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
`web.Gateway` SHALL 透過 `gin` 與 `ginmill` 註冊路由：`GET /` 偵測為 WebSocket Protocol Upgrade 請求時升級並轉交 `kittyd.WS`，否則作為 Fallback 回傳經 `go-kittyd v0.3.0+` 伺服器端注入 UI 組態之 `index.html`（HTTP 200，`text/html; charset=utf-8`，維持網址於 `/`）；`GET /ws` 維持為 WebSocket 終端機別名；`GET /dist/*filepath` 透過 Overlay `http.FileSystem` 優先提供 `go-qkmj` 客製前端並回落至 `go-kittyd` 內嵌字型資產；`GET /healthz` 回傳節點健康 JSON。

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
`web.Gateway` SHALL 預設透過 `kittyd.Config.UI` 設定繁體中文視窗標題（`go-qkmj — 台灣十六張麻將`）、固定格線 `80×24`、最大化置中縮放模式（`ScaleMaximize`、`ScaleRatio=0.98`、小螢幕由 `go-kittyd` 雙階段縮放保底完整顯示全部 `80×24`）、純黑背景（`#000000`）、停用捲動緩衝（`Scrollback=0`）、DOM 渲染器（`Renderer=kittyd.RendererDOM`）與繁體中文斷線提示；並提供 `WithUITitle`、`WithUIScaleMode`、`WithUIScaleRatio` 與 `WithUIConfig` 覆寫選項，於建構期驗證非法參數回傳 `ErrInvalidConfig`。

#### Scenario: 預設啟動 web.Gateway 輸出 80×24 最大化與繁體中文客製入口頁
- **WHEN** 以預設選項建立並啟動 `web.Gateway`，並向 `GET /` 與 `GET /dist/` 發送 HTTPS 請求
- **THEN** 兩者皆回傳含 `<title>go-qkmj — 台灣十六張麻將</title>`、`background-color: #000000` 與內嵌 `#kittyd-config` JSON（`cols: 80`、`rows: 24`、`scaleMode: "maximize"`、`scaleRatio: 0.98`、`scrollback: 0`、`renderer: "dom"`、繁體中文 `closeMessage`）之 HTML

#### Scenario: 透過 Functional Options 覆寫 UI 參數並於建構期拒絕非法設定
- **WHEN** 呼叫端傳入 `WithUITitle("自訂麻將站")` 與 `WithUIScaleRatio(0.95)` 建立 `web.Gateway`；另測試傳入空白標題、非法 `ScaleMode` 或超出範圍之 `ScaleRatio`
- **THEN** 合法覆寫立即反映於 `GET /` 渲染結果；非法參數於 `NewGateway` 建構期即回傳包裝 `ErrInvalidConfig` 之錯誤

### Requirement: WebSocket Subprotocol 協商（預設 telnet）與覆寫選項
`web.Gateway` SHALL 預設透過 `kittyd.Config.Subprotocols` 啟用 `[]string{"telnet"}` 協商，使攜帶 `Sec-WebSocket-Protocol: telnet` 的 `wss://` 客戶端（如 `waterball`）收到包含 `Sec-WebSocket-Protocol: telnet` 的 HTTP `101 Switching Protocols` 回應；同時 SHALL 提供 Functional Option `WithSubprotocols(subprotocols ...string)` 供呼叫端覆寫清單或傳入空清單以停用協商；對於空白項目或非法含逗號／控制字元之名稱，建構期 MUST 回傳包裝 `ErrInvalidConfig` 之錯誤。

#### Scenario: 預設啟用 telnet subprotocol 協商
- **WHEN** 以預設選項啟動 `web.Gateway`，且客戶端攜帶 `Sec-WebSocket-Protocol: telnet` 升級 `GET /` 或 `GET /ws`
- **THEN** 伺服器回傳 HTTP `101 Switching Protocols` 且回應標頭包含 `Sec-WebSocket-Protocol: telnet`，並成功進入 `go-qkmj` TUI

#### Scenario: 瀏覽器未帶 Sec-WebSocket-Protocol 維持正常升級
- **WHEN** 瀏覽器 `xterm.js` 前端未攜帶 `Sec-WebSocket-Protocol` 標頭升級 `GET /ws`
- **THEN** 伺服器回傳 HTTP `101 Switching Protocols`（不含 `Sec-WebSocket-Protocol` 標頭）並正常運作

#### Scenario: 透過 WithSubprotocols 覆寫或拒絕非法 subprotocol
- **WHEN** 呼叫端傳入 `WithSubprotocols()` 清空清單，或傳入含控制字元／逗號之非法名稱
- **THEN** 空清單會停用 subprotocol 回應標頭；非法名稱於 `NewGateway` 建構期即回傳包裝 `ErrInvalidConfig` 之錯誤

