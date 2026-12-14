## Why

GitHub Issue #3：玩家丟牌後、其他家尚未回應（吃／碰／槓／胡／過）期間，右下羅盤的即時計時仍持續在「丟牌者」身上跳動，造成誤解。雖然 `internal/rules` 與 `internal/table` 不會把宣告等待時間計入丟牌者，但 TUI 的 `computeLiveThinking` 僅依 `m.turnSeat` 累加。進一步盤點也發現兩個同源不一致：
1. `PhaseWaitDraw`（等待按空白鍵摸牌或槓後補摸）：後端不計入思考時間，但 TUI 在 `TurnChangedEvent` 即開始跳秒，導致出牌時秒數倒跳。
2. `PhaseWaitSelfDeclare`（摸牌後的自摸／暗槓／加槓／九么九和／過選單）：原版 `qkmj` 從摸進牌起算思考時間，但現行 `TurnEngine.applySelfDeclare` 忽略了 `thinkElapsed`，導致自宣告思考後選擇「過」再出牌時秒數倒跳。

## What Changes

- **Rules 層（`rules/turn-cycle`）**：`TurnEngine.applySelfDeclare` 改為將傳入的 `thinkElapsed` 累加至行動座位的 `thinkingTime[seat]`；摸牌（`PhaseWaitDraw`）與他家宣告視窗（`PhaseWaitClaims`／`PhaseWaitChowChoice`）維持不計入（與原版 `qkmj` 一致）。
- **TUI 層（`tui/table-canvas`）**：
  - 羅盤即時計時改為僅在主動思考階段（`PhaseWaitSelfDeclare` 與 `PhaseWaitDiscard`，且無結算疊加層）替 `CurrentTurn` 累加經過秒數；在 `PhaseWaitClaims`、`PhaseWaitChowChoice`、`PhaseWaitDraw` 期間四家皆凍結於累計值。
  - 收到 `DiscardedEvent` 時立即套用 `e.ThinkingTime` 並進入凍結，避免等待快照回傳期間短暫多跳 1 秒。
  - 當進入主動思考階段、回合換人或同座位快照 `ThinkingTime` 更新（例如 `SelfDeclarePass` 後端入帳）時重設 `turnStartedAt`，確保不重複計算亦不倒跳。
  - 羅盤中央「東／南／西／北」風位反白維持跟隨 `CurrentTurn` 不變。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
- `rules/turn-cycle`：修改「注入式累計思考時間」，將 `PhaseWaitSelfDeclare` 納入累計並明確界定 `PhaseWaitDraw` 與宣告視窗不計入。
- `tui/table-canvas`：新增羅盤即時計時階段凍結與基準同步規格。

## Impact

- `internal/rules/turn.go`（`applySelfDeclare`）、`internal/rules/turn_test.go`。
- `internal/table/settlement_test.go`（補齊 `SelfDeclare` → `Discard` 累計測試，驗證 Table 既有 `turnStartedAt` 重設邏輯配合無誤）。
- `internal/tui/model.go`（`computeLiveThinking`、`syncFromSnapshot`、`applyRulesTurnEvent`）、對應 `_test.go`。
- 不變更公開事件型別與 `HandSnapshot` 結構，不影響 `store`／`lobby`／`adapter`。
