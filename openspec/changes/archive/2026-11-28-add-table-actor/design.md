# Design

## Context

`internal/rules`（純台灣 16 張麻將狀態機 `MatchEngine`）與 `internal/store`（SQLite/`rqlite` 雙後端語意儲存）皆已實作並通過完整品質閘門；詳見 `proposal.md` 的動機與範圍。

本設計受以下現有系統約束：
- `architecture` 規格禁止 `internal/table` 宣告全域單例、使用 `init()`、或匯入 `internal/store`、`internal/bot`、`gin`、`wish`、`bubbletea`。
- `internal/rules` 的 `MatchEngine` 已封裝開局發牌、補花、回合、宣告仲裁、胡牌結算與四圈推進，並透過強型別 `rules.Event`（含 `Audience()` 與 `TargetSeat()`）輸出事件；`TurnEngine` 內部亦持有完整 `concealed`、`melds`、`flowers`、`discards`、`thinkingTime`、`passedWin`、`riichi`、`tianTing` 狀態，但目前 `MatchEngine` 尚未暴露視角安全之唯讀快照方法。
- `internal/store` 已提供 `SettleHand(ctx, HandSettlement)`、`RecordAbandonedHand(ctx, username)` 與 `IsBlocked(ctx, blocker, blocked)`，皆具備語意原子性且不洩漏 `*sql.Tx`。

## Goals / Non-Goals

**Goals:**
- 建立純記憶體、零鎖競爭、零 goroutine 洩漏的 Single-Owner `Table` Actor 套件（`internal/table`），可直接被未來的 `internal/lobby`、`internal/bot` 與 `internal/tui` 透過強型別 API 驅動。
- 透過 Consumer-Side Port 介面與 `Player` 抽象，在編譯期即保證真人桌長、真人成員與 AI 機器人共享完全對稱的隱藏資訊邊界。
- 以 `golang-design-patterns`（Functional Options 建構驗證、零值為 Unknown 之強型別列舉、防禦性拷貝、有界資源與外部呼叫逾時）與 `golang-concurrency`（單方通道擁有權、非阻塞 fan-out、`ctx.Done()` 全覆蓋、`Close()`/`Done()` 結構化生命週期）為標準打造高可測並發元件。

**Non-Goals:**
- 不定義大廳斜線指令字串解析（如 `/bot`、`/mute`、密碼輸入互動流程）——保留給 `internal/lobby` 與 `internal/tui`。
- 不實作真實麻將 AI 決策演算法——保留給 `internal/bot`（本變更僅定義 `BotFactory` 介面並以測試假 Bot 驗證整合與隔離）。
- 不實作跨節點共享同一張牌桌（遵循 `architecture` 每節點獨立運行 `Lobby` 與 `Table` Actor，跨節點僅透過 `internal/store` 同步帳務與稽核）。

## Decisions

### 1. Single-Owner Actor 模型與命令通道設計

每張牌桌對應一個 `*Table` 與單一內部 goroutine `run(ctx)`：
- **所有對外方法皆為薄命令封裝**：`Join`、`Leave`、`Kick`、`AddBot`、`RemoveBot`、`SubmitAction`、`SendChat`、`SetMuted`、`SetNote`、`Summary`、`SnapshotFor`、`Close`，皆將強型別 `command`（內含單次緩衝 `reply chan error` 或型別回應通道）送入 `t.cmdCh`，並 `select` 監聽 `ctx.Done()` 與 `t.done`（牌桌已解散時立即回傳 `ErrTableClosed`，絕不永久阻塞）。
- **結構化關閉**：`Table` 持有內部 `cancel context.CancelFunc` 與 `done chan struct{}`（由 `run()` 的 `defer close(t.done)` 關閉）。外部 `Close()` 呼叫 `cancel()` 並等待 `<-t.done`（冪等可重複呼叫），確保關機後零殘留 goroutine。
- **備選方案比較**：改用 `sync.Mutex` 保護 `Table` struct 雖省下每桌 1 個 goroutine（~2–4 KB），但在慢消費者清理、關桌同步等待與外部 `SettleHand` 執行期間容易產生鎖順序死鎖或持鎖 I/O；Single-Owner Actor 明確化狀態擁有權且更符合 `architecture` 規格。

### 2. 統一 `Player` 介面、有界事件佇列與單方通道擁有權

