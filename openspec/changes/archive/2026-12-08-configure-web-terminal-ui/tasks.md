# Tasks: 串接 `go-kittyd v0.3.0` 瀏覽器終端 UI 客製化與 80×24 最大化縮放

## 1. `web.Gateway` UI 預設組態、覆寫選項與統一入口頁渲染（`internal/adapter/web`）

- [x] 1.1 以 TDD 修改 `internal/adapter/web/gateway.go` 與 `internal/adapter/web/gateway_test.go`：新增 `defaultUIConfig()`（標題 `"go-qkmj — 台灣十六張麻將"`、語系 `"zh-Hant"`、固定格線 `80×24`、`ScaleMaximize`、`ScaleRatio: 0.98`、`MinFontSize: 10`、`MaxFontSize: 48`、純黑背景 `#000000`／前景 `#e5e5e5`、`Scrollback: 0`、繁體中文 `CloseMessage`），新增具建構期驗證之 Functional Options（`WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio`、`WithUIConfig`，非法輸入回傳包裝 `ErrInvalidConfig` 之錯誤）；移除手動 `loadEmbeddedIndexHTML(distFS)` 與直接匯入 `go-kittyd/frontend`，改以 `kittyd.Config.RenderIndexHTML()` 統一服務 `GET /` 與 `GET /dist/`；補齊預設值、覆寫與非法參數驗證測試並通過 `make test-race`

## 2. 跨 Repo 依賴升級與完整品質閘門驗證（`go.mod`）

- [x] 2.1 確認上游 `go-kittyd` 已完成 `v0.3.0` 發布，執行 `GOPROXY=direct GOWORK=off go get github.com/gjchentw/go-kittyd@v0.3.0 && GOWORK=off go mod tidy` 更新 `go.mod`／`go.sum`（維持零 `replace` 指令），並執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate configure-web-terminal-ui --strict` 全部通過

## Workflow follow-up

- 完成所有任務並通過五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，同步主規格、封存變更並提交推送。
