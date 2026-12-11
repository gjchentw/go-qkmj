# Tasks

## 1. 安全相依升級（`go.mod`、`go.sum`）

- [x] 1.1 在 `GOWORK=off` 獨立模式下將 `go.mod` 的 `go` 版本更新至 `1.27.5` 並將 `golang.org/x/net` 升級至 `v0.65.0`，執行 `GOWORK=off go mod tidy` 同步 `go.sum`，並檢視 `git diff go.mod` 確認無多餘套件或本地 `replace` 指令。

## 2. 弱點掃描、建置與完整品質閘門驗證

- [x] 2.1 以 `go1.27.5` 執行 `GOWORK=off GOTOOLCHAIN=go1.27.5 go run golang.org/x/vuln/cmd/govulncheck@latest ./...` 確認退出碼 `0`（零已知受影響漏洞，確認 `GO-2026-7051` 與 stdlib 弱點皆已消除），並執行 `CGO_ENABLED=0 GOWORK=off go build -trimpath -o /dev/null ./cmd/qkmj` 驗證靜態編譯。
- [x] 2.2 執行完整品質閘門 `make check`、`make coverage-check` 與 `GOWORK=off make check`，並針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（含相依升級審查）。

## Workflow follow-up

- 驗證通過後歸檔變更 `fix-govulncheck-x-net-upgrade` 並提交推送，確認 GitHub Actions Release/CI 轉綠。
