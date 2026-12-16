# Design

## Context

從 4 張 Waterball 實測截圖與 `maplebbs-pharos`（`bbsd.c`／`visio.c`）對照分析已確認：台灣 BBS WSS Telnet 客戶端將 East Asian Ambiguous 字元（`─│┌┐╭╮├┤█▉▇`）一律繪製為 2 欄全形，而 `go-qkmj` 目前的 `TeaTerminal` 預設採 `GlyphModeNarrow`、`ColorLevelTrueColor` 與 `bubbletea/v2` 的 `ultraviolet` 渲染器（不支援 Ambiguous=2 寬度計算，且繼承主機 `TERM` 送出 `CHA`/`VPA`/`ECH`/`?2026h` 等進階序列），加上未在 `subprotocol == "telnet"` 時送出初始 Telnet IAC 協商（動機見 `proposal.md - Why`）。

`internal/tui` 已完整支援 `tui.WithGlyphMode(tui.GlyphModeWide)`、`tui.WithColorLevel(tui.ColorLevel16)`（皆設 `glyphOverride`/`colorOverride = true` 防止登入覆寫），且 `tui.Model.View()` 會回傳以該寬度與色階排好之 80×24 畫面字串與精準 `(Cursor.X, Cursor.Y)`。`bubbletea/v2` 原生提供 `tea.WithoutRenderer()`，會在停用 `ultraviolet` 輸出的同時維持完整輸入解析、事件迴圈與每幀呼叫 `model.View()`。

## Goals / Non-Goals

**Goals:**
- 透過 `go-kittyd` 新增的 `SessionFactoryWithInfo` 精確辨識 `subprotocol == "telnet"`，讓內建瀏覽器 `xterm.js` 與 SSH 路徑 100% 維持原狀。
- 在 Telnet 模式下補齊標準 BBS 初始 IAC 協商、輸出 `0xFF` 跳脫與輸入 NVT `\r\0` 正規化。
- 在 Telnet 模式下以 `GlyphModeWide` + `ColorLevel16` + 純 VT100 逐列 diff 渲染器，徹底消除模糊寬度字元造成的畫面破版與游標偏移。

**Non-Goals:**
- 不修改 `internal/rules`、`internal/table`、`internal/lobby`、`internal/tui` 或 `internal/adapter/ssh`。
- 不在伺服器端實作 Big5 轉碼（維持 `AGENTS.md` 原生 UTF-8 不變量；實測 Waterball 等現代 WSS client 已原生支援 UTF-8）。
- 不實作複雜的 Telnet `TTYPE` 輪詢阻塞握手（像 `maplebbs-pharos` 早期 `select(1s)` 會拖慢連線；我們以非阻塞排入初始協商即可）。

## Decisions

### 1. Telnet 模式啟用開關：`WithTelnetMode(enabled bool)` BridgeOption

- `web.Gateway` 使用 `kittyd.Config.SessionFactoryWithInfo` 建立會話，當 `strings.EqualFold(info.Subprotocol, "telnet")` 時傳入 `WithTelnetMode(true)` 給 `NewTeaTerminal`。
- 非 Telnet 會話（`info.Subprotocol == ""` 等）`telnetMode == false`：
  - 不送出任何初始 IAC 協商。
  - 輸出不套用 `0xFF` 跳脫。
  - `tui.Model` 維持預設 `GlyphModeNarrow` + `ColorLevelTrueColor`，`tea.Program` 維持原生 `cursedRenderer`。
  - 輸入仍保留既有 `telnetIACFilter` 的安全相容性（ground 狀態無 `0xFF` 時零配置直接透傳）。

### 2. Telnet 協定層設計（對齊 `maplebbs-pharos` 與 RFC 854/857/858/1073）

- **初始主動協商**：`telnetMode == true` 時，於 `NewTeaTerminal` 啟動 `t.run` 前立即呼叫 `t.enqueueIACReply(telnetInitNegotiation)` 排入：
  ```go
  var telnetInitNegotiation = []byte{
      telnetIAC, telnetWILL, telnetOptEcho,   // 0xFF 0xFB 0x01: server handles echo (disable client local echo)
      telnetIAC, telnetWILL, telnetOptSGA,    // 0xFF 0xFB 0x03: character-at-a-time mode
      telnetIAC, telnetDO, telnetOptNAWS,     // 0xFF 0xFD 0x1F: request client window size updates
      telnetIAC, telnetWILL, telnetOptBinary, // 0xFF 0xFB 0x00: 8-bit clean server->client
      telnetIAC, telnetDO, telnetOptBinary,   // 0xFF 0xFD 0x00: 8-bit clean client->server
  }
  ```
