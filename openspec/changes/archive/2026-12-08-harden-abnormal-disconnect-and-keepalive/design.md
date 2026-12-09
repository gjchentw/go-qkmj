# Design: 強化異常斷線清理、會話關閉契約與 SSH／WebSocket 心跳偵測

## Context

詳見 `proposal.md`。目前 `Lobby.Disconnect` 與 `Table.Disconnect` 已完整實作離線清理（含退桌、中止牌局記棄賽、房主解散牌桌與事件通道關閉），但除 `/quit` 與登入完成後之 `Ctrl+C` 外，SSH 與 Web 閘道於 `tea.Program.Run()` 結束後皆未呼叫 `Lobby.Disconnect`，造成殭屍在線帳號、牌桌卡死與事件等待器 goroutine 洩漏。此外，SSH 與 WebSocket 亦缺乏應用層心跳以對抗半開 TCP 斷網。

本設計依多 Repo 由底向上順序協作：先於上游 `go-kittyd`（變更 `add-ws-keepalive-deadlines`，發布 `v0.2.2`）提供通用的 WebSocket Ping/Pong 與寫入逾時，再於 `go-qkmj` 串接全鏈路清理與 SSH Keepalive。

## Goals / Non-Goals

**Goals:**
- 建立單一、冪等且併發安全之 `tui.Model.Close(ctx, reason)` 契約，統一涵蓋 `/quit`、`Ctrl+C`、SSH 斷線／心跳逾時／閒置逾時、Web 斷線／心跳逾時／慢消費者背壓驅逐、`--local-tui` 退出與伺服器 `Shutdown`。
- 徹底消除認證 RPC 進行中斷線造成的孤兒會話競態，以及 `waitLobbyEventCmd`／`waitTableEventCmd` 永久阻塞之 goroutine 洩漏。
- 以 `keepalive@openssh.com`（SSH）與 RFC 6455 Ping/Pong（WebSocket via `go-kittyd v0.2.2`）在 ~30–60 秒內主動偵測半開斷網。
- 貫徹 `golang-error-handling` 單一處理原則與結構化 `slog` 分級日誌，消除 Charm 全域 logger 誤報 `ERROR`。

**Non-Goals:**
- 不引入「斷線重連寬限期」或「回合操作倒數自動出牌」（維持既有 `Table.Disconnect` 即時退桌／解散規則）。
- 不新增跨節點共享連線狀態或 DB 心跳寫入（持續遵守 `AGENTS.md` 水平擴展不變量）。

## Decisions

### 1. `tui.Model` 冪等併發安全關閉契約（`Close(ctx, reason)`）與防洩漏設計

