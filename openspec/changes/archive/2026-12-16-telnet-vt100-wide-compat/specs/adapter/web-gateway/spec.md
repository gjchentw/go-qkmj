# Spec Delta

## ADDED Requirements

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
