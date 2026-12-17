# table/table-actor Specification

## Purpose

定義 `internal/table` 的單一擁有者牌桌執行期（Single-Owner Table Actor）：涵蓋牌桌狀態機（`Open` / `Playing` / `Dissolved`）、1–4 號座位分配與 AI 補位、統一 `Player` 與外部 Consumer-Side Port 依賴注入、低介入桌長自治（整桌靜音、`/kick` 禁重入同桌、私人密碼桌、黑名單阻擋）、思考時間累計、局末同步結算與強跳處理，以及優雅關機不變量。

## Requirements

### Requirement: 單一擁有者 Table Actor 與依賴隔離
系統 SHALL 為每張牌桌配置單一專屬的 Actor goroutine 獨占所有可變狀態（含 `rules.MatchEngine`、四席座位、牌桌設定與踢除名單），所有外部操作皆須透過強型別指令（Command）進入該 Actor 序列化處理。`internal/table` MUST NOT 宣告任何套件層級單例或可變全域狀態，MUST NOT 使用 `init()`，且 MUST NOT 匯入 `internal/store`、`internal/bot`、`gin`、`ginmill`、`go-kittyd`、`wish` 或 `bubbletea`；所有外部能力（結算、AI 工廠、黑名單檢查、亂數來源與時鐘）皆 MUST 透過 Consumer-Side Port 介面與建構期驗證之 Functional Options 注入。

#### Scenario: 透過注入埠建構並並發送出操作不發生資料競態
- **WHEN** 四位玩家 goroutine 並發送出動作、聊天與查詢指令至同一 `Table` 實例，並以 `-race` 執行驗證
- **THEN** 所有指令皆由單一 Table Actor goroutine 依序處理，不產生資料競態，且建構時若傳入無效設定（如缺漏桌長或無效緩衝大小）SHALL 於建構期即回傳型別錯誤

#### Scenario: 優雅關機與已解散牌桌安全拒收
- **WHEN** 系統取消牌桌 context 或呼叫 `Close()`，隨後外部再次向該桌送出指令
- **THEN** Table Actor 依序釋放所有座位與 AI 機器人並乾淨結束 goroutine（零洩漏），對已解散牌桌之任何後續呼叫皆立即回傳牌桌已關閉錯誤而不永久阻塞

### Requirement: 牌桌生命週期、座位分配與自動開賽
每張牌桌 SHALL 維護三種生命週期狀態：`Open`（等人，1–3 席）、`Playing`（打牌中，4 席）與 `Dissolved`（已解散，終態）。開桌時桌長固定坐 1 號位（`Seat1`），後續加入之真人或 AI 依目前最小空位（`Seat2` → `Seat3` → `Seat4`）入座，牌桌人數僅計入已成功入座者且不設負數餘額門檻。當已入座人數達 4 席時，Table Actor SHALL 立即以四家目前餘額呼叫 `MatchEngine.StartMatch` 自動開打；打牌中若有非桌長成員離開或被踢，Table Actor SHALL 呼叫 `MatchEngine.PlayerLeft` 中止本場並回退至 `Open` 等待補人；桌長於任一狀態離開或斷線時，牌桌 SHALL 立即進入 `Dissolved` 解散並通知全體成員。

#### Scenario: 最小空位補位與湊滿四席自動開賽
- **WHEN** 桌長坐 1 號位，玩家 B、C 依序坐 2、3 號位，玩家 B 離開後玩家 D 加入，最後第 4 位玩家 E 加入
- **THEN** 玩家 D 分配至 2 號位、玩家 E 分配至 4 號位，第 4 席入座當下自動進入 `Playing` 並啟動第一局

#### Scenario: 桌長於打牌中離開導致整桌解散
- **WHEN** 四人於 `Playing` 狀態進行牌局時，桌長主動離開或連線中斷
- **THEN** 本局立即中止、牌桌進入 `Dissolved` 終態、所有在席成員收到桌長離桌解散通知，且所有在席 AI 均被乾淨釋放

