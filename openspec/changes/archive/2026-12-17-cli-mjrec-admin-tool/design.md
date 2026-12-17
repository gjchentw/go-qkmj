# Design: 致敬原版 `mjrec` 之 CLI 帳號管理工具（`cli-mjrec-admin-tool`）

## Context

`cmd/qkmj` 目前於 `runWithHooks` 直接呼叫 `parseConfig(args, lookupEnv)` 啟動伺服器或 `--local-tui`。原版 QKMJ 提供獨立工具 `mjrec` 操作帳號檔 `qkmj.rec`；在 `go-qkmj` 單一靜態執行檔架構下，以子命令 `qkmj mjrec <subcmd>` 內建於同一支執行檔最符合現代容器（`docker exec go-qkmj /qkmj mjrec ...`）與 `rqlite` 遠端維運需求，且能直接共用 `internal/store` 的 SQLite／`rqlite` 連線與驗證邏輯。

## Goals / Non-Goals

- **Goals**：
  - 在 `internal/store` 實作純語意、全原子批次（`ExecBatch`）且 100% 參數化查詢的管理操作，同時支援 SQLite 與 `rqlite`。
  - 在 `cmd/qkmj/mjrec.go` 實作清晰易用、支援 `--store-driver`／`--store-dsn`／`--rqlite-consistency`（與對應 `QKMJ_*` 環境變數）之 `qkmj mjrec` 子命令家族，且不更動既有 `qkmj` 伺服器旗標解析行為。
  - 所有破壞性操作具明確護欄：`delete` 強制 `--yes`；禁止對內建機器人帳號（`QKMJ0`–`QKMJ9`）執行修改或刪除；`resetpw` 隨機密碼採 `crypto/rand`。
- **Non-Goals**：
  - 不實作原版 `mjrec.c` 的二進位索引重建（`qkmj.inx`）或修改自增主鍵 ID（現代關聯式資料庫由主鍵與索引自動維護）。
  - 不於此提案中新增線上遊戲內 `/resetpasswd` 或 `/setmoney`（保持單一焦點於 CLI `mjrec`；後續若有需要可複用同組 `store` 方法另案擴充）。

## Decisions

### 1. `internal/store/admin.go`：語意原子操作與稽核軌跡

1. **新增 `ModAction` 列舉常數**（於 `internal/store/types.go`）：
   - `ModActionResetPassword`（`"reset_password"`）
   - `ModActionSetBalance`（`"set_balance"`）
   - `ModActionSetExp`（`"set_exp"`）
   - 同步更新 `ModAction.Valid()` 與 `ModAction.String()`。
2. **新增 `AccountFilter` 結構**：
   ```go
   type AccountFilter struct {
       MinBalance  *int64
       MaxBalance  *int64
       MinGames    *int64
       OnlyBanned  bool
       IncludeBots bool
       Limit       int // <= 0 預設 100，最大 1000
   }
   ```
   - `ListAccounts(ctx, filter)` 動態組裝僅含固定欄位條件與 `?` 佔位符之 `WHERE` 子句（絕不拼接使用者字串），依 `id ASC` 排序，並批次載入各帳號角色（避免與機器人過濾混淆：`IncludeBots == false` 時透過 `NOT EXISTS (SELECT 1 FROM account_roles ar WHERE ar.account_id = accounts.id AND ar.role_name = ?)` 過濾 `bot` 角色）。
3. **CLI 站長操作之稽核紀錄模型**：
   - 沿用 `BootstrapAdmin` 既有慣例：`actor_account_id = target.ID, target_account_id = target.ID`，並於 `reason` 加上 `"mjrec:"` 前綴（例如 `"mjrec:resetpw"`、`"mjrec:setmoney 20000->50000 <reason>"`、`"mjrec:setexp 0->12000 <reason>"`）。
   - 所有修改方法（`AdminResetPassword`、`AdminSetBalance`、`AdminSetExp`、`AdminAssignRole`、`AdminRevokeRole`、`AdminBanAccount`、`AdminUnbanAccount`）先載入目標帳號並驗證 `!target.account.IsBot()`，再以單一 `s.exec.ExecBatch` 完成更新與寫入 `moderation_logs`。
