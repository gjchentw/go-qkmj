# Proposal

## Why

原版 QKMJ `0.95p3+`／`0.95p5` 的正式中文名稱為「**QKMJ 網路休閒麻將**」（執行檔橫幅 `QKMJ 網路休閒麻將 Ver %c.%s Beta`、`readme.txt` 載明「QKMJ 之中文名稱為網路休閒麻將」）。目前 `go-qkmj` 的 Web 站點標題與 TUI 登入歡迎橫幅使用「`go-qkmj — 台灣十六張麻將`」，為還原經典識別並統一瀏覽器分頁標題與終端入口體驗，將站點標題與歡迎橫幅改回原版正式名稱 `QKMJ 網路休閒麻將`。

## What Changes

- **Web 站點標題與預設 UI 組態改為 `QKMJ 網路休閒麻將`**：
  - 更新 `internal/adapter/web/gateway.go` 的 `defaultUIConfig().Title` 為 `"QKMJ 網路休閒麻將"`（仍支援既有的 `WithUITitle`／`WithUIConfig` 覆寫）。
  - 更新 `web/frontend/index.html` 的 `<title>` 為 `QKMJ 網路休閒麻將`，`<meta name="description">` 為 `QKMJ 網路休閒麻將 Web 終端介面`。
  - 更新 `web/frontend/src/main.ts` 的 `DEFAULT_CONFIG.title` 為 `'QKMJ 網路休閒麻將'`。
- **TUI 登入歡迎橫幅同步更新**：
  - 更新 `internal/tui/format.go` 的 `FormatWelcomeBanner(version, nodeName)` 第 2 行為 `"歡迎來到 QKMJ 網路休閒麻將"`（第 1 行 `連往 go-qkmj 節點 [<nodeName>]  (<version>)` 維持不變）。

## Capabilities

### New Capabilities

（無新增獨立 capability）

### Modified Capabilities

- `adapter/web-gateway`: 更新 `Web 終端 80×24 最大化 UI 預設組態與覆寫選項`，將預設繁體中文視窗標題自 `go-qkmj — 台灣十六張麻將` 改為 `QKMJ 網路休閒麻將`。
- `tui/table-canvas`: 更新 `精簡客觀之連線歡迎橫幅`，將 `FormatWelcomeBanner` 第 2 行改為 `歡迎來到 QKMJ 網路休閒麻將`。

## Impact

- Go 端：`internal/adapter/web/gateway.go`、`internal/adapter/web/gateway_test.go`、`internal/tui/format.go`、`internal/tui/render_lobby_test.go`。
- Web 前端：`web/frontend/index.html`、`web/frontend/src/main.ts`（重建內嵌 `dist/`）。
- 相容性：非破壞性文案調整，`WithUITitle` 與 `WithUIConfig` 覆寫介面及 74 欄寬度上限皆維持不變。