### Requirement: 桌長主動補位 AI 機器人語意
系統 SHALL 僅允許桌長於 `Open` 狀態下透過語意化指令向注入之 `BotFactory` 請求空閒 AI（例如 `QKMJ0`–`QKMJ9` 池中未佔用帳號）補入空位，並允許桌長於 `Open` 或 `Playing` 狀態下將已入座之 AI 移出牌桌。AI 入座後 SHALL 透過與真人完全相同之 `Player` 介面參與湊滿 4 席自動開賽、出牌宣告與帳務結算；同一張牌桌 MUST NOT 重複入座相同帳號之 AI；牌桌解散或 AI 被移出時 MUST 透過 `BotFactory` 釋放該 AI 並停止其 goroutine。

#### Scenario: 桌長補入 AI 湊滿四席開打並於關桌時回收
- **WHEN** 桌長與一名真人成員在桌時，桌長連續補入 2 名 AI 機器人，隨後於牌局中關桌
- **THEN** 第 2 名 AI 入座後自動開打且兩名 AI 帳號互不重複；關桌後兩名 AI 皆透過 `BotFactory` 釋放且無殘留 goroutine

#### Scenario: 非桌長或滿席時禁止補入 AI
- **WHEN** 一般成員嘗試補入 AI，或牌桌已滿 4 席時桌長嘗試再補入 AI
- **THEN** 系統拒絕操作並回傳對應權限或滿席錯誤，座位狀態不變

### Requirement: 桌長低介入自治（整桌靜音、踢除禁重入、私人密碼桌與黑名單）
系統 SHALL 將牌桌自治權限完全集中於桌長（不對全域管理員另開牌桌干預後門），包含四項機制：
1. **整桌靜音（Table-level Mute）**：可於開桌時設定或由桌長隨時切換；靜音開啟期間任何成員（含桌長）送出之同桌對話 MUST 被擋下並回傳靜音提示而不廣播。
2. **`/kick` 禁重入同桌**：僅桌長可踢除其他在席成員（不可踢自己）；被踢之真人成員 MUST 立即移出座位並記入該桌之禁重入名單（不分大小寫），於該桌解散前禁止再次加入同一桌；若桌長移出的是 AI，則不記入禁重入名單。
3. **私人密碼桌**：開桌時可選設密碼；真人加入有密碼之牌桌 MUST 提供相符密碼（以常數時間比對驗證），且牌桌對外摘要僅揭露 `HasPassword` 布林旗標，MUST NOT 暴露密碼明文。
4. **個人黑名單阻擋**：若注入選配之 `BlockChecker`，真人加入牌桌前系統 SHALL 檢查桌長或任一在席真人是否與加入者存在封鎖關係（含逾時保護），若遭封鎖則拒絕入桌。

#### Scenario: 整桌靜音切換阻擋一般交談
- **WHEN** 桌長開啟整桌靜音後，成員送出同桌聊天文字，隨後桌長解除靜音該成員再次發言
- **THEN** 靜音期間發言遭拒且同桌無人收到聊天事件；解除靜音後發言正常廣播至全桌所有成員

#### Scenario: 真人被桌長踢除後禁止重入同桌，AI 被踢除不列入禁重入
- **WHEN** 桌長踢除真人玩家 B 並移出 AI `QKMJ0`，隨後 B 嘗試重新加入同桌，桌長則重新補入 `QKMJ0`
- **THEN** B 收到被踢通知且再次加入同一桌時遭拒（回傳禁重入錯誤）；`QKMJ0` 可被桌長再次正常補入

#### Scenario: 私人密碼桌驗證與黑名單阻擋入桌
- **WHEN** 桌長開設設密牌桌且已封鎖玩家 C；玩家 B 以錯誤密碼嘗試加入、玩家 C 以正確密碼嘗試加入、玩家 D 以正確密碼嘗試加入
- **THEN** B 因密碼錯誤遭拒、C 因黑名單關係遭拒、D 成功入座，且牌桌摘要僅標示 `HasPassword=true` 不含密碼明文

