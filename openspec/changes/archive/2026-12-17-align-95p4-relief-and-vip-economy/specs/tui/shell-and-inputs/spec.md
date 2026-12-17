# Spec Delta

## ADDED Requirements

### Requirement: 登入問候與 /stat 依持久化 VIP 等級與分級補血呈現
`FormatLoginGreeting` 與 `FormatStatLines` SHALL 一律依帳號持久化之 `VIPLevel`（而非由 `Exp` 單獨推導）顯示等級名稱與底／台上限。當登入觸發補血（`ReliefGranted=true`）時，登入問候 MUST 顯示該等級實際補回之目標金額與扣除之經驗值（`ExpPenalty`）；若因扣除經驗值導致降級（`NewVIPLevel < OldVIPLevel`），MUST 額外附上一行正體中文降級提示。

#### Scenario: 登入觸發高階分級補血且經驗值不足導致降級時完整提示
- **WHEN** 原本為鐵卡之玩家登入觸發補血回 `50000`、扣除 `1000` 經驗值並降級為錫卡
- **THEN** 登入問候顯示等級為錫卡（底/台上限 `600/300`）、補血通知包含目標金額 `50000` 與扣除經驗值 `1000`，並附註已由鐵卡降級為錫卡之正體中文提示

## MODIFIED Requirements

### Requirement: AI 破產救濟事件餘額同步與系統通知
收到強型別 `table.BotReliefEvent` 時，`internal/tui` SHALL 即時更新本地 `tableSummary.Seats` 中該席餘額為 `NewBalance`，絕不搶奪使用中之輸入列焦點：非結算疊加期間 SHALL 立即於牌桌訊息區附上正體中文救濟系統通知（含實際 `NewBalance`，若有扣除經驗值或降級亦同步呈現）；處於結算疊加畫面（`OverlayWin`／`OverlaySettle`／`OverlayDraw`）期間 SHALL 暫存通知，待離開 `OverlaySettle`／`OverlayDraw`（或直接收到 `HandStartedEvent`）時依序沖洗輸出；若遇離桌、牌局中止、結算失敗或解散則安全清空暫存。

#### Scenario: 收到 BotReliefEvent 即時更新席位餘額並顯示系統救濟通知
- **WHEN** 玩家位於等桌或非結算疊加之打牌畫面（含 `ModeTalk` 輸入文字中），收到 `table.BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000, ExpPenalty: 2300}`
- **THEN** 該座位顯示餘額立即更新為 `20000`，牌桌訊息區新增包含 `QKMJ0`、`20000` 與扣除經驗值 `2300` 之繁體中文系統救濟通知，且玩家輸入列文字與焦點維持不變

#### Scenario: 北四結算疊加期間收到 BotReliefEvent 延後揭曉餘額與通知至離開金額統計
- **WHEN** 北風北局結束使會話依序收到 `HandSettledEvent`、`RoundCycleCompletedEvent` 與 `BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000, ExpPenalty: 2300}`，隨後玩家先後於 `OverlayWin` 按第 1 次 `<ENTER>`、於 `OverlaySettle` 按第 2 次 `<ENTER>` 進入 `OverlayCycleStats`
- **THEN** 於 `OverlayWin` 與 `OverlaySettle` 期間，右側 `QKMJ0` 顯示結算前餘額且牌桌訊息區尚未出現救濟通知；第 2 次 `<ENTER>` 進入 `OverlayCycleStats` 當下，右側 `QKMJ0` 立即更新為 `20000` 且牌桌訊息區同步印出 `QKMJ0` 獲得救濟金補回 `20000` 之系統通知

#### Scenario: 結算疊加期間發生離桌或牌局中止時安全清空暫存救濟通知
- **WHEN** 會話於 `OverlayWin` 期間已暫存一筆 `BotReliefEvent` 通知，尚未離開 `OverlaySettle` 即收到 `SeatLeftEvent`（退回等桌）或 `MatchAbortedEvent`／`DissolvedEvent`
- **THEN** 暫存救濟通知與結算快照皆被清空，後續重開牌局或進入大廳時不會重複或錯置輸出舊局救濟公告
