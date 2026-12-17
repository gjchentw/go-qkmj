# Tasks: 致敬原版 `mjrec` 之 CLI 帳號管理工具（`cli-mjrec-admin-tool`）

所有實作任務 MUST 嚴格遵守 `test-driven-development`（RED → GREEN → REFACTOR），且每次驗證執行 `go test -race ./...`。

## 1. `internal/store`：管理員查詢與原子維運操作（TDD）

- [x] 1.1 **RED**：於 `internal/store/admin_test.go` 撰寫失敗測試，涵蓋：
  - `ListAccounts` 依 `MinBalance`、`MaxBalance`、`MinGames`、`OnlyBanned`、`IncludeBots`、`Limit` 篩選並載入正確角色。
  - `AdminResetPassword` 更新 `Argon2id` 雜湊使新密碼可登入、舊密碼失效並寫入 `moderation_logs`；拒絕弱密碼與機器人帳號。
  - `AdminSetBalance`、`AdminSetExp`（含拒絕負經驗值）、`AdminAssignRole`、`AdminRevokeRole`、`AdminBanAccount`、`AdminUnbanAccount` 之正常路徑、稽核紀錄與拒絕機器人帳號。
  - `AdminDeleteAccount` 原子清除帳號與關聯之 `moderation_logs`、`account_roles`、`user_preferences`、`user_blocks`（SQLite 外鍵開啟下成功），並拒絕刪除內建機器人帳號。
  - `ListRecentModerationLogs`（全站近期稽核日誌）。
- [x] 1.2 **GREEN**：於 `internal/store/types.go` 與 `internal/store/admin.go` 實作上述型別與方法，並確保 SQLite 與 `rqlite` 皆採參數化查詢與 `ExecBatch`。執行 `make test-race` 驗證全數綠燈。

## 2. `cmd/qkmj`：`qkmj mjrec` CLI 子指令與部署文件（TDD）

- [x] 2.1 **RED**：於 `cmd/qkmj/mjrec_test.go` 撰寫失敗測試，透過 `run(ctx, args, env, &stdout, logger)` 驗證所有子指令：
  - `mjrec help`／無參數／未知子指令之說明與錯誤處理。
  - `mjrec list`（各篩選旗標與 `--store-dsn` 前置／後置）。
  - `mjrec show <user>`（含 VIP 等級、統計與近期稽核紀錄）。
  - `mjrec resetpw <user>`（自動產生 12 字元隨機密碼並可登入）與 `mjrec resetpw <user> --password <pw>`。
  - `mjrec setmoney <user> <amount>`、`mjrec setexp <user> <exp>`。
  - `mjrec role <add|del> <user> <role>`、`mjrec ban`、`mjrec unban`、`mjrec logs [user]`。
  - `mjrec delete <user>` 未帶 `--yes` 遭拒、帶 `--yes` 成功刪除、刪除機器人遭拒。
- [x] 2.2 **GREEN**：建立 `cmd/qkmj/mjrec.go` 並於 `cmd/qkmj/main.go` 接入 `args[0] == "mjrec"` 分派（含 `crypto/rand` 隨機臨時密碼與位置參數／旗標友善重排）。執行 `make test-race` 驗證全數綠燈。
- [x] 2.3 **文件更新**：於 `docs/deployment.md` 新增「五、離線／遠端帳號管理工具（`qkmj mjrec`）」章節，列出各子指令用法與 Docker／`rqlite` 維運範例。

## 3. 重構與封存前品質閘門（Pre-Archive Gate）

- [x] 3.1 執行 `make check`（`fmt-check`、`vet`、`lint`、`test-coverage`）與 `GOWORK=off make check`，確認覆蓋率達標且零 lint、零 race、零洩漏。
- [x] 3.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical / High 項目。
