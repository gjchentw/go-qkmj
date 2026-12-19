# Tasks: `limit-username-max-10-chars`

- [x] 1. **RED：更新並新增 Store 10 字元邊界測試**
  - 更新 `internal/store/types_test.go`：10 字元合法、11 字元（如 `AbCdEfGhIj1`）回傳 `ErrInvalidUsername`。
  - 檢查並修正 `internal/store/admin_test.go` 等既有測試中超過 10 字元的帳號名稱（如 `BannedPlayer` -> `BannedUser`）。
  - 執行 `go test ./internal/store/...` 確認新邊界測試呈現 RED。
- [x] 2. **GREEN：更新 `internal/store/types.go` 帳號名稱驗證上限**
  - 定義 `MaxUsernameLen = 10`，將 `usernameRegex` 與錯誤訊息改為 `^[0-9A-Za-z]{1,10}$`。
  - 執行 `make test-race` 確認通過。
- [x] 3. **RED：新增 TUI 帳號輸入上限、錯誤提示與 10 字元完整顯示測試**
  - 於 `internal/tui` 測試驗證：`PhaseWaitName` 輸入／貼上超過 10 字元僅保留 10 字元；`ErrInvalidUsername` 顯示「帳號名稱格式不合法（限 1–10 位英數字）」；10 字元帳號在牌桌右側與四圈統計完整顯示。
  - 執行 `go test ./internal/tui/...` 確認測試呈現 RED。
- [x] 4. **GREEN：更新 `internal/tui/input.go` 與 `internal/tui/model.go`**
  - `insertPromptText` 預設 `maxRunes` 改為 `10`（不匯入 `internal/store`，維持分層邊界）。
  - `formatAuthError` 更新為「帳號名稱格式不合法（限 1–10 位英數字）」。
  - 執行 `make test-race` 確認通過。
- [x] 5. **品質閘門驗證**
  - 執行 `make check` 與 `GOWORK=off make check` 確認格式、vet、lint、覆蓋率（`>= 90%`）與架構邊界全數通過。
