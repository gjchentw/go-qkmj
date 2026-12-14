# Design

## Context

詳見 [proposal.md](./proposal.md) 的動機說明。`go-qkmj` 的 Web 閘道位於 `internal/adapter/web`：
- `gateway.go` 透過 `kittyd.New(kittydCfg)` 啟動 WebSocket 終端。
- `bridge.go` 的 `TeaTerminal` 以 `io.Pipe` 將 WebSocket `BinaryMessage` 轉交 `bubbletea/v2`，並以有界 `outCh chan []byte` 將 TUI 輸出串流回 `go-kittyd`。

既有專案規範（`AGENTS.md`）要求：
- 嚴格分層、`go.work` 開發時絕不提交本地 `replace` 指令；正式發布時由下而上（`go-kittyd` → `go-qkmj`）並確認 `GOWORK=off make check`。
- 錯誤處理遵循 single handling rule、`%w` 包裝與 `slog` 結構化日誌。
- 避免全域狀態與 `init()`，資源皆有明確邊界。

## Goals / Non-Goals

**Goals:**
- 在 `web.Gateway` 預設協商 `Sec-WebSocket-Protocol: telnet`（透過 `go-kittyd` 新欄位 `Config.Subprotocols`）。
- 在 `TeaTerminal.Write` 邊界提供純狀態機、有界緩衝、支援跨 frame 分割的 Telnet IAC 過濾器（`telnetIACFilter`），完整相容 `waterball` 的 `NAWS`/`TTYPE`/`TIMING-MARK` 封包。
- 不對無 `0xFF` 的瀏覽器正常輸入引入額外配置或鎖競爭。

**Non-Goals:**
- 不實作完整 Telnet server 協商狀態機（不主動對 `WILL TTYPE` 送 `DO TTYPE` + `SB TTYPE SEND` 迴圈，也不處理 ECHO / SGA 雙向協商，避免與 `bubbletea/v2` raw mode 衝突）。
- 不處理自簽 TLS 信任問題（`waterball` 端使用 `native-tls` 嚴格驗證，需部署有效憑證或透過反向代理提供 TLS）。
- 不在伺服器端自動猜測／轉換 Big5（`go-qkmj` 規範要求原生 UTF-8，客戶端需將分頁編碼切為 UTF-8）。

## Decisions

### Decision 1: `Subprotocol` 由 `go-kittyd` 協商、`Telnet IAC` 由 `go-qkmj` 處理
- **原因**: `websocket.Upgrader` 封裝於 `go-kittyd`，只有它能回應 `Sec-WebSocket-Protocol`；而 `go-kittyd` 是通用 PTY-over-WS 轉接層，不應預設剝除任意應用的 `0xFF` 位元組。將 `Subprotocols []string` 放在 `go-kittyd`、將 `telnetIACFilter` 放在 `go-qkmj/internal/adapter/web`，職責最清晰且改動最小。
- **替代方案**: 在 `go-qkmj` 內自行包一層 `websocket.Upgrader` 取代 `kittyd.WS`。放棄原因：會重複 `go-kittyd` 的心跳、寫入逾時與 pump 邏輯。

### Decision 2: `telnetIACFilter` 採用純狀態機＋Callback 注入（無 goroutine、無全域狀態）
- **狀態列舉（從 1 開始或明確 Ground/Unknown）**:
  - `iacStateGround`（預設一般資料）
  - `iacStateIAC`（已讀 `0xFF`）
  - `iacStateNegotiate`（已讀 `WILL`/`WONT`/`DO`/`DONT`，等待 1 byte option）
  - `iacStateSB`（已讀 `SB`，等待 option）
  - `iacStateSBData`（子協商資料累積中，上限 `maxSubnegBytes = 256`）
  - `iacStateSBIAC`（子協商內遇到 `0xFF`，辨識 `IAC IAC` 或 `IAC SE`）
- **介面與依賴注入**:
  - 使用 Functional Option `withIACResize(func(rows, cols int) error)` 與 `withIACReply(func([]byte))` 注入 `TeaTerminal.Resize` 與非阻塞 `outCh` 回寫。
  - `TeaTerminal` 以 `writeMu sync.Mutex`（或獨立 `iacMu`）保護 `iacFilter.Process(p)`，確保即使未來有並發 `Write` 也不會產生 data race。
- **快速路徑**:
  - 若 `state == iacStateGround && bytes.IndexByte(p, telnetIAC) == -1`，直接呼叫 `inW.Write(p)`，零額外配置。

### Decision 3: `IAC DO TIMING-MARK` 非阻塞回寫 `outCh`
- **做法**: `onReply` 使用 `select { case t.outCh <- reply: default: t.logger.Debug("dropping telnet IAC reply due to full output queue", ...) }` 非阻塞寫入 `outCh`。
- **原因**: `TeaTerminal.Write` 由 `go-kittyd` 的 `pumpWSToTerminal` 呼叫；若因輸出佇列暫滿而阻塞，可能拖住 WebSocket 讀取迴圈與 `Pong` 處理，造成死鎖或心跳逾時。
- **安全性**: 回寫的 `[]byte{0xFF, 0xFC, 0x06}` 僅有 3 bytes，且必須先 `bytes.Clone` 避免共享切片。

### Decision 4: `WithSubprotocols` 建構期驗證
- **做法**: `WithSubprotocols(subprotocols ...string)` 驗證每個元素：Trim 後若為空、包含 `,`、空白或 RFC 7230 token 非法控制字元（`< 0x21` 或 `> 0x7E`），於 `NewGateway` 建構期回傳包裝 `ErrInvalidConfig` 之錯誤。
- **預設值**: 未呼叫 `WithSubprotocols` 時預設 `[]string{"telnet"}`；若明確呼叫 `WithSubprotocols()`（無參數）則設為 `nil` 停用 subprotocol 回應。

## Risks / Trade-offs

- [超長或畸形 `IAC SB` 沒有 `IAC SE` 結尾] → 硬性限制 `maxSubnegBytes = 256`；超限時丟棄該段子協商、記錄 Debug 日誌並重置回 `iacStateGround`。
- [惡意或舊客戶端送出 `NAWS` `0x0` 或超大尺寸] → 直接重用 `TeaTerminal.Resize(rows, cols)` 既有的 `[minTerminalDim..maxTerminalDim]` 驗證，錯誤僅記錄於單一位置而不中斷連線。
- [跨 repo 發佈風險] → 本地開發透過 `../go.work` 驗證，但正式合併前必須先發佈 `go-kittyd` tag，再將 `go-qkmj/go.mod` 升級至該版本並通過 `GOWORK=off make check`。
- [既有瀏覽器 `xterm.js` 不受影響] → 瀏覽器不送 `Sec-WebSocket-Protocol` 且不送 `0xFF`，分別走「省略標頭」與「零配置快速路徑」。
