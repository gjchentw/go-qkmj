# Design

## Context

`go-qkmj` 目前已完成 `internal/rules`、`internal/store`、`internal/table`、`internal/bot` 與 `cmd/qkmj`，具備純 Go 無 CGO 的 [Dockerfile](file:///home/antigravity/gjchentw/go-qkmj/Dockerfile)、支援單節點與 3 節點 HA 的 [compose.yaml](file:///home/antigravity/gjchentw/go-qkmj/compose.yaml)，以及統一品質目標的 [Makefile](file:///home/antigravity/gjchentw/go-qkmj/Makefile)（含 `COVERAGE_MIN ?= 90.0`）。變更動機與需求範圍見 [proposal.md](proposal.md) 與 [specs/adapter/ci-cd/spec.md](specs/adapter/ci-cd/spec.md)。

## Goals / Non-Goals

**Goals:**
- 以 `ci.yml` 作為單一品質真理來源（Single Source of Truth），同時服務 PR 守門與 `release.yml` 前置閘門，避免重複維護檢查步驟。
- 透過 Buildx 原生 Go 交叉編譯加速多架構（`linux/amd64`、`linux/arm64`）映像建置，避免 QEMU 模擬帶來的慢速與不穩定性。
- 維持零額外 Go 相依與零外部密鑰需求（完全使用內建 `GITHUB_TOKEN` 與 OIDC `id-token` 完成 GHCR 推送、GitHub Release 與 Build Provenance Attestation）。
- 讓 `cmd/qkmj` 的版本資訊可在 CLI（`--version`）、結構化日誌與 `/healthz` 一致呈現，且可由單元測試覆蓋以維持 `>= 90.0%` 覆蓋率。

**Non-Goals:**
- 不實作自動部署至外部雲端／VPS／Kubernetes 叢集（保留給未來部署環境定案後另案擴充）。
- 不導入 GoReleaser 等外部發佈編排工具，維持標準 `go build` 與精簡可讀之 YAML。
- 本次不新增跨套件架構依賴邊界測試（留待 `lobby/*` 與 `tui/*` 實作階段加入）。

## Decisions

### Decision 1: `ci.yml` 支援 `workflow_call`，作為 `release.yml` 的前置品質閘門
- **選擇**：在 `.github/workflows/ci.yml` 宣告 `on: [push(main), pull_request(main), workflow_call]`；`.github/workflows/release.yml` 第一個 job 以 `uses: ./.github/workflows/ci.yml` 執行完整品質檢查，通過後才進入 `build-binaries` 與 `docker-publish`。
- **理由**：推送 `v*` tag 時若不經過 CI 驗證，可能將未經測試或覆蓋率不足的 commit 發佈出去；透過 `workflow_call` 複用 `ci.yml` 可確保 PR、main 與 Release 採用完全一致的驗證邏輯，消除雙份 YAML 漂移。
- **替代方案**：在 `release.yml` 直接執行建置並假設維護者只會在綠燈 commit 上打 tag，或在 `release.yml` 複製貼上 `ci.yml` 步驟。前者有誤發風險，後者增加維護負擔，故不採用。

### Decision 2: `Dockerfile` 改採 `FROM --platform=$BUILDPLATFORM` 原生 Go 交叉編譯
- **選擇**：將 [Dockerfile](file:///home/antigravity/gjchentw/go-qkmj/Dockerfile) 的 builder 階段改為 `FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder`，並透過 BuildKit 自動注入的 `ARG TARGETOS TARGETARCH` 執行 `CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build ...`，再複製到對應目標架構的 `gcr.io/distroless/static-debian12:nonroot`。
- **理由**：`go-qkmj` 全專案為純 Go（`modernc.org/sqlite` 無 CGO），在 `amd64` runner 上直接交叉編譯 `arm64` 僅需數秒；相較於 QEMU user-mode 模擬編譯 Go 動輒數分鐘且偶發 OOM/逾時，原生交叉編譯更快速且穩定。
- **替代方案**：在 GitHub Actions 中使用 `docker/setup-qemu-action` 跑模擬建置，或開啟付費 `ubuntu-24.04-arm` runner。成本與延遲較高，故不採用。

### Decision 3: 原生 `go build` 矩陣打包三平台執行檔＋統一 `SHA256SUMS`
- **選擇**：`release.yml` 在 `v*` 標籤觸發時，於單一或矩陣 job 以標準 `go build`（`CGO_ENABLED=0`、`-trimpath`、`-ldflags="-s -w -X main.version=... -X main.commit=... -X main.buildDate=..."`）建置 `linux/amd64`、`linux/arm64`、`darwin/arm64`，打包為 `qkmj-<tag>-<os>-<arch>.tar.gz`（內含 `qkmj` 執行檔與 `LICENSE`），產生 `SHA256SUMS`，再透過 `actions/attest-build-provenance` 簽發來源認證並以 `softprops/action-gh-release` 建立 Release。
- **理由**：僅 3 個純 Go 平台、零 CGO，以 20 餘行 shell 即可清晰掌控檔名、權限與校驗和，無須維護 `.goreleaser.yml` 或追蹤第三方發佈工具版本變動。
- **替代方案**：引入 GoReleaser。對單一純 Go binary 專案過度設計，故不採用。

### Decision 4: `cmd/qkmj` 以可測試的 `io.Writer` 與套件變數支援 `--version`
- **選擇**：在 [cmd/qkmj/main.go](file:///home/antigravity/gjchentw/go-qkmj/cmd/qkmj/main.go) 新增 `var (version = "dev"; commit = "none"; buildDate = "unknown")` 與 `formatVersion()`，於 `parseConfig` 新增 `--version` 布林旗標；重構內部啟動入口接收輸出 `io.Writer`（正式 `mainExit` 傳入 `os.Stdout`，測試傳入 `&bytes.Buffer{}`），當 `--version` 為真時直接寫出版本字串並回傳 `nil`，完全不開啟資料庫或 HTTP listener。同時在 `/healthz` JSON 與啟動日誌加入 `"version": version`。
- **理由**：維持函式純度與依賴注入風格，不需靠外部子行程即可在單元測試完整驗證 `--version` 與 `/healthz` 版本欄位，兼顧 `90%+` 覆蓋率門檻。
- **替代方案**：在 `main()` 直接 `fmt.Println` 並 `os.Exit(0)`。難以被單元測試覆蓋且破壞現有 `run()`/`runWithReady()` 測試架構，故不採用。

### Decision 5: 最小權限、Build Provenance Attestation 與 Dependabot
- **選擇**：
  - `ci.yml` 頂層固定 `permissions: { contents: read }`。
  - `release.yml` 頂層固定 `permissions: {}`，僅在 `release-binaries` 授予 `contents: write`、`id-token: write`、`attestations: write`，在 `docker-publish` 授予 `contents: read`、`packages: write`、`id-token: write`、`attestations: write`。
  - 使用 `actions/attest-build-provenance@v2`（或最新主版本）分別對 `dist/*.tar.gz` + `dist/SHA256SUMS` 與 GHCR `subject-digest` 產生 SLSA Build Provenance Attestation。
  - 新增 `.github/dependabot.yml`，每週針對 `github-actions`、`gomod`、`docker` 檢查更新（`open-pull-requests-limit: 5`）。
- **理由**：遵循 GitHub Actions 安全最佳實踐，完全無需額外 PAT，同時讓下游維運者得以驗證每一份二進位與容器映像確由本 repo 官方 CI 建置。

## Risks / Trade-offs

- **[Risk] `main` push 同時觸發 `ci.yml` 與 `release.yml`（而 `release.yml` 內又呼叫 `ci.yml`），導致 `main` 每次合併跑兩次 CI**
  → **Mitigation**：`ci.yml` 的 `push` 觸發改為僅監聽 PR（或保持 `pull_request` 在 `ci.yml`，而 `main` push 統一由 `release.yml` 呼叫 `ci.yml` 執行驗證再推 `edge` 映像），確保每次 `main` 合併只跑一次 CI 且不浪費 runner 時間！若仍希望 `ci.yml` 獨立顯示在 PR 狀態檢查，PR 由 `ci.yml` 觸發、`main` push 與 `v*` tag 由 `release.yml` 呼叫 `ci.yml` 作為 `verify` job。
- **[Risk] Go 版本在 `go.mod`、`Dockerfile` 與 workflows 之間發生漂移**
  → **Mitigation**：所有 GitHub Actions 的 `actions/setup-go` 一律設定 `go-version-file: go.mod`（不寫死 Go 版本字串），讓 `go.mod` 成為 CI Go 版本的單一來源；`Dockerfile` 基礎映像由 Dependabot `docker` 生態系追蹤更新。
- **[Risk] `golangci-lint` 版本與 `.golangci.yml` v2 格式不相容**
  → **Mitigation**：在 `ci.yml` 使用官方 `golangci/golangci-lint-action` 並明確鎖定 v2 版本（例如 `version: v2.1` 或與本機 `.golangci.yml` v2 相容之最新 v2.x），並先執行 `golangci-lint config verify`（已內建於 `make lint`）。
- **[Risk] GHCR 映像於首次推送前若倉庫套件權限未開啟，可能導致推送失敗**
  → **Mitigation**：於 workflow 顯式宣告 `packages: write`，並確認 GitHub repo 預設 `GITHUB_TOKEN` 具備寫入自身 GHCR package 權限（首次 `main` push 即自動建立 `ghcr.io/gjchentw/go-qkmj`）。

## Migration Plan

1. 透過 TDD 實作 `cmd/qkmj` 版本資訊注入（`--version`、啟動日誌、`/healthz`）與 `Dockerfile` 多架構原生交叉編譯支援。
2. 新增 `.github/workflows/ci.yml`、`.github/workflows/release.yml` 與 `.github/dependabot.yml`，於本機驗證 `GOWORK=off make check`、`GOWORK=off make coverage-check`、`docker compose config --quiet` 與 YAML 語法／schema 檢查。
3. 推送後於 GitHub Actions 觀察首輪 `main` push（確認 `verify` 綠燈與 `ghcr.io/gjchentw/go-qkmj:edge` 推送及 Attestation 成功），後續即可透過推送 `v0.x.y` tag 驗證完整 Release 流程。
