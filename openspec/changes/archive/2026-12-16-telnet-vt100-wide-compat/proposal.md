# Proposal

## Why

實測台灣主流 WSS Telnet / BBS 客戶端（如 Waterball、PttChrome、PCMan 等）連上 `go-qkmj` 時，雖然 UTF-8 與基本連線已打通，但畫面出現嚴重排版錯位、右側資訊遭截斷、以及輸入游標偏移等破版問題。經比對 `maplebbs-pharos`（`bbsd.c`／`visio.c`）與實測截圖，根因有三：

1. **模糊寬度字元（East Asian Ambiguous Width）認知落差**：台灣 BBS WSS 客戶端將框線（`─│┌┐╭╮├┤`）與方塊牌背（`█▉▇`）繪製為 2 欄全形，而 `TeaTerminal` 預設使用 `GlyphModeNarrow`（每個 2 欄單位輸出兩個字元如 `──`、`██`、`████`），導致整列被撐成 2 倍寬並溢出 80 欄。
2. **`bubbletea/v2`（`ultraviolet`）渲染器限制**：即使切至 `GlyphModeWide`，`ultraviolet` 的 `ansi.WcWidth`/`GraphemeWidth` 仍把模糊字元當作 1 欄計算局部 diff 與游標跳躍，且在繼承 `xterm*` 環境時會送出許多 BBS 客戶端不支援的進階 CSI（`CHA`/`VPA`/`ECH`/`?2026h`/`?2027h`）與 24-bit TrueColor（`38;2;R;G;B`）。
3. **Telnet 協定層缺口**：伺服器從未於 `subprotocol == "telnet"` 連線建立時主動送出標準 BBS 初始協商（`IAC WILL ECHO`、`IAC WILL SGA`、`IAC DO NAWS`、`IAC WILL/DO BINARY`），亦未對輸出做 `0xFF -> 0xFF 0xFF` 跳脫或正規化輸入端 Telnet NVT `\r\0`。

## What Changes

- **升級引用 `go-kittyd` 並依協商 Subprotocol 分流**：
  - `web.Gateway` 改掛載 `go-kittyd` 的 `SessionFactoryWithInfo`，當 `info.Subprotocol == "telnet"` 時啟用 Telnet 相容模式；非 Telnet 連線（內建瀏覽器 `xterm.js` 前端）完全維持既有 `TrueColor` + `GlyphModeNarrow` + `bubbletea/v2` 原生渲染不變。
- **Telnet 協定層完整化（對齊 `maplebbs-pharos` 與 RFC 854/857/858/1073）**：
  - 僅於 Telnet 模式建立會話時，主動排入初始協商序列：`IAC WILL ECHO`、`IAC WILL SGA`、`IAC DO NAWS`、`IAC WILL BINARY`、`IAC DO BINARY`。
  - 輸出層掛載 `telnetEscapeWriter`，將任何資料位元組 `0xFF` 跳脫為 `0xFF 0xFF`（IAC 指令回覆本身不重複跳脫）。
  - 輸入層 `telnetIACFilter` 於 Telnet 模式正規化 RFC 854 NVT `\r\x00` 為 `\r`，並針對客戶端 `DO/WILL` 常見協商（`ECHO`/`SGA`/`BINARY`/`NAWS`/`TTYPE`）維持穩定無迴圈處理。
- **Telnet 專屬 `GlyphModeWide` + `ColorLevel16` 與純 VT100 逐列 Diff 渲染器**：
  - Telnet 會話建構 `tui.Model` 時明確套用 `tui.WithGlyphMode(tui.GlyphModeWide)` 與 `tui.WithColorLevel(tui.ColorLevel16)`（鎖定覆寫，確保玩家登入後不會被帳號在 SSH／網頁儲存的 `narrow`/`truecolor` 偏好覆蓋而破版）。
  - Telnet 會話啟動 `tea.NewProgram` 時搭配 `tea.WithoutRenderer()` 與精簡的 `telnetVT100Model` 包裝層：在每次 `View()` 取得預先以 `GlyphModeWide` + `ColorLevel16` 排好之 80×24 畫面列與精準硬體游標 `(X, Y)`，以純 VT100 逐列 diff 輸出（首幀／縮放清屏 `\x1b[2J\x1b[H`，變動列一律從第 1 欄整列重寫 `\x1b[<row>;1H<line>\x1b[0m\x1b[K`，最後以 `\x1b[<y+1>;<x+1>H` 精準定位硬體游標），徹底繞開 `ultraviolet` 的模糊寬度局部 diff 漂移與進階 CSI 不相容問題。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更擴充既有 `adapter/web-gateway` 規格。）

### Modified Capabilities

- `adapter/web-gateway`: 新增依 WebSocket 協商結果分流 Telnet 模式（主動送出 `WILL ECHO`/`WILL SGA`/`DO NAWS`/`WILL+DO BINARY`、輸出 `0xFF` 跳脫、輸入 NVT `\r\0` 正規化、鎖定 `GlyphModeWide` + `ColorLevel16`，並以純 VT100 逐列 diff 渲染避免模糊寬度游標與排版漂移）之需求，同時確保內建瀏覽器 `xterm.js` 與 SSH 路徑零退化。

## Impact

- **受影響程式碼**：
  - 上游前置依賴：`go-kittyd`（`ws-session-subprotocol-info` 變更與新 tag 發布後更新 `go-qkmj/go.mod`）。
  - `go-qkmj`：`internal/adapter/web/gateway.go`、`internal/adapter/web/bridge.go`、`internal/adapter/web/telnet_iac.go`、新增 `internal/adapter/web/telnet_vt100.go` 及對應測試；不修改 `internal/rules`、`internal/table`、`internal/lobby`、`internal/tui` 或 `internal/adapter/ssh`。
- **相容性**：
  - 內建瀏覽器 `xterm.js`（`subprotocol == ""`）與 SSH 玩家行為 100% 不變。
  - WSS Telnet 客戶端（Waterball、PttChrome、PCMan 等）開局與遊戲中 80×24 牌桌框線、綠色牌背、右側資訊與輸入游標全面對齊。