### Requirement: 思考時間累計與局末同步帳務結算
系統 SHALL 透過注入之時鐘累計各家思考時間並傳入 `MatchEngine.Apply`，不強制出牌或宣告逾時。每局開打時 Table Actor MUST 產生並快取該局專屬之全域唯一 `HandID`（預設包含時間有序加密隨機 UUID，且可透過 `WithHandIDGenerator` 注入以利測試），確保跨重啟、跨節點與同桌多局皆不碰撞，同時同局重試維持相同 `HandID` 以保留冪等性。當 `MatchEngine` 產生 `HandSettledEvent` 時，Table Actor SHALL 同步呼叫 `HandSettler.SettleHand`，成功落盤後才廣播結算；若結算失敗，MUST 以注入之結構化記錄器記錄低基數錯誤日誌、廣播結算失敗事件並中止本場退回 `Open`。

#### Scenario: 胡牌與和局皆同步落盤後才進入局間準備
- **WHEN** 一局以胡牌或流局結束並產生 `HandSettledEvent`
- **THEN** Table Actor 以唯一 `HandID` 與 `NodeName` 同步呼叫 `HandSettler.SettleHand` 完成四家（含 AI）帳務寫入，成功後才向四家投遞結算與等待確認事件

#### Scenario: 結算寫入失敗時安全中止本場避免帳務脫鉤
- **WHEN** 一局結束呼叫 `HandSettler.SettleHand` 時底層回傳逾時或資料庫錯誤
- **THEN** Table Actor 以結構化日誌記錄該次失敗（含 `table_id`、`hand_id`、`node_name` 與 `error`）、向全桌廣播結算錯誤通知並中止本場退回 `Open`，不允許以未落盤餘額直接推進下一局

#### Scenario: 同名節點重啟或重用 TableID 皆產出不重複之全域唯一 HandID
- **WHEN** 兩個獨立建立之 `Table` 使用相同 `tableID` 與 `nodeName`（模擬固定節點名重啟後重用桌號）先後完成第 1 局並寫入同一個持久化儲存層
- **THEN** 兩次結算產出之 `HandID` 互不相同，皆成功原子落盤而不觸發重複結算錯誤

### Requirement: 中途離桌強跳紀錄邊界
當 `MatchAbortedEvent.HandAborted == true` 時，系統 SHALL 僅在離桌者為真人且離桌原因為主動離開、斷線或慢消費者剔除（含桌長中途強跳）時，以帶逾時之 context 呼叫 `HandSettler.RecordAbandonedHand`；被桌長 `/kick` 或 AI 移出 MUST NOT 計入 `abandoned_hands`。

#### Scenario: 中途主動離桌計入強跳，被桌長踢出不計入強跳
- **WHEN** 案例一：打牌中成員 B 主動離開；案例二：打牌中桌長將成員 C 踢出牌桌
- **THEN** 案例一對 B 呼叫一次 `RecordAbandonedHand`；案例二中止本局但不呼叫 `RecordAbandonedHand`

### Requirement: 牌桌自訂底／台與局末即時升等通知
`Table` SHALL 提供建構期選項 `WithStakes(base, perFan)` 設定該桌底／台（預設 `500/200`，若 `base < 500` 或 `perFan < 200` MUST 回傳 `ErrInvalidConfig`），傳遞予 `rules.MatchEngine` 並揭露於 `Summary.Base` 與 `Summary.PerFan`。局末 `HandSettledEvent` 同步呼叫 `HandSettler.SettleHand` 時，系統 SHALL 依 `rules.ExpDeltaForHand` 傳入各席 `ExpDelta`；僅在結算落盤成功且結算結果回傳 `NewLevel > OldLevel`（經雙條件核定升等）時，立即廣播強型別 `LevelUpEvent`（含座位、帳號名稱、舊等級、新等級與最新經驗值）。

#### Scenario: 自訂底台貫穿對局計分並拒絕低於 500/200 之建構設定
- **WHEN** 以 `WithStakes(1000, 500)` 建立牌桌並湊滿四席胡牌結算，另嘗試以 `WithStakes(400, 200)` 建立牌桌
- **THEN** `1000/500` 牌桌之 `Summary` 顯示 `Base=1000`、`PerFan=500` 且結算金額依 1000 底 500 台計算；`400/200` 於建構期即回傳 `ErrInvalidConfig`

