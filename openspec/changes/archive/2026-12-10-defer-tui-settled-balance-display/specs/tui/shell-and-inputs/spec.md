# tui/shell-and-inputs Spec Delta

## ADDED Requirements

### Requirement: 結算疊加期間本地摘要同步與離場清理
收到 `rules.HandSettledEvent` 時，`internal/tui` SHALL 同步將各席結算後金額（`After`）寫入本地 `tableSummary.Seats`，並保留 `Settled` 快照供結算疊加畫面顯示結算前金額，確保未收非同步快照前快速離開金額統計仍立即呈現正確結算後餘額；後端 DB 同步原子入帳不變，結算疊加期間執行 `/stat` 或斷線重登一律反映最新資料庫餘額。

#### Scenario: 未收到非同步快照前快速連按兩次 Enter 仍能立即顯示結算後餘額
- **WHEN** 會話收到 `rules.HandSettledEvent`（尚未收到後續 `tableSnapshotMsg`），玩家於 `OverlayWin` 迅速按兩次 `<ENTER>` 依序經過 `OverlaySettle` 進入 `OverlayNone`
- **THEN** `OverlayWin` 與 `OverlaySettle` 期間右側皆顯示結算前金額（`Before`）；第二次 `<ENTER>` 離開 `OverlaySettle` 當下，右側玩家名單立即顯示結算後金額（`After`），不需等待非同步快照回傳

## MODIFIED Requirements

### Requirement: AI 破產救濟事件餘額同步與系統通知
收到強型別 `table.BotReliefEvent` 時，`internal/tui` SHALL 即時更新本地 `tableSummary.Seats` 中該席餘額為 `NewBalance`，絕不搶奪使用中之輸入列焦點：非結算疊加期間 SHALL 立即於牌桌訊息區附上正體中文救濟系統通知；處於結算疊加畫面（`OverlayWin`／`OverlaySettle`／`OverlayDraw`）期間 SHALL 暫存通知，待離開 `OverlaySettle`／`OverlayDraw`（或直接收到 `HandStartedEvent`）時依序沖洗輸出；若遇離桌、牌局中止、結算失敗或解散則安全清空暫存。

#### Scenario: 收到 BotReliefEvent 即時更新席位餘額並顯示系統救濟通知
- **WHEN** 玩家位於等桌或非結算疊加之打牌畫面（含 `ModeTalk` 輸入文字中），收到 `table.BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000}`
- **THEN** 該座位顯示餘額立即更新為 `20000`，牌桌訊息區新增包含 `QKMJ0` 與 `20000` 之繁體中文系統救濟通知，且玩家輸入列文字與焦點維持不變

#### Scenario: 北四結算疊加期間收到 BotReliefEvent 延後揭曉餘額與通知至離開金額統計
- **WHEN** 北風北局結束使會話依序收到 `HandSettledEvent`（`QKMJ0` 由 `1000` 輸 `4000` 變 `-3000`）、`RoundCycleCompletedEvent` 與 `BotReliefEvent{Seat: Seat2, Username: "QKMJ0", OldBalance: -3000, NewBalance: 20000}`，隨後玩家先後於 `OverlayWin` 按第 1 次 `<ENTER>`、於 `OverlaySettle` 按第 2 次 `<ENTER>` 進入 `OverlayCycleStats`
- **THEN** 於 `OverlayWin` 與 `OverlaySettle` 期間，右側 `QKMJ0` 顯示結算前餘額 `1000` 且牌桌訊息區尚未出現救濟通知；第 2 次 `<ENTER>` 進入 `OverlayCycleStats` 當下，右側 `QKMJ0` 立即更新為 `20000` 且牌桌訊息區同步印出 `QKMJ0` 獲得救濟金補回 `20000` 之系統通知

#### Scenario: 結算疊加期間發生離桌或牌局中止時安全清空暫存救濟通知
- **WHEN** 會話於 `OverlayWin` 期間已暫存一筆 `BotReliefEvent` 通知，尚未離開 `OverlaySettle` 即收到 `SeatLeftEvent`（退回等桌）或 `MatchAbortedEvent`／`DissolvedEvent`
- **THEN** 暫存救濟通知與結算快照皆被清空，後續重開牌局或進入大廳時不會重複或錯置輸出舊局救濟公告
