# Tasks

## 1. Rules 層自身宣告思考時間累加（TDD）

- [x] 1.1 [RED] 於 `internal/rules/turn_test.go` 新增表格驅動測試，涵蓋：`WaitSelfDeclare`（`SelfDeclarePass`、暗槓、加槓、自摸）累加 `thinkElapsed`、`WaitDraw` 與 `WaitClaims` 不累加 `thinkElapsed`；確認新測試失敗。
- [x] 1.2 [GREEN] 修改 `internal/rules/turn.go` 的 `applySelfDeclare`，於驗證通過後將 `thinkElapsed` 累加至 `e.thinkingTime[action.Seat]`，並跑 `make test-race` 確認綠燈。
- [x] 1.3 [TEST] 於 `internal/table/settlement_test.go` 新增整合測試，驗證 Table 端「`SelfDeclarePass`（經過 2s）→ `Discard`（經過 3s）」累計為 5s，且「`WaitDraw`（經過 4s）→ `Draw`」與「`WaitClaims`（經過 5s）→ `Pass`/`Claim`」皆不計入任何座位；跑 `make test-race`。

## 2. TUI 羅盤即時計時階段凍結與基準同步（TDD）

- [x] 2.1 [RED] 於 `internal/tui` 新增表格驅動測試，涵蓋：
  - 丟牌後 `DiscardedEvent` 與 `PhaseWaitClaims`／`PhaseWaitChowChoice` 期間時鐘前進 5s，四家皆凍結於累計值且羅盤風位反白維持 `CurrentTurn`；
  - `PhaseWaitDraw` 期間時鐘前進 4s 凍結，摸進牌轉入 `PhaseWaitDiscard` 後過 3s 僅增加 3s；
  - `PhaseWaitSelfDeclare` 經過 4s 後收到後端累計 +4s 之 `PhaseWaitDiscard` 快照再過 3s，總計顯示 `+7s`（不重複計時亦不倒跳）；
  - 他家吃／碰轉入 `PhaseWaitDiscard` 後改由宣告者起算；
  - 確認測試失敗。
- [x] 2.2 [GREEN] 於 `internal/tui/model.go` 實作 `isActiveThinkingPhase`、`timerFrozen`／`liveTurnPhase`／`liveTurnBase` 基準追蹤，更新 `computeLiveThinking`、`syncFromSnapshot`、`applyRulesTurnEvent` 與 `HandStartedEvent`／`detachTable` 重設邏輯；跑 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 整理 `internal/tui/model.go` 計時同步輔助方法，維持低圈複雜度與 `use-modern-go` 風格，再跑 `make test-race`。

## 3. Pre-Archive 驗證與收尾

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`lint` 與覆蓋率全數通過。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical／High 問題。
- [x] 3.3 封存 `freeze-live-timer-during-claims`（同步更新 `rules/turn-cycle` 與 `tui/table-canvas` 主規格）、提交並推送，回報 Issue #3。
