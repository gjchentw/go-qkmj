# Proposal: 內建 AI 玩家破產救濟機制（`QKMJ0`–`QKMJ9`）

## Why

目前系統的 QKMJ 95p3+ 破產救濟規則（當 `balance < 20000` 且 `games_played >= 16` 時原子補回 `20000`）僅實作於真人帳號密碼登入流程（`Store.Authenticate`）。內建 AI 帳號 `QKMJ0`–`QKMJ9` 雖為真實帳號且與真人一視同仁參與零和結算與全服排名，但因依安全規範永遠禁止密碼登入（`ErrBotLoginForbidden`），從未觸發救濟流程。當 AI 連輸多將時，其餘額會永久跌入負值（如 `-50000`）而無任何回復途徑。

## What Changes

1. **儲存層新增 AI 原子救濟語意操作（`internal/store`）**：
   - 新增 `Store.GrantBotRelief(ctx, username string) (BotReliefResult, error)`：驗證帳號存在且具備 `bot` 角色（非 AI 帳號回傳包裝 `ErrInvalidRole` 之錯誤，禁止誤用於真人），並以與 `Authenticate` 相同之條件式原子 SQL `CASE`（`balance < 20000 AND games_played >= 16` → 補回 `20000`）於單一 `ExecBatch` 落盤，同時相容 SQLite 與 rqlite 且多節點並發結算不覆寫贏局。
2. **純規則引擎新增局間座位餘額同步方法（`internal/rules`）**：
   - 新增純函式方法 `MatchEngine.SetSeatBalance(seat Seat, balance int) error`：僅允許於 `HandPhaseWaitReady`（已結算完成、尚未開始下一局／下一將）更新指定席位餘額，維持 `internal/rules` 零 I/O 與零副作用，確保新一將開局帶入救濟後餘額而不影響剛完成該將的零和統計。
3. **牌桌雙時機 AI 救濟與強型別事件（`internal/table`、`internal/lobby`、`cmd/qkmj`）**：
   - 新增選配 Consumer-Side Port `table.BotReliefGranter` 與選項 `table.WithBotReliefGranter`／`lobby.WithBotReliefGranter`（由 `cmd/qkmj/adapter.go` 的 `storeAdapter` 實作並自動注入本機試玩與正式伺服器），維持 `internal/bot` 絕不匯入 `internal/store` 之分層不變量。
   - **時機 A（`/ai` 召喚入座）**：`Table.AddBot` 向 `BotFactory` 取得空閒 AI 後、入座前呼叫 `GrantBotRelief`；若觸發救濟則同步該 AI 入座餘額為 `20000`，記錄結構化 `slog` 日誌，並於入座完成後廣播 `table.BotReliefEvent`。
   - **時機 B（打完一將進入新一將前）**：北風北結算並廣播 `RoundCycleCompletedEvent` 後、`WaitReadyEvent` 等待確認期間，對席上所有 AI 逐一執行 `GrantBotRelief`；若觸發救濟則原子更新 `slot.identity.Balance` 與 `MatchEngine.SetSeatBalance(seat, 20000)`，記錄 `slog` 日誌並廣播 `table.BotReliefEvent`（不額外觸發 AI 聊天 LLM）。
   - 若 `GrantBotRelief` 發生暫時性儲存錯誤，僅記錄低基數 `slog.WarnContext` 日誌，不阻擋 `/ai` 入座亦不中斷進行中牌局。
4. **TUI 即時餘額同步與系統提示（`internal/tui`）**：
   - 處理 `table.BotReliefEvent`：即時更新該席於 `tableSummary` 與畫面上的金額顯示，並於牌桌訊息區顯示簡潔正體中文系統通知（例如 `【系統】QKMJ0 獲得救濟金，賭幣補回 20000！`）。

## Capabilities

### New Capabilities

### Modified Capabilities
- `store/account-economy`: 新增內建 AI 帳號專屬原子救濟操作 `GrantBotRelief`（對齊 `balance < 20000 && games_played >= 16` → 補回 `20000` 規則，拒絕非 `bot` 帳號）。
- `rules/match-progression`: 新增 `MatchEngine.SetSeatBalance` 契約，允許外層於 `HandPhaseWaitReady` 同步局間非結算餘額調整（如跨將 AI 救濟）至下一將開局。
- `table/table-actor`: 新增 `BotReliefGranter` 選配 Port、雙時機 AI 救濟（`/ai` 入座與打完一將後）、儲存錯誤容錯降級與強型別 `BotReliefEvent` 廣播。
- `tui/shell-and-inputs`: 處理 `table.BotReliefEvent`，即時同步座位餘額並輸出正體中文系統救濟通知。

## Impact

- **受影響程式碼**：
  - `internal/store/account.go`、`internal/store/types.go`、`internal/store/account_test.go`
  - `internal/rules/match.go`、`internal/rules/match_test.go`
  - `internal/table/ports.go`、`internal/table/events.go`、`internal/table/types.go`、`internal/table/actor.go`、`internal/table/settlement.go` 及對應測試
  - `internal/lobby/types.go`、`internal/lobby/actor.go`、`internal/lobby/table_commands.go`
  - `internal/tui/model.go`、`internal/tui/format.go`、`internal/tui/model_edge_cases_test.go`
  - `cmd/qkmj/adapter.go`、`cmd/qkmj/main.go`
- **架構不變量**：零新增第三方依賴、`internal/rules` 維持純函式、`internal/bot` 零匯入 `internal/store`、`internal/store` 維持語意原子批次不外洩 `*sql.Tx`。
