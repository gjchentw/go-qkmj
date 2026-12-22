# adapter/ci-cd Specification

## Purpose

定義 `go-qkmj` 的 GitHub Actions CI/CD 管線契約，涵蓋 PR 與主線品質／安全閘門、跨平台靜態執行檔與多架構 GHCR 容器映像之雙軌交付、編譯期版本中繼資料注入、最小權限與供應鏈 Build Provenance 認證，以及 Dependabot 自動維護。

## Requirements

### Requirement: CI 獨立品質與安全閘門
系統 SHALL 提供 `.github/workflows/ci.yml`，於每次 `pull_request`（針對 `main`）與 `workflow_call` 執行。工作流程 MUST 設定 `concurrency` 群組自動取消同 PR 舊執行；於 `GOWORK=off` 獨立模組模式下，先以最新 Node LTS（`lts/*`）執行 `web/frontend` 之 `npm ci && npm run build`，再依序驗證 `make fmt-check`、`make vet`、`make lint`、`make coverage-check`（`-race`、`>= 90.0%`）、`govulncheck ./...` 及 `CGO_ENABLED=0` 靜態編譯。

#### Scenario: PR 提交時完整執行品質與弱點掃描
- **WHEN** 開發者開啟或更新指向 `main` 的 Pull Request
- **THEN** CI 工作流程 SHALL 先以 Node LTS 完成 `web/frontend` 建置，再以 `GOWORK=off` 執行格式檢查、`go vet`、`golangci-lint` v2、含 `-race` 測試且驗證總覆蓋率 `>= 90.0%`、執行 `govulncheck ./...` 與 `CGO_ENABLED=0 go build ./cmd/qkmj`，任一項目失敗即判定該次檢查失敗並阻擋合併

#### Scenario: 同一個 PR 連續推送新提交
- **WHEN** 同一個 Pull Request 在前一次 CI 尚未完成前收到新的 commit
- **THEN** GitHub Actions `concurrency` 機制 SHALL 自動取消同 PR 的過期執行，僅保留最新 commit 的檢查結果

### Requirement: CI 容器映像與 Compose 編排驗證
CI 工作流程 SHALL 在每次 PR 與 `main` 推送時驗證容器化交付設定：在不推送映像至遠端登錄檔的前提下，使用 Docker Buildx 執行三階段 `Dockerfile`（`node:lts-alpine` 建置前端 → `golang` 靜態編譯 → `distroless`）乾跑驗證，並以 `docker compose config --quiet` 驗證預設單節點設定與 `--profile monitoring` 設定檔語法正確（不再驗證已移除的 `--profile ha`）。

#### Scenario: PR 修改 Dockerfile 或 compose.yaml 後觸發驗證
- **WHEN** PR 修改了 `Dockerfile`、`compose.yaml`、前端或 Go 原始碼
- **THEN** CI 工作流程 SHALL 驗證三階段 `Dockerfile` 可由原始碼完成前端打包與 Go 靜態建置且不執行 `push`，同時驗證 `compose.yaml`（預設與 `monitoring` profile）皆通過語法解析

### Requirement: 雙軌 CD 多架構容器映像推送至 GHCR
系統 SHALL 提供 `.github/workflows/release.yml`，先呼叫 `ci.yml` 確認品質閘門通過，再使用 `GITHUB_TOKEN` 推送 `linux/amd64` 與 `linux/arm64` 多架構映像至 `ghcr.io/gjchentw/go-qkmj`（含 OCI labels 與建置版本參數）。正式語意化標籤（`vMAJOR.MINOR.PATCH`）推送版本與 `latest`；預發佈標籤 MUST NOT 覆寫 `latest`；`main` 推送與 `workflow_dispatch` 推送 `edge` 與 `sha-<short>`，且 MUST NOT 建立 Release。

#### Scenario: 推送正式版本標籤至 GitHub
- **WHEN** 維護者推送符合 `v1.2.3` 格式的 Git tag
- **THEN** `release.yml` SHALL 先通過 CI 驗證，再建置並推送 `linux/amd64` 與 `linux/arm64` 多架構映像至 `ghcr.io/gjchentw/go-qkmj`，標記 `v1.2.3`、`1.2`、`sha-<short>` 與 `latest`

#### Scenario: 推送預發佈標籤不覆寫 latest
- **WHEN** 維護者推送帶有預發佈後綴的 Git tag（例如 `v1.2.3-rc.1`）
- **THEN** `release.yml` SHALL 推送 `v1.2.3-rc.1` 與 `sha-<short>` 映像標籤，且不更新 `latest` 標籤

#### Scenario: 合併至 main 分支推送開發主線映像
- **WHEN** 程式碼合併並推送至 `main` 分支
- **THEN** `release.yml` SHALL 在 CI 驗證通過後推送 `edge` 與 `sha-<short>` 多架構映像至 `ghcr.io/gjchentw/go-qkmj`，且不觸發 GitHub Release 建立

