# Proposal

## Why

`go-qkmj` 已完成核心規則（`internal/rules`）、雙後端持久化（`internal/store`）、單一擁有者牌桌（`internal/table`）、Google AI 機器人（`internal/bot`）以及靜態編譯的 [Dockerfile](file:///home/antigravity/gjchentw/go-qkmj/Dockerfile) 與 [compose.yaml](file:///home/antigravity/gjchentw/go-qkmj/compose.yaml)，並將覆蓋率門檻拉高至 `90.0%`。然而專案目前尚未建立 GitHub Actions 自動化 CI/CD 管線，所有品質檢核、弱點掃描、容器建置驗證與跨平台版本發佈皆依賴本機手動執行，缺乏一致的 PR 守門機制與可驗證的供應鏈交付產物。

## What Changes

- 新增 GitHub Actions CI 工作流程（`.github/workflows/ci.yml`），於每次 `pull_request` 與 `push` 至 `main` 時以 `GOWORK=off` 獨立模式執行完整品質閘門：格式檢查（`fmt-check`）、`go vet`、`golangci-lint` v2、`go test -race` 與 `>= 90.0%` 覆蓋率門檻（`make coverage-check`）、`govulncheck` 弱點掃描、`CGO_ENABLED=0` 靜態建置、`Dockerfile` 建置乾跑驗證與 `compose.yaml` 設定語法驗證。
- 新增 GitHub Actions CD 發佈工作流程（`.github/workflows/release.yml`），採雙軌觸發與最小權限設計：
  - `v*` 標籤觸發：以原生 `go build`（`CGO_ENABLED=0`）建置 `linux/amd64`、`linux/arm64`、`darwin/arm64` 靜態執行檔並打包為 `.tar.gz` 與 `SHA256SUMS`，建立 GitHub Release（自動判別預發佈標籤如 `-rc` / `-beta` / `-alpha`），並推送多架構（`linux/amd64`、`linux/arm64`）容器映像至 GHCR（`ghcr.io/gjchentw/go-qkmj`），標記語意化版本與正式版 `latest`。
  - `main` 分支 push 觸發：僅於 CI 邏輯通過或直接建置推送 `edge` 與 `sha-<short>` 多架構映像至 GHCR（不建立 GitHub Release），並支援 `workflow_dispatch` 手動觸發預覽建置與推送。
  - 為發佈之二進位壓縮檔與 GHCR 容器映像產生 GitHub Artifact Build Provenance Attestation（`actions/attest-build-provenance`）。
- 擴充 `cmd/qkmj` 建置中繼資料注入（`-ldflags` 注入 `version`、`commit`、`buildDate`），新增 `--version` 旗標輸出版本資訊並於啟動日誌與 `/healthz` 回應納入 `version` 欄位；同步更新 `Dockerfile` 支援對應建置參數（`ARG VERSION`、`COMMIT`、`BUILD_DATE`）與 OCI Image Labels。
- 新增 `.github/dependabot.yml`，每週自動檢查並開立 `github-actions`、`gomod` 與 `docker` 相依套件更新 PR。

## Capabilities

### New Capabilities
- `adapter/ci-cd`: 定義 `go-qkmj` 的 GitHub Actions CI 品質閘門、雙軌 CD 交付（跨平台 GitHub Release 靜態執行檔與多架構 GHCR 容器映像）、建置版本資訊注入（`--version`／`/healthz`）、最小權限與 Build Provenance 供應鏈認證，以及 Dependabot 自動更新規範。

### Modified Capabilities
<!-- 無既有主規格需求異動 -->

## Impact

- **新增檔案**：
  - `.github/workflows/ci.yml`
  - `.github/workflows/release.yml`
  - `.github/dependabot.yml`
- **調整檔案**：
  - `cmd/qkmj/main.go` 與 `cmd/qkmj/main_test.go`（新增編譯期版本變數、`--version` 旗標與 `/healthz` `version` 欄位，維持 `>= 90%` 覆蓋率）
  - `Dockerfile`（新增 `ARG VERSION`、`COMMIT`、`BUILD_DATE`、`-ldflags` 注入與標準 OCI labels，以及支援多架構 `TARGETOS`/`TARGETARCH`）
- **外部依賴與 `go.mod`**：不新增任何 Go module 相依套件；工作流程使用 GitHub 官方與社群標準 Actions，且預設採用最小權限 token（無須額外手動設定外部密鑰）。