### Requirement: Telnet IAC 控制指令過濾與快速路徑
`TeaTerminal` SHALL 在輸入路徑（WebSocket `BinaryMessage` → `inW`）內建無全域狀態、支援跨 frame 分割的串流式 Telnet IAC 過濾器：剝除 `WILL`/`WONT`/`DO`/`DONT <opt>`、`NOP` 與一般雙位元組指令（`0xF0`–`0xF9`），將 `IAC IAC`（`0xFF 0xFF`）還原為單一 `0xFF`；狀態機位於 ground 且輸入不含 `0xFF` 時 MUST 直接轉發底層 pipe。

#### Scenario: 連線初期 NAWS/TTYPE 協商指令被過濾
- **WHEN** 客戶端送入 `waterball` 連線初始化封包（`FF FB 1F FF FA 1F 00 50 00 18 FF F0 FF FB 18`）與一般文字 `"abc"`
- **THEN** 只有 `"abc"` 被寫入 `bubbletea/v2` 輸入 pipe，所有 IAC 位元組均被剝除

#### Scenario: IAC 指令跨 WebSocket frame 分割仍正確解析
- **WHEN** `FF FA 1F 00 50` 與 `00 18 FF F0` 分成兩次 `Write` 呼叫送入，或 `FF FD` 與 `06` 分開送入
- **THEN** 狀態機正確跨呼叫接續解析，不外洩任何控制位元組

#### Scenario: IAC IAC 跳脫還原為單一位元組
- **WHEN** 輸入包含 `a FF FF b`
- **THEN** 輸出至 `bubbletea/v2` 輸入 pipe 的內容為 `a FF b`

### Requirement: Telnet NAWS 視窗尺寸同步與子協商上限防護
過濾器 SHALL 解析 `IAC SB NAWS <w_hi> <w_lo> <h_hi> <h_lo> IAC SE`（支援子協商內 `IAC IAC` 跳脫）並轉呼叫 `TeaTerminal.Resize(rows, cols)`；無效或超界維度 MUST 僅記錄日誌而不中斷會話。子協商緩衝超過 `256` bytes 時 MUST 強制捨棄並重置狀態機。

#### Scenario: NAWS 封包同步終端視窗尺寸
- **WHEN** 客戶端送入 `IAC SB NAWS 00 50 00 18 IAC SE`（80×24）
- **THEN** `TeaTerminal.Resize(24, 80)` 被正確觸發

#### Scenario: NAWS 尺寸超界不中斷會話
- **WHEN** 客戶端送入 `IAC SB NAWS 00 00 00 00 IAC SE`（`0x0`）或超過 `maxTerminalDim` 的維度
- **THEN** `TeaTerminal.Resize` 回傳 `ErrInvalidConfig`，過濾器僅記錄日誌而不關閉會話或中斷後續輸入

#### Scenario: 惡意超長子協商安全捨棄並重置
- **WHEN** 輸入包含未以 `IAC SE` 結尾、長度超過 `256` bytes 的子協商後接正常輸入 `"ok"`
- **THEN** 超長子協商被安全捨棄且狀態機重置，後續 `"ok"` 仍正常轉發至 `bubbletea/v2`

### Requirement: Telnet TIMING-MARK 非阻塞回應
當收到 `IAC DO TIMING-MARK`（`0xFF 0xFD 0x06`）時，`TeaTerminal` SHALL 以非阻塞有界方式透過輸出通道排入 `IAC WONT TIMING-MARK`（`0xFF 0xFC 0x06`），避免緩慢消費端阻塞 WebSocket 讀取迴圈。

#### Scenario: 閒置保活 IAC DO TIMING-MARK 回應 IAC WONT TIMING-MARK
- **WHEN** 客戶端送入 `FF FD 06`
- **THEN** `bubbletea/v2` 輸入 pipe 不收到任何位元組，且輸出端非阻塞排入 `FF FC 06`（若輸出佇列已滿則安全略過並記錄日誌，不阻塞寫入）

### Requirement: 依 WebSocket Subprotocol 分流 Telnet 會話與主動初始協商
`web.Gateway` SHALL 透過 `go-kittyd` 的 `SessionFactoryWithInfo` 讀取協商結果：僅當 `info.Subprotocol == "telnet"` 時啟用 `TeaTerminal` 的 Telnet 模式，於連線建立後立即非阻塞排入標準 BBS Telnet 初始協商序列（`IAC WILL ECHO`、`IAC WILL SGA`、`IAC DO NAWS`、`IAC WILL BINARY`、`IAC DO BINARY`）。未協商 `"telnet"` 的瀏覽器 `xterm.js` 會話 MUST NOT 收到任何 Telnet IAC 位元組，維持既有 TrueColor 與原生渲染行為。

