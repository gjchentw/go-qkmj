# Proposal

## Why

`go-qkmj` 目前鎖定 `github.com/gjchentw/go-kittyd v0.2.0`，其內嵌的 `@xterm/xterm@6.0.0` 前端產物（`index-DVSt1fku.js`）受 `evanw/esbuild#4508` 影響，在處理 Bubble Tea v2（`ultraviolet`）啟動即送出的 DECRQM 模式查詢（`ESC[?2026$p ESC[?2027$p`）時會於嚴格 ESM 模式拋出 `Uncaught ReferenceError: i is not defined` 並凍結 `WriteBuffer`，導致瀏覽器開啟 `https://localhost:8443` 永遠呈現空白畫面。此外，實機瀏覽器截圖驗收亦揭露 `internal/adapter/web` 的 `TeaTerminal` 缺少 POSIX PTY `ONLCR`（`\n` → `\r\n`）輸出正規化，導致 `bubbletea/v2` 於非 OS TTY 輸入（`mapNl = true`）下送出之裸 `\n` 在 `xterm.js` 造成登入標題與輸入提示行向右偏移錯位。本變更同步將 `go-qkmj` 相依升級至已修復的 `go-kittyd v0.2.1` 並補齊 `TeaTerminal` `ONLCR` 輸出正規化，使網頁終端完整呈現登入與對局畫面。

## What Changes

- **升級相依模組**（`go.mod`、`go.sum`）：將 `github.com/gjchentw/go-kittyd` 從 `v0.2.0` 升級至已發佈的 `v0.2.1`（絕不加入任何本機 `replace` 指令），確保 `GOWORK=off` 獨立建置直接拉取修復版內嵌前端資產。
- **補齊 `TeaTerminal` `ONLCR` 輸出正規化**（`internal/adapter/web/bridge.go`、`internal/adapter/web/bridge_test.go`）：於 `TeaTerminal` 輸出路徑加入 `onlcrWriter` 包裝 `boundedWriter`，將單獨 `\n` 正規化為 `\r\n`（保留既有 `\r\n` 不重複、跨 chunk 邊界安全且不影響既有背壓與 `io.Writer` 回傳長度契約），對齊 POSIX PTY `ONLCR` 與 `charm.land/ssh.NewPtyWriter` 語義。
- **補齊 Web 閘道內嵌前端防呆測試**（`internal/adapter/web/gateway_test.go`）：透過 `GET /` 取得內嵌 HTML 並追蹤其參照之 `/dist/assets/*.js`，驗證 `go-qkmj` 實際供應的瀏覽器 bundle 具備完整 `requestMode` 定義且不含 `evanw/esbuild#4508` 未宣告變數賦值缺陷（`void 0||(<id>={})`）。
- **更新 `adapter/web-gateway` 規格與實機瀏覽器視覺驗收**：將規格中 `go-kittyd` 基線更新至 `v0.2.1+`、補入 `TeaTerminal` `ONLCR` 換行正規化要求，並以 Headless Chrome 實測 `https://localhost:8443` 驗證 Console 零 `ReferenceError` 且登入畫面文字與框線完整正確顯示。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，本次屬於既有 adapter/web-gateway 相依修復與橋接層修正 -->

### Modified Capabilities
- `adapter/web-gateway`: 更新 `go-kittyd` 基線至 `v0.2.1+`、要求 `TeaTerminal` 輸出路徑執行 `ONLCR`（`\n` → `\r\n`）換行正規化，並驗證瀏覽器開啟 `https://` 正常處理 DECRQM 且完整呈現登入畫面。

## Impact

- 受影響檔案：
  - `go.mod`、`go.sum`（升級 `github.com/gjchentw/go-kittyd` 至 `v0.2.1`）
  - `internal/adapter/web/bridge.go`、`internal/adapter/web/bridge_test.go`（新增 `onlcrWriter` 與單元測試）
  - `internal/adapter/web/gateway_test.go`（新增內嵌 JS bundle 防呆迴歸測試）
- 不影響 `internal/rules`、`internal/table`、`internal/lobby`、`internal/store`、`internal/bot`、`internal/tui`、`internal/adapter/ssh` 或 `cmd/qkmj` 既有業務邏輯與安全邊界。
