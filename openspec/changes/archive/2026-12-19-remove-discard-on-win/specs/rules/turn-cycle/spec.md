# Delta for rules/turn-cycle

## MODIFIED Requirements

### Requirement: 等待出牌與宣告結果轉移
在 `WaitDiscard` 系統 SHALL 僅接受該家打出暗手（含剛摸牌）中的一張非花牌（可選附帶 `DeclareRiichi`；已立直者 MUST 僅接受不附帶重複宣告且打出剛摸進或補進之牌，否則拒絕）；公開打出牌、依規則驗證附帶之聽牌宣告、更新出牌紀錄與思考時間後開啟出牌宣告視窗，並清除回合引擎的 `LastDrawn`（重設為 `TileInvalid`）。依仲裁結果：放槍胡則自牌河移除該張放槍牌並結束、一炮三響則和局、明槓則換宣告者進 `WaitDraw`、碰吃則換宣告者進 `WaitDiscard`；唯有真正摸牌、補牌、莊家起手第 17 張與放棄自身宣告轉入 `WaitDiscard` 保留 `LastDrawn`。無人宣告則依序檢查四風連和、四槓和與海底流局。

#### Scenario: 對家碰牌跳過中間座位並移走牌河該牌
- **WHEN** 1 號打出三筒，3 號碰三筒後打出九萬且無人宣告
- **THEN** 三筒自牌河移入 3 號牌組，3 號直接出牌不摸牌，其後輪到 4 號摸牌而跳過 2 號

#### Scenario: 吃牌或碰牌進入等待出牌時清除 LastDrawn 且不外洩他家暗摸牌
- **WHEN** 1 號摸進暗牌三萬後打出七筒，2 號吃或碰七筒進入 `WaitDiscard`（不論 2 號手中是否亦持有三萬）
- **THEN** `HandSnapshotFor(2 號).Private.LastDrawn` MUST 為 `TileInvalid`，不得回傳 1 號先前摸進之三萬；其餘三家快照之 `Private.LastDrawn` 亦維持 `TileInvalid`

#### Scenario: 棄牌進入宣告視窗時立即清除出牌者之 LastDrawn
- **WHEN** 1 號摸進暗牌五索後打出二萬，且觸發他家吃／碰／槓／胡宣告視窗（引擎處於 `PhaseWaitClaims`）
- **THEN** 1 號與所有座位之 `HandSnapshotFor(seat).Private.LastDrawn` 皆 MUST 為 `TileInvalid`

#### Scenario: 摸牌後放棄自身宣告進入等待出牌仍保留本人 LastDrawn
- **WHEN** 玩家摸進暗牌白板並觸發 `WaitSelfDeclare`（例如可暗槓、加槓或自摸），選擇「過」（`SelfDeclarePass`）進入 `WaitDiscard`
- **THEN** `HandSnapshotFor(該玩家).Private.LastDrawn` MUST 仍為白板，且已立直玩家之摸切鎖定檢查維持正確

#### Scenario: 放槍胡牌時將放槍張自牌河移除
- **WHEN** 牌河已有 1 張棄牌，隨後玩家打出放槍張並由他家宣告 `ClaimWin` 胡牌
- **THEN** 該張放槍牌自 `Discards()` 移除（僅保留先前棄牌），並由贏家之 `Score.WinTile` 呈現
