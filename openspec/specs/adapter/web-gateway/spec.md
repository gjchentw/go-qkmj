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
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：
- `GET /`：偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS` 啟動終端機；否則作為 Fallback 直接回傳 `go-kittyd` 內嵌之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）。
- `GET /ws`：維持為 WebSocket 終端機別名以直接相容 `go-kittyd v0.2.0` 內建前端。
- `GET /dist/*filepath`：提供 `xterm.js` 與 `Sarasa Fixed TC` 靜態資產；`GET /healthz`：回傳節點健康與版本 JSON。

#### Scenario: GET / 同時服務瀏覽器頁面與 WebSocket 升級
- **WHEN** 一般 HTTPS 請求存取 `GET /`，以及帶有 `Upgrade: websocket` 標頭的請求存取 `wss://<host>/` 與 `wss://<host>/ws`
- **THEN** 一般 `GET /` 回傳 HTTP 200 與內嵌終端機 HTML；`wss://<host>/` 與 `wss://<host>/ws` 皆成功升級為 WebSocket 並進入 `go-qkmj` TUI

### Requirement: Same-Origin CSWSH 防護與外部 L7 代理白名單
`web.Gateway` MUST 預設啟用同源（Same-Origin）CSWSH 驗證，比對 `Origin` 標頭之主機與請求 `Host`（同時支援經由 L7 Load Balancer 轉發之同源主機），拒絕不符來源之 WebSocket 升級（`403 Forbidden`）；亦 SHALL 透過 `WithAllowedOrigins(origins)` 支援明確白名單供跨網域反向代理部署使用。

#### Scenario: 跨站 WebSocket 升級被拒絕且白名單來源放行
- **WHEN** 來自 `https://evil.example` 的請求嘗試升級 `/` 或 `/ws`，以及來自已列入 `AllowedOrigins` 的 `https://play.qkmj.example` 嘗試升級
- **THEN** `evil.example` 收到 `403 Forbidden` 且不建立 TUI 會話；白名單來源成功升級連線

### Requirement: Bounded In-Process kittyd.Terminal 橋接、背壓隔離與協調關閉
`web.Gateway` SHALL 實作純進程內（零 `os/exec`）之 `kittyd.Terminal` 橋接每個 WebSocket 會話至獨立 `bubbletea/v2`（`tui.Model`）實例：
- 顯式注入 TrueColor 色彩設定與預設 `80×24` 尺寸，並在首次 `Resize(rows, cols)`（邊界驗證 `1..500`）與 `bubbletea/v2` 啟動時序間確保最新尺寸不遺失。
- 採用有界輸出佇列（例如固定容量通道／緩衝）：當慢速瀏覽器停滯導致輸出滿載超過背壓容忍時主動終止該會話，絕不阻塞 `bubbletea/v2` 渲染或同桌玩家。
- 以 `sync.Once` 協調雙向關閉（瀏覽器斷線、`/quit` 或伺服器 `Shutdown` 任一觸發皆完整釋放 pipe 與 goroutine）並以外層 `recover()` 隔離單一會話 Panic。

#### Scenario: 首次 Resize、雙向互動與任一端斷線零洩漏
- **WHEN** WebSocket 連線建立後立即送出 `{"type":"resize","rows":30,"cols":100}` 與鍵盤輸入，隨後由瀏覽器端關閉或伺服器執行 `Shutdown(ctx)`
- **THEN** `bubbletea/v2` 正確接收最新終端尺寸並輸出 80×24 置中 TUI 畫面，關閉後該會話所有 goroutine 與通道於時限內完全釋放

#### Scenario: 慢速瀏覽器連線觸發有界輸出背壓清理
- **WHEN** WebSocket 客戶端停止讀取導致 `Terminal` 輸出佇列滿載
- **THEN** 橋接層主動關閉該停滯會話且不阻塞其他進行中之連線或伺服器關機