- **公開型別設計**：
  - `PlayerIdentity`：`Username string`、`Balance int`、`IsBot bool`（由 Lobby/BotFactory 於入座時提供）。
  - `PlayerSession`（回傳給成功 `Join` 或 `NewTable` 之呼叫端，以及注入至 `BotFactory` 建立的 Bot）：
    - `Seat() rules.Seat`
    - `Events() <-chan Event`（唯讀通道，容量由 `WithEventBuffer` 設定，預設 `64`）
    - `Identity() PlayerIdentity`
  - `Table` 內部 `seatSlot` 獨占對應 `events chan Event` 的寫入端與關閉權（`closed bool` 僅於 Actor goroutine 內讀寫），徹底消除 send-on-closed 或 double-close panic。
- **非阻塞派發與慢消費者隔離**：
  - `deliver(slot, ev)` 使用 `select { case slot.events <- ev: default: markSlow(slot) }`。
  - 若 `deliver` 觸發溢位，先於當前迴圈步驟完成後立即以 `LeaveReasonSlowConsumer` 執行該席離桌清理（關閉其 `events` 通道；成員則中止本局退回 `Open`；桌長則解散整桌）。
  - **為何不讓呼叫端自帶 `OnEvent(Event)` callback？** Callback 會在 Table Actor goroutine 內執行外部未知程式碼，容易發生阻塞、panic 或反向呼叫 `Table` 造成自我死鎖；唯讀有界 `<-chan Event` 強制將消費者處理留在玩家自己的 goroutine。

### 3. 唯讀視角投影：於 `internal/rules` 補齊 `SnapshotFor(seat)` 而非重複追蹤手牌

- **決策**：在 `internal/rules` 為 `TurnEngine`、`HandEngine` 與 `MatchEngine` 新增純唯讀方法 `HandSnapshotFor(seat Seat) (HandSnapshot, bool)`（包含公開資訊 `RoundWind`、`Dealer`、`DealerStreak`、`DoorSeat`、`HandPhase`、`TurnPhase`、`CurrentTurn`、`DrawableRemaining`、`Discards`、`Seats map[Seat]SeatPublicView`、`Riichi`、`TianTing`、`ThinkingTime`、`ReadySeats`、`Revealed map[Seat]SeatReveal`，以及僅屬於 `seat` 之 `Private PlayerPrivateView`）。
  - 暗槓牌面使用既有 `rules.ProjectMeld(m, reveal)`：僅對 `seat` 本人或 `revealed == true` 時展開牌面，其餘一律保持空白。
  - `TurnEngine` 記錄目前待回應之私有提示（`lastSelfPrompt`、`pendingClaimPrompt[seat]`、`pendingChowPrompt[seat]`），使 `HandSnapshotFor(seat)` 即使在重繪瞬間也能完整還原該席可選動作，且絕不含他家提示。
- **替代方案**：在 `internal/table` 單獨重播所有 `rules.Event` 自行維護一份四家暗手／加槓／補花副本。該作法容易與 `internal/rules` 狀態漂移且增加雙倍維護成本；由 `internal/rules` 單一真相來源輸出唯讀防禦性拷貝最乾淨且 100% 不外洩牌牆。

### 4. Consumer-Side Port 介面與錯誤／逾時契約

`internal/table` 僅定義自身所需之最小介面（不匯入 `internal/store` 或 `internal/bot`）：

```text
  HandSettler (optional; nil => in-memory only, useful for unit tests)
    - SettleHand(ctx context.Context, req SettlementRequest) error
    - RecordAbandonedHand(ctx context.Context, username string) error

  BotFactory (optional; required only when Host calls AddBot)
    - AcquireBot(ctx context.Context, tableID string, exclude []string) (BotHandle, error)
    (BotHandle exposes Identity() PlayerIdentity, Start(session *PlayerSession, table ActionSubmitter), Stop())

  BlockChecker (optional; nil => skip block check)
    - IsBlocked(ctx context.Context, blocker, blocked string) (bool, error)
```

- **外部呼叫逾時**：
  - `SettleHand`、`RecordAbandonedHand` 與 `IsBlocked` 皆以 `context.WithTimeout(actorCtx, settleTimeout)` 包裝（預設 `5s`，可透過 `WithSettleTimeout` 注入測試短逾時）。
  - `HandID` 格式為 `fmt.Sprintf("%s-%d", t.id, t.handSeq)`（搭配 `tableID` 具備節點＋隨機唯一性，保證跨節點寫入 `hand_settlements` 絕不撞主鍵）。
