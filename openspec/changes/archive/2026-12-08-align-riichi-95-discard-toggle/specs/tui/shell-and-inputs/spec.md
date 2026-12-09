# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 完整純鍵盤打牌、95p3+ 擴充宣告與雙重游標指示
系統 SHALL 支援純鍵盤操作與「反白高亮＋硬體游標」雙重指示：`ModePlay` 未宣告聽牌時按鍵摸切，出牌階段按 `5` 可切換待確認聽牌（再按 `5` 取消）並在手牌 `A`–`Q` 選打任一張牌附帶 `DeclareRiichi`；每次進入出牌階段選牌焦點預設停於最右端 `(15,45)`，出牌期間背景快照刷新 MUST 保留手動游標；已宣告聽牌後由系統自動摸打並停游標於 `(15,45)`；`ModeAction` 支援 `0`–`5`（自身宣告按 `5` 視同先選「無」並切換出牌待確認聽牌）與 `6` 九么九和；局間依胡牌／流局／四圈統計節奏確認。

#### Scenario: 代號大小寫出牌、多組吃法選擇與胡牌兩段 Enter 節奏
- **WHEN** 玩家於出牌階段按 `Shift+C` 出牌，隨後在兩種吃法（`234`、`345`）時按 `3` 選吃，最後於一般胡牌畫面按 `Space` 再連按兩次 `Enter`
- **THEN** `Shift+C` 立即送出第 3 張手牌的 `ActionDiscard`；按 `3` 立即送出 `345` 的 `ActionChooseChow`；胡牌畫面按 `Space` 無效，第一次 `Enter` 切至金額統計，第二次 `Enter` 送出 `ActionReady`

#### Scenario: 六項動作列選聽與已宣告聽牌期間鎖定手動摸切
- **WHEN** 玩家於出牌階段按 `5` 切換待確認聽牌並出牌宣告成立（或於自身宣告 `ModeAction` 選 `5` 硬體游標位於 `(13, 74)` 放棄自身宣告進入待確認聽牌後出牌），隨後在 `ModePlay` 按 `5`、`Enter`、`Space` 或 `a`–`q`，再按 `TAB` 對話，最後摸到可自摸之牌
- **THEN** 出牌附帶 `DeclareRiichi: true` 完成聽牌宣告；已宣告期間 `ModePlay` 手動摸切鍵與 `5` 皆無效且不顯示「摸牌」徽章，`TAB` 正常切換對話，摸到可自摸牌時進入 `ModeAction` 僅提供「無」與「胡」

#### Scenario: 出牌階段按 5 切換待確認聽牌並直接於手牌區選打任意一張牌
- **WHEN** 未宣告聽牌的玩家於 `ModePlay` 出牌階段先按 `5`、再按一次 `5` 取消、再次按 `5` 並按手牌代號 `c`（或方向鍵移至任一張按 `Enter`）；另於等待他家或摸牌階段按 `5`
- **THEN** 第一次按 `5` 使 `(14, 74)`「聽」反白且游標留在手牌區、第二次按 `5` 取消反白、第三次按 `5` 後打牌送出 `ActionDiscard{Tile: C, DeclareRiichi: true}` 並清除待確認狀態；非出牌階段按 `5` 無任何作用

#### Scenario: 自身宣告模式按 5 視同放棄自身宣告並進入待確認聽牌，他家出牌視窗按 5 無效
- **WHEN** 玩家於自身宣告 `ModeAction`（如可自摸或暗槓）按 `5`；另於他家出牌之宣告視窗（如可碰）按 `5`
- **THEN** 自身宣告按 `5` 立即送出 `SelfDeclarePass`、回到 `ModePlay` 出牌階段（游標位於最右 `Q`）並點亮 `(14, 74)`「聽」待確認；他家出牌宣告視窗按 `5` 毫無作用

#### Scenario: 打完一將時金額統計 Enter 銜接四圈統計而非立即送出 ActionReady
- **WHEN** 北風北局閒家胡牌使會話收到 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，玩家依序於胡牌畫面按 `Enter`、於金額統計按 `Enter`
- **THEN** 第二次 `Enter` 尚不送出 `ActionReady`，而是清除輸入列提示並切至四圈統計畫面（`ModeTalk`，記憶模式 `ModeContinue`），待玩家按 `TAB` 再按 `Enter`/`Space` 方送出 `ActionReady`

#### Scenario: 莊家開局未補花與新局進牌游標預設停於 Q，出牌中快照刷新保留手動選牌
- **WHEN** 玩家坐 1 號位做莊開局拿到 17 張牌（未觸發開局補花）進入出牌階段直接按 `Enter`；另於下一手先按 `←` 移至 `P` 後收到一次背景快照刷新再按 `Enter`
- **THEN** 開局游標預設位於最右端 `Q`（`(15,45)`）並直接打出第 17 張進牌；手動移至 `P` 後之背景快照不重置游標，按 `Enter` 打出 `P` 對應之手牌
