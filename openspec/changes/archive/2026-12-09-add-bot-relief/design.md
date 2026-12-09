# Design: 內建 AI 玩家破產救濟機制（`QKMJ0`–`QKMJ9`）

## Context

`go-qkmj` 的內建 AI 帳號（`QKMJ0`–`QKMJ9`）於 `internal/store` 中作為真實帳號參與每局零和原子結算（`SettleHand`），但永遠禁止密碼登入（`ErrBotLoginForbidden`）。因此真人登入時於 `Store.Authenticate` 執行的 QKMJ 95p3+ 破產救濟（`balance < 20000 && games_played >= 16` → 補回 `20000`）從未套用於 AI。

本設計嚴格遵守既有架構不變量：
- `internal/rules` 維持 100% 純函式 FSM（零 I/O、零 goroutine、零外部相依）。
- `internal/bot` 維持零匯入 `internal/store`，僅透過 `table.Player` 介面互動。
- `internal/store` 僅暴露語意原子批次操作（相容 SQLite 與 rqlite，不外洩 `*sql.Tx`）。
- 錯誤處理嚴守 `golang-error-handling` 單一處理原則（不是回傳就是記錄，絕不重複記錄；以 `%w` 保留哨兵錯誤鏈，結構化 `slog` 低基數訊息）。

## Goals / Non-Goals

**Goals:**
- 為 `QKMJ0`–`QKMJ9` 提供與真人完全一致之破產救濟規則（`balance < 20000 && games_played >= 16` → 補回 `20000`）。
- 於兩個乾淨且不破壞牌局零和透明度的時機觸發：(A) `/ai` 召喚入座時（對齊真人登入），以及 (B) 打完一將（`RoundCycleCompletedEvent` 後、進入新一將前）。
- 多節點並發結算下，條件式 SQL `CASE` 保護不會將並發贏局後的餘額向下覆寫。
- 救濟查詢／寫入若發生暫時性儲存錯誤，僅記錄低基數 `slog.WarnContext` 並容錯降級，絕不阻擋 `/ai` 入座或中止牌局。
- 透過強型別 `table.BotReliefEvent` 同步 TUI 席位餘額並顯示簡潔正體中文系統提示，不額外觸發 AI 聊天 LLM。

**Non-Goals:**
- 不改變真人登入救濟規則、初始賭幣（`20000`）或全服排名 16 局門檻。
- 不於一將中途（單局胡牌後）突兀改動餘額，維持一將四圈累計與單局金額統計的零和一致性。
- 不為 AI 救濟新增獨立聊天 LLM 呼叫或資料庫 Schema 遷移（零 Schema 異動）。

## Decisions

### 1. 儲存層語意原子操作（`internal/store/account.go`、`internal/store/types.go`）

```go
// BotReliefResult captures the atomic outcome of a built-in AI bot relief check.
type BotReliefResult struct {
    Account       Account
    OldBalance    int64
    ReliefGranted bool
}

func (s *Store) GrantBotRelief(ctx context.Context, username string) (BotReliefResult, error)
```

- 驗證順序：
  1. `ValidateUsername(username)`（不合法回傳 `ErrInvalidUsername`）。
  2. 讀取帳號；不存在回傳 `ErrAccountNotFound`；若 `!row.account.IsBot()` 回傳 `fmt.Errorf("grant bot relief for non-bot account %q: %w", row.account.Username, ErrInvalidRole)`。
  3. 預檢 `reliefCandidate := row.account.Balance < ReliefThreshold && row.account.GamesPlayed >= ReliefMinGames`。若不符合條件，直接回傳 `BotReliefResult{Account: row.account, OldBalance: row.account.Balance, ReliefGranted: false}, nil`（**零無謂寫入**，節省 rqlite Raft 寫入流量！）。
  4. 若符合條件，執行單一原子批次條件式更新（與 `Authenticate` 同邏輯，防止多節點並發 `SettleHand` 贏局被往下覆寫）：
     ```sql
     UPDATE accounts
     SET balance = CASE
             WHEN balance < ? AND games_played >= ? THEN ?
             ELSE balance
         END
     WHERE id = ?
     ```
  5. 重新讀取更新後帳號，以 `ReliefGranted: updated.account.Balance == ReliefThreshold && row.account.Balance < ReliefThreshold` 回傳精確結果。

### 2. 純規則引擎局間餘額同步（`internal/rules/match.go`）

```go
// SetSeatBalance updates a seated player's balance between hands (HandPhaseWaitReady only),
// e.g. to reflect out-of-band post-cycle bot relief before the next cycle deals.
func (m *MatchEngine) SetSeatBalance(seat Seat, balance int) error
```

- 邊界守衛：
  - `!seat.Valid()` → 回傳包裝 `ErrInvalidAction` 之錯誤。
  - `m.phase != HandPhaseWaitReady` → 回傳包裝 `ErrInvalidPhase` 之錯誤（禁止在 `Gathering` 或摸打階段 `Playing` 竄改牌局餘額！）。