- **結算失敗處理**：
  - 當 `MatchEngine.Apply` 觸發 `HandSettledEvent` 時，Actor 在廣播結算事件前同步呼叫 `HandSettler.SettleHand`。
  - 若 `SettleHand` 回傳錯誤：不讓牌局帶著未落盤餘額進入下一局，而是廣播 `SettlementFailedEvent{HandID, Err}` 並中止目前對局（呼叫 `MatchEngine.PlayerLeft(Seat1)` 或專用中止回退至 `Open`，保留原四席但還原至等人狀態或提醒重新開局——具體實作上呼叫 `MatchEngine` 重置回 `MatchPhaseGathering` 並維持牌桌 `Open` 狀態且保留既有成員，同時發送系統通知）。*備註：為避免 `MatchEngine.PlayerLeft` 誤發「某家離桌」事件，可在 `MatchEngine` 確認是否沿用或由 `Table` 重新實例化新的 `MatchEngine` 乾淨退回 `Open`——重新實例化新的 `MatchEngine` 既零副作用又不汙染 `rules` 規格！*
- **強跳紀錄（`RecordAbandonedHand`）**：
  - 僅當 `MatchAbortedEvent.HandAborted == true` 且離桌原因屬於 `{LeaveReasonVoluntary, LeaveReasonDisconnected, LeaveReasonSlowConsumer}` 且 `!leaver.IsBot` 時呼叫。
  - `RecordAbandonedHand` 失敗時記錄錯誤事件（不阻塞離桌／關桌流程本身）。

### 5. 桌長自治不變量（靜音、`/kick`、私人密碼、黑名單）

- **強型別列舉（0 為 Unknown）**：
  - `State`：`StateUnknown`、`StateOpen`、`StatePlaying`、`StateDissolved`
  - `LeaveReason`：`LeaveReasonUnknown`、`LeaveReasonVoluntary`、`LeaveReasonKicked`、`LeaveReasonDisconnected`、`LeaveReasonSlowConsumer`、`LeaveReasonHostLeft`、`LeaveReasonTableClosed`
- **私人密碼比對**：開桌透過 `WithPassword(secret)` 存入不可對外讀取的私密字串；`Join` 透過 `subtle.ConstantTimeCompare([]byte(provided), []byte(t.password))` 驗證；`Summary` 僅含 `HasPassword bool`。
- **黑名單雙向檢查**：玩家 `joiner` 請求 `Join` 時，若 `BlockChecker != nil`，對桌內所有現存真人（包含桌長）檢查 `IsBlocked(seatUser, joiner)` 與 `IsBlocked(joiner, seatUser)`；任一為 `true` 即回傳 `ErrBlockedByTableMember`。
- **思考計時**：於 `HandStartedEvent` / `TurnChangedEvent` / `ClaimPromptEvent` 進入等待時記錄 `turnStartedAt = t.clock()`；收到 `SubmitAction` 時計算 `elapsed := max(0, t.clock().Sub(t.turnStartedAt))` 傳入 `MatchEngine.Apply(action, elapsed)`，送出成功後重設 `turnStartedAt`。

## Risks / Trade-offs

- **[Risk] `SettleHand` 同步呼叫若遇 `rqlite` 暫時停頓，該單一牌桌聊天將暫停至多 `settleTimeout`（預設 5s）** → Mitigation：僅影響剛結束該局之單一牌桌，完全不影響同節點其他牌桌；透過可設定 `WithSettleTimeout`（預設 5s）確保絕不永久卡死；若超時即觸發 `SettlementFailedEvent` 並安全退回 `Open`。
- **[Risk] Bot goroutine 若在收到事件後反向同步呼叫 `Table.SubmitAction`，在關桌瞬間可能發生互等死鎖** → Mitigation：`Table` 內部命令通道送出時必監聽 `<-t.done` 立即返回 `ErrTableClosed`，且 `Table` 關閉時先取消 context 與關閉所有 `slot.events` 通道，再於 Actor 迴圈退出後（或帶超時）呼叫 `bot.Stop()`，徹底切斷循環等待。
- **[Risk] `PlayerView` 快照若直接暴露 `MatchEngine` 內部切片，呼叫端誤改會破壞規則引擎不變量** → Mitigation：所有回傳切片與 map 均使用 `slices.Clone` / `maps.Clone` 防禦性拷貝，並以單元測試專門驗證外部修改快照不影響後續查詢。
- **[Risk] 黑名單檢查若針對在席 3 名真人逐一查詢 `rqlite`，入桌會產生最多 6 次查詢** → Mitigation：所有檢查共用單一帶逾時之 `ctx`，且僅在低頻率入桌事件觸發（非打牌熱路徑）；未來若有需要可在 `BlockChecker` 或 `store` 擴充批次查詢而不影響 `Table` 語意。