#### Scenario: 結算跨過 VIP 門檻時即時派發 LevelUpEvent，結算失敗時不派發
- **WHEN** 某席玩家結算後同時跨過錫卡經驗值與基本金額門檻使 `SettleHand` 回傳 `OldLevel=一般`、`NewLevel=錫卡`；另模擬經驗值達標但餘額未達標（`OldLevel == NewLevel`）與 `SettleHand` 回傳資料庫錯誤
- **THEN** 僅在落盤成功且 `NewLevel > OldLevel` 時立即派發 `LevelUpEvent`（`一般` → `錫卡`）；餘額未達標或結算失敗時皆不派發 `LevelUpEvent`

### Requirement: 已宣告聽牌之系統自動摸打與節奏控制
當 `MatchEngine` 輪到已宣告聽牌座位（`Riichi[seat] == true`）進入 `PhaseWaitDraw` 或 `PhaseWaitDiscard` 時，Table Actor SHALL 自動代為送出 `ActionDraw`（含補花）或 `ActionDiscard(lastDrawn)`（思考時間計 `0`），僅於可自摸或他家放槍／搶槓可胡時暫停等待玩家決定；放棄自摸成相公後隨即自動切出該張牌。Table Actor SHALL 抑制對已宣告座位派送 `DrawPromptEvent`，並對其手動 `ActionDraw`／`ActionDiscard` 回傳 `ErrRiichiAutoPlay`。建構期 SHALL 提供 `WithAutoPlayDelay(d time.Duration)`（預設 `250ms`，`d < 0` 回傳 `ErrInvalidConfig`），以 Actor 迴圈內之非阻塞計時器驅動，確保聊天、`/kick` 與 `Close()` 零阻塞且零洩漏。

#### Scenario: 已宣告聽牌玩家自動摸牌、補花並自動切出非胡牌
- **WHEN** 以 `WithAutoPlayDelay(0)` 建立牌桌，1 號座位宣告聽牌後再次輪到 1 號摸牌（摸到花牌補進一張非胡牌）
- **THEN** 1 號座位不會收到 `DrawPromptEvent`，Table Actor 自動完成摸牌、補花與切出補進之牌，四家皆收到對應公開摸牌、補花與出牌事件

#### Scenario: 已宣告聽牌玩家摸到自摸牌時暫停詢問，放棄自摸後成為相公並自動切牌
- **WHEN** 已宣告聽牌之 1 號座位摸到可自摸之牌並收到 `SelfDeclarePromptEvent(CanSelfWin=true)`，玩家送出 `SelfDeclarePass`
- **THEN** 1 號座位私有收到 `PassedWinChangedEvent{Passed: true}` 成為永久相公，Table Actor 隨即自動打出剛摸進之牌並繼續推進牌局

#### Scenario: 四家皆宣告聽牌時自動摸打推進至胡牌或流局且關桌零阻塞
- **WHEN** 四家皆宣告聽牌並以 `WithAutoPlayDelay(20ms)` 進行自動摸打，期間有成員送出聊天或桌長呼叫 `Close()`
- **THEN** 非阻塞計時器逐步推進摸打（不阻塞 `cmdCh`），聊天即時處理，呼叫 `Close()` 後立即終止計時器並乾淨結束 goroutine（零洩漏）；若無中斷則順利推進至胡牌或海底流局結算

#### Scenario: 已宣告聽牌座位手動送出摸牌或出牌遭拒絕
- **WHEN** 已宣告聽牌之 1 號座位在系統自動摸打期間手動呼叫 `SubmitAction(ActionDraw)` 或 `SubmitAction(ActionDiscard)`
- **THEN** `SubmitAction` 回傳 `ErrRiichiAutoPlay`，牌局狀態不受影響

