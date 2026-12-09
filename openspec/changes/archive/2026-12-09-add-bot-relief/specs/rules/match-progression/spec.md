# rules/match-progression Spec Delta

## ADDED Requirements

### Requirement: 局間等待確認期之座位餘額同步
`MatchEngine` SHALL 提供純函式方法 `SetSeatBalance(seat, balance)`，僅允許於局間等待確認階段（`HandPhaseWaitReady`）更新指定合法座位的牌局餘額，使下一局／下一將開打時以最新餘額起算，而不回溯已結算之歷史事件或剛完成之四圈統計；於非法座位或非 `HandPhaseWaitReady` 階段呼叫 MUST 回傳對應型別錯誤且不變更任何狀態。

#### Scenario: 局間等待確認期更新座位餘額並套用於下一將開局
- **WHEN** 北風北局結算完成進入 `HandPhaseWaitReady`，外層對 2 號座位呼叫 `SetSeatBalance(Seat2, 20000)`，隨後四家確認 `ActionReady` 開始下一將東風一局
- **THEN** `SetSeatBalance` 成功回傳 `nil`，`MatchEngine.Balances()[Seat2]` 為 `20000`，且新開局之 `HandStarted`／後續結算皆以 `20000` 作為 2 號座位期初餘額

#### Scenario: 非法座位或非等待確認期呼叫 SetSeatBalance 遭拒絕
- **WHEN** 牌局處於 `MatchPhaseGathering` 或摸打階段 `MatchPhasePlaying` 呼叫 `SetSeatBalance(Seat2, 20000)`，或於 `HandPhaseWaitReady` 傳入 `SeatUnknown`
- **THEN** 系統分別回傳包裝 `ErrInvalidPhase` 或 `ErrInvalidAction` 之錯誤，原有四家餘額維持不變
