# rules/turn-cycle Specification

## Purpose

定義 `internal/rules` 單局內的回合狀態機：等待摸牌、摸牌與自動補花、全手自身選項（自摸、暗槓、加槓）、搶槓轉移、等待出牌、宣告結果座位轉移、可摸張數為 0 僅能胡與海底流局，以及由外部注入耗時之累計思考時間。

```mermaid
stateDiagram-v2
  classDef wait fill:#fff3bf,stroke:#e67700,stroke-width:2px
  state "WaitDraw 等待摸牌" as WaitDraw
  state "取得一張牌" as Drawn
  state "亮花並自動補牌" as Flower
  state "計算自身選項" as SelfCheck
  state "WaitSelfDeclare 自身宣告" as WaitSelf
  state "搶槓視窗（claim-arbitration）" as RobKong
  state "WaitDiscard 等待出牌" as WaitDiscard
  state "出牌宣告視窗（claim-arbitration）" as Claim
  state "流局檢查" as WallCheck
  state "本局結束（hand-lifecycle）" as HandEnd

  [*] --> WaitDraw : 輪到此家 / 公開輪到誰與私有摸牌提示
  [*] --> SelfCheck : 莊家第一手不摸牌
  WaitDraw --> Drawn : 摸牌 / 私有牌面與公開可摸張數
  Drawn --> Flower : 是花牌
  Flower --> Drawn : 自動補一張 / 公開花牌
  Flower --> HandEnd : 花牌宣告胡或無牌可補流局
  Drawn --> SelfCheck : 不是花牌
  SelfCheck --> WaitSelf : 可自摸或可槓 / 私有選項
  SelfCheck --> WaitDiscard : 無自身選項
  WaitSelf --> WaitDiscard : 無
  WaitSelf --> HandEnd : 自摸
  WaitSelf --> WaitDraw : 暗槓 / 公開有人暗槓不含牌面
  WaitSelf --> RobKong : 加槓
  RobKong --> HandEnd : 有人搶槓
  RobKong --> WaitDraw : 無人搶槓 / 公開加槓
  WaitDiscard --> Claim : 出牌 / 公開打出牌與思考時間
  Claim --> HandEnd : 胡
  Claim --> WaitDraw : 明槓 / 公開牌組換宣告者
  Claim --> WaitDiscard : 碰或吃 / 公開牌組換宣告者
  Claim --> WallCheck : 無人宣告
  WallCheck --> WaitDraw : 可摸張數大於 0 換下家
  WallCheck --> HandEnd : 可摸張數為 0 流局
  class WaitDraw,WaitSelf,WaitDiscard wait
```

## Requirements

### Requirement: 等待摸牌與槓後手動補牌
輪到某家摸牌（上一家出牌無人宣告，或該家剛完成暗槓、明槓、加槓須補牌）時，系統 SHALL 公開輪到誰、私下提示該家摸牌並進入 `WaitDraw`，僅接受該家送出摸牌動作。

#### Scenario: 暗槓後進入等待摸牌補牌
- **WHEN** 玩家在自己回合完成暗槓
- **THEN** 系統不自動發補牌，而是讓該家進入 `WaitDraw` 等待送出摸牌，且補進之牌標記為補牌供杠上開花判定

### Requirement: 摸牌與自動連續補花
該家送出摸牌後，系統 SHALL 自可摸牌牆取一張牌私下交付該家，並公開誰摸牌與新可摸張數。摸到或補到花牌時，系統 SHALL 公開亮出花牌、先檢查花牌宣告視窗（8 張或 7+1），無人宣告後自動補一張牌直到補到非花牌；若此時可摸張數已為 0 無法補牌，SHALL 直接以流局結束，絕不動用 16 張保留牌。

#### Scenario: 摸到連續花牌自動補花
- **WHEN** 玩家摸到梅１後自動補到竹４，再自動補到五萬
- **THEN** 梅１與竹４依序公開亮出，五萬私下交付該家，可摸張數共減少 3 張

#### Scenario: 最後一張可摸牌為花牌時保護保留牌
- **WHEN** 可摸張數為 1，玩家摸到最後一張牌為花牌且無人宣告花牌胡
- **THEN** 系統公開亮花後因可摸張數已為 0 不動用保留牌，本局直接以流局結束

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

### Requirement: 可摸張數為 0 僅能胡與海底流局
可摸張數為 0 時，系統 SHALL 禁止暗槓、加槓以及出牌後的吃、碰、明槓，僅允許自摸（海底摸月）或胡最後打出之牌（河底撈魚）。若可摸張數為 0 且出牌後無人宣告胡，系統 SHALL 立即以海底流局結束本局。

