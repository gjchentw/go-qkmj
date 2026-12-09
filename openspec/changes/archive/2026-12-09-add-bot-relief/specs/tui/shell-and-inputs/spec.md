# tui/shell-and-inputs Spec Delta

## ADDED Requirements

### Requirement: AI 破產救濟事件餘額同步與系統通知
當會話收到強型別 `table.BotReliefEvent` 時，`internal/tui` SHALL 即時更新本地牌桌摘要與畫面狀態中該座位的餘額顯示為 `NewBalance`，並於牌桌訊息區附上一則簡潔正體中文系統通知（例如 `【系統】QKMJ0 獲得救濟金，賭幣補回 20000！`），同時絕不搶奪使用中之輸入列焦點。

#### Scenario: 收到 BotReliefEvent 即時更新席位餘額並顯示系統救濟通知
- **WHEN** 玩家位於等桌或打牌畫面（含 `ModeTalk` 輸入文字中），收到 `table.BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000}`
- **THEN** 該座位顯示餘額立即更新為 `20000`，牌桌訊息區新增包含 `QKMJ0` 與 `20000` 之繁體中文系統救濟通知，且玩家輸入列文字與焦點維持不變