- 更新 `m.balances[seat] = balance`，讓後續全員送出 `ActionReady` 進入下一將東風一局時，`buildAndStartHand` 自動帶入更新後的 `20000` 餘額，同時剛完成的北風北結算與四圈統計資料 100% 維持原零和數據。

### 3. Table Consumer-Side Port 與雙時機觸發（`internal/table`）

- Consumer-Side Port（`internal/table/ports.go`）：
  ```go
  type BotReliefOutcome struct {
      Username      string
      OldBalance    int
      NewBalance    int
      ReliefGranted bool
  }

  type BotReliefGranter interface {
      GrantBotRelief(ctx context.Context, username string) (BotReliefOutcome, error)
  }
  ```
- Functional Option（`internal/table/types.go` & `internal/lobby/types.go`）：
  - `table.WithBotReliefGranter(granter BotReliefGranter) Option`（`nil` 回傳 `ErrInvalidConfig`）。
  - `lobby.WithBotReliefGranter(granter table.BotReliefGranter) Option`（`nil` 回傳 `ErrInvalidConfig`），於 `Lobby` 建桌時透傳至 `table.NewTable`。
  - `cmd/qkmj/adapter.go` 的 `storeAdapter` 實作 `GrantBotRelief` 並於 `startLobby` 自動注入（涵蓋正式伺服器與 `--local-tui`）。
- 強型別事件（`internal/table/events.go`）：
  ```go
  type BotReliefEvent struct {
      Seat       rules.Seat
      Username   string
      OldBalance int
      NewBalance int
  }
  func (BotReliefEvent) tableEvent() {}
  ```
- 觸發流程與容錯：
  - **時機 A（`handleAddBot`）**：`botFactory.AcquireBot` 成功取得 AI 後，若 `t.botRelief != nil`，以 `settleTimeout` 有界 `ctx` 呼叫 `t.tryGrantBotRelief(actorCtx, identity.Username)`；若 `ReliefGranted` 為真，立即將欲入座之 `identity.Balance` 設為 `outcome.NewBalance`（確保後續 `SeatJoinedEvent` 與開賽初始餘額已是 `20000`），並於 AI 入座後、開賽前廣播 `BotReliefEvent`（使同桌所有玩家立即看見救濟通知）。
  - **時機 B（`processMatchEvents` 處理 `rules.RoundCycleCompletedEvent`）**：先依既有順序路由廣播 `RoundCycleCompletedEvent`（確保原零和四圈統計先送達），接著呼叫 `t.grantPostCycleBotRelief(actorCtx)`：依 `rules.AllSeats` 順序遍歷席上所有 `slot.identity.IsBot` 座位呼叫 `GrantBotRelief`；若 `ReliefGranted` 為真，同步更新 `slot.identity.Balance = outcome.NewBalance`、`t.match.SetSeatBalance(seat, outcome.NewBalance)`，記錄結構化 `slog.InfoContext`，並廣播 `BotReliefEvent`。
  - **容錯原則**：若 `GrantBotRelief` 回傳錯誤，僅記錄低基數 `slog.WarnContext("bot relief failed", "table_id", t.id, "username", username, "error", err)`，保留既有餘額，絕不失敗回退 `/ai` 入座或中止牌局。

### 4. TUI 事件處理（`internal/tui/model.go`、`internal/tui/format.go`）

- `applyTableEvent` 處理 `table.BotReliefEvent`：
  - 更新 `m.tableSummary.Seats` 中對應座位（或同帳號）之 `Balance = e.NewBalance`；若 `m.tableState.Balances != nil`，同步更新 `m.tableState.Balances[e.Seat] = e.NewBalance`。
  - 呼叫 `FormatBotReliefNotice(e)` 產生正體中文系統訊息（`fmt.Sprintf("【系統】%s 獲得救濟金，賭幣補回 %d！", e.Username, e.NewBalance)`）並透過 `m.appendMessage(line, false, true)` 顯示於牌桌訊息區（不搶焦點）。

## Risks / Trade-offs

- **並發多桌／多節點競態**：若同一 AI 帳號在某種測試情境下被並發結算，SQL `CASE WHEN balance < 20000 AND games_played >= 16 THEN 20000 ELSE balance END` 保證只有低於門檻且滿 16 局才會上修至 20000，絕不往下覆寫剛贏得的餘額。
- **跨將等待期間玩家看到餘額的時間點**：因 `RoundCycleCompletedEvent` 先於 `BotReliefEvent` 送出，四圈統計表上的輸贏淨額完全反映剛結束的該將；同時訊息列顯示 AI 獲得救濟金，玩家按 Enter 進入新一將時，畫面右下角與牌桌摘要上的 AI 金額即已是 `20000`，體感自然清晰。
- **既有 `bot.Pool` 與 `store.ListBotAccounts` 快取同步**：`Pool.AcquireBot` 每次都會透過 `AccountLoader` 重新查詢最新餘額，加上 `Table.handleAddBot` 於入座前執行 `GrantBotRelief` 並覆寫入座 `identity.Balance`，保證座位餘額與資料庫零落差。
