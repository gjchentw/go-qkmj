# Proposal: 強化異常斷線清理、會話關閉契約與 SSH／WebSocket 心跳偵測

## Why

目前除 `/quit` 與登入完成後的 `Ctrl+C` 外，任何異常離線（直接關閉 SSH 視窗／瀏覽器分頁、Web 慢消費者背壓驅逐、SSH 閒置逾時、或在登入 RPC 進行中斷線）皆只中止 `bubbletea/v2` 程式，未呼叫 `Lobby.Disconnect`，導致殭屍在線帳號、牌桌永久卡死以及 `waitLobbyEventCmd`／`waitTableEventCmd` goroutine 永久洩漏。此外，SSH 與 WebSocket 皆缺乏應用層心跳探測，在斷網／半開 TCP 情境下（尤其打牌中每秒計時器重繪會不斷重置 SSH `IdleTimeout`）無法於合理時間內偵測對端失聯。

## What Changes

- **TUI 會話統一關閉契約與防洩漏（`internal/tui`）**：
  - 於 `tui.Model` 新增冪等且併發安全之 `Close(ctx context.Context, reason lobby.DisconnectReason) error`：立即關閉內部停止信號以解除 `waitLobbyEventCmd`／`waitTableEventCmd` 阻塞、取消進行中之登入／註冊 RPC，並對已建立（或競態晚到）的 `ClientSession` 確實呼叫 `Lobby.Disconnect`（已由 `/quit`、`Ctrl+C` 或 `DisconnectedEvent` 結束者不重複斷線）。
  - `Ctrl+C`（`quitGracefully`）改由同一套同步關閉契約驅動，避免雙重呼叫或與認證 RPC 競態留下孤兒會話。
- **SSH 閘道斷線清理、結構化日誌與 OpenSSH Keepalive（`internal/adapter/ssh`）**：
  - 改以自管 `bubbletea/v2` 會話中介層（保留 `wishbubbletea.MakeOptions`），於 `program.Run()` 結束或 panic 恢復後一律透過 `defer` 以有界 `context.WithoutCancel` 呼叫 `model.Close(cleanCtx, lobby.DisconnectClientClosed)`；並統一以注入之 `slog.Logger` 分級記錄（正常退出／取消記 `Debug`，非預期錯誤記 `Warn`/`Error`），不再走 Charm 全域 logger 誤報 `ERROR`。
  - 新增 Functional Options `WithKeepAliveInterval(d)`（預設 `30s`，`0` 停用）與 `WithKeepAliveTimeout(d)`（預設 `15s`），於每條活動 SSH 連線定期發送 `keepalive@openssh.com` 探測，連續逾時或失敗時主動關閉連線以觸發上述清理鏈。
- **Web 閘道斷線清理、原因區分與 `go-kittyd` 心跳接線（`internal/adapter/web`）**：
  - 於 `TeaTerminal.run()` 的 `defer`（在 `close(t.doneCh)` 之前）一律以有界逾時呼叫 `model.Close(cleanCtx, reason)`；若由輸出背壓溢位（`ErrSlowConsumer`）觸發則傳入 `lobby.DisconnectSlowConsumer`，其餘傳輸斷線傳入 `lobby.DisconnectClientClosed`。
  - 於 `web.Gateway` 新增 Functional Options `WithPingInterval(d)`（預設 `30s`，`0` 停用）、`WithPongTimeout(d)`（預設 `60s`）與 `WithWriteTimeout(d)`（預設 `10s`），轉交給 `go-kittyd v0.2.2+` 的 `kittyd.Config` 啟用標準 WebSocket Ping/Pong 心跳與寫入逾時。
- **本機 TUI 與大廳錯誤觀測性一致性（`cmd/qkmj`、`internal/lobby`）**：
  - `cmd/qkmj` `--local-tui` 於 `prog.Run()` 結束後同樣 `defer model.Close(...)`，並以 `errors.Is` 區分正常退出與意外錯誤。
  - `internal/lobby/actor.go` 的 `runDetachCleanup` 將非預期之 `Table.Disconnect` 失敗日誌由 `DebugContext` 升級為 `WarnContext`（維持 `ErrTableClosed`／`ErrNotSeated` 靜默忽略），符合 `golang-error-handling` 嚴重度分級。

## Capabilities

### New Capabilities

（無）

### Modified Capabilities

- `tui/shell-and-inputs`：補齊會話異常退出之冪等清理契約（`Model.Close`）、認證競態孤兒連線防護與可取消事件等待器零洩漏保證。
- `adapter/ssh-gateway`：補齊客戶端異常中斷時必觸發 `Lobby.Disconnect(DisconnectClientClosed)`、統一結構化 `slog` 分級日誌，以及可組態 `keepalive@openssh.com` 心跳逾時斷線。
- `adapter/web-gateway`：補齊瀏覽器關閉／背壓驅逐／心跳逾時時必觸發 `Lobby.Disconnect`（精準區分 `DisconnectClientClosed` 與 `DisconnectSlowConsumer`），並透過 `go-kittyd` 啟用可組態 WebSocket Ping/Pong 心跳與寫入逾時。

## Impact

- 影響檔案：`internal/tui/{model,input,events}.go`、`internal/adapter/ssh/gateway.go`、`internal/adapter/web/{gateway,bridge}.go`、`cmd/qkmj/main.go`、`internal/lobby/actor.go` 與對應測試檔。
- 跨 Repo 相依：須先完成上游 `go-kittyd` 變更 `add-ws-keepalive-deadlines` 並發布 `v0.2.2`，再更新 `go-qkmj/go.mod` 升級 `github.com/gjchentw/go-kittyd` 至 `v0.2.2`（維持零 `replace` 指令，通過 `GOWORK=off make check`）。
- 既有牌桌與大廳規則不變：`Table.Disconnect` 既有之「非房主斷線中止牌局記棄賽並回 `StateOpen`、房主斷線解散牌桌」語意完全沿用，本變更確保所有異常斷線路徑都能可靠抵達此既有清理鏈。
