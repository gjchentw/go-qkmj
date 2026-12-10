# adapter/web-gateway Specification

## Purpose

定義 `internal/adapter/web` 基於 `gin`、`ginmill` 與 `go-kittyd v0.2.0` 之永遠強制 TLS（正式憑證或自動自簽）Web 終端閘道契約：涵蓋根路徑 `/` Protocol Upgrade 分流與 `index.html` Fallback、`/ws` 向下相容、Same-Origin CSWSH 防護，以及具背壓隔離與雙向協調關閉之 Bounded In-Process `kittyd.Terminal` 橋接層。

## Requirements

### Requirement: 永遠強制 TLS（正式憑證或自動自簽 ECDSA 憑證）
`internal/adapter/web` SHALL 永遠以 TLS（HTTPS/WSS）提供服務：當透過 `WithTLSCertFiles(certPath, keyPath)` 指定憑證時載入正式憑證（缺失或損毀時於建構期回傳 `ErrInvalidConfig`）；未指定時自動於記憶體產生自簽 ECDSA P-256 憑證（含 `localhost`、`127.0.0.1`、`::1` 及可選 `WithTLSHosts` SANs），並強制 `MinVersion >= tls.VersionTLS12`、明確 HTTP ReadHeader/Idle 逾時與啟動指紋日誌，使本機瀏覽器與外部 L7 Load Balancer 皆可直接以 `https://`／`wss://` 連線。

#### Scenario: 未設定正式憑證時自動以自簽 TLS 啟動並接受 HTTPS/WSS
- **WHEN** 未指定 cert/key 檔案啟動 `web.Gateway` 並以 TLS 客戶端連線
- **THEN** 伺服器以自動產生之自簽 ECDSA 憑證完成 TLS 1.2+ 握手，啟動資訊包含可驗證之憑證 SHA-256 指紋

