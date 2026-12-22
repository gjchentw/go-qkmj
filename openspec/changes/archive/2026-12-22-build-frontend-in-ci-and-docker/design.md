# Design

## Context

`go-qkmj` 是最終部署的伺服器應用程式，交付管道為 GHCR 多架構容器映像與 GitHub Release 三平台靜態執行檔。原本比照 Go library（`go-kittyd`）將 `web/frontend/dist/` 提交至 Git，但除了漏寫 `Dockerfile` 導致 CI 失敗外，也會累積大量 minified JS diff 與 `src/`/`dist/` 脫節風險。

## Goals / Non-Goals

**Goals:**
- Git 僅追蹤前端原始碼與鎖定檔（`web/frontend/src/`、`package.json`、`package-lock.json` 等），`web/frontend/dist/` 一律於建置期產生。
- `Dockerfile` 採用三階段建置（`node:lts-alpine` → `golang:1.27-alpine` → `distroless`），永遠追蹤最新 Node LTS，且支援 `linux/amd64` 與 `linux/arm64` 原生交叉編譯（兩段 builder 皆在 `$BUILDPLATFORM` 執行，零 QEMU 模擬）。
- `ci.yml`、`release.yml` 與本機 `Makefile` 皆能無縫自動完成前端建置，無須手動前置步驟。
- 透過 `.github/dependabot.yml` 追蹤 `/web/frontend` 的 `npm` 依賴更新。

**Non-Goals:**
- 不引入 `//go:build` 條件編譯 tag（保持單一編譯路徑，確保 `go test` 永遠驗證真實內嵌前端）。
- 不鎖死 Node 主版本號（明確使用 `node:lts-alpine` 與 `node-version: "lts/*"`，讓 LTS 升級時第一時間暴露並修復相容性問題）。

## Decisions

### 1. 三階段 `Dockerfile` 與 `.dockerignore`
```dockerfile
FROM --platform=$BUILDPLATFORM node:lts-alpine AS frontend-builder
WORKDIR /web
COPY web/frontend/package.json web/frontend/package-lock.json ./
RUN npm ci
COPY web/frontend/index.html web/frontend/tsconfig.json web/frontend/vite.config.ts ./
COPY web/frontend/src ./src
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder
...
COPY web/frontend/embed.go ./web/frontend/embed.go
COPY --from=frontend-builder /web/dist ./web/frontend/dist
```
- 兩段 builder 皆使用 `--platform=$BUILDPLATFORM`，多架構建置（`amd64` + `arm64`）時 `frontend-builder` 僅執行一次並共享 BuildKit layer cache。
- 先複製 `package*.json` 再 `npm ci`，使 `src/` 修改時可命中 npm 依賴層快取。
- 新增 `.dockerignore` 排除 `.git`、`web/frontend/node_modules`、`web/frontend/dist`、`.coverage`、`bin`、`openspec`、`.env`，縮減 build context 並防止本機過期檔案干擾。

### 2. `Makefile` 自動補建（`web-ensure`）與強制重建（`web-build`）
- `web-ensure`：檢查 `web/frontend/dist/index.html` 是否存在；若不存在，若缺少 `web/frontend/node_modules` 則先執行 `npm --prefix web/frontend ci`，再執行 `npm --prefix web/frontend run build`。
- `vet`、`lint`、`test`、`test-race`、`test-coverage` 皆依賴 `web-ensure`；因此 fresh clone 後直接執行 `make check` 即可一次通過。
- `web-build`：直接執行 `npm --prefix web/frontend run build`（Vite `emptyOutDir: true` 強制重建），供開發者修改前端後快速重編。

### 3. CI / Release Node LTS 整合
- `.github/workflows/ci.yml`（`go-quality`）與 `.github/workflows/release.yml`（`release-binaries`）皆加入：
  - `actions/setup-node@v4`（`node-version: "lts/*"`, `cache: "npm"`, `cache-dependency-path: web/frontend/package-lock.json`）
  - `npm --prefix web/frontend ci && npm --prefix web/frontend run build`
- 這樣 `ci.yml` 同時驗證 TypeScript 型別檢查（`tsc --noEmit`）、Vite 打包、以及後續所有 Go lint/vet/race-test/coverage/static-build。

### 4. Dependabot 涵蓋 `npm`
- 在 `.github/dependabot.yml` 新增第四個生態系：`package-ecosystem: "npm"`、`directory: "/web/frontend"`、`schedule.interval: "weekly"`、`open-pull-requests-limit: 5`。

## Risks / Trade-offs

- **Node LTS 主版本切換**：使用 `node:lts-alpine` 與 `lts/*` 在 Node LTS 跨主版時可能出現套件相容性失敗，這符合專案明確策略（第一時間發現並修復，而非長期停留在舊版）。
- **純 Go 環境限制**：未安裝 Node.js 的環境無法從 fresh clone 直接執行 `go build`（需先有 `web/frontend/dist/` 或使用 Docker 建置）；這是 Source-Only 應用程式的預期取捨。
