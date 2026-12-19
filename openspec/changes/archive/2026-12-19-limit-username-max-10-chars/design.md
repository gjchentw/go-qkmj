# Design: 限制帳號名稱長度上限為 10 字元

## 1. 統一驗證邊界（`internal/store`）

- 於 `internal/store/types.go` 定義 `MaxUsernameLen = 10` 並將 `usernameRegex` 更新為 `^[0-9A-Za-z]{1,10}$`。
- `ValidateUsername` 與 `ValidateRegistrationUsername` 皆採用此規則，確保登入、註冊、`/find`、`/stat` 與 `qkmj mjrec` 行為一致。
- 錯誤訊息回傳 `username %q must match ^[0-9A-Za-z]{1,10}$: %w`（包裹 `ErrInvalidUsername`）。

## 2. TUI 輸入與錯誤訊息對齊（`internal/tui`）

- `internal/tui/input.go`：`insertPromptText` 針對非密碼、非確認題（即 `PhaseWaitName`）將 `maxRunes` 由 `20` 改為 `10`（可透過 `store.MaxUsernameLen` 或獨立常數，需注意 `internal/tui` 禁止匯入 `internal/store` 單向分層邊界！因此 `internal/tui` 應定義本地常數 `maxUsernameInputRunes = 10` 或透過 `lobby` 匯出，維持 `arch_test.go` 單向分層）。
- `internal/tui/model.go`：`formatAuthError` 回傳 `"帳號名稱格式不合法（限 1–10 位英數字）"`。
- 顯示對齊驗證：`render_table.go`（欄 64，寬度 10）與 `render_cycle_stats.go`（欄 13，寬度 10）已配置 10 欄寬度，無需更動版面即可完整顯示最長 10 字元帳號。

## 3. 既有測試資料調整

- 盤點既有測試中超過 10 字元的假帳號（例如 `internal/store/admin_test.go` 的 `"BannedPlayer"` 12 字元），改為 10 字元以內名稱（如 `"BannedUser"`），並於 `types_test.go` 測試 10 字元邊界（合法）與 11 字元邊界（`ErrInvalidUsername`）。
