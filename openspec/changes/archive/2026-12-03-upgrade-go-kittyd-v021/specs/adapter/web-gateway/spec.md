# adapter/web-gateway Spec Delta

## MODIFIED Requirements

### Requirement: 根路徑 / Protocol Upgrade 分流、Fallback 與 /ws 相容
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：
- `GET /`：偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS` 啟動終端機；否則作為 Fallback 直接回傳 `go-kittyd v0.2.1+` 內嵌之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）。
- `GET /ws`：維持為 WebSocket 終端機別名以直接相容 `go-kittyd v0.2.1+` 內建前端。
- `GET /dist/*filepath`：提供修正 `requestMode` 降級缺陷之 `xterm.js` 與 `Sarasa Fixed TC` 靜態資產；`GET /healthz`：回傳節點健康與版本 JSON。

#### Scenario: GET / 同時服務瀏覽器頁面與 WebSocket 升級
- **WHEN** 一般 HTTPS 請求存取 `GET /`，以及帶有 `Upgrade: websocket` 標頭的請求存取 `wss://<host>/` 與 `wss://<host>/ws`
- **THEN** 一般 `GET /` 回傳 HTTP 200 與內嵌終端機 HTML；`wss://<host>/` 與 `wss://<host>/ws` 皆成功升級為 WebSocket 並進入 `go-qkmj` TUI

#### Scenario: 瀏覽器連線 HTTPS 入口正常處理 DECRQM 並呈現登入畫面
- **WHEN** 瀏覽器開啟 `https://<host>/` 載入 `go-qkmj` Web Gateway 所供應之 `/dist/assets/*.js` 並建立 `/ws` 連線接收 `bubbletea/v2` 啟動之 DECRQM 查詢（`ESC[?2026$p ESC[?2027$p`）與登入畫面
- **THEN** 內嵌 JS bundle 不含 `evanw/esbuild#4508` 未宣告變數賦值缺陷，瀏覽器 Console 零 `ReferenceError`，終端機正常回覆 DECRPM 並完整呈現 `go-qkmj` 登入畫面

### Requirement: Bounded In-Process kittyd.Terminal 橋接、背壓隔離與協調關閉
`web.Gateway` SHALL 實作純進程內（零 `os/exec`）之 `kittyd.Terminal` 橋接每個 WebSocket 會話至獨立 `bubbletea/v2`（`tui.Model`）實例：
- 顯式注入 TrueColor 色彩設定與預設 `80×24` 尺寸，於輸出路徑對齊 POSIX PTY `ONLCR` 將單獨 `\n` 正規化為 `\r\n`（保留既有 `\r\n` 不重複、跨 chunk 安全），並在首次 `Resize(rows, cols)`（`1..500`）與啟動時序間不遺失最新尺寸。
- 採用有界輸出佇列：慢速瀏覽器停滯超過背壓容忍時主動終止該會話，絕不阻塞 `bubbletea/v2` 或同桌玩家。
- 以 `sync.Once` 協調雙向關閉並以外層 `recover()` 隔離單一會話 Panic。

#### Scenario: 首次 Resize、雙向互動與任一端斷線零洩漏
- **WHEN** WebSocket 連線建立後立即送出 `{"type":"resize","rows":30,"cols":100}` 與鍵盤輸入，隨後由瀏覽器端關閉或伺服器執行 `Shutdown(ctx)`
- **THEN** `bubbletea/v2` 正確接收最新終端尺寸並輸出 80×24 置中 TUI 畫面，關閉後該會話所有 goroutine 與通道於時限內完全釋放

#### Scenario: 慢速瀏覽器連線觸發有界輸出背壓清理
- **WHEN** WebSocket 客戶端停止讀取導致 `Terminal` 輸出佇列滿載
- **THEN** 橋接層主動關閉該停滯會話且不阻塞其他進行中之連線或伺服器關機

#### Scenario: 進程內橋接輸出正規化裸 LF 為 CRLF 防止網頁終端排版錯位
- **WHEN** `bubbletea/v2` 於非 OS TTY 模式下透過 `TeaTerminal` 輸出包含裸 `\n`、既有 `\r\n` 或跨 chunk 分割之 `\r` 與 `\n` 序列
- **THEN** 橋接輸出層將單獨 `\n` 轉為 `\r\n` 且不重複既有 `\r\n`，使瀏覽器 `xterm.js`（`convertEol: false`）於每行正確回到第 1 欄並完整顯示登入與牌桌畫面
