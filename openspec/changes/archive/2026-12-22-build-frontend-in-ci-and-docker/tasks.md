# Tasks

## 1. Source-Only 版控清理與 `.dockerignore`

- [x] 1.1 更新 `.gitignore` 忽略 `web/frontend/dist/`，並以 `git rm -r --cached web/frontend/dist` 移除已追蹤的前端建置產物。
- [x] 1.2 新增 `.dockerignore`，排除 `.git`、`web/frontend/node_modules`、`web/frontend/dist`、`.coverage`、`bin`、`openspec`、`.env`、`*.test`、`*.out`。

## 2. 三階段 `Dockerfile`（Node LTS → Go → Distroless）

- [x] 2.1 更新 `Dockerfile`：新增 `FROM --platform=$BUILDPLATFORM node:lts-alpine AS frontend-builder` 階段執行 `npm ci && npm run build`，並在 Go builder 階段複製 `web/frontend/embed.go` 與 `COPY --from=frontend-builder /web/dist ./web/frontend/dist`。

## 3. `Makefile` 自動補建與強制重建

- [x] 3.1 更新 `Makefile`：新增 `web-ensure` 目標（`web/frontend/dist/index.html` 缺失時自動補建）並掛接於 `vet`、`lint`、`test`、`test-race`、`test-coverage`；保留 `web-build` 強制重建。

## 4. CI / Release / Dependabot 更新

- [x] 4.1 更新 `.github/workflows/ci.yml`：`go-quality` job 加入 `actions/setup-node`（`node-version: "lts/*"` + npm cache）並於 Go 檢查前執行 `npm --prefix web/frontend ci && npm --prefix web/frontend run build`。
- [x] 4.2 更新 `.github/workflows/release.yml`：`release-binaries` job 加入相同 Node LTS 前端建置步驟。
- [x] 4.3 更新 `.github/dependabot.yml`：新增 `/web/frontend` 的 `npm` 每週相依更新檢查。

## 5. 驗證與 Pre-Archive Gate

- [x] 5.1 刪除本機 `web/frontend/dist/` 後執行 `make check && GOWORK=off make check`，驗證 `web-ensure` 自動補建與完整測試／覆蓋率／lint 皆通過。
- [x] 5.2 若環境具備 Docker daemon，驗證 `docker build` 通過；並確認 `openspec validate build-frontend-in-ci-and-docker --strict` 與五軸審查無 blocking 問題。
