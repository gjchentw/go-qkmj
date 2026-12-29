## MODIFIED Requirements

### Requirement: Web 終端 80×24 最大化 UI 預設組態與覆寫選項
`web.Gateway` SHALL 預設透過 `kittyd.Config.UI` 設定繁體中文視窗標題（`go-qkmj — 台灣十六張麻將`）、固定格線 `80×24`、最大化置中縮放模式（`ScaleMaximize`、`ScaleRatio=0.98`、小螢幕由 `go-kittyd` 雙階段縮放保底完整顯示全部 `80×24`）、純黑背景（`#000000`）、停用捲動緩衝（`Scrollback=0`）、DOM 渲染器（`Renderer=kittyd.RendererDOM`）與繁體中文斷線提示；並提供 `WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio` 與 `WithUIConfig` 覆寫選項，於建構期驗證非法參數回傳 `ErrInvalidConfig`。

#### Scenario: 預設啟動 web.Gateway 輸出 80×24 最大化與繁體中文客製入口頁
- **WHEN** 以預設選項建立並啟動 `web.Gateway`，並向 `GET /` 與 `GET /dist/` 發送 HTTPS 請求
- **THEN** 兩者皆回傳含 `<title>go-qkmj — 台灣十六張麻將</title>`、`background-color: #000000` 與內嵌 `#kittyd-config` JSON（`cols: 80`、`rows: 24`、`scaleMode: "maximize"`、`scaleRatio: 0.98`、`scrollback: 0`、`renderer: "dom"`、繁體中文 `closeMessage`）之 HTML

#### Scenario: 透過 Functional Options 覆寫 UI 參數並於建構期拒絕非法設定
- **WHEN** 呼叫端傳入 `WithUITitle("自訂麻將站")` 與 `WithUIScaleRatio(0.95)` 建立 `web.Gateway`；另測試傳入空白標題、非法 `ScaleMode` 或超出範圍之 `ScaleRatio`
- **THEN** 合法覆寫立即反映於 `GET /` 渲染結果；非法參數於 `NewGateway` 建構期即回傳包裝 `ErrInvalidConfig` 之錯誤
