# Tasks: 強化異常斷線清理、會話關閉契約與 SSH／WebSocket 心跳偵測

## 1. TUI 會話冪等關閉契約與防洩漏事件等待器（`internal/tui`）

- [x] 1.1 以 TDD 修改 `internal/tui/model.go`、`internal/tui/input.go` 與 `internal/tui/events.go`：新增受 `sessionMu` 保護之生命週期狀態（`closed`、`disconnected`、`closedCh`、`closeCtx`/`closeCancel`）與公開冪等方法 `Model.Close(ctx, reason) error`（未登入或已由 `DisconnectedEvent`/`Ctrl+C` 斷線者不重複呼叫，`ErrLobbyClosed`/`ErrSessionNotFound` 視為冪等成功，其餘以 `%w` 包裝回傳）；將 `submitLoginCmd`/`submitRegisterCmd` 綁定 `closeCtx` 並於 RPC 返回時防護關閉競態孤兒會話；`quitGracefully()` 統一改呼叫 `Close(ctx, lobby.DisconnectQuit)`；更新 `waitLobbyEventCmd`/`waitTableEventCmd` 同時監聽 `<-m.closedCh` 防止 goroutine 洩漏；於 `internal/tui/model_edge_cases_test.go` 補齊冪等重複呼叫、登入競態孤兒防護、`Ctrl+C` 後外部 `Close` 與等待器取消測試後執行 `go test -race -count=1 ./internal/tui` 通過

## 2. SSH 閘道異常斷線清理、結構化日誌與 Keepalive（`internal/adapter/ssh`）

- [x] 2.1 以 TDD 修改 `internal/adapter/ssh/gateway.go`：新增 `WithKeepAliveInterval(d)`（預設 `30s`、`0` 停用、`< 0` 回傳 `ErrInvalidConfig`）與 `WithKeepAliveTimeout(d)`（預設 `15s`、`<= 0` 回傳 `ErrInvalidConfig`）；以自管 `bubbleTeaMiddleware()`（沿用 `wishbubbletea.MakeOptions`）取代 `wishbubbletea.Middleware`，於 `defer` 中以有界 `context.WithoutCancel` 一律呼叫 `closer.Close(cleanCtx, lobby.DisconnectClientClosed)` 並改用注入之 `slog.Logger` 分級記錄退出錯誤；新增基於 `charmssh.ContextKeyConn` 的 `keepalive@openssh.com` 背景探測迴圈，於探測失敗或逾時時關閉底層連線並確保零 goroutine 洩漏；於 `internal/adapter/ssh/gateway_test.go` 補齊異常斷線自動觸發 `Lobby.Disconnect`、Keepalive 逾時中斷與選項驗證測試後執行 `go test -race -count=1 ./internal/adapter/ssh` 通過

## 3. Web 閘道斷線原因清理與 `go-kittyd` 心跳接線（`internal/adapter/web`）

- [x] 3.1 以 TDD 修改 `internal/adapter/web/bridge.go` 與 `internal/adapter/web/gateway.go`：於 `TeaTerminal` 追蹤 `closer sessionCloser` 與 `evictedSlow atomic.Bool`，於 `run()` 的 `defer`（在 `close(t.doneCh)` 前）以有界逾時呼叫 `closer.Close(cleanCtx, reason)`（背壓驅逐送 `DisconnectSlowConsumer`，其餘送 `DisconnectClientClosed`）；於 `web.Gateway` 新增 `WithPingInterval(d)`（預設 `30s`、`0` 停用）、`WithPongTimeout(d)`（預設 `60s`）與 `WithWriteTimeout(d)`（預設 `10s`）並轉交 `kittyd.Config`；於 `bridge_test.go` 與 `gateway_test.go` 補齊瀏覽器關閉自動 `Lobby.Disconnect(DisconnectClientClosed)`、背壓驅逐送 `DisconnectSlowConsumer`、Pong 逾時自動斷線與選項驗證測試後執行 `go test -race -count=1 ./internal/adapter/web` 通過

## 4. 本機 TUI、大廳觀測性與跨 Repo 依賴收尾（`cmd/qkmj`、`internal/lobby`、`go.mod`）

- [x] 4.1 以 TDD 修改 `cmd/qkmj/main.go`（`runLocalTUI` 加入 `defer model.Close(cleanCtx, lobby.DisconnectClientClosed)` 並以 `errors.Is` 區分正常取消與異常錯誤）與 `internal/lobby/actor.go`（`runDetachCleanup` 非預期拆桌錯誤日誌由 `DebugContext` 升級為 `WarnContext`）；補齊對應測試後執行 `make test-race` 通過
- [x] 4.2 確認上游 `go-kittyd` 已完成 `v0.2.2` 發布（或依多 Repo 規範先完成上游），更新 `go.mod`／`go.sum` 指向 `github.com/gjchentw/go-kittyd v0.2.2`（維持零 `replace` 指令），並執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate harden-abnormal-disconnect-and-keepalive --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
