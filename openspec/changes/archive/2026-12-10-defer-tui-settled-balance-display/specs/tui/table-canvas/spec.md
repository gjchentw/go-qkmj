# tui/table-canvas Spec Delta

## ADDED Requirements

### Requirement: 結算疊加畫面右側玩家餘額延遲揭曉
當打牌畫面處於局末結算疊加狀態（`OverlayWin`、`OverlaySettle` 或 `OverlayDraw`）且 `Settled` 包含各席結算明細時，右側玩家名單區（列 4–11）之各家金額 MUST 維持顯示結算前餘額（`Settled.Balances[seat].Before`），不受 `Summary.Seats` 已更新為結算後或 AI 破產救濟後金額影響；待離開結算疊加畫面（進入 `OverlayNone` 或 `OverlayCycleStats`）後，右側玩家名單區 MUST 立即顯示 `Summary.Seats` 之最新真實餘額。

#### Scenario: 胡牌與金額統計疊加畫面期間右側金額維持結算前餘額，離開後切換最新真實餘額
- **WHEN** 南家（結算前 `21500`、本局 `+2300`、結算後 `23800`）放槍胡北家（結算前 `19500`、本局 `-2300`、結算後 `17200`），且 `Summary.Seats` 已更新為結算後餘額（或北四 AI 已因破產救濟更新為 `20000`）；畫布依序以 `OverlayWin`、`OverlaySettle`、`OverlayNone`（與北四 `OverlayCycleStats`）渲染
- **THEN** 於 `OverlayWin` 與 `OverlaySettle` 期間，右側玩家名單區皆顯示結算前金額（南家 `21500`、北家 `19500`），同時 `OverlaySettle` 中央明帳仍完整顯示 `21500 + 2300 = 23800` 與 `19500 - 2300 = 17200`；切換至 `OverlayNone` 或 `OverlayCycleStats` 後，右側玩家名單區立即顯示 `Summary.Seats` 中的最新真實餘額（南家 `23800`、北家 `17200`，若該席受 AI 破產救濟則顯示 `20000`）
