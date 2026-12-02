# Tasks

## 1. 編譯期版本資訊與容器多架構建置支援

- [x] 1.1 以 TDD（RED -> GREEN -> REFACTOR）在 `cmd/qkmj/main.go` 與 `cmd/qkmj/main_test.go` 新增 `version`／`commit`／`buildDate` 變數、`formatVersion()`、`--version` 旗標（立即輸出至可注入 `io.Writer` 並結束且不初始化資料庫），以及將 `version` 加入啟動日誌與 `/healthz` JSON 回應；驗證 `GOWORK=off go test -race -count=1 ./cmd/qkmj` 通過且 `cmd/qkmj` 覆蓋率維持高水準
- [x] 1.2 更新 `Dockerfile` 改用 `FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder` 搭配 `ARG TARGETOS TARGETARCH VERSION COMMIT BUILD_DATE`，以原生 `CGO_ENABLED=0` 交叉編譯注入 `-ldflags` 版本資訊並加入標準 OCI labels；驗證本機 `CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=v0.0.0-test -X main.commit=abc1234 -X main.buildDate=2026-12-01T00:00:00Z" ./cmd/qkmj` 產出之執行檔執行 `--version` 正確輸出

## 2. GitHub Actions CI 工作流程（品質、安全與容器驗證）

- [x] 2.1 建立 `.github/workflows/ci.yml`（觸發 `pull_request` 至 `main` 與 `workflow_call`，設定 `permissions: { contents: read }` 與 PR `concurrency` 自動取消）；實作 Go 品質與安全 job（`GOWORK=off`、`go-version-file: go.mod`、`make fmt-check`、`make vet`、`golangci-lint` v2、`make coverage-check`、`govulncheck ./...`、`CGO_ENABLED=0 go build ./cmd/qkmj`），並以 YAML 解析器／`actionlint`（若可用）驗證語法正確
- [x] 2.2 在 `.github/workflows/ci.yml` 加入容器與編排檔驗證 job（Docker Buildx 乾跑驗證 `Dockerfile` 不推送，並執行 `docker compose config --quiet` 與 `docker compose --profile ha config --quiet`）；於本機實際執行 `docker compose config --quiet` 與 `docker compose --profile ha config --quiet`（或檢查 compose 語法）與 YAML 驗證

## 3. 雙軌 CD 工作流程與供應鏈認證

- [x] 3.1 建立 `.github/workflows/release.yml`（觸發 `push` 至 `main`、`push` 符合 `v*` 標籤與 `workflow_dispatch`，頂層 `permissions: {}`），前置呼叫 `uses: ./.github/workflows/ci.yml` 作為 `verify` 閘門，並實作多架構（`linux/amd64`、`linux/arm64`）GHCR 映像建置與推送 job（`packages: write`、`id-token: write`、`attestations: write`、`docker/metadata-action` 區分正式 tag `latest`、預發佈 tag 不覆寫 `latest`、以及 `main`/`workflow_dispatch` 推送 `edge` + `sha-<short>`，最後呼叫 `actions/attest-build-provenance` 認證推送之 digest）；驗證 YAML 結構與權限最小化
- [x] 3.2 在 `.github/workflows/release.yml` 實作僅於 `v*` 標籤執行的跨平台靜態執行檔與 GitHub Release job（`contents: write`、`id-token: write`、`attestations: write`）：建置 `linux/amd64`、`linux/arm64`、`darwin/arm64` 靜態執行檔、打包 `.tar.gz`（含 `qkmj` 與 `LICENSE`）、產生 `SHA256SUMS`、為壓縮檔與 `SHA256SUMS` 產生 `actions/attest-build-provenance`、最後以 `softprops/action-gh-release` 建立 Release（依標籤含 `-` 自動設定 `prerelease`）；於本機以三平台 `GOOS`/`GOARCH` 試編譯並驗證 `.tar.gz` 與 `sha256sum -c SHA256SUMS` 通過

## 4. Dependabot 與整合驗證

- [x] 4.1 建立 `.github/dependabot.yml`，設定每週檢查 `github-actions`、`gomod` 與 `docker` 更新並配置 `open-pull-requests-limit`；驗證 YAML 語法與欄位正確
- [x] 4.2 執行完整整合品質閘門：`make check`、`make coverage-check`（`>= 90.0%`）、`GOWORK=off make check`、`GOWORK=off make coverage-check` 與 `govulncheck ./...`（若環境已安裝），並針對完整 `git diff` 完成 5-axes 程式碼審查且解決所有 Critical/High 問題

## Workflow follow-up

- 完成實作與審查後，將變更封存並同步至 `openspec/specs/adapter/ci-cd/spec.md`。
- 推送至 `origin/main` 後檢視 GitHub Actions 首輪 `verify`、`ghcr.io/gjchentw/go-qkmj:edge` 與 Build Provenance Attestation 執行結果。
