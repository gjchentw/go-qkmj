## Context

目前計時在三層之間存在不對齊：
1. `Table.handleSubmitAction`（`internal/table/actor.go`）在每個合法動作都計算 `elapsed = clock() - t.turnStartedAt` 傳給 `MatchEngine.Apply(action, elapsed)`，成功後重設 `t.turnStartedAt = clock()`。
2. `TurnEngine`（`internal/rules/turn.go`）僅在 `executeDiscard` 累加 `e.thinkingTime[seat] += thinkElapsed`；`applyDraw`、`applySelfDeclare`、`applyClaim` 均未累加。
3. `Model.computeLiveThinking`（`internal/tui/model.go`）只要 `m.overlay == OverlayNone` 且 `m.turnSeat` 有效，就持續加上 `clock() - m.turnStartedAt`，不分 `TurnPhase`，也不在同座位快照累計值更新時重設 `m.turnStartedAt`。

結果造成：
- **Issue #3**：丟牌後進入 `PhaseWaitClaims`／`PhaseWaitChowChoice`，`CurrentTurn` 仍是丟牌者，畫面持續替丟牌者跳秒。
- **同源倒跳**：`PhaseWaitDraw` 與 `PhaseWaitSelfDeclare` 畫面都在跳秒，但後端未計入，丟牌結算時秒數往回跳。

## Goals / Non-Goals

**Goals**
- 後端 `rules` 與原版 `qkmj` 對齊：從摸進牌（或莊家開局首手／吃碰後）到丟牌（含 `PhaseWaitSelfDeclare` 與 `PhaseWaitDiscard`）皆計入該玩家思考時間；`PhaseWaitDraw` 與宣告視窗（`PhaseWaitClaims`／`PhaseWaitChowChoice`）不計入。
- TUI 羅盤即時計時與後端 100% 一致：只在主動思考階段跳秒，其餘階段凍結，零重複計算、零秒數倒跳。

**Non-Goals**
- 不改變宣告視窗（吃／碰／槓／胡／過）的計時規則（維持不計入任何人）。
- 不改變羅盤中央「東／南／西／北」風位反白邏輯（維持跟隨 `CurrentTurn`）。
- 不新增公開事件型別、快照欄位或改變 `Table` 對外介面。

## Decisions

1. **`TurnEngine.applySelfDeclare` 累加 `thinkElapsed`**：
   - 在 `applySelfDeclare` 驗證通過後、`switch action.SelfDeclare` 前執行 `e.thinkingTime[action.Seat] += thinkElapsed`。
   - 如此不論選擇 `SelfDeclarePass`（續進 `WaitDiscard`）、`SelfDeclareConcealedKong`、`SelfDeclareAddedKong`、`SelfDeclareSelfWin` 或 `SelfDeclareNineTerminals`，思考耗時皆準確計入。
   - `Table.handleSubmitAction` 既有「動作成功後重設 `t.turnStartedAt = t.clock()`」機制已完全吻合分段累計，無需改動 `internal/table/actor.go`（僅補測試驗證）。
   - `MatchEngine` 四圈總時間最後由 `Table` 以牆鐘時間覆寫，不受影響。

2. **TUI 主動思考階段判斷 `isActiveThinkingPhase(phase rules.TurnPhase) bool`**：
   - 僅 `PhaseWaitSelfDeclare` 與 `PhaseWaitDiscard` 回傳 `true`；`PhaseWaitClaims`、`PhaseWaitChowChoice`、`PhaseWaitDraw`、`PhaseNotStarted`、`PhaseHandEnded`、`PhaseUnknown` 皆回傳 `false`。
   - `computeLiveThinking()` 需同時滿足 `m.overlay == OverlayNone`、`!m.timerFrozen`、`isActiveThinkingPhase(m.snapshot.TurnPhase)` 才替 `m.turnSeat` 加上 `clock() - m.turnStartedAt`。

3. **即時凍結與基準重設（消除非同步快照空窗與雙重累計）**：
   - `Model` 記錄：`liveTurnPhase rules.TurnPhase`、`liveTurnBase time.Duration`、`timerFrozen bool`。
   - 收到 `DiscardedEvent`：立即設 `m.timerFrozen = true`；若 `m.snapshot != nil && m.snapshot.ThinkingTime != nil`，同步寫入 `m.snapshot.ThinkingTime[e.Seat] = e.ThinkingTime`（不改共享物件，因快照為深拷貝），避免快照回傳前短暫閃回或續跳。
   - 收到 `TurnChangedEvent`：更新 `m.turnSeat = e.Seat`；若 `e.WaitingForDraw` 為 `true`，設 `m.timerFrozen = true`；若為 `false`（莊家起手、吃／碰後直接進主動思考），設 `m.timerFrozen = false` 並 `m.turnStartedAt = m.clock()`。
   - 收到 `TileDrawnPublicEvent`（含自己與他家摸牌）：解凍（`m.timerFrozen = false`）並若先前處於凍結狀態則 `m.turnStartedAt = m.clock()`（若摸到花牌進花牌宣告視窗，後續快照 `PhaseWaitClaims` 會立刻重新凍結）。
   - `syncFromSnapshot(snap)`：
     - 依 `active := isActiveThinkingPhase(snap.TurnPhase)` 決定 `m.timerFrozen = !active`。
     - 若 `active` 為 `true`，在以下任一情況重設 `m.turnStartedAt = m.clock()`：
       1. `snap.CurrentTurn != m.turnSeat`（換人）；
       2. `!isActiveThinkingPhase(m.liveTurnPhase)`（剛從凍結階段進入主動思考）；
       3. `snap.ThinkingTime[snap.CurrentTurn] != m.liveTurnBase`（同座位後端剛將階段耗時入帳，例如本人 `SelfDeclarePass` 後收到新快照，避免雙重計算）。
     - 同步更新 `m.turnSeat = snap.CurrentTurn`、`m.liveTurnPhase = snap.TurnPhase`、`m.liveTurnBase = snap.ThinkingTime[snap.CurrentTurn]`。
   - **對他家視角之驗證**：Seat 1 `SelfDeclarePass` 不會觸發他家刷新快照，因此他家 `m.liveTurnBase` 與 `m.turnStartedAt` 維持不變，一路從摸牌平滑跳到 Seat 1 丟牌；Seat 1 本人收到快照後 `ThinkingTime` 跳升觸發重設 `m.turnStartedAt`，同樣無雙重計算、無倒跳。

4. **純函式化與確定性測試**：
   - 抽出 `isActiveThinkingPhase` 與集中更新函式，所有測試以注入時鐘（`WithClock`）驅動，零 `time.Sleep`。

## Risks / Trade-offs

- [花牌自動補花途中觸發花牌宣告視窗（`PhaseWaitClaims`）] → 雖然 `TileDrawnPublicEvent` 先暫時解凍，但快照 `TurnPhase == PhaseWaitClaims` 會立刻讓 `isActiveThinkingPhase` 回傳 `false` 並凍結；實際補花與快照為同一輪事件，間隔小於 1 秒不會跳秒。
- [立直（聽牌）自動摸打（預設 250ms，`elapsed=0`）] → `PhaseWaitDraw` 凍結、`PhaseWaitDiscard` 僅短暫停留 250ms（小於 1 秒），不影響畫面顯示。
- [`HandStartedEvent` / `detachTable` 殘留狀態] → 兩處同步清空 `m.timerFrozen = false`、`m.liveTurnPhase = rules.PhaseUnknown`、`m.liveTurnBase = 0`、`m.turnStartedAt = time.Time{}`。