- **決定**：
  - 於 `tui.Model` 新增受 `sessionMu sync.Mutex` 保護之生命週期狀態：`closed bool`、`disconnected bool`、`closedCh chan struct{}`、`closeCtx context.Context`、`closeCancel context.CancelFunc`。
  - **認證競態防護**：
    - `submitLoginCmd` / `submitRegisterCmd` 以 `context.WithTimeout(m.closeCtx, timeout)` 呼叫 `client.Login` / `client.Register`。
    - 登入／註冊回傳後、寫入 `m.sessionID` 前，於 `sessionMu` 鎖下檢查 `m.closed`：若 `Model` 已於 RPC 飛行期間關閉，立即使用 `context.WithTimeout(context.Background(), timeout)` 補發 `client.Disconnect(cleanCtx, sess.ID(), m.closeReason)` 並直接丟棄該 session，徹底杜絕孤兒會話。
    - 若正常完成，於鎖下紀錄 `m.sessionID = sess.ID()`。
  - **冪等 `Close(ctx context.Context, reason lobby.DisconnectReason) error`**：
    1. 於 `sessionMu` 鎖下：若 `!m.closed`，設 `m.closed = true`、`m.closeReason = reason`，呼叫 `m.closeCancel()` 並關閉 `m.closedCh`（立即喚醒所有 `waitLobbyEventCmd`／`waitTableEventCmd`）。
    2. 檢查是否仍須呼叫 `Lobby.Disconnect`：僅當 `m.sessionID != ""` 且 `!m.disconnected` 時設 `m.disconnected = true` 並取出 `sid`；否則直接回傳 `nil`（涵蓋未登入、`/quit` 收到 `DisconnectedEvent`、`Ctrl+C` 已先觸發，或重複呼叫 `Close`）。
    3. 於鎖外使用傳入的 `ctx`（若未帶 deadline 則包一層 `m.opTimeout`）呼叫 `m.client.Disconnect(callCtx, sid, reason)`；若錯誤匹配 `lobby.ErrLobbyClosed` 或 `lobby.ErrSessionNotFound`，視為冪等成功回傳 `nil`；其他非預期錯誤以 `fmt.Errorf("disconnect lobby session %s: %w", sid, err)` 包裝回傳（單一處理原則：由呼叫端統一決定日誌層級，不在 `Close` 內重複記 log）。
  - **`Ctrl+C`（`quitGracefully`）統一走 `Close`**：
    - `quitGracefully()` 呼叫 `m.Close(ctx, lobby.DisconnectQuit)`，若回傳非預期錯誤才由 TUI logger 記 `Warn`，隨後回傳 `disconnectDoneMsg{}` → `tea.Quit`。
  - **可取消事件等待器**：
    - `waitLobbyEventCmd(ch, done)` 與 `waitTableEventCmd(tableID, ch, done)` 改以 `select` 同時等待 `<-ch` 與 `<-done`（`m.closedCh`），確保即使外部未關閉 channel 或 `Disconnect` 失敗亦零 goroutine 洩漏。

### 2. SSH 閘道自管 `bubbletea/v2` 中介層與 OpenSSH Keepalive

- **決定**：
  - 於 `internal/adapter/ssh/gateway.go` 以私有 `g.bubbleTeaMiddleware()` 取代 `wishbubbletea.Middleware(g.teaHandler)`，重用 `wishbubbletea.MakeOptions(sess)` 與既有 `activeterm`／`sessionLimit`／`panicRecovery` 中介層：
    1. 建立 `model`（支援既有測試 hook `withModelFactory`，並以 `type sessionCloser interface { Close(context.Context, lobby.DisconnectReason) error }` 解耦測試用 stub model）。
    2. 以 `defer` 保護：無論 `program.Run()` 正常結束、因斷線取消或 panic，皆以 `context.WithTimeout(context.WithoutCancel(sess.Context()), defaultCleanupTimeout)` 呼叫 `closer.Close(cleanCtx, lobby.DisconnectClientClosed)`；若有非預期錯誤則以 `g.cfg.logger.Warn` 記錄。
    3. `program.Run()` 錯誤分級：`nil`、`tea.ErrProgramKilled`、`context.Canceled` 記 `Debug`；其餘記 `Warn`，徹底取代 Charm 全域 `log.Error`。
  - **SSH Keepalive（`keepalive@openssh.com`）**：
    - 新增 `WithKeepAliveInterval(d time.Duration)`（預設 `30s`，`0` 停用，`< 0` 回傳 `ErrInvalidConfig`）與 `WithKeepAliveTimeout(d time.Duration)`（預設 `15s`，`<= 0` 回傳 `ErrInvalidConfig`）。
    - 從 `sess.Context().Value(charmssh.ContextKeyConn)` 取得 `gossh.Conn`（相容測試環境無該 key 時略過）。
    - 啟動 `keepAliveLoop` goroutine（隨 session 結束關閉 `stopKeepAlive` 並 `Wait` 回收）：每 `keepAliveInterval` 透過單次探測 goroutine 呼叫 `conn.SendRequest("keepalive@openssh.com", true, nil)` 並受 `keepAliveTimeout` 限時；若回傳錯誤或逾時，以 `g.cfg.logger.Warn` 記錄後呼叫 `conn.Close()`，進而觸發 `sess.Context()` 取消與 `defer closer.Close(...)`。
