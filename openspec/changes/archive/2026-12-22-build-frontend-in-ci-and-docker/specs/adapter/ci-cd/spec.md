## MODIFIED Requirements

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

### Requirement: 跨平台靜態執行檔建置與 GitHub Release 發佈
當推送符合 `v*` 格式的 Git tag 且前置 CI 驗證通過時，`release.yml` SHALL 先以最新 Node LTS（`lts/*`）建置 `web/frontend`，再使用原生 `go build`（`CGO_ENABLED=0`、`-trimpath` 與 `-ldflags` 注入版本中繼資料）建置 `linux/amd64`、`linux/arm64`、`darwin/arm64` 靜態執行檔，打包為 `qkmj-<tag>-<os>-<arch>.tar.gz` 與 `SHA256SUMS` 並發佈至 GitHub Release（含 `-` 後綴則標記為 `prerelease`）。

#### Scenario: 正式版本標籤產出三平台壓縮檔與 SHA256SUMS
- **WHEN** 維護者推送 `v0.1.0` tag 且 CI 驗證通過
- **THEN** `release.yml` SHALL 產出 `qkmj-v0.1.0-linux-amd64.tar.gz`、`qkmj-v0.1.0-linux-arm64.tar.gz`、`qkmj-v0.1.0-darwin-arm64.tar.gz` 與 `SHA256SUMS`，並附掛於自動建立之 `v0.1.0` GitHub Release（`prerelease: false`）

#### Scenario: 預發佈標籤自動標記為 Pre-release
- **WHEN** 維護者推送 `v0.1.0-rc.1` tag 且 CI 驗證通過
- **THEN** `release.yml` SHALL 建立 `v0.1.0-rc.1` GitHub Release 並標記為 `prerelease: true`，且附掛三平台壓縮檔與 `SHA256SUMS`

### Requirement: Dependabot 自動化相依維護
專案 SHALL 提供 `.github/dependabot.yml`，設定每週自動檢查 `github-actions`、`gomod`、`docker` 與 `/web/frontend` 之 `npm` 四類生態系相依版本更新並自動開立 Pull Request（搭配 `open-pull-requests-limit` 上限避免 PR 氾濫）。

#### Scenario: 定期檢查 Actions、Go 模組與基礎映像更新
- **WHEN** 達到每週排程時間且上游 GitHub Actions、`go.mod` 套件、`Dockerfile` 基礎映像或 `web/frontend` npm 套件有新版本
- **THEN** Dependabot SHALL 依生態系各自開立更新 PR，並自動觸發 `ci.yml` 品質與測試閘門驗證相容性
