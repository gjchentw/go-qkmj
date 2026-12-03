# Tasks

## 1. `internal/table`：`HandID` 全域唯一、Functional Options 與結算失敗結構化日誌

- [x] 1.1 （TDD RED → GREEN）於 `internal/table/types.go`、`internal/table/actor.go`、`internal/table/settlement.go` 實作 `HandIDGenerator`（預設使用 Go 1.27 標準庫 `uuid.NewV7()`，格式 `<tableID>-<handSeq>-<uuidv7>`）、`WithHandIDGenerator` 與 `WithLogger`（皆於 `nil` 時回傳包裝 `ErrInvalidConfig` 之錯誤；`logger` 預設 `slog.Default()`），並於 `advanceHand()`（開局與 `rules.MatchProgressedEvent`）快取當局 `t.handID`，維持同局重試冪等性；於 `internal/table/types_test.go` 與 `internal/table/settlement_test.go` 補齊單元測試（驗證 `nil` option 拒絕、兩張相同 `tableID` 與 `nodeName` 牌桌預設產生不同 `HandID` 不撞車、`WithHandIDGenerator` 確定性注入、跨局更新與同局快取一致），執行 `make test-race` 通過。
- [x] 1.2 （TDD RED → GREEN）於 `internal/table/settlement.go` 更新 `handleSettlementFailure`（以低基數訊息 `"hand settlement failed"` 與結構化欄位 `table_id`、`hand_id`、`node_name`、`error` 呼叫 `t.logger.ErrorContext` 記錄一次）並將 `maybeRecordAbandon` 改用 `t.logger`；於 `internal/table/settlement_test.go` 注入捕獲式 `slog.Handler` 驗證結算失敗時精準記錄一次結構化日誌且包含完整屬性與錯誤原因，執行 `make test-race` 通過。

## 2. `internal/lobby`：進程啟動世代碼 `bootID` 強化 `TableID` 跨重啟唯一性

- [x] 2.1 （TDD RED → GREEN）於 `internal/lobby/actor.go` 的 `NewLobby` 使用 Go 標準庫 `crypto/rand.Text()` 產生 8 字元小寫 `bootID`，並於 `internal/lobby/table_commands.go` 將新建牌桌 ID 格式改為 `<nodeName>-<bootID>-tbl-<seq>`；於 `internal/lobby/table_commands_test.go` 新增測試驗證兩個使用相同 `NodeName`（例如 `qkmj-node-1`）建立的 `Lobby` 實例其首張牌桌產生不同 `TableID` 且符合格式，執行 `make test-race` 通過。

## 3. `internal/tui`：結算失敗友善提示與 UI 狀態清理

- [x] 3.1 （TDD RED → GREEN）於 `internal/tui/model.go` 的 `table.SettlementFailedEvent` 處理路徑改為顯示固定正體中文友善訊息 `"結算寫入失敗，本場已安全中止，請稍後再試"`（不得暴露 `e.Err.Error()` 亦不得重複寫入 `slog`），並同步清除 `overlay = OverlayNone`、`waitEnterPrompt = ""`、呼叫 `clearActionPrompts()`（保留 `ModeTalk`／`ModePrompt`）、設定 `timerRunning = false` 與 `tableSummary.State = table.StateOpen`；於 `internal/tui/model_edge_cases_test.go` 更新並擴充測試驗證上述所有不變量，執行 `make test-race` 通過。

## 4. 全域品質閘門與 5 軸程式碼審查

- [x] 4.1 執行完整驗證與審查：`openspec validate fix-settlement-hand-id-uniqueness --strict`、`make check`、`make coverage-check`（總覆蓋率 >= 90%）、`GOWORK=off make check`、`GOWORK=off make coverage-check` 全部通過，並依 `code-review-and-quality`（Correctness、Readability、Architecture、Security、Performance）與 `golang-error-handling` 準則完成完整 `git diff` 審查，確認無任何 Critical / High 項目與 `go.mod` 本機 `replace`。

## Workflow follow-up

- 待使用者審核實作完成後，依序執行 spec 同步、變更歸檔、提交與推送。