### Requirement: 根路徑 / Protocol Upgrade 分流、Fallback 與 /ws 相容
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：`GET /` 偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS`，否則作為 Fallback 回傳經 `go-kittyd v0.3.0+` 伺服器端注入 UI 組態之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）；`GET /ws` 維持為 WebSocket 終端機別名；`GET /dist/*filepath` 提供內嵌前端與字型資產；`GET /healthz` 回傳節點健康 JSON。

#### Scenario: GET / 同時服務瀏覽器頁面與 WebSocket 升級
- **WHEN** 一般 HTTPS 請求存取 `GET /`，以及帶有 `Upgrade: websocket` 標頭的請求存取 `wss://<host>/` 與 `wss://<host>/ws`
- **THEN** 一般 `GET /` 回傳 HTTP 200 與注入 `go-qkmj` UI 組態之終端機 HTML（與 `GET /dist/` 一致）；`wss://<host>/` 與 `wss://<host>/ws` 皆成功升級為 WebSocket 並進入 `go-qkmj` TUI

#### Scenario: 瀏覽器連線 HTTPS 入口正常處理 DECRQM 並呈現登入畫面
- **WHEN** 瀏覽器開啟 `https://<host>/` 載入 `go-qkmj` Web Gateway 所供應之 `/dist/assets/*.js` 並建立 `/ws` 連線接收 `bubbletea/v2` 啟動之 DECRQM 查詢（`ESC[?2026$p ESC[?2027$p`）與登入畫面
- **THEN** 內嵌 JS bundle 不含 `evanw/esbuild#4508` 未宣告變數賦值缺陷，瀏覽器 Console 零 `ReferenceError`，終端機正常回覆 DECRPM 並完整呈現 `go-qkmj` 登入畫面

### Requirement: Same-Origin CSWSH 防護與外部 L7 代理白名單
`web.Gateway` 預設 MUST NOT 於 WebSocket 升級入口（`GET /` 與 `GET /ws`）強制阻擋跨來源 `Origin`（未設定 `WithAllowedOrigins` 或僅含空白項目時，允許任意 `Origin` 升級連線），以相容反向代理、L7 Load Balancer、Tunnel 與跨網域前端部署。若呼叫端明確設定非空之 `WithAllowedOrigins(origins)`，則 SHALL 啟用來源白名單驗證，僅放行白名單內來源、同源 `https://<Host>` 與無 `Origin` 標頭之非瀏覽器客戶端，並以 `403 Forbidden` 拒絕其餘跨站升級請求。

#### Scenario: 預設未設定白名單時不卡同源限制，跨來源皆可升級連線
- **WHEN** `web.Gateway` 未設定 `WithAllowedOrigins`（或僅傳入空白字串），且來自不同網域（如 `https://any-frontend.example`）或無 `Origin` 標頭的客戶端嘗試升級 `GET /` 與 `GET /ws`
- **THEN** 閘道層直接放行 WebSocket 升級並建立獨立 TUI 會話，不回傳 `403 Forbidden`

#### Scenario: 跨站 WebSocket 升級被拒絕且白名單來源放行
- **WHEN** `web.Gateway` 明確設定 `WithAllowedOrigins("https://play.qkmj.example")`，來自未列入白名單之 `https://evil.example` 嘗試升級 `/` 或 `/ws`，以及來自已列入白名單的 `https://play.qkmj.example` 或同源 `https://<Host>` 嘗試升級
- **THEN** `evil.example` 收到 `403 Forbidden` 且不建立 TUI 會話；白名單來源與同源請求皆成功升級連線

### Requirement: Bounded In-Process kittyd.Terminal 橋接、背壓隔離與協調關閉
`web.Gateway` SHALL 實作純進程內（零 `os/exec`）之 `kittyd.Terminal` 橋接每個 WebSocket 會話至獨立 `bubbletea/v2`（`tui.Model`），並透過 `WithPingInterval`／`WithPongTimeout`／`WithWriteTimeout` 向 `go-kittyd` 啟用 Ping/Pong 心跳與寫入逾時；維持 TrueColor、`80×24` 預設尺寸、輸出裸 `\n` 正規化為 `\r\n`、首發 `Resize` 保序、有界背壓佇列與外層 `recover()`。當連線關閉、心跳逾時、背壓驅逐或 `Shutdown` 結束會話時，MUST 於 `Done()` 關閉前執行 `Model.Close` 通知 `Lobby.Disconnect`（背壓送 `DisconnectSlowConsumer`，其餘送 `DisconnectClientClosed`）。

#### Scenario: 首次 Resize、雙向互動與任一端斷線零洩漏
- **WHEN** WebSocket 連線建立後立即送出 `{"type":"resize","rows":30,"cols":100}` 與鍵盤輸入並登入大廳／入座，隨後由瀏覽器端直接關閉連線或伺服器執行 `Shutdown(ctx)`
- **THEN** `bubbletea/v2` 正確接收最新終端尺寸並輸出 80×24 置中 TUI 畫面，關閉後自動執行 `Lobby.Disconnect(..., DisconnectClientClosed)` 釋放在線帳號與牌桌座位，且所有 goroutine 與通道於時限內完全釋放

#### Scenario: 慢速瀏覽器連線觸發有界輸出背壓清理
- **WHEN** WebSocket 客戶端停止讀取導致 `Terminal` 輸出佇列滿載超過背壓容忍時間
- **THEN** 橋接層主動關閉該停滯會話並以 `lobby.DisconnectSlowConsumer` 通知 `Lobby.Disconnect` 離線退桌，且不阻塞其他進行中之連線或伺服器關機

#### Scenario: WebSocket 心跳 Pong 逾時自動回收半開斷網會話
- **WHEN** `web.Gateway` 以短週期設定 `WithPingInterval` 與 `WithPongTimeout`，且已登入之 WebSocket 客戶端停止回應 Pong 幀
- **THEN** 底層 `go-kittyd` 於逾時後關閉連線與 `TeaTerminal`，觸發 `Lobby.Disconnect(..., DisconnectClientClosed)` 釋放帳號與牌桌座位

#### Scenario: 進程內橋接輸出正規化裸 LF 為 CRLF 防止網頁終端排版錯位
- **WHEN** `bubbletea/v2` 於非 OS TTY 模式下透過 `TeaTerminal` 輸出包含裸 `\n`、既有 `\r\n` 或跨 chunk 分割之 `\r` 與 `\n` 序列
- **THEN** 橋接輸出層將單獨 `\n` 轉為 `\r\n` 且不重複既有 `\r\n`，使瀏覽器 `xterm.js`（`convertEol: false`）於每行正確回到第 1 欄並完整顯示登入與牌桌畫面

### Requirement: Web 終端 80×24 最大化 UI 預設組態與覆寫選項
`web.Gateway` SHALL 預設透過 `kittyd.Config.UI` 設定繁體中文視窗標題（`go-qkmj — 台灣十六張麻將`）、固定格線 `80×24`、最大化置中縮放模式（`ScaleMaximize`、`ScaleRatio=0.98`、小螢幕由 `go-kittyd` 雙階段縮放保底完整顯示全部 `80×24`）、純黑背景（`#000000`）、停用捲動緩衝（`Scrollback=0`）與繁體中文斷線提示；並提供 `WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio` 與 `WithUIConfig` 覆寫選項，於建構期驗證非法參數回傳 `ErrInvalidConfig`。

#### Scenario: 預設啟動 web.Gateway 輸出 80×24 最大化與繁體中文客製入口頁
- **WHEN** 以預設選項建立並啟動 `web.Gateway`，並向 `GET /` 與 `GET /dist/` 發送 HTTPS 請求
- **THEN** 兩者皆回傳含 `<title>go-qkmj — 台灣十六張麻將</title>`、`background-color: #000000` 與內嵌 `#kittyd-config` JSON（`cols: 80`、`rows: 24`、`scaleMode: "maximize"`、`scaleRatio: 0.98`、`scrollback: 0`、繁體中文 `closeMessage`）之 HTML

#### Scenario: 透過 Functional Options 覆寫 UI 參數並於建構期拒絕非法設定
- **WHEN** 呼叫端傳入 `WithUITitle("自訂麻將站")` 與 `WithUIScaleRatio(0.95)` 建立 `web.Gateway`；另測試傳入空白標題、非法 `ScaleMode` 或超出範圍之 `ScaleRatio`
- **THEN** 合法覆寫立即反映於 `GET /` 渲染結果；非法參數於 `NewGateway` 建構期即回傳包裝 `ErrInvalidConfig` 之錯誤
