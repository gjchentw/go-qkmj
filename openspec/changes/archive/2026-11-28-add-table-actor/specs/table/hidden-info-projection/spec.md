# Spec Delta: table/hidden-info-projection

## Purpose

定義 `internal/table` 的統一 `Player` 視角過濾投影層（Perspective Projector）與事件派發隔離機制：確保真人桌長、真人成員與 AI 機器人共享完全一致的資訊邊界，亮牌前絕不外洩任何隱藏資訊，並以有界事件佇列隔離慢速消費者。

## ADDED Requirements

### Requirement: 統一 Player 介面與零特權資訊對稱
系統 SHALL 以單一 `Player` 介面（提供帳號識別、是否為 AI 與接收過濾後事件之有界通道／接收端）抽象桌長、一般成員與 `internal/bot` AI 機器人。所有參與者皆僅能透過公開 `Table` 指令方法送出強型別指令，並僅能讀取經 Perspective Projector 過濾後之事件與自身視角快照；桌長與 AI 在牌局中 MUST NOT 享有任何額外牌面、牌牆或宣告資訊存取權限。

#### Scenario: 桌長與 AI 收到與一般成員完全對稱之牌局事件
- **WHEN** 牌局進行中 2 號位摸牌、暗槓或進入吃碰槓胡宣告視窗
- **THEN** 1 號位（桌長）、3 號位（成員）與 4 號位（AI）收到的公開事件內容完全對稱，皆不包含牌牆順序、2 號位暗手、2 號位暗槓牌面或他家宣告選項

### Requirement: 事件路由與 PlayerView 快照隱藏資訊零外洩
Perspective Projector SHALL 嚴格依 `rules.Event.Audience()` 與 `TargetSeat()` 派發每筆規則事件：`AudiencePublic` 廣播予全體四席、`AudiencePrivate` 僅投遞予 `TargetSeat()` 本人。當外部請求重繪或檢視單一座位之完整快照（`PlayerView`）時，投影層 MUST 僅組裝公開牌桌資訊（圈風、門風、莊家與連莊、出牌河、各家暗手張數、花牌、立直狀態、思考時間、已遮罩暗槓之牌組）加上該請求座位本人之私有資訊（本人暗手、本人最近摸進牌、本人過水狀態、本人暗槓牌面與本人待處理提示），並回傳深拷貝／防禦性拷貝，使呼叫端修改快照切片或 map 不得污染牌桌內部狀態。僅在該局已觸發 `HandsRevealedEvent` 亮牌後，所有暗手與暗槓牌面始得公開於各家視角。

#### Scenario: 私有規則事件嚴格僅送達目標座位
- **WHEN** `MatchEngine` 發出 `HandDealtEvent`、`TileDrawnEvent`、`SelfDeclarePromptEvent`、`ClaimPromptEvent`、`ChowChoicePromptEvent` 或 `PassedWinChangedEvent`
- **THEN** 僅 `TargetSeat()` 對應之 `Player` 收到該私有事件，其餘三席事件佇列中絕不出現任何該事件副本

#### Scenario: 牌局進行中與亮牌前後之 PlayerView 快照遮罩驗證
- **WHEN** 牌局中 2 號位宣告暗槓後，分別為 1 號位與 2 號位擷取 `PlayerView` 快照；隨後該局胡牌觸發 `HandsRevealedEvent`，再次為 1 號位擷取快照
- **THEN** 亮牌前 1 號位快照僅見 2 號位暗手張數與空白牌面之暗槓（且不含牌牆與 2 號位宣告選項），2 號位快照可見自己暗手與自己暗槓牌面；亮牌後 1 號位快照方可見四家完整暗手與暗槓牌面

#### Scenario: 快照防禦性拷貝隔離外部竄改
- **WHEN** 呼叫端取得 `PlayerView` 後直接修改其中之手牌切片、出牌河切片或座位 map，隨後再次擷取快照
- **THEN** 牌桌內部狀態與新擷取之快照內容完全不受影響

### Requirement: 有界事件佇列與慢消費者非阻塞隔離
Table Actor SHALL 為每位入座之 `Player` 配置固定容量之有界事件佇列（由 Table Actor 單方擁有並負責關閉），派發事件時 MUST 採非阻塞寫入（`select` + `default`）。當某位玩家因網路停滯或長期未消費導致其事件佇列滿載時，Table Actor MUST NOT 阻塞主事件迴圈，而 SHALL 立刻標記該席為慢消費者、終止並關閉其接收通道、於同桌執行離桌清理（成員則中止本局退回 `Open` 並視條件計入強跳；桌長則觸發整桌解散），確保其餘三位玩家維持流暢互動。

#### Scenario: 單一慢速成員佇列溢位不阻塞同桌其他三家
- **WHEN** 成員 B 停止讀取其事件佇列，牌桌持續產生超過緩衝容量之聊天或牌局事件
- **THEN** Table Actor 在非阻塞下偵測 B 佇列滿載並立即將 B 依慢消費者機制移出牌桌，其餘三家在極短時間內收到 B 離桌通知且 Actor 迴圈完全未停滯

#### Scenario: 離桌與解散時通道由發送端安全關閉不發生 Panic
- **WHEN** 玩家於事件派發期間同時主動離桌、被踢除或遇上牌桌解散
- **THEN** 該玩家之事件通道僅由 Table Actor 單一擁有者關閉一次，絕不發生 send-on-closed 或 double-close panic
