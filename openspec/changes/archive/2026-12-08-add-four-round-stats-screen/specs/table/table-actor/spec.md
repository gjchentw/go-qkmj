# table/table-actor Spec Delta

## ADDED Requirements

### Requirement: 一將經過時間計時與四圈統計派發
Table Actor SHALL 透過注入式時鐘記錄每一將（自東風圈 1 號位連莊 0 開局起）的起始時間：於湊滿四席開賽及每當 `MatchProgressedEvent` 進入新一將（東風圈、1 號位做莊、連莊數 0）時重設起始時間。當北風北局結算落盤成功並處理 `RoundCycleCompletedEvent` 時，Table Actor SHALL 以當前時鐘與該將起始時間之差值（整秒計，不小於 0）覆寫事件 `Elapsed` 後向四家廣播完全相同之四圈統計；若結算寫入失敗，MUST 於廣播 `RoundCycleCompletedEvent` 前中止本場，不外洩未落盤統計。

#### Scenario: 透過注入式時鐘精準計算一將耗時並廣播全桌一致統計
- **WHEN** 以可控注入時鐘於 `20:00:00` 開賽，經歷四圈於 `21:23:45` 完成北風北局閒家胡牌並成功寫入結算
- **THEN** 四家於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前皆收到完全相同之 `RoundCycleCompletedEvent`，其 `Elapsed` 為 `1h23m45s`（5025 秒）

#### Scenario: 結算寫入失敗時中止本場且不派發四圈統計
- **WHEN** 北風北局閒家胡牌但 `HandSettler.SettleHand` 回傳資料庫錯誤
- **THEN** Table Actor 廣播 `SettlementFailedEvent` 並中止本場退回 `Open`，四家皆不會收到 `RoundCycleCompletedEvent`
