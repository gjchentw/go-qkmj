# table/table-actor Spec Delta

## ADDED Requirements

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
