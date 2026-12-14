# Proposal

## Why

如 `waterball` 等 BBS `wss://` 客戶端連線至 `go-qkmj` 時，會在 WebSocket 握手階段攜帶 `Sec-WebSocket-Protocol: telnet`，且在連線建立後與閒置期間送出 Telnet IAC 控制位元組（例如 `NAWS`、`TTYPE` 與 `IAC DO TIMING-MARK`）。目前 `go-qkmj` 不會回傳 `Sec-WebSocket-Protocol: telnet`，且會將 Telnet IAC raw bytes 直接當作鍵盤輸入送進 `bubbletea/v2`，影響跨客戶端相容性與輸入正確性。

## What Changes

- 透過 `go-kittyd` 新增的 `Config.Subprotocols` 欄位，讓 `web.Gateway` 預設協商並回傳 `Sec-WebSocket-Protocol: telnet`（並提供 `WithSubprotocols(subprotocols ...string)` Functional Option 供覆寫或停用）。
- 於 `internal/adapter/web` 新增純狀態機 `telnetIACFilter`，在 `TeaTerminal.Write` 邊界過濾並解析跨 WebSocket frame 分割之 Telnet IAC 指令（RFC 854 / 855 / 860 / 1073）：
  - 剝除 `WILL`／`WONT`／`DO`／`DONT` 與單雙位元組 IAC 指令，防止控制碼進入 `bubbletea/v2` 輸入 pipe。
  - 支援 `IAC IAC`（`0xFF 0xFF`）還原為單一位元組 `0xFF`。
  - 支援 `IAC SB NAWS <w_hi> <w_lo> <h_hi> <h_lo> IAC SE` 解析視窗尺寸並轉呼叫既有 `TeaTerminal.Resize(rows, cols)`。
  - 對 `IAC DO TIMING-MARK`（`0xFF 0xFD 0x06`）回送 `IAC WONT TIMING-MARK`（`0xFF 0xFC 0x06`）。
  - 對非法的超長子協商（subnegotiation）設硬性緩衝上限，避免記憶體無界增長或卡死。
- 一般不含 `0xFF` 的 UTF-8／ASCII 鍵盤輸入走零配置（zero-copy）快速路徑。
- 不含破壞性變更；既有瀏覽器 `xterm.js` 與 SSH 終端行為完全維持不變。

## Capabilities

### New Capabilities

（無）

### Modified Capabilities

- `adapter/web-gateway`: 擴充 WebSocket 連線相容性要求，涵蓋預設 `Sec-WebSocket-Protocol: telnet` 協商與可組態覆寫，以及 `TeaTerminal` 輸入邊界的串流式 Telnet IAC 過濾、NAWS 尺寸同步與 `TIMING-MARK` 回應。

## Impact

- 受影響程式碼：
  - `internal/adapter/web/gateway.go`（新增 `WithSubprotocols` 選項並傳遞 `Subprotocols` 至 `kittyd.Config`）
  - `internal/adapter/web/bridge.go`（整合 `telnetIACFilter` 至 `TeaTerminal.Write`，必要時支援有界 IAC 回覆寫入 `outCh`）
  - `internal/adapter/web/telnet_iac.go`（新增串流狀態機與相關常數／選項）
  - 對應單元與整合測試（`telnet_iac_test.go`、`bridge_test.go`、`gateway_test.go`）
- 上游相依：依賴 `go-kittyd` 變更 `ws-subprotocol-negotiation` 新增之 `kittyd.Config.Subprotocols []string`。正式發版須依 `AGENTS.md` 規範由下而上發佈（`go-kittyd` tag → 更新 `go-qkmj/go.mod` → 驗證 `GOWORK=off make check`）。
