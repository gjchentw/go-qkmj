# Delta Spec: adapter/node-runtime

## ADDED Requirements

### Requirement: qkmj mjrec 帳號管理 CLI 子指令
`cmd/qkmj` SHALL 支援 `qkmj mjrec <子指令>` CLI 入口（共用 `QKMJ_STORE_DRIVER`、`QKMJ_STORE_DSN`、`QKMJ_RQLITE_CONSISTENCY` 環境變數與對應旗標，且不啟動 SSH／Web／Health 伺服器），提供：`list`、`show <user>`、`resetpw <user> [--password <pw>]`、`setmoney <user> <amount>`、`setexp <user> <exp>`、`role <add|del> <user> <role>`、`ban <user>`、`unban <user>`、`delete <user> --yes` 與 `logs [user]`。`resetpw` 未指定 `--password` 時 MUST 以 `crypto/rand` 產生 12 字元臨時密碼並輸出一次；`delete` 未帶 `--yes` MUST 拒絕執行。

#### Scenario: 透過 qkmj mjrec 完成查詢、重設密碼、調整籌碼經驗與安全刪除
- **WHEN** 維運人員透過 `qkmj mjrec` 依序對指定 SQLite 資料庫執行 `list --min-balance 10000`、`resetpw alice`（不帶 `--password`）、`setmoney alice 88000`、`setexp alice 25000`、`show alice`、`delete alice`（未帶 `--yes`）與 `delete alice --yes`
- **THEN** `list` 輸出符合條件帳號；`resetpw` 產生隨機 12 字元臨時密碼並使其生效；`setmoney` 與 `setexp` 落盤並可於 `show` 見到最新數值與 VIP 等級；未帶 `--yes` 的 `delete` 遭拒且帳號保留，帶 `--yes` 後乾淨刪除帳號並回傳退出碼 0

#### Scenario: qkmj mjrec 支援離線角色與封鎖管理及稽核日誌查詢
- **WHEN** 維運人員執行 `qkmj mjrec role add bob moderator`、`qkmj mjrec ban bob --duration 2h --reason 測試封鎖`、`qkmj mjrec logs bob` 與 `qkmj mjrec unban bob`
- **THEN** 各指令成功更新資料庫並於 `logs` 呈現完整稽核軌跡，且全過程不啟動任何網路監聽埠
