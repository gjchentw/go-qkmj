## MODIFIED Requirements

### Requirement: 根路徑 / Protocol Upgrade 分流、Fallback 與 /ws 相容
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：`GET /` 偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS`，否則作為 Fallback 回傳經 `go-kittyd v0.3.0+` 伺服器端注入 UI 組態之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）；`GET /ws` 維持為 WebSocket 終端機別名；`GET /dist/*filepath` 透過 Overlay `http.FileSystem` 優先提供 `go-qkmj` 客製前端並回落至 `go-kittyd` 內嵌字型資產；`GET /healthz` 回傳節點健康 JSON。

#### Scenario: GET / 同時服務瀏覽器頁面與 WebSocket 升級
- **WHEN** 一般 HTTPS 請求存取 `GET /`，以及帶有 `Upgrade: websocket` 標頭的請求存取 `wss://<host>/` 與 `wss://<host>/ws`
- **THEN** 一般 `GET /` 回傳 HTTP 200 與注入 `go-qkmj` UI 組態之終端機 HTML（與 `GET /dist/` 一致）；`wss://<host>/` 與 `wss://<host>/ws` 皆成功升級為 WebSocket 並進入 `go-qkmj` TUI

#### Scenario: 瀏覽器連線 HTTPS 入口正常處理 DECRQM 並呈現登入畫面
- **WHEN** 瀏覽器開啟 `https://<host>/` 載入 `go-qkmj` Web Gateway 所供應之 `/dist/assets/*.js` 並建立 `/ws` 連線接收 `bubbletea/v2` 啟動之 DECRQM 查詢（`ESC[?2026$p ESC[?2027$p`）與登入畫面
- **THEN** 內嵌 JS bundle 不含 `evanw/esbuild#4508` 未宣告變數賦值缺陷，瀏覽器 Console 零 `ReferenceError`，終端機正常回覆 DECRPM 並完整呈現 `go-qkmj` 登入畫面