#### Scenario: telnet subprotocol 連線主動送出初始 IAC 協商而 xterm.js 不送出
- **WHEN** 客戶端 A 攜帶 `Sec-WebSocket-Protocol: telnet` 升級 `GET /ws`，客戶端 B 未攜帶 `Sec-WebSocket-Protocol` 升級 `GET /ws`
- **THEN** 客戶端 A 於首段輸出收到包含 `IAC WILL ECHO`、`IAC WILL SGA`、`IAC DO NAWS`、`IAC WILL BINARY`、`IAC DO BINARY` 之協商序列；客戶端 B 的輸出串流完全不包含任何 `0xFF` IAC 協商位元組

### Requirement: Telnet 輸出 0xFF 跳脫與輸入 NVT CR-NUL 正規化
在 Telnet 模式下，`TeaTerminal` 的終端畫面輸出路徑 SHALL 將資料流中任何 `0xFF` 位元組跳脫為 `0xFF 0xFF`（不對 Telnet 協定層主動發送或回覆的 IAC 指令雙重跳脫）；輸入過濾器 `telnetIACFilter` SHALL 將 RFC 854 NVT 換行序列 `\r\x00`（含跨 WebSocket frame 分割之 `\r` 與 `\x00`）正規化為單一 `\r`，避免產生多餘 NUL 控制字元。

#### Scenario: 輸出資料 0xFF 跳脫且輸入跨幀 CR-NUL 正規化為 CR
- **WHEN** Telnet 模式會話的終端資料輸出包含原始 `0xFF` 位元組，且客戶端輸入先送 `"abc\r"` 再於下一個 frame 送 `"\x00def"`
- **THEN** 傳往客戶端的二進位資料將該 `0xFF` 編碼為 `0xFF 0xFF`（而 `IAC WONT TIMING-MARK` 維持單一 `0xFF 0xFC 0x06`）；寫入 `bubbletea/v2` 的輸入流為 `"abc\rdef"`，不含 `\x00`

### Requirement: Telnet 模式鎖定 GlyphModeWide 與 ColorLevel16
在 Telnet 模式下，`TeaTerminal` SHALL 以 `tui.WithGlyphMode(tui.GlyphModeWide)` 與 `tui.WithColorLevel(tui.ColorLevel16)` 建立 `tui.Model`，確保登入前後皆維持全形框線與 16 色標準 ANSI，不被帳號於 SSH 或網頁儲存之 `narrow`／`truecolor` 偏好覆蓋。

#### Scenario: Telnet 會話登入前後皆維持寬框與 16 色標準 ANSI
- **WHEN** 客戶端以 `Sec-WebSocket-Protocol: telnet` 連線並登入偏好為 `narrow` 與 `truecolor` 的帳號
- **THEN** 伺服器持續輸出 `GlyphModeWide`（單字元框線 `─`/`│` 與 `▉`/`▇▇` 牌背）與 16 色 ANSI SGR，絕不包含 24-bit TrueColor 序列（`38;2;`／`48;2;`）

### Requirement: Telnet 模式純 VT100 逐列 Diff 渲染與硬體游標定位
在 Telnet 模式下，`TeaTerminal` SHALL 搭配 `tea.WithoutRenderer()` 與純 VT100 逐列 diff 渲染器輸出畫面：首幀或尺寸變更時送出 `\x1b[2J\x1b[H` 重繪，後續僅對內容變動之列由第 1 欄整列輸出 `\x1b[<row>;1H<line>\x1b[0m\x1b[K`，並依 `view.Cursor` 以 `\x1b[<y+1>;<x+1>H` 定位游標；輸出 MUST NOT 含 `CHA`/`VPA`/`ECH`/`?2026h`/`?2027h`/`?1049h` 等進階 CSI。

#### Scenario: 純 VT100 逐列更新不產生進階 CSI 且硬體游標精準對齊
- **WHEN** Telnet 會話渲染首幀後再更新單一輸入列與游標座標
- **THEN** 首幀送出 `\x1b[2J\x1b[H` 並逐列輸出，後續更新僅對變動列送出 `\x1b[<row>;1H<line>\x1b[0m\x1b[K` 與 `\x1b[<y+1>;<x+1>H`，且全程零 `CHA`／`VPA`／`ECH`／`?2026h`／`?2027h`／`?1049h` 序列