4. **`AdminDeleteAccount(ctx, username)` 雙後端外鍵安全**：
   - `moderation_logs` 對 `accounts(id)` 具外鍵參照但無 `ON DELETE CASCADE`。
   - 以單一原子 `ExecBatch` 依序執行：
     1. `DELETE FROM moderation_logs WHERE actor_account_id = ? OR target_account_id = ?`
     2. `DELETE FROM user_blocks WHERE account_id = ? OR blocked_account_id = ?`
     3. `DELETE FROM user_preferences WHERE account_id = ?`
     4. `DELETE FROM account_roles WHERE account_id = ?`
     5. `DELETE FROM accounts WHERE id = ?`
   - 確保不論在 SQLite（開啟 `PRAGMA foreign_keys=ON`）或 `rqlite` 皆能一次原子刪除且不留孤兒資料。
5. **全域稽核日誌查詢**：
   - `ListModerationLogs(ctx, targetUsername, limit)` 若 `targetUsername == ""` 時改為查詢全站最近 `limit` 筆稽核紀錄（原本空字串會直接回傳無效名稱錯誤；維持非空時精確查詢目標帳號，空字串則查全站最新紀錄，讓 `qkmj mjrec logs` 與 `qkmj mjrec logs alice` 皆能自然運作）。

### 2. `cmd/qkmj/mjrec.go`：CLI 分派與旗標設計

- 於 `cmd/qkmj/main.go` 的 `runWithHooks` 最前端檢查 `len(args) > 0 && args[0] == "mjrec"`：
  - 若符合，直接交由 `runMJRec(ctx, args[1:], lookupEnv, stdout, logger)` 執行並返回，完全不碰伺服器閘道、`Lobby` 或 `BotFactory`。
- **共享 Store 旗標**：每個 `mjrec` 子指令之 `flag.FlagSet` 皆註冊 `--store-driver`（預設 `QKMJ_STORE_DRIVER` 或 `sqlite`）、`--store-dsn`（預設 `QKMJ_STORE_DSN` 或 `qkmj.db`）、`--rqlite-consistency`（預設 `QKMJ_RQLITE_CONSISTENCY` 或 `weak`），同時支援寫在 `mjrec` 之後或子指令之後（例如 `qkmj mjrec --store-dsn /data/qkmj.db resetpw alice` 與 `qkmj mjrec resetpw --store-dsn /data/qkmj.db alice` 皆合法！）。
- **位置參數與旗標混排友善處理**：Go 標準 `flag.FlagSet` 遇到第一個位置參數就會停止解析後續旗標（如 `qkmj mjrec delete alice --yes` 會把 `--yes` 當成位置參數）。實作一個輕量 `reorderFlags(args, boolFlags)` 或在文件／解析上支援將旗標移至位置參數之前，確保 `qkmj mjrec resetpw alice --password newpass123` 與 `qkmj mjrec delete alice --yes` 符合直覺 CLI 習慣！
- **隨機臨時密碼產生器**：使用 `crypto/rand` 自無混淆字元集（排除 `0/O/1/l/I`）產生 12 字元密碼，確保通過 `store.ValidatePassword` 並僅輸出於 stdout 一次（絕不寫入日誌或 `moderation_logs`）。

## Risks / Trade-offs

- **風險 1：在線玩家被 CLI `setmoney`／`ban`／`delete` 修改時的記憶體快取同步**
  - *緩解*：與原版 `mjrec` 相同，`qkmj mjrec` 屬直接操作持久化 Store 的維運工具；`docs/deployment.md` 明確提醒：若目標玩家正在線上，建議先以線上 `/kill` 踢下線或搭配短暫維護視窗操作，避免結算時覆寫剛調整的籌碼；`resetpw`、`ban`（下次登入即擋）與 `list`/`show`/`logs` 則可隨時安全執行。
- **風險 2：`ListModerationLogs` 放寬空字串查詢是否影響既有測試**
  - *緩解*：實作前先檢視 `internal/store/governance_test.go` 確認是否有測試斷言 `ListModerationLogs(ctx, "", 10)` 必回錯誤；若有則另提供 `ListRecentModerationLogs(ctx, limit)` 以維持 100% 既有 API 契約相容！
