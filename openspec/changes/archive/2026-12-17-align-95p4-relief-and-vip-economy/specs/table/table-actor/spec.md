# Spec Delta

## MODIFIED Requirements

### Requirement: 牌桌自訂底／台與局末即時升等通知
`Table` SHALL 提供建構期選項 `WithStakes(base, perFan)` 設定該桌底／台（預設 `500/200`，若 `base < 500` 或 `perFan < 200` MUST 回傳 `ErrInvalidConfig`），傳遞予 `rules.MatchEngine` 並揭露於 `Summary.Base` 與 `Summary.PerFan`。局末 `HandSettledEvent` 同步呼叫 `HandSettler.SettleHand` 時，系統 SHALL 依 `rules.ExpDeltaForHand` 傳入各席 `ExpDelta`；僅在結算落盤成功且結算結果回傳 `NewLevel > OldLevel`（經雙條件核定升等）時，立即廣播強型別 `LevelUpEvent`（含座位、帳號名稱、舊等級、新等級與最新經驗值）。

#### Scenario: 自訂底台貫穿對局計分並拒絕低於 500/200 之建構設定
- **WHEN** 以 `WithStakes(1000, 500)` 建立牌桌並湊滿四席胡牌結算，另嘗試以 `WithStakes(400, 200)` 建立牌桌
- **THEN** `1000/500` 牌桌之 `Summary` 顯示 `Base=1000`、`PerFan=500` 且結算金額依 1000 底 500 台計算；`400/200` 於建構期即回傳 `ErrInvalidConfig`

#### Scenario: 結算跨過 VIP 門檻時即時派發 LevelUpEvent，結算失敗時不派發
- **WHEN** 某席玩家結算後同時跨過錫卡經驗值與基本金額門檻使 `SettleHand` 回傳 `OldLevel=一般`、`NewLevel=錫卡`；另模擬經驗值達標但餘額未達標（`OldLevel == NewLevel`）與 `SettleHand` 回傳資料庫錯誤
- **THEN** 僅在落盤成功且 `NewLevel > OldLevel` 時立即派發 `LevelUpEvent`（`一般` → `錫卡`）；餘額未達標或結算失敗時皆不派發 `LevelUpEvent`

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