- **輸出 `0xFF` 跳脫**：新增小型 `telnetEscapeWriter` 包在 `outW` 外層（只包終端畫面資料流，不包 `enqueueIACReply`），遇到 `0xFF` 時寫出 `0xFF 0xFF`；無 `0xFF` 時零配置直接轉發底層 writer。
- **輸入 NVT `\r\x00` 正規化**：於 `telnetIACFilter` 加入 `normalizeCRNUL bool` 選項（`telnetMode == true` 啟用），記錄 `prevCR bool`：若前一個乾淨資料位元組為 `\r` 且當前位元組為 `\x00`，丟棄該 `\x00`（支援跨 WebSocket frame 分割的 `\r` 與 `\x00`）。

### 3. 純 VT100 逐列 Diff 渲染器（`internal/adapter/web/telnet_vt100.go`）

```text
tui.Model (GlyphModeWide + ColorLevel16)
    |
    v  View() -> tea.View{Content: "row0\nrow1\n...", Cursor: &{X, Y}}
telnetVT100Model (tea.Model wrapper, used with tea.WithoutRenderer())
    |
    v  per-row diff against prevLines []string
    |  - first frame or line count / size change: "\x1b[2J\x1b[H" + all rows
    |  - changed row i: "\x1b[<i+1>;1H" + line + "\x1b[0m\x1b[K"
    |  - cursor: "\x1b[<Y+1>;<X+1>H" (plus \x1b[?25h / \x1b[?25l on visibility toggle)
    |
    v  telnetEscapeWriter -> boundedWriter -> outCh -> WebSocket BinaryMessage
```

- **為何不用 `ultraviolet` + `TERM=vt100` 就好？**
  - 即使設 `TERM=vt100` 關閉 `CHA`/`VPA`/`ECH`，`ultraviolet` 的 `ScreenBuffer` 與 diff 引擎仍硬編碼 `ansi.WcWidth`（將 `─`、`│`、`▉`、`▇` 算成寬度 1）。當某列只有右半部文字更新（例如打字輸入帳號、或更新右側分數）時，`ultraviolet` 會跳過左側的 `│`/`▇▇` 並用 `CUP` 跳到錯誤欄位，游標與局部重繪依然會漂移。
  - 透過 `tea.WithoutRenderer()` + `telnetVT100Model` 逐列整列重寫（永遠從 `col 1` 寫到行尾 `\x1b[0m\x1b[K`），整列的每個字元都由客戶端從第 1 欄連續排版，**完全不會產生任何行內欄數估算落差**；而硬體游標座標 `(Cursor.X, Cursor.Y)` 由 `tui.Canvas` 依 `GlyphModeWide` 精確計算，直接送 `\x1b[<Y+1>;<X+1>H` 即可 100% 精準對齊！
- **效能與頻寬**：80×24 畫面每次更新通常僅變動 1–4 列（每列 ~100–250 bytes），遠小於 1 KB，與 MapleBBS `visio.c` 相同等級，毫無效能壓力。
- **生命週期相容**：`telnetVT100Model` 實作 `sessionCloser` 轉發至底層 `tui.Model.Close`，確保斷線、背壓與 `Shutdown` 清理流程與既有行為完全一致。

## Risks / Trade-offs

- **[風險] 若有少數非台灣 BBS 的標準 `xterm` 客戶端刻意帶 `Sec-WebSocket-Protocol: telnet` 連線，其模糊寬度為 1 欄** → **緩解**：`Sec-WebSocket-Protocol: telnet` 在實務上幾乎專用於 BBS WSS 客戶端（Waterball、PttChrome 等）；一般瀏覽器或 `xterm.js` 不帶此 subprotocol，走預設 `GlyphModeNarrow` + `TrueColor`。
- **[風險] `tea.WithoutRenderer()` 下 `bubbletea/v2` 是否仍會呼叫 `View()`** → **已於原始碼驗證**：`bubbletea/v2@v2.3.0/tea.go:1009` 的 `Program.render` 對 `nilRenderer` 仍照常呼叫 `model.View()`，且會於實作階段補齊完整端對端整合測試鎖定此契約。
- **[風險] 跨 repo 依賴順序** → **緩解**：先完成 `go-kittyd` 的 `ws-session-subprotocol-info` 並發布新 tag（如 `v0.3.2`），再更新 `go-qkmj/go.mod`（不留 `replace`）並驗證 `GOWORK=off make check`。
