# Proposal

## Why

GitHub Actions Release/CI 執行紀錄 `#48737206045`（對應 commit `c844f36`）中，所有格式檢查、`go vet`、`golangci-lint`、競態單元測試與覆蓋率檢查（`90.9% >= 90.0%`）皆已通過，唯一失敗原因為 `govulncheck` 偵測到 `go.mod` 間接相依 `golang.org/x/net@v0.63.0` 受最新安全漏洞 **`GO-2026-7051`**（*Excessive CPU consumption in IDNA processing in net/http*，已於 `v0.64.0` 修正）影響，導致建置與發佈管線以 `exit status 3` 中止。

此外，`go.mod` 宣告之 Go 版本仍為 `go 1.27.4`（CI 因 `go-version: "1.27.x"` 與 `check-latest: true` 已使用 `go1.27.5`），於本機以 `go1.27.4` 執行 `govulncheck` 亦會觸發標準函式庫已於 `go1.27.5` 修正之弱點（`GO-2026-7037`、`GO-2026-7038`、`GO-2026-7039`、`GO-2026-7049`、`GO-2026-7051`）。本變更進行最小範圍之安全相依升級以修復 CI 並對齊本機安全基線。

## What Changes

- 將 `go.mod` 中受 `GO-2026-7051` 影響之間接相依 `golang.org/x/net` 由 `v0.63.0` 升級至最新修正版 `v0.65.0`（涵蓋 `v0.64.0` 漏洞修復），並執行 `GOWORK=off go mod tidy` 同步更新 `go.sum`。
- 將 `go.mod` 的 `go` 版本指引由 `1.27.4` 升級至 `1.27.5`，與 CI 所用 `go1.27.5` 工具鏈一致並消除本機 `govulncheck` 標準函式庫弱點告警。
- 不變更任何應用程式邏輯、外部介面或規格行為（已於 `.openspec.yaml` 標註 `skip_specs: true`）。

## Capabilities

### New Capabilities

（無；純相依安全性升級，無新增行為能力。）

### Modified Capabilities

（無；既有系統與 CI/CD 規格契約維持不變，已透過 `.openspec.yaml` 之 `skip_specs: true` 跳過 delta spec。）

## Impact

- **受影響檔案**：僅 `go.mod` 與 `go.sum`（不修改任何 `.go` 程式碼或 CI 工作流程）。
- **驗證影響**：需驗證 `GOWORK=off GOTOOLCHAIN=go1.27.5 go run golang.org/x/vuln/cmd/govulncheck@latest ./...` 零漏洞（退出碼 `0`）、`CGO_ENABLED=0 GOWORK=off go build -trimpath -o /dev/null ./cmd/qkmj`、`make check`、`make coverage-check` 與 `GOWORK=off make check`。