- **替代方案考量**：
  - *僅依賴 `wish.WithIdleTimeout`*：因打牌每秒重繪會透過 `serverConn.Write` 重置 deadline，在對局中完全失效，故必須導入協議層 `keepalive@openssh.com`。

### 3. Web 閘道斷線原因精準傳遞與 `go-kittyd` 心跳接線

- **決定**：
  - `internal/adapter/web/bridge.go`：
    - `TeaTerminal` 持有 `closer sessionCloser`（由 `tui.Model` 滿足）與 `evictedSlow atomic.Bool`。
    - `boundedWriter.onOverflow` 先執行 `t.evictedSlow.Store(true)` 再呼叫 `t.triggerClose()`。
    - `TeaTerminal.run()` 的 `defer` 在 `t.triggerClose()` 之後、`close(t.doneCh)` 之前，以 `context.WithTimeout(context.Background(), defaultCleanupTimeout)` 呼叫 `closer.Close(cleanCtx, reason)`（`evictedSlow.Load()` 為 true 時傳 `lobby.DisconnectSlowConsumer`，否則傳 `lobby.DisconnectClientClosed`）；非預期錯誤記 `t.logger.Warn`。
    - 如此 `Gateway.Shutdown(ctx)` 等待 `<-term.Done()` 時必然同時保證所有 `Lobby.Disconnect` 已執行完畢。
  - `internal/adapter/web/gateway.go`：
    - 新增 `WithPingInterval(d)`（預設 `30s`，`0` 停用，`< 0` 回傳 `ErrInvalidConfig`）、`WithPongTimeout(d)`（預設 `60s`，`<= 0` 回傳 `ErrInvalidConfig`）與 `WithWriteTimeout(d)`（預設 `10s`，`<= 0` 回傳 `ErrInvalidConfig`）。
    - 建構 `kittyd.Config` 時對應傳遞（若 `pingInterval == 0` 傳 `-1` 顯式告知 `go-kittyd` 停用心跳，否則傳實際值與 `PongTimeout`/`WriteTimeout`）。

### 4. `--local-tui` 與 `Lobby.runDetachCleanup` 一致性

- **決定**：
  - `cmd/qkmj/main.go` 的 `runLocalTUI` 於 `prog.Run()` 後以 `defer` 呼叫 `model.Close(cleanCtx, lobby.DisconnectClientClosed)`；並若 `prog.Run()` 回傳 `context.Canceled` 或 `tea.ErrProgramKilled`（例如外部 `SIGTERM`）視為正常優雅退出。
  - `internal/lobby/actor.go` 的 `runDetachCleanup` 將非預期之 `cleanup.tbl.Disconnect` 失敗日誌升級為 `WarnContext`，以利維運觀測。

## Risks / Trade-offs

- **[Risk] `keepalive@openssh.com` 在個別極端非標準 SSH 實作中若忽略 `wantReply=true` 而不回傳 `SSH_MSG_REQUEST_FAILURE` 亦不回傳 `SUCCESS`**
  → Mitigation：依 RFC 4254 §4，任何合規 SSH 客戶端對 `wantReply=true` 的未知 global request 皆會回覆 `SSH_MSG_REQUEST_FAILURE`（OpenSSH / PuTTY / Terminal / iTerm2 / Go `x/crypto/ssh` 皆如此，且 `SendRequest` 僅在底層傳輸錯誤才回傳 `err != nil`，`ok=false, err=nil` 代表對端仍存活！）；同時保留 `WithKeepAliveInterval(0)` 可關閉。
- **[Risk] 跨 Repo 發布順序**
  → Mitigation：嚴格依 `AGENTS.md` 多 Repo 規範由底向上執行——先在 `go-kittyd` 完成 TDD、驗證、封存並 tag `v0.2.2`，再在 `go-qkmj` 升級 `go.mod` 至 `go-kittyd v0.2.2` 並通過 `GOWORK=off make check`。