### Requirement: 一將經過時間計時與四圈統計派發
Table Actor SHALL 透過注入式時鐘記錄每一將（自東風圈 1 號位連莊 0 開局起）的起始時間：於湊滿四席開賽及每當 `MatchProgressedEvent` 進入新一將（東風圈、1 號位做莊、連莊數 0）時重設起始時間。當北風北局結算落盤成功並處理 `RoundCycleCompletedEvent` 時，Table Actor SHALL 以當前時鐘與該將起始時間之差值（整秒計，不小於 0）覆寫事件 `Elapsed` 後向四家廣播完全相同之四圈統計；若結算寫入失敗，MUST 於廣播 `RoundCycleCompletedEvent` 前中止本場，不外洩未落盤統計。

#### Scenario: 透過注入式時鐘精準計算一將耗時並廣播全桌一致統計
- **WHEN** 以可控注入時鐘於 `20:00:00` 開賽，經歷四圈於 `21:23:45` 完成北風北局閒家胡牌並成功寫入結算
- **THEN** 四家於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前皆收到完全相同之 `RoundCycleCompletedEvent`，其 `Elapsed` 為 `1h23m45s`（5025 秒）

#### Scenario: 結算寫入失敗時中止本場且不派發四圈統計
- **WHEN** 北風北局閒家胡牌但 `HandSettler.SettleHand` 回傳資料庫錯誤
- **THEN** Table Actor 廣播 `SettlementFailedEvent` 並中止本場退回 `Open`，四家皆不會收到 `RoundCycleCompletedEvent`

### Requirement: AI 破產救濟雙時機觸發、容錯降級與事件廣播
`Table` SHALL 透過選配之 Consumer-Side Port `BotReliefGranter`（`WithBotReliefGranter` 注入，`nil` 回傳 `ErrInvalidConfig`）於兩處時機為 AI 執行 QKMJ 0.95p4 分級破產救濟：桌長呼叫 `AddBot` 取得空閒 AI 入座前，以及北風北局結算落盤並廣播 `RoundCycleCompletedEvent` 後。若救濟成立，MUST 同步座位餘額（跨將時一併同步 `MatchEngine.SetSeatBalance`）、記錄結構化 `slog` 並廣播強型別 `BotReliefEvent`（含 `OldBalance`、`NewBalance`、`ExpPenalty`、`OldLevel`、`NewLevel`）；若救濟查詢失敗，MUST 記錄警告日誌並容錯降級，不得阻擋入座或中止牌局。

#### Scenario: 召喚負餘額且符合資格之 AI 入座時先補回 20000 並廣播救濟事件
- **WHEN** 桌長於 `Open` 狀態呼叫 `AddBot`，`BotFactory` 配得餘額 `-5000` 之一般等級 `QKMJ0` 且 `BotReliefGranter` 核准補回 `20000`（扣經驗值 `2500`）
- **THEN** `QKMJ0` 以 `Balance=20000` 入座，全桌收到 `BotReliefEvent{Seat, Username: "QKMJ0", OldBalance: -5000, NewBalance: 20000, ExpPenalty: 2500}`

#### Scenario: 打完一將後為席上破產 AI 補回 20000 且不污染原四圈統計
- **WHEN** 四人桌（含 `QKMJ0`）完成北風北局閒家胡牌並成功結算，此時 `QKMJ0` 餘額低於該級門檻且獲得救濟，隨後全員確認 `ActionReady` 進入第 2 將
- **THEN** 全桌先收到原零和之 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，接著收到包含新餘額、扣除經驗值與等級變動之 `BotReliefEvent`，且第 2 將開局時 `QKMJ0` 的牌局餘額已同步更新

#### Scenario: BotReliefGranter 暫時性錯誤時記錄警告並維持對局與入座不中斷
- **WHEN** 執行 `AddBot` 或完成北風北局時，注入之 `BotReliefGranter` 回傳資料庫逾時錯誤
- **THEN** Table Actor 以結構化警告日誌記錄失敗、保留 AI 原有餘額且不廣播 `BotReliefEvent`，入座與後續牌局照常進行不中斷
