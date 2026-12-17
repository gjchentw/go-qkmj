# Proposal: 致敬原版 `mjrec` 之 CLI 帳號管理工具（`cli-mjrec-admin-tool`）

## Why

原版 QKMJ 除了線上 `/broadcast`、`/kill`、`/shutdown` 管理指令外，另提供一支名為 `mjrec` 的獨立帳號管理工具，讓站長能查詢帳號（依金額／局數篩選）、重設忘記的密碼、調整籌碼、刪除帳號。

目前 `go-qkmj` 已完整對齊並以現代 RBAC 強化了所有線上管理指令與管理員特權，但仍缺乏對應 `mjrec` 的維運入口——例如玩家忘記密碼時無法由站長重設、無法快速查詢異常金額／局數帳號或檢視稽核紀錄，也無法在無需登入遊戲的情況下調整角色、封鎖或清理帳號。

為延續原版 QKMJ 歷史脈絡同時維持單一靜態執行檔與 SQLite／`rqlite` 雙後端相容性，本提案於 `cmd/qkmj` 新增 `qkmj mjrec <子指令>` CLI 子命令，致敬原版 `mjrec` 並以現代語意原子操作與稽核日誌實作完整維運能力。

## What Changes

1. **`internal/store` 擴充管理員語意原子操作**（完全相容 SQLite 與 `rqlite` `ExecBatch`，絕不外洩 `*sql.Tx`）：
   - `ListAccounts(ctx, AccountFilter)`：支援 `MinBalance`、`MaxBalance`、`MinGames`、`OnlyBanned`、`IncludeBots` 與 `Limit` 篩選（參數化查詢，嚴禁字串拼接 SQL），並回傳各帳號角色清單。
   - `AdminResetPassword(ctx, username, newPassword)`：驗證密碼強度、拒絕內建機器人帳號、以 `Argon2id` 雜湊更新 `password_hash` 並於同一原子批次寫入 `moderation_logs`（`reset_password`）。
   - `AdminSetBalance(ctx, username, balance, reason)` 與 `AdminSetExp(ctx, username, exp, reason)`：拒絕機器人帳號與負經驗值，更新 `balance`／`exp` 並於同一原子批次記錄前後數值至 `moderation_logs`（`set_balance`／`set_exp`）。
   - `AdminAssignRole`／`AdminRevokeRole`／`AdminBanAccount`／`AdminUnbanAccount`：供 CLI 站長免登入會話直接操作角色與封鎖（含 `moderation_logs` 稽核紀錄），拒絕修改機器人帳號。
   - `AdminDeleteAccount(ctx, username)`：拒絕刪除內建機器人帳號（`QKMJ0`–`QKMJ9`），於同一原子批次清理關聯之 `moderation_logs`、`account_roles`、`user_preferences`、`user_blocks` 與 `accounts`。
2. **`cmd/qkmj` 新增 `qkmj mjrec` CLI 子指令**（共用 `QKMJ_STORE_DRIVER`、`QKMJ_STORE_DSN`、`QKMJ_RQLITE_CONSISTENCY` 與對應旗標，操作完成後乾淨關閉 Store 並結束程序）：
   - `qkmj mjrec list [--min-balance N] [--max-balance N] [--min-games N] [--banned] [--include-bots] [--limit N]`
   - `qkmj mjrec show <user>`（顯示完整帳號資料、VIP 等級、封鎖狀態與近期稽核日誌）
   - `qkmj mjrec resetpw <user> [--password <pw>]`（未指定 `--password` 時以 `crypto/rand` 產生 12 字元隨機臨時密碼並於 stdout 印出一次，避免在容器 `docker exec` 卡住 stdin）
   - `qkmj mjrec setmoney <user> <amount> [--reason <text>]`
   - `qkmj mjrec setexp <user> <exp> [--reason <text>]`
   - `qkmj mjrec role <add|del> <user> <player|moderator|admin> [--reason <text>]`
   - `qkmj mjrec ban <user> [--duration <dur>|perm] [--reason <text>]` 與 `qkmj mjrec unban <user> [--reason <text>]`
   - `qkmj mjrec delete <user> --yes`（強制 `--yes` 防止誤刪）
   - `qkmj mjrec logs [user] [--limit N]`
3. **部署與維運文件**：於 `docs/deployment.md` 補充 `qkmj mjrec` 各子指令用法與 Docker／rqlite 操作範例。

## Capabilities

### New Capabilities

（無新增獨立 capability；既有 `store/account-economy` 與 `adapter/node-runtime` 能力直接擴充。）

### Modified Capabilities

- `store/account-economy`：新增 `管理員帳號清單查詢與原子維運操作` 規格。
- `adapter/node-runtime`：新增 `qkmj mjrec 離線與遠端帳號管理 CLI 子指令` 規格。

## Impact

- **修改與新增檔案**：
  - `internal/store/types.go`、`internal/store/admin.go`、`internal/store/admin_test.go`
  - `cmd/qkmj/main.go`、`cmd/qkmj/mjrec.go`、`cmd/qkmj/mjrec_test.go`
  - `docs/deployment.md`
- **安全性與相容性**：所有 SQL 均為參數化查詢；密碼一律採 `Argon2id`；自動產生之臨時密碼採 `crypto/rand`；完全相容 SQLite 與 `rqlite` 叢集；不影響既有伺服器與 `--local-tui` 啟動路徑。
