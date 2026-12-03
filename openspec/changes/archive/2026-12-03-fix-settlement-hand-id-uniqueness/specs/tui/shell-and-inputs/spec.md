# tui/shell-and-inputs Spec Delta

## MODIFIED Requirements

### Requirement: 宣告視窗結束自動歸位與焦點清理
當他家完成吃／碰／槓宣告、牌局胡牌／流局結算、牌局中止、結算寫入失敗或他家進入摸牌導致現有宣告視窗關閉時，系統 MUST 清除所有宣告與子選擇狀態，並將殘留之 `ModeAction`/`ModeChow`（含 `TAB` 記憶模式）歸位回 `ModePlay`，同時絕不搶奪使用中的 `ModeTalk` 或 `ModePrompt` 焦點；收到 `SettlementFailedEvent` 時 MUST 額外清除覆蓋層、停止思考計時、將牌桌狀態同步回 `Open`，並以不暴露底層錯誤鏈之友善正體中文訊息提示玩家。

#### Scenario: 他家搶先副露或胡牌時自動歸位且不殘留動作列焦點
- **WHEN** 玩家正處於 `ModeAction`（或已於 `ModeTalk` 打字且記憶模式為 `ModeAction`）等待決定是否吃牌，此時他家優先碰牌或直接胡牌結算
- **THEN** 系統立即清除宣告提示並將動作焦點與 `TAB` 記憶模式歸位至 `ModePlay`（若原為 `ModeTalk` 則持續保留輸入列焦點與文字），畫面動作列不殘留任何反白

#### Scenario: 結算寫入失敗時顯示友善中文訊息並同步清理動作列與計時狀態
- **WHEN** 玩家於打牌中收到含底層資料庫／網路錯誤之 `SettlementFailedEvent`
- **THEN** 系統向玩家顯示不暴露原始技術錯誤細節的友善正體中文提示、清除覆蓋層與宣告提示列（不搶走使用中之 `ModeTalk` 焦點）、停止思考計時並將牌桌狀態重設為 `Open`
