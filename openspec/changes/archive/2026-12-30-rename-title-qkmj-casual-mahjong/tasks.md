# Tasks

## 1. Web Gateway 與前端標題更新（TDD）

- [x] 1.1 先更新 `internal/adapter/web/gateway_test.go` 的 `TestGateway_DefaultUIConfigAndRootDistConsistency` 與 `web/frontend/embed_test.go`（驗證 `<title>QKMJ 網路休閒麻將</title>` 與 `meta description`），確認測試先紅（RED）；再更新 `internal/adapter/web/gateway.go` 的 `defaultUIConfig().Title`、`web/frontend/index.html`（`<title>` 與 `<meta name="description">`）與 `web/frontend/src/main.ts`（`DEFAULT_CONFIG.title`），重建前端（`npm --prefix web/frontend run build`）並執行 `go test -race ./...` 驗證轉綠（GREEN）

## 2. TUI 登入歡迎橫幅更新（TDD）

- [x] 2.1 先更新 `internal/tui/render_lobby_test.go` 中預期歡迎橫幅第 2 行為 `"歡迎來到 QKMJ 網路休閒麻將"` 並確認測試先紅（RED）；再更新 `internal/tui/format.go` 的 `FormatWelcomeBanner` 第 2 行，並執行 `go test -race ./...` 驗證全套測試轉綠（GREEN）

## 3. 整合驗證與封存前檢查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認格式、靜態檢查、lint 與測試覆蓋率（含 `-race`）皆全數通過
- [x] 3.2 針對完整 `git diff` 執行五軸程式碼審查（Correctness、Readability、Architecture、Security、Performance）並確認無 Critical／High 發現

## Workflow follow-up

- 審查與驗證全數通過後執行 `openspec archive rename-title-qkmj-casual-mahjong --yes` 封存並同步主規格。
