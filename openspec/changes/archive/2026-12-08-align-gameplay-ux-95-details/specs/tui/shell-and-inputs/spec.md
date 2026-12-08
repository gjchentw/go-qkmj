# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 完整純鍵盤打牌、95p3+ 擴充宣告與雙重游標指示
系統 SHALL 支援純鍵盤操作與「反白高亮＋硬體游標」雙重指示：`ModePlay` 未宣告聽牌時按鍵摸切，每次進入出牌階段（含莊家開局第 17 張、摸牌後、吃碰後、放棄自摸宣告與出牌後）選牌焦點預設停於最右端新牌位 `(15,45)`，出牌期間背景快照刷新 MUST 保留玩家手動移動之游標；已宣告聽牌後由系統自動摸打並停游標於 `(15,45)`；`ModeAction` 支援 `0`–`5` 與 `6` 九么九和；局間一般胡牌兩段 `Enter`、流局單次 `Enter`、一將完成銜接四圈統計與 `ModeContinue`。

#### Scenario: 代號大小寫出牌、多組吃法選擇與胡牌兩段 Enter 節奏
- **WHEN** 玩家於出牌階段按 `Shift+C` 出牌，隨後在兩種吃法（`234`、`345`）時按 `3` 選吃，最後於一般胡牌畫面按 `Space` 再連按兩次 `Enter`
- **THEN** `Shift+C` 立即送出第 3 張手牌的 `ActionDiscard`；按 `3` 立即送出 `345` 的 `ActionChooseChow`；胡牌畫面按 `Space` 無效，第一次 `Enter` 切至金額統計，第二次 `Enter` 送出 `ActionReady`

#### Scenario: 六項動作列選聽與已宣告聽牌期間鎖定手動摸切
- **WHEN** 玩家於可聽牌時在 `ModeAction` 選 `5`（硬體游標位於 `(13, 74)`）完成宣告聽牌，隨後在 `ModePlay` 按 `Enter`、`Space` 或 `a`–`q`，再按 `TAB` 對話，最後摸到可自摸之牌
- **THEN** 選 `5` 觸發立直棄牌選單或直接送出 `SelfDeclareRiichi`；已宣告期間 `ModePlay` 手動摸切鍵皆無效且不顯示「摸牌」徽章，`TAB` 正常切換對話，摸到可自摸牌時進入 `ModeAction` 提供「無」與「胡」

#### Scenario: 打完一將時金額統計 Enter 銜接四圈統計而非立即送出 ActionReady
- **WHEN** 北風北局閒家胡牌使會話收到 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，玩家依序於胡牌畫面按 `Enter`、於金額統計按 `Enter`
- **THEN** 第二次 `Enter` 尚不送出 `ActionReady`，而是清除輸入列提示並切至四圈統計畫面（`ModeTalk`，記憶模式 `ModeContinue`），待玩家按 `TAB` 再按 `Enter`/`Space` 方送出 `ActionReady`

#### Scenario: 莊家開局未補花與新局進牌游標預設停於 Q，出牌中快照刷新保留手動選牌
- **WHEN** 玩家坐 1 號位做莊開局拿到 17 張牌（未觸發開局補花）進入出牌階段直接按 `Enter`；另於下一手先按 `←` 移至 `P` 後收到一次背景快照刷新再按 `Enter`
- **THEN** 開局游標預設位於最右端 `Q`（`(15,45)`）並直接打出第 17 張進牌；手動移至 `P` 後之背景快照不重置游標，按 `Enter` 打出 `P` 對應之手牌
