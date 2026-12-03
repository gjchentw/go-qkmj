# Design

## Context

`compose.yaml` 預設固定 `QKMJ_NODE_NAME=qkmj-node-1` 並掛載持久化 `rqlite1-data` volume。當節點重啟後，`Lobby.nextTableSeq` 與 `Table.handSeq` 皆歸零重置，導致重啟後重新組出 `qkmj-node-1-tbl-2-1` 撞上 `hand_settlements.hand_id` 主鍵而回傳 `ErrDuplicateSettlement`（動機詳見 `proposal.md`）。本設計同時解決 ID 跨重啟碰撞與結算失敗路徑上的錯誤處理／UI 狀態清理缺口，並全面採用 Go 1.27 標準庫零新增外部依賴。

## Goals / Non-Goals

**Goals:**
- 以兩層防線保證 `HandID` 與 `TableID` 跨進程重啟、跨節點與獨立建構皆全域唯一：
  1. `internal/table`：每局啟動時使用 Go 1.27 標準庫 `uuid.NewV7()` 產生時間有序且具加密隨機熵的唯一 `handID`，並在該局生命週期內快取於 `t.handID` 以維持 `SettleHand` 重試冪等性。
  2. `internal/lobby`：建構期以 `crypto/rand.Text()` 生成 8 字元小寫啟動世代碼 `bootID`，組出 `<nodeName>-<bootID>-tbl-<seq>` 作為 `TableID`。
- 遵循 `golang-design-patterns` 與 `golang-error-handling`：
  - 新增 `table.WithHandIDGenerator` 與 `table.WithLogger` Functional Options（皆驗證非 `nil`，否則於建構期回傳 `ErrInvalidConfig`）。
  - `Table.handleSettlementFailure` 作為單一伺服器日誌處理點，以低基數訊息 `"hand settlement failed"` 與結構化屬性（`table_id`、`hand_id`、`node_name`、`error`）記錄完整錯誤鏈；`maybeRecordAbandon` 同步改用注入之 `t.logger`。
  - `tui.Model` 收到 `table.SettlementFailedEvent` 時不顯示底層 `e.Err.Error()` 亦不重複寫日誌，改顯示友善正體中文訊息並同步清理覆蓋層、動作提示列、計時器與 `tableSummary.State = table.StateOpen`。

**Non-Goals:**
- 不變更 `internal/store` 的 `hand_settlements.hand_id` 主鍵唯一約束與 `ErrDuplicateSettlement` 冪等防重複扣款語義。
- 不修改 `compose.yaml` 中固定的 `QKMJ_NODE_NAME` 慣例（固定節點名於 HA 運維與觀測上是合理配置，程式必須能原生容忍同名節點重啟）。

## Decisions

### Decision 1：`Table` 每局生成並快取 UUIDv7 `HandID`＋可注入 `WithHandIDGenerator`
- **做法**：
  - 於 `internal/table/types.go` 定義 `HandIDGenerator func(tableID string, handSeq uint64) string`，預設實作為：
    ```go
    func defaultHandIDGenerator(tableID string, handSeq uint64) string {
        return fmt.Sprintf("%s-%d-%s", tableID, handSeq, uuid.NewV7())
    }
    ```
  - 提供 `WithHandIDGenerator(fn HandIDGenerator) Option` 與 `WithLogger(logger *slog.Logger) Option`，建構期若傳入 `nil` 立即回傳包裝 `ErrInvalidConfig` 的錯誤。
  - 在 `Table` 結構新增 `handID string`、`handIDGen HandIDGenerator`、`logger *slog.Logger`：
    - `startMatchLocked` 與 `processMatchEvents` 收到 `rules.MatchProgressedEvent` 時呼叫輔助方法 `t.advanceHand()`（執行 `t.handSeq++` 並快取 `t.handID = t.handIDGen(t.id, t.handSeq)`）。
    - `currentHandID()` 直接回傳 `t.handID`（若為空則防禦性補生成，確保絕不回傳空字串）。
