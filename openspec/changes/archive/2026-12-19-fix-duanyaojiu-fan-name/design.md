# Design: 修正台型顯示名稱「斷么九」用字

## 1. 顯示名稱修正（`internal/rules/scoring.go`）

將 `scoreAllSimples`（`FanAllSimples`）回傳的 `Fan.Name` 由 `"斷麼九"` 改為 `"斷么九"`（維持 `ID: FanAllSimples` 與 `Points: 1` 不變）。

## 2. 測試與規格對齊

- `internal/rules/scoring_samples_test.go`：`A05_斷么九` 明確斷言 `Fan.Name == "斷么九"`（而非僅檢查 `FanID`）。
- 同步更新 `openspec/specs/rules/scoring/spec.md` 的「順子類台型」表格與 Purpose 用字。
