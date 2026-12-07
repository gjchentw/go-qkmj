# Spec Delta

## ADDED Requirements

### Requirement: 牌桌自訂底／台與局末即時升等通知
`Table` SHALL 提供建構期選項 `WithStakes(base, perFan)` 設定該桌底／台（預設 `500/200`，若 `base < 500` 或 `perFan < 200` MUST 回傳 `ErrInvalidConfig`），傳遞予 `rules.MatchEngine` 並揭露於 `Summary.Base` 與 `Summary.PerFan`。局末 `HandSettledEvent` 同步呼叫 `HandSettler.SettleHand` 時，系統 SHALL 依 `rules.ExpDeltaForHand` 傳入各席 `ExpDelta`；僅在結算落盤成功且 `rules.VIPLevelForExp(NewExp) > rules.VIPLevelForExp(OldExp)` 時，立即廣播強型別 `LevelUpEvent`（含座位、帳號名稱、舊等級、新等級與最新經驗值）。

#### Scenario: 自訂底台貫穿對局計分並拒絕低於 500/200 之建構設定
- **WHEN** 以 `WithStakes(1000, 500)` 建立牌桌並湊滿四席胡牌結算，另嘗試以 `WithStakes(400, 200)` 建立牌桌
- **THEN** `1000/500` 牌桌之 `Summary` 顯示 `Base=1000`、`PerFan=500` 且結算金額依 1000 底 500 台計算；`400/200` 於建構期即回傳 `ErrInvalidConfig`

#### Scenario: 結算跨過 VIP 門檻時即時派發 LevelUpEvent，結算失敗時不派發
- **WHEN** 某席玩家結算前經驗值 `4990`、本局贏牌獲 `+15` 使結算後達 `5005`（跨過 `5000` 錫卡門檻）；另模擬 `SettleHand` 回傳資料庫錯誤
- **THEN** 落盤成功後 Table Actor 立即派發 `LevelUpEvent`（`一般` → `錫卡`）；結算失敗時中止本場且不派發 `LevelUpEvent`