- **原因**：
  - Go 1.27 標準庫 `uuid.NewV7()` 含 48-bit 毫秒時間戳與 ≥62-bit 加密隨機數，時間單調遞增對 SQLite / rqlite B-tree 主鍵索引最友善，且零外部相依。
  - 將 `handID` 快取在每局生命週期中，保證同一局若因重試多次呼叫結算仍使用同一把 `HandID`，100% 保留冪等性；而下一局或跨重啟的新局必為全新 `HandID`。
  - 提供 `WithHandIDGenerator` 讓單元測試既可測預設 UUIDv7 跨實例不撞車，也可針對特定測試注入確定性產生器。
- **備案考量**：僅於 `Lobby` 加 `bootID` 不改 `Table` → 若未來測試或新呼叫端直接呼叫 `table.NewTable` 重用相同 `tableID` 仍會碰撞，故採雙層防護。

### Decision 2：`Lobby` 以 `crypto/rand.Text()` 生成進程啟動世代碼 `bootID`
- **做法**：
  - 於 `internal/lobby/actor.go` 的 `NewLobby` 建構時計算 `bootID: strings.ToLower(rand.Text()[:8])`（使用 Go 標準庫 `crypto/rand.Text()`，8 個 RFC 4648 base32 字元具 40-bit 加密隨機熵，小寫英數適合用於 `TableID` 與日誌）。
  - 於 `internal/lobby/table_commands.go` 改為 `tableID := fmt.Sprintf("%s-%s-tbl-%d", l.nodeName, l.bootID, l.nextTableSeq)`。
  - 並透過 `buildTableOptions` 將 `table.WithLogger`（若 `Lobby` 未來或現有 logger 存在）維持一致風格。
- **原因**：即使節點名固定為 `qkmj-node-1` 且同一毫秒重啟，兩個進程產生的 `TableID` 仍清晰可辨且互不重複。

### Decision 3：結算失敗單一處理點日誌與 TUI 友善錯誤及狀態清理
- **做法**：
  - `Table.handleSettlementFailure(actorCtx context.Context, handID string, err error)`：
    - 使用 `t.logger.ErrorContext(actorCtx, "hand settlement failed", "table_id", t.id, "hand_id", handID, "node_name", t.nodeName, "error", err)` 記錄結構化錯誤日誌（低基數穩定訊息，高基數 ID 置於結構化欄位）。
    - 重設 `t.state = StateOpen` 與新鮮 `MatchEngine`，廣播 `SettlementFailedEvent{HandID: handID, Err: err}`。
  - `tui.Model.applyTableEvent` 處理 `table.SettlementFailedEvent`：
    - 清除 `m.overlay = OverlayNone`、`m.waitEnterPrompt = ""`、呼叫 `m.clearActionPrompts()`（保留 `ModeTalk`/`ModePrompt` 不搶焦點）、停止 `m.timerRunning = false`、更新 `m.tableSummary.State = table.StateOpen`。
    - 顯示固定友善訊息 `"結算寫入失敗，本場已安全中止，請稍後再試"`，絕不拼接 `e.Err.Error()`，亦不於 TUI 重複寫入 `slog`（遵守單一處理原則）。

## Risks / Trade-offs

- **[Risk] 既有測試斷言固定格式的 `HandID`（如 `tbl-settle-1-1`）或 TUI 錯誤字串含 `write err`**
  → **Mitigation**：於 `internal/table/settlement_test.go` 明確區分「預設 UUIDv7 唯一性測試（兩張同 `tableID` 牌桌連續寫入真實或假儲存皆不撞車）」與「注入 `WithHandIDGenerator` 的確定性測試」；於 `internal/tui/model_edge_cases_test.go` 改為斷言顯示友善中文訊息、**不含**底層 `write err` 字串，且動作列／覆蓋層／計時器／牌桌狀態皆正確清理。
- **[Risk] `hand_id` 長度略為增加（由約 20 字元增至約 65 字元）**
  → **Mitigation**：`hand_settlements.hand_id` 為 `TEXT PRIMARY KEY` 無長度上限，65 字元對 SQLite / rqlite 儲存與索引開銷可忽略，且 UUIDv7 具備時間局部性反而改善寫入效能。
