# Delta Spec: store/account-economy

## ADDED Requirements

### Requirement: 管理員帳號清單查詢與原子維運操作
`store.Store` SHALL 提供參數化查詢之 `ListAccounts(ctx, AccountFilter)`（支援 `MinBalance`、`MaxBalance`、`MinGames`、`OnlyBanned`、`IncludeBots`、`Limit`），以及採原子批次 `ExecBatch` 之管理員操作：`AdminResetPassword`（`Argon2id` 重設密碼）、`AdminSetBalance`、`AdminSetExp`（拒絕負值）、`AdminAssignRole`、`AdminRevokeRole`、`AdminBanAccount`、`AdminUnbanAccount` 與 `AdminDeleteAccount`（清理關聯資料後刪除帳號）。除刪除與查詢外皆 MUST 寫入 `moderation_logs`，且所有修改／刪除操作 MUST 拒絕內建機器人帳號（`QKMJ0`–`QKMJ9`）。

#### Scenario: 管理員重設密碼、調整籌碼與經驗值並記錄稽核日誌
- **WHEN** 呼叫端對真人帳號 `Alice` 依序執行 `AdminResetPassword`、`AdminSetBalance(50000)` 與 `AdminSetExp(12000)`
- **THEN** `Alice` 可使用新密碼登入（舊密碼失效），`GetAccount` 回報 `Balance=50000` 與 `Exp=12000`，且 `ListModerationLogs` 依序保留三筆對應之稽核紀錄；對 `QKMJ0` 執行上述操作或傳入負經驗值皆回傳明確錯誤

#### Scenario: 依金額、局數與封鎖狀態篩選帳號並原子刪除指定帳號
- **WHEN** 資料庫存有多名不同籌碼／局數／封鎖狀態之真人帳號與內建機器人，呼叫端以 `AccountFilter` 查詢後對一般帳號執行 `AdminDeleteAccount`，並嘗試刪除 `QKMJ0`
- **THEN** `ListAccounts` 預設排除機器人並精確回傳符合條件之帳號與角色；`AdminDeleteAccount` 成功移除真人帳號及其關聯之 `moderation_logs`、`account_roles`、`user_preferences`、`user_blocks`（後續 `GetAccount` 回傳 `ErrAccountNotFound`）；嘗試刪除 `QKMJ0` 遭拒並保留該機器人帳號
