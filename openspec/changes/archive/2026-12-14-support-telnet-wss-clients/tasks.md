# Tasks

## 1. Telnet IAC 串流過濾器（TDD）

- [x] 1.1 [RED] 新增 `internal/adapter/web/telnet_iac_test.go`，以表格驅動測試涵蓋：
  - 一般不含 `0xFF` 的 UTF-8／ASCII 輸入直接通過（零額外修改）
  - `waterball` 連線初始化封包（`FF FB 1F FF FA 1F 00 50 00 18 FF F0 FF FB 18`）混雜 `"abc"` 時，僅 `"abc"` 進入輸出並觸發 `onResize(24, 80)`
  - `WILL`/`WONT`/`DO`/`DONT`、雙位元組指令（`IAC NOP` 等）與跨 chunk 分割之 IAC 序列（含 `IAC SB NAWS` 與 `IAC DO TIMING-MARK`）
  - `IAC IAC`（`0xFF 0xFF`）於一般資料及子協商內皆正確還原
  - `IAC DO TIMING-MARK`（`0xFF 0xFD 0x06`）觸發 `onReply([]byte{0xFF, 0xFC, 0x06})`
  - 超長未結尾 `IAC SB`（> `256` bytes）安全丟棄並重置狀態機，後續正常輸入仍可通過
  - `onResize` 回傳錯誤（例如 `0x0` 或超界維度）時不中斷後續資料處理
- [x] 1.2 [GREEN] 新增 `internal/adapter/web/telnet_iac.go`，實作無全域狀態、無 goroutine 之 `telnetIACFilter`（Functional Options `withIACResize`、`withIACReply`、明確 `iacState` enum 從 1 開始、`bytes.IndexByte` 快速路徑、`maxSubnegBytes = 256` 上限、單一錯誤處理原則）
- [x] 1.3 [REFACTOR] 檢視 modern Go 用法與註解，執行 `make test-race` 確認全數通過

## 2. 整合至 `TeaTerminal` 橋接層（TDD）

- [x] 2.1 [RED] 在 `internal/adapter/web/bridge_test.go` 新增測試，驗證：
  - 透過 `TeaTerminal.Write` 送入 `waterball` `init_naws` 與 `"ok"` 時，僅 `"ok"` 進入 `bubbletea/v2` pipe 且觸發視窗尺寸更新
  - `TeaTerminal.Write` 收到 `FF FD 06` 時，非阻塞排入 `FF FC 06` 至 `outCh`；當 `outCh` 已滿時不阻塞且不 panic
  - 併發呼叫 `TeaTerminal.Write` 與 `Close` 無 data race
  - `NAWS` 送入無效維度（如 `0x0`）時僅記錄日誌而不關閉會話
- [x] 2.2 [GREEN] 於 `internal/adapter/web/bridge.go` 整合 `telnetIACFilter` 至 `TeaTerminal`，以互斥鎖保護狀態機並透過 `select` 非阻塞回寫 `TIMING-MARK` 回應（`bytes.Clone` 避免共享切片）
- [x] 2.3 [REFACTOR] 執行 `make test-race` 確認全數通過

## 3. `web.Gateway` 預設協商 `telnet` subprotocol（TDD）

- [x] 3.1 [RED] 在 `internal/adapter/web/gateway_test.go` 新增測試，驗證：
  - 預設 `NewGateway` 對帶 `Sec-WebSocket-Protocol: telnet` 的 `wss://` 升級請求（`/` 與 `/ws`）回傳 HTTP `101` 與 `Sec-WebSocket-Protocol: telnet`
  - 瀏覽器未帶 `Sec-WebSocket-Protocol` 時仍回傳 HTTP `101`（不含該標頭）
  - `WithSubprotocols()` 可停用協商；傳入空白或含逗號／控制字元之非法 subprotocol 於建構期回傳包裝 `ErrInvalidConfig` 之錯誤
  - 端對端模擬 `waterball` 連線（`Origin: https://term.ptt.cc` + `Sec-WebSocket-Protocol: telnet` + `init_naws` + `IAC DO TIMING-MARK`）可穩定維持連線並收到 `FF FC 06` 回應與 TUI 畫面
- [x] 3.2 [GREEN] 於 `internal/adapter/web/gateway.go` 新增 `WithSubprotocols(subprotocols ...string)`（含 RFC 7230 token 驗證），預設 `[]string{"telnet"}`，並傳入 `kittyd.Config.Subprotocols`
- [x] 3.3 [REFACTOR] 執行 `make test-race` 確認全數通過

## 4. 跨 repo 驗證與 Pre-Archive Gate

- [x] 4.1 確認 `go.mod` 無任何本地 `replace` 指令；先完成 `go-kittyd` 變更驗證與發版後，再於 `go-qkmj` 更新 `go-kittyd` 版本
- [x] 4.2 執行 `make check` 與 `GOWORK=off make check` 並通過覆蓋率門檻
- [x] 4.3 執行 5-axes `code-review-and-quality` 檢視完整 `git diff` 並修復所有 Critical/High 問題