### Requirement: 跨平台靜態執行檔建置與 GitHub Release 發佈
當推送符合 `v*` 格式的 Git tag 且前置 CI 驗證通過時，`release.yml` SHALL 先以最新 Node LTS（`lts/*`）建置 `web/frontend`，再使用原生 `go build`（`CGO_ENABLED=0`、`-trimpath` 與 `-ldflags` 注入版本中繼資料）建置 `linux/amd64`、`linux/arm64`、`darwin/arm64` 靜態執行檔，打包為 `qkmj-<tag>-<os>-<arch>.tar.gz` 與 `SHA256SUMS` 並發佈至 GitHub Release（含 `-` 後綴則標記為 `prerelease`）。

#### Scenario: 正式版本標籤產出三平台壓縮檔與 SHA256SUMS
- **WHEN** 維護者推送 `v0.1.0` tag 且 CI 驗證通過
- **THEN** `release.yml` SHALL 產出 `qkmj-v0.1.0-linux-amd64.tar.gz`、`qkmj-v0.1.0-linux-arm64.tar.gz`、`qkmj-v0.1.0-darwin-arm64.tar.gz` 與 `SHA256SUMS`，並附掛於自動建立之 `v0.1.0` GitHub Release（`prerelease: false`）

#### Scenario: 預發佈標籤自動標記為 Pre-release
- **WHEN** 維護者推送 `v0.1.0-rc.1` tag 且 CI 驗證通過
- **THEN** `release.yml` SHALL 建立 `v0.1.0-rc.1` GitHub Release 並標記為 `prerelease: true`，且附掛三平台壓縮檔與 `SHA256SUMS`

### Requirement: 編譯期版本中繼資料注入與查詢介面
`cmd/qkmj` SHALL 宣告可由 `-ldflags -X` 覆寫的套件層級建置資訊變數（`version` 預設 `"dev"`、`commit` 預設 `"none"`、`buildDate` 預設 `"unknown"`），並支援以下行為：
- 執行 `qkmj --version` 時，立即於標準輸出印出包含 `version`、`commit`、`buildDate` 的單行版本資訊並以退出碼 `0` 結束，MUST NOT 初始化資料庫、連線 rqlite 或啟動 HTTP 監聽。
- 伺服器啟動日誌與 `GET /healthz` JSON 回應 SHALL 包含 `version` 欄位。
- `Dockerfile` SHALL 透過 `FROM --platform=$BUILDPLATFORM` 與 `ARG TARGETOS TARGETARCH VERSION COMMIT BUILD_DATE` 進行原生交叉編譯與 `-ldflags` 版本注入，使容器內執行檔回報正確版本。

#### Scenario: 執行 --version 旗標快速回報建置資訊
- **WHEN** 使用者以 `qkmj --version` 啟動程式（無論是否提供資料庫路徑）
- **THEN** 程式 SHALL 輸出 `qkmj <version> (commit=<commit>, built=<buildDate>)` 並立即以退出碼 `0` 結束，且不開啟或建立任何 SQLite/rqlite 連線

#### Scenario: 透過 /healthz 查詢執行中節點版本
- **WHEN** 監控系統向已啟動節點發送 `GET /healthz`
- **THEN** 回應 JSON SHALL 維持既有的 `status`、`node`、`driver`、`ai` 欄位，並新增 `version` 欄位反映編譯期注入之版本字串

### Requirement: 工作流程最小權限與 Build Provenance 供應鏈認證
所有 GitHub Actions 工作流程 MUST 遵循最小權限原則：頂層預設僅宣告 `permissions: {}` 或唯讀權限，僅在實際需要發佈產物或簽發認證的 job 顯式授予 `contents: write`、`packages: write`、`id-token: write` 與 `attestations: write`。`release.yml` MUST 使用 `actions/attest-build-provenance` 為發佈之跨平台壓縮檔／`SHA256SUMS` 以及推送至 GHCR 的容器映像摘要（digest）產生可驗證的 Build Provenance Attestation。

#### Scenario: CI 工作流程維持純唯讀權限
- **WHEN** `ci.yml` 於任意外部 PR 或主線執行
- **THEN** 所有 CI jobs 僅具備 `contents: read` 權限，無法寫入 repository 內容、Release 或 GHCR packages

#### Scenario: Release 產物與 GHCR 映像附帶來源認證
- **WHEN** `release.yml` 完成跨平台壓縮檔建置或 GHCR 映像推送
- **THEN** 工作流程 SHALL 針對所有發佈壓縮檔／`SHA256SUMS` 與 GHCR 推送後之 image digest 簽發 GitHub Build Provenance Attestation，使部署端可透過 `gh attestation verify` 驗證產物來源

### Requirement: Dependabot 自動化相依維護
專案 SHALL 提供 `.github/dependabot.yml`，設定每週自動檢查 `github-actions`、`gomod`、`docker` 與 `/web/frontend` 之 `npm` 四類生態系相依版本更新並自動開立 Pull Request（搭配 `open-pull-requests-limit` 上限避免 PR 氾濫）。

#### Scenario: 定期檢查 Actions、Go 模組與基礎映像更新
- **WHEN** 達到每週排程時間且上游 GitHub Actions、`go.mod` 套件、`Dockerfile` 基礎映像或 `web/frontend` npm 套件有新版本
- **THEN** Dependabot SHALL 依生態系各自開立更新 PR，並自動觸發 `ci.yml` 品質與測試閘門驗證相容性
