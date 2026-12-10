# Tasks

## 1. 右側玩家金額結算前顯示邏輯（`internal/tui/render_table.go`）

- [x] 1.1 （RED → GREEN）於 `internal/tui/render_table_test.go` 新增表驅動單元測試，驗證 `RenderTableCanvas` 於 `OverlayWin`、`OverlaySettle`、`OverlayDraw` 時右側玩家名單顯示 `Settled.Balances[seat].Before`（即使 `Summary.Seats` 已更新為結算後或 AI 救濟後 `20000`），且 `OverlaySettle` 中央明帳仍完整呈現 `Before ± Delta = After`；於 `OverlayNone` 與 `OverlayCycleStats` 時右側玩家名單顯示 `Summary.Seats` 最新真實餘額（含 `After` 與救濟後 `20000`）；並實作 `isPreSettlementOverlay` 與更新 `renderPlayerList`，執行 `make test-race` 通過。

## 2. 會話結算餘額同步與跨將 AI 破產救濟公告延遲沖洗（`internal/tui/model.go`、`input.go`）

- [x] 2.1 （RED → GREEN）於 `internal/tui/model_edge_cases_test.go` 新增一般局快速連按兩次 `<ENTER>` 測試：在尚未收到非同步 `tableSnapshotMsg` 前，驗證 `HandSettledEvent` 收到後於 `OverlayWin` 與 `OverlaySettle` 畫面右側皆顯示 `Before`，且按下第 2 次 `<ENTER>` 離開 `OverlaySettle` 進入 `OverlayNone` 當下右側立即顯示 `After`；於 `Model.handleHandSettled` 同步更新 `m.tableSummary.Seats[i].Balance = change.After`，執行 `make test-race` 通過。
- [x] 2.2 （RED → GREEN）於 `internal/tui/model_edge_cases_test.go` 新增北四跨將 AI 破產救濟延遲揭曉測試，驗證：`HandSettledEvent` → `RoundCycleCompletedEvent` → `BotReliefEvent` 連續送達後，於 `OverlayWin` 與 `OverlaySettle` 期間右側顯示 `Before` 且訊息區尚未印出救濟公告；於 `OverlaySettle` 按 `<ENTER>` 進入 `OverlayCycleStats` 當下，右側立即切換為 `$20000`（其他席位顯示 `After`）並同步依序印出救濟公告；另驗證非結算疊加期間（等桌／一般打牌）收到 `BotReliefEvent` 仍維持即時更新與通知且不搶奪 `ModeTalk` 焦點；實作 `pendingBotReliefs` 暫存與 `flushPendingBotReliefNotices()` 並串接至 `applyBotRelief`、`handleWaitEnterKey` 及 `HandStartedEvent`，執行 `make test-race` 通過。
- [x] 2.3 （RED → GREEN）於 `internal/tui/model_edge_cases_test.go` 新增結算疊加期間異常退場測試，驗證於 `OverlayWin`／`OverlaySettle` 暫存 `BotReliefEvent` 後遭遇 `SeatLeftEvent`（退回等桌）、`MatchAbortedEvent`、`SettlementFailedEvent` 或 `DissolvedEvent` 時，皆安全清空 `pendingBotReliefs` 與 `settled` 不跨局殘留；補齊各離場清理路徑後執行 `make test-race` 通過。

## 3. 整合驗證與品質閘門

- [x] 3.1 執行完整品質閘門 `make check`、`make coverage-check` 與 `GOWORK=off make check`，確認零 lint 錯誤、零資料競態、架構邊界測試通過且測試覆蓋率達標（`>= 90%`）。
- [x] 3.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），確認零 Critical / High 問題。

## Workflow follow-up

- 實作並通過品質閘門後，同步 delta spec 至主規格並歸檔變更 `defer-tui-settled-balance-display`。
