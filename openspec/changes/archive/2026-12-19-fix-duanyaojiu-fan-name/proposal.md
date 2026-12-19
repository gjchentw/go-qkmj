# Proposal: 修正台型顯示名稱「斷么九」用字 (`fix-duanyaojiu-fan-name`)

## Why

目前 `internal/rules/scoring.go`（`FanAllSimples`）與 `openspec/specs/rules/scoring/spec.md` 將台型名稱誤寫為「斷麼九」（「麼」），然而台灣麻將正體中文正確寫法應為「**斷么九**」（「么」），與本專案其餘么九相關用語（如「九么九和」「清么九」「混么九」）保持一致。

## What Changes

1. **修正台型顯示名稱（`internal/rules/scoring.go`）**：
   - 將 `FanAllSimples` 的 `Name` 由 `"斷麼九"` 更正為 `"斷么九"`。
2. **更新測試案例（`internal/rules/scoring_samples_test.go` 等）**：
   - 更新 `A05_斷麼九` 測試名稱為 `A05_斷么九`，並驗證 `FanAllSimples` 回傳之 `Fan.Name` 為 `"斷么九"`。
3. **同步規格用字（`openspec/specs/rules/scoring/spec.md`）**：
   - 將「順子類台型」表格與 Purpose 中的「斷麼九」修正為「斷么九」。

## Capabilities

### Modified Capabilities
- `rules/scoring`：將「順子類台型」中的「斷麼九」正名為「斷么九」。

## Impact

- **受影響檔案**：`internal/rules/scoring.go`、`internal/rules/scoring_samples_test.go`、`openspec/specs/rules/scoring/spec.md`（於 archive 時同步）。
- **In-Scope**：僅修正 `FanAllSimples` 顯示名稱為 `"斷么九"` 與對應測試、規格。
- **Out-of-Scope**：不修改 `FanAllSimples` 計台規則條件與台數（仍為 1 台），亦不改動其他台型名稱（如「混全帶麼」等，除非另行提案）。
