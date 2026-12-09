# adapter/web-gateway Spec Delta

## MODIFIED Requirements

### Requirement: 根路徑 / Protocol Upgrade 分流、Fallback 與 /ws 相容
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：`GET /` 偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS`，否則作為 Fallback 回傳經 `go-kittyd v0.3.0+` 伺服器端注入 UI 組態之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）；`GET /ws` 維持為 WebSocket 終端機別名；`GET /dist/*filepath` 提供內嵌前端與字型資產；`GET /healthz` 回傳節點健康 JSON。

#### Scenario: GET / 同時服務瀏覽器頁面與 WebSocket 升級
- **WHEN** 一般 HTTPS 請求存取 `GET /`，以及帶有 `Upgrade: websocket` 標頭的請求存取 `wss://<host>/` 與 `wss://<host>/ws`
- **THEN** 一般 `GET /` 回傳 HTTP 200 與注入 `go-qkmj` UI 組態之終端機 HTML（與 `GET /dist/` 一致）；`wss://<host>/` 與 `wss://<host>/ws` 皆成功升級為 WebSocket 並進入 `go-qkmj` TUI

#### Scenario: 瀏覽器連線 HTTPS 入口正常處理 DECRQM 並呈現登入畫面
- **WHEN** 瀏覽器開啟 `https://<host>/` 載入 `go-qkmj` Web Gateway 所供應之 `/dist/assets/*.js` 並建立 `/ws` 連線接收 `bubbletea/v2` 啟動之 DECRQM 查詢（`ESC[?2026$p ESC[?2027$p`）與登入畫面
- **THEN** 內嵌 JS bundle 不含 `evanw/esbuild#4508` 未宣告變數賦值缺陷，瀏覽器 Console 零 `ReferenceError`，終端機正常回覆 DECRPM 並完整呈現 `go-qkmj` 登入畫面

## ADDED Requirements

### Requirement: Web 終端 80×24 最大化 UI 預設組態與覆寫選項
`web.Gateway` SHALL 預設透過 `kittyd.Config.UI` 設定繁體中文視窗標題（`go-qkmj — 台灣十六張麻將`）、固定格線 `80×24`、最大化置中縮放模式（`ScaleMaximize`、`ScaleRatio=0.98`、小螢幕由 `go-kittyd` 雙階段縮放保底完整顯示全部 `80×24`）、純黑背景（`#000000`）、停用捲動緩衝（`Scrollback=0`）與繁體中文斷線提示；並提供 `WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio` 與 `WithUIConfig` 覆寫選項，於建構期驗證非法參數回傳 `ErrInvalidConfig`。

#### Scenario: 預設啟動 web.Gateway 輸出 80×24 最大化與繁體中文客製入口頁
- **WHEN** 以預設選項建立並啟動 `web.Gateway`，並向 `GET /` 與 `GET /dist/` 發送 HTTPS 請求
- **THEN** 兩者皆回傳含 `<title>go-qkmj — 台灣十六張麻將</title>`、`background-color: #000000` 與內嵌 `#kittyd-config` JSON（`cols: 80`、`rows: 24`、`scaleMode: "maximize"`、`scaleRatio: 0.98`、`scrollback: 0`、繁體中文 `closeMessage`）之 HTML

#### Scenario: 透過 Functional Options 覆寫 UI 參數並於建構期拒絕非法設定
- **WHEN** 呼叫端傳入 `WithUITitle("自訂麻將站")` 與 `WithUIScaleRatio(0.95)` 建立 `web.Gateway`；另測試傳入空白標題、非法 `ScaleMode` 或超出範圍之 `ScaleRatio`
- **THEN** 合法覆寫立即反映於 `GET /` 渲染結果；非法參數於 `NewGateway` 建構期即回傳包裝 `ErrInvalidConfig` 之錯誤
