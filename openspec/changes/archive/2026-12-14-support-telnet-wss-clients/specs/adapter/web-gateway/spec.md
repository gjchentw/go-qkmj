# Spec Delta

## ADDED Requirements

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
