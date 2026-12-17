# Spec Delta

## ADDED Requirements

### Requirement: 指標核心套件分層邊界
`internal/metrics` SHALL 作為純葉節點套件註冊於 `cmd/qkmj/arch_test.go`，禁止匯入任何其他 `internal/*` 套件或 Gin／Wish／Bubble Tea 等傳輸與 UI 框架。`internal/store`、`internal/table`、`internal/lobby`、`internal/adapter/ssh` 與 `internal/adapter/web` 僅可透過介面或可選依賴匯入 `internal/metrics`。

#### Scenario: 架構邊界測試驗證 internal/metrics 零逆向依賴
- **WHEN** 執行 `go test ./cmd/qkmj -run TestArchitecture`
- **THEN** 驗證 `internal/metrics` 未匯入任何其他 `internal/*` 與禁止框架，且所有核心套件仍遵守單向分層規則
