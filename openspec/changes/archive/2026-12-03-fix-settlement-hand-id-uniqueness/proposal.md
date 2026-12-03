# Proposal

## Why

在持久化儲存環境（如 Docker Compose 掛載 `rqlite1-data` 並固定 `QKMJ_NODE_NAME=qkmj-node-1`，或本機固定 SQLite 檔搭配 `--node-name`）中，服務重啟後 `Lobby.nextTableSeq` 與 `Table.handSeq` 皆會從頭起算，導致重啟後的新牌局產生與歷史紀錄完全相同的 `hand_id`（例如 `qkmj-node-1-tbl-2-1`），寫入 `hand_settlements` 時撞上主鍵唯一約束而回傳 `ErrDuplicateSettlement`，使正常打完的牌局被當成結算失敗而中止。此外，目前結算失敗路徑缺乏伺服器端結構化日誌，且 TUI 直接向玩家顯示底層 Go 錯誤鏈且未清除殘留的動作列與計時器狀態。

## What Changes

- **每局全域唯一 `HandID`（Go 1.27 標準庫 `uuid.NewV7()`）與可注入選項**（`internal/table`）：
  - `Table` 於每局開始（`startMatchLocked` 與 `MatchProgressedEvent`）生成並快取該局專屬之全域唯一 `handID`（預設格式 `<tableID>-<handSeq>-<uuidv7>`），同一局內維持不變以保留 `SettleHand` 重試冪等性，跨重啟、跨節點與獨立呼叫 `NewTable` 皆絕不撞車。
  - 新增 `WithHandIDGenerator(fn func(tableID string, handSeq uint64) string) Option` 與 `WithLogger(logger *slog.Logger) Option`（建構期拒絕 `nil` 並回傳 `ErrInvalidConfig`），兼顧測試確定性與結構化日誌注入。
- **跨重啟唯一 `TableID` 啟動世代**（`internal/lobby`）：
  - `Lobby` 建構時以 `crypto/rand.Text()` 產生 8 字元小寫加密隨機 `bootID`，組出 `<nodeName>-<bootID>-tbl-<seq>` 作為 `TableID`，避免重啟後新舊牌桌在日誌與稽核紀錄中共用相同 `TableID`。
- **結算失敗單一處理點日誌與 TUI 友善錯誤及狀態清理**（`internal/table`、`internal/tui`）：
  - `Table.handleSettlementFailure` 於伺服器端以 `t.logger.ErrorContext` 記錄低基數訊息與結構化屬性（`table_id`、`hand_id`、`node_name`、`error`）；同步將 `maybeRecordAbandon` 改用注入之 `t.logger`。
  - `tui.Model` 收到 `table.SettlementFailedEvent` 時，改顯示不暴露底層錯誤鏈之正體中文友善訊息（「結算寫入失敗，本場已安全中止，請稍後再試」），並清除覆蓋層、動作提示列（含 `TAB` 記憶模式）、停止計時器且同步將 `tableSummary.State` 重設為 `table.StateOpen`（不搶走 `ModeTalk`/`ModePrompt` 焦點，也不重複記 log）。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，本次屬於既有三項規格之可靠性與錯誤處理補強 -->

### Modified Capabilities
- `table/table-actor`: 明定每局 `HandID` 須跨重啟與跨節點全域唯一（預設採用時間有序加密隨機 UUID 且同局內穩定保留冪等性），並於結算失敗時記錄伺服器結構化錯誤日誌。
- `lobby/lobby-actor`: 明定 `Lobby` 為每張牌桌配置的 `TableID` 須具備進程啟動世代唯一性，防止節點重啟後重用既有 `TableID`。
- `tui/shell-and-inputs`: 明定收到 `SettlementFailedEvent` 時須顯示不含內部技術錯誤細節的友善中文提示，並比照牌局中止清除覆蓋層、宣告提示與計時器狀態。

## Impact

- 受影響套件與檔案：
  - `internal/table/types.go`、`internal/table/actor.go`、`internal/table/settlement.go`、`internal/table/types_test.go`、`internal/table/settlement_test.go`
  - `internal/lobby/actor.go`、`internal/lobby/table_commands.go`、`internal/lobby/table_commands_test.go`
  - `internal/tui/model.go`、`internal/tui/model_edge_cases_test.go`
- 零外部相依新增（完全使用 Go 1.27 標準庫 `uuid` 與 `crypto/rand`），嚴守所有單向分層邊界與 `internal/store` 冪等契約。
