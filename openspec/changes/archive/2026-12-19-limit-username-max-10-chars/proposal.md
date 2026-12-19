# Proposal: 限制帳號名稱長度上限為 10 字元 (`limit-username-max-10-chars`)

## Why

目前系統在 `internal/store/types.go` 與 `internal/tui/input.go` 允許帳號名稱（ID）最長達 **20** 個英數字元，但 80×24 牌桌介面中的兩個核心顯示區域寬度上限僅為 **10 欄**：
1. 牌桌右側玩家列表（`internal/tui/render_table.go`：`c.WriteStringClipped(nameRow, 64, 10, s.Username, CellStyle{})`）緊鄰「莊」字標記，僅容納 10 字元。
2. 四圈統計畫面（`internal/tui/render_cycle_stats.go`：`c.WriteStringClipped(row, 13, 10, seatUsername(...), ...)`）的「使用者代號」欄位寬度亦為 10 欄。

超過 10 字元的帳號名稱在牌桌與結算統計畫面都會遭到截斷而顯示不完整。因此需將帳號名稱長度上限統一收斂為 **1–10 位英數字**。

## What Changes

1. **Store 帳號名稱驗證收斂（`internal/store/types.go`）**：
   - 將 `usernameRegex` 由 `^[0-9A-Za-z]{1,20}$` 修改為 `^[0-9A-Za-z]{1,10}$`（可定義 `MaxUsernameLen = 10` 常數），統一套用於 `ValidateUsername`（登入／查詢／管理）與 `ValidateRegistrationUsername`（註冊）。
   - 同步更新 `internal/store/types_test.go`、`internal/store/admin_test.go` 等測試中超過 10 字元的測試帳號名稱（例如 `BannedPlayer` 為 12 字元）。
2. **TUI 登入輸入上限與錯誤提示更新（`internal/tui/input.go`、`internal/tui/model.go`）**：
   - 將 `insertPromptText` 於帳號輸入階段（`PhaseWaitName`）的 `maxRunes` 由 `20` 調整為 `10`。
   - 將 `formatAuthError` 中 `ErrInvalidUsername` 的中文提示由「帳號名稱格式不合法（限 1–20 位英數字）」更新為「帳號名稱格式不合法（限 1–10 位英數字）」。
   - 新增或更新單元測試驗證 10 字元可通過、11 字元遭拒絕，且牌桌右側與四圈統計可完整顯示 10 字元帳號。

## Capabilities

### Modified Capabilities
- `store/account-economy`：更新「帳號名稱驗證與保留字頭」規格，將合法帳號名稱格式由 `^[0-9A-Za-z]{1,20}$` 收斂為 `^[0-9A-Za-z]{1,10}$`。
- `tui/shell-and-inputs`：新增登入帳號輸入上限（10 字元）與格式錯誤提示契約。

## Impact

- **受影響檔案**：`internal/store/types.go`、`internal/store/types_test.go`、`internal/store/admin_test.go`、`internal/tui/input.go`、`internal/tui/model.go`、對應 TUI 單元測試。
- **向下相容性注意**：因統一收斂 `ValidateUsername`，資料庫中若已存在超過 10 字元的舊帳號將無法登入或查詢（目前為早期開發階段，使用者已確認統一套用 1–10 字元限制）。
