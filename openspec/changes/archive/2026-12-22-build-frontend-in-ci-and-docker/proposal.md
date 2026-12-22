# Proposal

## Why

新增客製化 `web/frontend/` 後，CI 的 `Container & Compose Validate` 失敗（`Dockerfile` 未複製 `web/frontend`），且將 `web/frontend/dist/` 納入 Git 版控會造成每次改動前端產生 480 KB 壓縮檔 diff 與產物脫節風險。作為應用程式（Application），前端靜態產物應改採 Source-Only 策略，於 Docker、CI 與 Release 管線即時由最新 Node LTS 建置。

## What Changes

- **Source-Only 版控策略**：移除 Git 版控中的 `web/frontend/dist/` 並加入 `.gitignore`；不引入額外 Go build tag，維持一律透過 `//go:embed all:dist` 內嵌。
- **三階段 `Dockerfile`（Node LTS → Go → Distroless）**：
  - 新增 `FROM --platform=$BUILDPLATFORM node:lts-alpine AS frontend-builder` 階段執行 `npm ci && npm run build`。
  - 在 `golang:1.27-alpine` 階段複製 `web/frontend/embed.go` 與 `COPY --from=frontend-builder /web/dist ./web/frontend/dist`，確保容器映像永遠由最新前端原始碼打包。
  - 新增 `.dockerignore` 排除 `.git`、`web/frontend/node_modules`、`web/frontend/dist`、`.coverage`、`bin`、`openspec`、`.env`，避免本機快取污染建置上下文。
- **`Makefile` 自動補建與強制重建**：
  - 新增 `web-ensure` 目標（僅在 `web/frontend/dist/index.html` 缺失時自動執行 `npm ci && npm run build`），掛接於 `vet`、`lint`、`test`、`test-race`、`test-coverage` 與 `check` 前置，讓 fresh clone 直接跑 `make check` 即可通過。
  - 保留 `make web-build` 作為明確強制重建入口。
- **CI / Release / Dependabot 更新**：
  - `.github/workflows/ci.yml`（`go-quality`）與 `.github/workflows/release.yml`（`release-binaries`）加入 `actions/setup-node`（`node-version: "lts/*"` 與 npm 快取）並於 Go 檢查／建置前執行 `npm ci && npm run build`。
  - `.github/dependabot.yml` 新增 `/web/frontend` 之 `npm` 每週相依更新檢查。

## Capabilities

### New Capabilities

### Modified Capabilities
- `adapter/ci-cd`: 調整 CI 品質閘門、Docker 容器驗證、跨平台 Release 執行檔建置與 Dependabot 規格，納入 Source-Only 前端建置（Node LTS）與 `npm` 生態系維護。

## Impact

- 修改：`Dockerfile`、`.gitignore`、`Makefile`、`.github/workflows/ci.yml`、`.github/workflows/release.yml`、`.github/dependabot.yml`。
- 新增：`.dockerignore`。
- 移除版控追蹤：`web/frontend/dist/*`（改為建置期產出）。
- 不影響：`internal/*` Go 業務邏輯、`web/frontend/src/*`、`go-kittyd`。
