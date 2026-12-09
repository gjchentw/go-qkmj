# Design: 串接 `go-kittyd v0.3.0` 瀏覽器終端 UI 客製化與 80×24 最大化縮放

## Context

`go-qkmj` 的 `internal/adapter/web/gateway.go` 透過 `gin`、`ginmill` 與 `go-kittyd` 提供強制 TLS 之 HTTPS/WSS 瀏覽器終端入口。目前 `NewGateway` 直接呼叫 `frontend.GetFileSystem().Open("/index.html")` 讀取未客製之靜態 HTML 作為 `GET /` Fallback，造成標題顯示 `Kittyd Terminal`、背景為 `#1a1b26`，且前端使用 `FitAddon` 動態格線而非專為 `go-qkmj` `80×24` 牌桌最佳化的最大化置中縮放。

本變更銜接上游 `go-kittyd`（`add-ui-customization` / `v0.3.0`），在不破壞分層邊界、零 `os/exec` 與既有 CSWSH／Keepalive／異常斷線清理契約的前提下，完成 `web.Gateway` 的 UI 預設組態與覆寫選項串接。

## Goals / Non-Goals

**Goals:**
- `web.NewGateway` 預設透過 `kittyd.Config.UI` 提供專為 `go-qkmj` 最佳化之瀏覽器終端設定：
  - 標題 `"go-qkmj — 台灣十六張麻將"`、語系 `"zh-Hant"`
  - 固定格線 `80×24`、`ScaleMaximize`、`ScaleRatio: 0.98`、`MinFontSize: 10`、`MaxFontSize: 48`（由 `go-kittyd` 雙階段縮放保證桌機銳利放大與小螢幕完整顯示 `80×24`）
  - 純黑背景 `#000000`、柔和前景 `#e5e5e5`、`Scrollback: 0`
  - 繁體中文斷線提示 `"\r\n連線已關閉。\r\n"`
- `GET /` 與 `GET /dist/` 統一透過 `kittyd.Config.RenderIndexHTML()` / `HandleIndex` 輸出相同之客製化入口頁，移除手動讀取 `frontend.GetFileSystem()` 原始 `index.html` 的邏輯。
- 提供建構期驗證之 `web.Gateway` Functional Options（`WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio`、`WithUIConfig`），供呼叫端與測試依需要覆寫。
- 完成上游 `go-kittyd v0.3.0` 發布後升級 `go.mod`/`go.sum`（零 `replace`），並以 `GOWORK=off make check` 驗證獨立建置測試全數通過。

**Non-Goals:**
- 本次不新增 `cmd/qkmj` CLI 旗標或環境變數（已與使用者確認維持 `web.Gateway` Option 層級）。
- 不修改 `internal/tui` 既有 80×24 畫布與置中渲染邏輯（當 WebSocket 固定回報 `80×24` 時，TUI 剛好以 1:1 零黑邊填滿整個 80×24 終端畫布）。

## Decisions

### 1. `defaultUIConfig()` 與 Option 覆寫合併策略

```go
func defaultUIConfig() kittyd.UIConfig {
    scrollback := 0
    return kittyd.UIConfig{
        Title:        "go-qkmj — 台灣十六張麻將",
        Lang:         "zh-Hant",
        Cols:         80,
        Rows:         24,
        ScaleMode:    kittyd.ScaleMaximize,
        ScaleRatio:   0.98,
        MinFontSize:  10,
        MaxFontSize:  48,
        Theme: kittyd.Theme{
            Background: "#000000",
            Foreground: "#e5e5e5",
        },
        Scrollback:   &scrollback,
        CloseMessage: "\r\n連線已關閉。\r\n",
    }
}
```

- Functional Options 驗證規則（違反者一律回傳 `%w` 包裝之 `ErrInvalidConfig`）：
  - `WithUITitle(title string)`：`strings.TrimSpace(title) == ""` 時回傳 `ErrInvalidConfig`。
  - `WithUIScaleMode(mode kittyd.ScaleMode)`：僅接受 `ScaleFit`、`ScaleMaximize`、`ScaleFixed`，其餘回傳 `ErrInvalidConfig`。
  - `WithUIScaleRatio(ratio float64)`：必須為有限正數（`!math.IsNaN(ratio) && !math.IsInf(ratio, 0) && ratio > 0`），並於 `NewGateway` 依最終 `ScaleMode` 檢核範圍（`ScaleMaximize` 須 `<= 1.0`、`ScaleFixed` 須 `[0.25, 4.0]`）。
  - `WithUIConfig(ui kittyd.UIConfig)`：整組替換 `cfg.ui`（並於 `NewGateway` 檢查無效 `ScaleMode` 或非正數/非有限 `ScaleRatio`）。

### 2. 統一 `GET /` 與 `GET /dist/` 渲染管線

- `NewGateway` 建立 `kittydCfg := kittyd.Config{..., UI: cfg.ui}` 後，呼叫 `indexHTML, err := kittydCfg.RenderIndexHTML()` 預渲染一次；`GET /` 非 WebSocket 升級請求直接回傳 `c.Data(http.StatusOK, "text/html; charset=utf-8", indexHTML)`。
- 因 `kittyd.New(kittydCfg)` 內部對 `GET /dist/` 與 `GET /dist/index.html` 亦使用同一份 `RenderIndexHTML()`，可確保 `/` 與 `/dist/` 輸出位元組層級一致，且啟動期就能及早攔截任何資源載入錯誤。
- `internal/adapter/web/gateway.go` 不再需要直接匯入 `github.com/gjchentw/go-kittyd/frontend`（交由 `kittyd.Config` 預設內嵌資產即可）。

## Risks / Trade-offs

- **既有測試對 `GET /` 內容的斷言**：需檢視 `internal/adapter/web/gateway_test.go`，確認是否曾假設 `<title>Kittyd Terminal</title>` 或特定原始內容，並更新測試驗證新的 `<title>go-qkmj — 台灣十六張麻將</title>` 與 `#kittyd-config` JSON 設定（`cols: 80`, `rows: 24`, `scaleMode: "maximize"`）。
- **跨 Repo 發布順序**：本地開發期間可透過父層 `go.work` 聯調，但封存前 MUST 先完成 `go-kittyd v0.3.0` 封存與標籤推送，再升級 `go-qkmj/go.mod` 並以 `GOWORK=off make check` 驗證。