#### Scenario: 最後一張打出僅問胡不問碰且無人胡即流局
- **WHEN** 可摸張數為 0，玩家打出一張下家有一對但不能胡的牌
- **THEN** 系統不詢問下家碰牌，本局立即以流局結束

### Requirement: 注入式累計思考時間
系統 SHALL 維護各家本局累計思考時間（每局開始歸零），於自身宣告（`WaitSelfDeclare`）與出牌（`WaitDiscard`）動作傳入由外部計算之思考耗時後累加至行動座位（並隨出牌事件及快照公開）；摸牌（`WaitDraw`）與他家宣告視窗（`WaitClaims`／`WaitChowChoice`）不累加思考時間；規則引擎內部 MUST NOT 讀取系統時鐘。

#### Scenario: 出牌累加並公開思考時間
- **WHEN** 2 號座位本局已累計 5 秒，本次出牌傳入思考耗時 12 秒
- **THEN** 2 號座位公開的累計思考時間更新為 17 秒，規則引擎本身未存取系統時間

#### Scenario: 摸牌後自身宣告與出牌分段累加思考時間
- **WHEN** 1 號座位在 `WaitSelfDeclare` 思考 4 秒後選擇「過」（`SelfDeclarePass`），再於 `WaitDiscard` 思考 3 秒後出牌
- **THEN** 1 號座位於 `SelfDeclarePass` 後快照累計為 4 秒，出牌事件與快照最終累計為 7 秒

#### Scenario: 自身宣告暗槓或加槓仍保留思考時間
- **WHEN** 1 號座位在 `WaitSelfDeclare` 思考 5 秒後宣告暗槓或加槓
- **THEN** 1 號座位累計思考時間增加 5 秒，後續進入等待補牌或搶槓視窗時不再增加

#### Scenario: 等待摸牌與他家宣告視窗不累加思考時間
- **WHEN** 在 `WaitDraw` 傳入 6 秒摸牌，或於 `WaitClaims` 傳入 8 秒吃／碰／過
- **THEN** 所有座位之累計思考時間皆不增加

### Requirement: 四風連和
開局第一輪無人吃、碰或槓的狀況下，自莊家起四家依序打出的前 4 張牌若為完全相同之風牌（例如皆為東風），且第 4 張牌無人宣告胡牌時，系統 SHALL 立即以四風連和（`HandEndFourWinds`）結束本局；若第 4 張牌有人胡牌則以胡牌優先。

#### Scenario: 四家連續打出東風且無人胡牌即四風連和
- **WHEN** 莊家與其餘三家開局連續各打出一張東風，中途無人吃碰槓且第 4 張東風無人胡牌
- **THEN** 本局立即以 `HandEndFourWinds` 和局結束

#### Scenario: 第 4 張同風被胡牌時胡牌優先
- **WHEN** 前三家皆打出東風，第 4 家打出東風時有人宣告胡牌
- **THEN** 胡牌優先成立，不觸發四風連和

### Requirement: 四槓和
一局中若由兩家以上累計完成 4 組槓（明槓、暗槓或加槓），系統 SHALL 在第 4 槓成立者補牌並打出一張牌且無人胡牌（亦未被自摸或搶槓）時，立即以四槓和（`HandEndFourKongs`）結束本局；若 4 組槓皆由同一家獨立完成，MUST NOT 觸發四槓和（維持四杠子牌局）。

#### Scenario: 兩家以上累計四槓於安全棄牌後成立四槓和
- **WHEN** 1 號已有 2 槓、2 號已有 1 槓，3 號再完成第 4 槓並補牌打出無人胡之牌
- **THEN** 本局立即以 `HandEndFourKongs` 和局結束

#### Scenario: 單家獨攬四槓不觸發四槓和
- **WHEN** 1 號獨自完成 4 組槓並補牌打出一張無人胡之牌
- **THEN** 牌局照常進行，不觸發四槓和

### Requirement: 九么九和
莊家第一手或各閒家第一輪首次摸牌（期間場上未曾有任一家吃、碰或槓）時，若該家暗手包含 9 種以上不同的一九數牌或字牌，系統 SHALL 於自身選項提供九么九和；玩家可選擇宣告以 `HandEndNineTerminals` 立即結束本局，亦可放棄繼續打牌。

#### Scenario: 九種么九牌宣告九么九和
- **WHEN** 閒家第一輪未中斷時首次摸牌後，暗手含一萬、九萬、一索、九索、一筒、九筒、東風、南風、紅中共 9 種么九牌並宣告九么九和
- **THEN** 本局立即以 `HandEndNineTerminals` 和局結束

#### Scenario: 同種么九牌重複不重複計種數
- **WHEN** 暗手僅有 8 種么九牌但其中東風有 3 張（共 10 張么九牌）
- **THEN** 不足 9 種不同么九牌，不提供九么九和選項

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
