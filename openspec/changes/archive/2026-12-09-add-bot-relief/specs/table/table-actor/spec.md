# table/table-actor Spec Delta

## ADDED Requirements

### Requirement: AI 破產救濟雙時機觸發、容錯降級與事件廣播
`Table` SHALL 透過選配之 Consumer-Side Port `BotReliefGranter`（`WithBotReliefGranter` 注入，`nil` 回傳 `ErrInvalidConfig`）於兩處時機為 AI 執行破產救濟：其一為桌長呼叫 `AddBot` 取得空閒 AI 入座前；其二為北風北局結算落盤並廣播 `RoundCycleCompletedEvent` 後（等待進入新一將前）。若救濟成立，MUST 同步座位餘額（跨將時一併同步 `MatchEngine.SetSeatBalance`）、記錄結構化 `slog` 並廣播強型別 `BotReliefEvent`；若救濟查詢失敗，MUST 記錄警告日誌並容錯降級，不得阻擋入座或中止牌局。

#### Scenario: 召喚負餘額且符合資格之 AI 入座時先補回 20000 並廣播救濟事件
- **WHEN** 桌長於 `Open` 狀態呼叫 `AddBot`，`BotFactory` 配得餘額 `-5000` 之 `QKMJ0` 且 `BotReliefGranter` 核准補回 `20000`
- **THEN** `QKMJ0` 以 `Balance=20000` 入座（湊滿 4 席開賽時初始餘額即為 `20000`），全桌收到 `BotReliefEvent{Seat, Username: "QKMJ0", OldBalance: -5000, NewBalance: 20000}`

#### Scenario: 打完一將後為席上破產 AI 補回 20000 且不污染原四圈統計
- **WHEN** 四人桌（含 `QKMJ0`）完成北風北局閒家胡牌並成功結算，此時 `QKMJ0` 餘額為 `-2000` 且符合救濟資格，隨後全員確認 `ActionReady` 進入第 2 將
- **THEN** 全桌先收到原零和之 `HandSettledEvent` 與 `RoundCycleCompletedEvent`，接著收到 `BotReliefEvent`（`NewBalance=20000`），且第 2 將開局時 `QKMJ0` 的牌局餘額已同步為 `20000`

#### Scenario: BotReliefGranter 暫時性錯誤時記錄警告並維持對局與入座不中斷
- **WHEN** 執行 `AddBot` 或完成北風北局時，注入之 `BotReliefGranter` 回傳資料庫逾時錯誤
- **THEN** Table Actor 以結構化警告日誌記錄失敗、保留 AI 原有餘額且不廣播 `BotReliefEvent`，入座與後續牌局照常進行不中斷
