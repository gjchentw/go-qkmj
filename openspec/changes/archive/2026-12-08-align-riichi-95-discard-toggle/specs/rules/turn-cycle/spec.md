# rules/turn-cycle Spec Delta

## MODIFIED Requirements

### Requirement: 全手計算自身選項與自身宣告
摸到或補到非花牌後（以及莊家第一手時），系統 SHALL 掃描整個暗手與既有碰牌計算自身選項：自摸（非過水且胡牌型成立）、暗槓、加槓與九么九和（第一輪未中斷且暗手含 >= 9 種么九牌）。可摸張數為 0、已立直或場上已有兩家以上累計 4 槓時不提供槓。聽牌宣告不觸發 `WaitSelfDeclare`。有上述自身選項時私下告知並進入 `WaitSelfDeclare`，否則直接進入 `WaitDiscard`。

#### Scenario: 暗手既有四張或留存碰牌第四張皆可槓
- **WHEN** 非立直玩家暗手早有四張五萬或留有已碰白板之第四張，本回合摸到二索且未達四槓和上限
- **THEN** 自身選項包含暗槓五萬或加槓白板，不限於剛摸進之二索

#### Scenario: 槓後補牌可連續槓
- **WHEN** 玩家暗槓後於 `WaitDraw` 補進一張牌，使暗手又湊成另一組暗槓或加槓且未達兩家四槓上限
- **THEN** 系統再次進入 `WaitSelfDeclare` 允許連續槓

#### Scenario: 僅能聽牌而無自摸槓或九么九時直接進入 WaitDiscard
- **WHEN** 玩家摸牌後（或吃碰牌後）暗手存在可聽棄牌，但無自摸、暗槓、加槓與九么九選項
- **THEN** 系統不送出 `SelfDeclarePromptEvent`，直接進入 `WaitDiscard` 讓玩家自由選牌或附帶宣告聽牌

### Requirement: 等待出牌與宣告結果轉移
在 `WaitDiscard` 系統 SHALL 僅接受該家打出暗手（含剛摸牌）中的一張非花牌（可選附帶 `DeclareRiichi`；已立直者 MUST 僅接受不附帶重複宣告且打出剛摸進或補進之牌，否則拒絕）；公開打出牌、依規則驗證附帶之聽牌宣告、更新出牌紀錄與思考時間後開啟出牌宣告視窗，並清除回合引擎的 `LastDrawn`（重設為 `TileInvalid`）。依仲裁結果：胡則結束、一炮三響則和局、明槓則換宣告者進 `WaitDraw`、碰吃則換宣告者進 `WaitDiscard`；唯有真正摸牌、補牌、莊家起手第 17 張與放棄自身宣告轉入 `WaitDiscard` 保留 `LastDrawn`。無人宣告則依序檢查四風連和、四槓和與海底流局。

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

### Requirement: 立直與天聽（公平版）
未宣告聽牌之玩家於 `WaitDiscard`（含莊家第一手、摸牌後與吃／碰之後）送出 `ActionDiscard{Tile, DeclareRiichi: true}` 時，系統 SHALL 先完成出牌，再判定宣告是否成立：須同時滿足非過水（`!PassedWin`）、可摸張數 > 0、未處於四槓和待決且出牌後剩餘暗手與副露構成聽牌（不限門清，僅看牌型）。成立時系統公開 `RiichiDeclaredEvent`（僅首輪無人吃碰槓且本人首次出牌時 `IsTianTing=true`）並鎖定手牌（禁止吃碰槓、後續摸牌未自摸僅能打出剛摸張、絕不揭露他家暗手）；不成立時出牌照常並僅私下送出 `RiichiRejectedEvent`；已宣告聽牌者再次附帶宣告 MUST 被拒絕且狀態不變。

#### Scenario: 門清聽牌宣告立直後鎖定摸切且不揭露他家暗手
- **WHEN** 門清且非過水玩家於 `WaitDiscard` 送出可聽棄牌並附帶 `DeclareRiichi: true`，下一輪摸到非胡牌五索後嘗試改打手中原本之一萬
- **THEN** 出牌完成並公開 `RiichiDeclaredEvent` 且無任何他家暗手事件；後續嘗試改打一萬遭 `ErrRiichiLocked` 拒絕，僅允許打出剛摸進之五索

#### Scenario: 吃碰副露後聽牌亦可宣告聽牌並鎖定摸切
- **WHEN** 玩家碰牌後直接進入 `WaitDiscard`，送出可聽棄牌並附帶 `DeclareRiichi: true`（非過水且可摸張數 > 0）
- **THEN** 出牌完成並公開 `RiichiDeclaredEvent`（`IsTianTing=false`）且鎖定後續摸切，胡牌時因非門清不計立直 1 台

#### Scenario: 過水狀態下不提供宣告聽牌
- **WHEN** 玩家剛放棄一次胡牌機會而處於過水狀態，於 `WaitDiscard` 打出原本可聽之牌並附帶 `DeclareRiichi: true`（或未過水但打出未聽牌之牌／可摸張數為 0）
- **THEN** 該牌照常打出並進入出牌宣告視窗／輪轉，系統不公開 `RiichiDeclaredEvent`，僅向該玩家私下送出 `RiichiRejectedEvent` 且維持未立直狀態

#### Scenario: 第一輪未中斷立直標記天聽
- **WHEN** 閒家於第一輪場上無人吃碰槓時首次摸牌後，於 `WaitDiscard` 送出可聽棄牌並附帶 `DeclareRiichi: true`，隨後胡牌
- **THEN** 公開 `RiichiDeclaredEvent` 標記 `IsTianTing=true`，胡牌計入「天聽 8 台」且不另計立直 1 台

#### Scenario: 已宣告聽牌者再次附帶宣告聽牌遭拒絕
- **WHEN** 本局已宣告聽牌成立的玩家於 `WaitDiscard` 再次送出 `DeclareRiichi: true`
- **THEN** 規則引擎拒絕該動作並回傳 `ErrAlreadyRiichi`，牌局狀態維持不變
