# Tasks: 內建 AI 玩家破產救濟機制（`QKMJ0`–`QKMJ9`）

## 1. 儲存層 AI 原子破產救濟（`internal/store`）

- [x] 1.1 以 TDD 修改 `internal/store/types.go`、`internal/store/account.go` 與 `internal/store/account_test.go`：新增 `BotReliefResult` 與 `Store.GrantBotRelief(ctx, username)`，驗證帳號存在且具 `bot` 角色（非 AI 帳號回傳包裝 `ErrInvalidRole` 之錯誤，不合法或不存在回傳對應哨兵錯誤），於符合 `balance < ReliefThreshold && games_played >= ReliefMinGames` 時以條件式原子 SQL `CASE` 補回 `20000`（未符條件時不執行無謂寫入），補齊 SQLite 單元測試（滿 16 局負數／低於 20000 救濟、未滿 16 局不救濟、高於 20000 不救濟、真人拒絕、不存在帳號）並通過 `go test -race -count=1 ./internal/store`

## 2. 純規則引擎局間餘額同步（`internal/rules`）

- [x] 2.1 以 TDD 修改 `internal/rules/match.go` 與 `internal/rules/match_test.go`：新增純函式方法 `MatchEngine.SetSeatBalance(seat, balance)`（僅允許於 `HandPhaseWaitReady` 更新合法座位餘額；非法座位回傳包裝 `ErrInvalidAction`、非 `HandPhaseWaitReady` 回傳包裝 `ErrInvalidPhase`），驗證北風北後更新餘額並於下一將東風一局正確以新餘額起算且不影響原四圈統計，通過 `go test -race -count=1 ./internal/rules`

## 3. 牌桌雙時機 AI 救濟、Lobby 透傳與 Composition Root 接線（`internal/table`、`internal/lobby`、`cmd/qkmj`）

- [x] 3.1 以 TDD 修改 `internal/table/ports.go`、`internal/table/events.go`、`internal/table/types.go`、`internal/table/actor.go`、`internal/table/settlement.go` 及測試：新增 `BotReliefOutcome`、`BotReliefGranter`、`WithBotReliefGranter`（`nil` 回傳 `ErrInvalidConfig`）與強型別 `BotReliefEvent`；於 `handleAddBot`（入座前）與 `processMatchEvents` 處理 `RoundCycleCompletedEvent` 後（等待進入新一將前）觸發救濟、同步席位與 `MatchEngine` 餘額、記錄結構化 `slog` 日誌並廣播 `BotReliefEvent`，且於 `GrantBotRelief` 失敗時記錄 `WarnContext` 容錯不中斷；通過 `go test -race -count=1 ./internal/table`
- [x] 3.2 以 TDD 修改 `internal/lobby/types.go`、`internal/lobby/actor.go`、`internal/lobby/table_commands.go`、`cmd/qkmj/adapter.go` 與 `cmd/qkmj/main.go`：新增 `lobby.WithBotReliefGranter` 並透傳至每張建桌；於 `storeAdapter` 實作 `GrantBotRelief` 並於 `startLobby` 自動注入（涵蓋正式伺服器與 `--local-tui`）；補齊整合測試並通過 `go test -race -count=1 ./internal/lobby ./cmd/qkmj`

## 4. TUI 事件呈現與完整品質閘門（`internal/tui`）

- [x] 4.1 以 TDD 修改 `internal/tui/format.go`、`internal/tui/model.go` 與 `internal/tui/model_edge_cases_test.go`：新增 `FormatBotReliefNotice` 並於 `applyTableEvent` 處理 `table.BotReliefEvent`，即時同步 `tableSummary` 與 `tableState.Balances` 席位餘額並於訊息區顯示正體中文系統救濟通知（不搶奪 `ModeTalk` 輸入列焦點）；補齊測試並執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate add-bot-relief --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
