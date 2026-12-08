# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 五種單一焦點輸入模式、TAB 記憶與打字不搶焦點
打牌畫面 SHALL 嚴格維持六種單一焦點輸入模式：`ModeTalk`、`ModePlay`、`ModeAction`、`ModeChow`、`ModeContinue`（四圈統計「在此按鍵繼續」確認）與 `ModePrompt`。`TAB` 僅於打牌畫面在 `ModeTalk` 與記憶之遊戲模式間切換；處於 `ModeTalk` 時收到新局、摸牌、可宣告或四圈統計出現皆 MUST 保留輸入列不搶焦點並更新記憶模式；`tea.View` 預設不攔截滑鼠事件。

#### Scenario: 對話模式中出現可碰提示絕不搶焦點
- **WHEN** 玩家正在打牌畫面 `ModeTalk` 輸入「等等」，此時對家打出可碰之牌
- **THEN** 輸入列仍保留「等等」且游標停於輸入列，右側動作列反白「無」與「碰」；玩家按 TAB 後立即進入 `ModeAction` 且原本選項完整保留

#### Scenario: 四圈統計畫面出現與繼續模式 TAB 切換及按鍵規則
- **WHEN** 打完北風北局後玩家在胡牌畫面與金額統計各按一次 Enter 進入四圈統計畫面：先直接按 Enter（輸入列為空），再輸入一句聊天送出，接著按 TAB 進入繼續模式按 A／Ctrl-L／TAB，最後再按 TAB 後按 Space（或 Enter）確認
- **THEN** 統計出現時焦點為 `ModeTalk` 且保留輸入列，直接按 Enter 不送出確認、聊天正常送出；按 TAB 進入 `ModeContinue` 時游標停於 `(16,21)`，按 A 無作用、按 `Ctrl-L` 重繪且仍留於 `ModeContinue`（游標 `(16,21)`）、按 TAB 回 `ModeTalk`；於 `ModeContinue` 按 Space（或 Enter）送出 `ActionReady`、畫面改顯示 `開始新的牌局...`、焦點回 `ModeTalk` 且記憶模式設為 `ModePlay`

### Requirement: 完整純鍵盤打牌、95p3+ 擴充宣告與雙重游標指示
系統 SHALL 支援純鍵盤操作與「反白高亮＋硬體游標」雙重指示：`ModePlay` 未宣告聽牌時按鍵摸切，已宣告聽牌後由系統自動摸打、鎖定手牌鍵並停游標於 `(15,45)`；`ModeAction` 主動作列 `0`–`5`（`col=59+3i`）對應無／吃／碰／槓／胡／聽、`6` 對應九么九和；局間一般胡牌兩段 `Enter`、流局單次 `Enter` 送 `ActionReady`，打完一將則於金額統計 `Enter` 後轉入四圈統計並於 `ModeContinue` 按 `Enter`/`Space` 送 `ActionReady`。

#### Scenario: 代號大小寫出牌、多組吃法選擇與胡牌兩段 Enter 節奏
- **WHEN** 玩家於出牌階段按 `Shift+C` 出牌，隨後在兩種吃法（`234`、`345`）時按 `3` 選吃，最後於一般胡牌畫面按 `Space` 再連按兩次 `Enter`
- **THEN** `Shift+C` 立即送出第 3 張手牌的 `ActionDiscard`；按 `3` 立即送出 `345` 的 `ActionChooseChow`；胡牌畫面按 `Space` 無效，第一次 `Enter` 切至金額統計，第二次 `Enter` 送出 `ActionReady`

#### Scenario: 六項動作列選聽與已宣告聽牌期間鎖定手動摸切
- **WHEN** 玩家於可聽牌時在 `ModeAction` 選 `5`（硬體游標位於 `(13, 74)`）完成宣告聽牌，隨後在 `ModePlay` 按 `Enter`、`Space` 或 `a`–`q`，再按 `TAB` 對話，最後摸到可自摸之牌
- **THEN** 選 `5` 觸發立直棄牌選單或直接送出 `SelfDeclareRiichi`；已宣告期間 `ModePlay` 手動摸切鍵皆無效且不顯示「摸牌」徽章，`TAB` 正常切換對話，摸到可自摸牌時進入 `ModeAction` 提供「無」與「胡」

#### Scenario: 打完一將時金額統計 Enter 銜接四圈統計而非立即送出 ActionReady
- **WHEN** 北風北局閒家胡牌使會話收到 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，玩家依序於胡牌畫面按 `Enter`、於金額統計按 `Enter`
- **THEN** 第二次 `Enter` 尚不送出 `ActionReady`，而是清除輸入列提示並切至四圈統計畫面（`ModeTalk`，記憶模式 `ModeContinue`），待玩家按 `TAB` 再按 `Enter`/`Space` 方送出 `ActionReady`
