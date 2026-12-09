# Proposal: 串接 `go-kittyd v0.3.0` 瀏覽器終端 UI 客製化與 80×24 最大化縮放

## Why

目前 `go-qkmj` 的 Web 終端閘道（`internal/adapter/web/gateway.go`）直接讀取 `go-kittyd` 靜態內嵌的 `index.html` 於 `GET /` 回傳，導致瀏覽器分頁標題顯示通用字樣 `Kittyd Terminal`、背景為 `#1a1b26`、斷線訊息為英文 `Connection closed.`，更重要的是前端以 `FitAddon` 固定 16px 字體渲染，使 `80×24` 麻將牌桌在大型螢幕上顯得過小，而在手機或窄視窗上又無法保證完整顯示全部 `80×24` 版面。

隨著上游 `go-kittyd`（`add-ui-customization` / `v0.3.0`）提供零 Node 重建的伺服器端 `kittyd.UIConfig` 注入與固定格線雙階段縮放引擎，`go-qkmj` 應串接此能力提供開箱即用的麻將 Web 終端體驗，同時允許透過 `web.Gateway` Functional Options 覆寫關鍵 UI 參數。

## What Changes

1. **預設套用 `go-qkmj` 專屬 `kittyd.UIConfig`（`internal/adapter/web`）**：
   - 於 `web.NewGateway` 建構 `kittyd.Config.UI`，預設設定：
     - `Title`: `"go-qkmj — 台灣十六張麻將"`
     - `Lang`: `"zh-Hant"`
     - `Cols`: `80`、`Rows`: `24`
     - `ScaleMode`: `kittyd.ScaleMaximize`、`ScaleRatio`: `0.98`（留 2% 呼吸邊距，小螢幕由 `go-kittyd` 雙階段縮放保底完整顯示 `80×24`）
     - `MinFontSize`: `10`、`MaxFontSize`: `48`
     - `Theme`: `Background: "#000000"`、`Foreground: "#e5e5e5"`
     - `Scrollback`: `0`（避免全螢幕 TUI 出現多餘捲動緩衝）
     - `CloseMessage`: `"\r\n連線已關閉。\r\n"`
2. **以 `kittyd` 注入渲染入口取代手動讀取 `index.html`**：
   - 移除 `internal/adapter/web/gateway.go` 中手動讀取未注入原始檔之 `loadEmbeddedIndexHTML(distFS)`，改用 `kittyd.Config.HandleIndex`（或 `RenderIndexHTML`），確保瀏覽器無論造訪 `GET /` 或 `GET /dist/` 皆取得一致的客製化入口頁。
3. **新增 `web.Gateway` UI 覆寫 Functional Options（建構期驗證）**：
   - 新增 `WithUITitle(title string)`、`WithUIScaleRatio(ratio float64)`、`WithUIScaleMode(mode kittyd.ScaleMode)` 與 `WithUIConfig(ui kittyd.UIConfig)`（驗證非法參數回傳包裝 `ErrInvalidConfig` 之錯誤）。
4. **上游依賴升級與跨 Repo 獨立驗證**：
   - 待上游 `go-kittyd v0.3.0` 發布後，將 `go.mod`／`go.sum` 升級至 `github.com/gjchentw/go-kittyd v0.3.0`（維持零 `replace` 指令），通過 `make check`、`make coverage-check` 與 `GOWORK=off make check`。

## Capabilities

### New Capabilities

### Modified Capabilities
- `adapter/web-gateway`: 更新 Web 終端入口頁渲染與 `kittyd.UIConfig` 預設組態（固定 `80×24` 最大化、小螢幕完整顯示保底、繁體中文標題與斷線提示、純黑背景）及對應 `web.Gateway` Functional Options 覆寫契約。

## Impact

- **受影響程式碼**：
  - `internal/adapter/web/gateway.go`、`internal/adapter/web/gateway_test.go`
  - `go.mod`、`go.sum`（升級 `github.com/gjchentw/go-kittyd` 至 `v0.3.0`）
- **架構不變量**：完全不觸及 `internal/rules`、`internal/table`、`internal/lobby` 與 `internal/tui`，維持嚴格分層與零 `os/exec`。
