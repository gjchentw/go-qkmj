# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 完整純鍵盤打牌、95p3+ 擴充宣告與雙重游標指示
系統 SHALL 支援全部經典純鍵盤操作並以「反白高亮＋硬體游標」雙重標示選中項：
- **摸牌與出牌（`ModePlay`）**：未宣告聽牌時，`WaitDraw` 按 `Enter`/`Space` 摸牌，`WaitThrow` 以方向鍵／`,`／`.`＋`Enter`/`Space` 或 `a`–`q`／`A`–`Q` 出牌；**已宣告聽牌後**由系統自動摸打，不進入 `WaitDraw`／`WaitThrow`，手牌按鍵無效且游標停於 `(15, 45)`（`TAB` 仍可切至 `ModeTalk`）。
- **動作與子選擇（`ModeAction`／`ModeChow`）**：主動作列 `0`–`5`（`col = 59 + 3*i`）對應無／吃／碰／槓／胡／聽，`6`（子框 `(16, 61)`）對應九么九和；多組選項於列 15–17 子框選取，單一組合直接送出。
- **局間 Enter 節奏**：胡牌採兩段 `Enter` 送出 `ActionReadyNextHand`；流局單次 `Enter` 送出。

#### Scenario: 代號大小寫出牌、多組吃法選擇與胡牌兩段 Enter 節奏
- **WHEN** 玩家於出牌階段按 `Shift+C` 出牌，隨後在兩種吃法（`234`、`345`）時按 `3` 選吃，最後於胡牌畫面按 `Space` 再連按兩次 `Enter`
- **THEN** `Shift+C` 立即送出第 3 張手牌的 `ActionDiscard`；按 `3` 立即送出 `345` 的 `ActionChooseChow`；胡牌畫面按 `Space` 無效，第一次 `Enter` 切至金額統計，第二次 `Enter` 送出 `ActionReadyNextHand`

#### Scenario: 六項動作列選聽與已宣告聽牌期間鎖定手動摸切
- **WHEN** 玩家於可聽牌時在 `ModeAction` 選 `5`（硬體游標位於 `(13, 74)`）完成宣告聽牌，隨後在 `ModePlay` 按 `Enter`、`Space` 或 `a`–`q`，再按 `TAB` 對話，最後摸到可自摸之牌
- **THEN** 選 `5` 觸發立直棄牌選單或直接送出 `SelfDeclareRiichi`；已宣告期間 `ModePlay` 手動摸切鍵皆無效且不顯示「摸牌」徽章，`TAB` 正常切換對話，摸到可自摸牌時進入 `ModeAction` 提供「無」與「胡」
