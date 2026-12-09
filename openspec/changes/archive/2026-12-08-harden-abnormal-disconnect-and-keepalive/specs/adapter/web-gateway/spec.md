# adapter/web-gateway Spec Delta

## MODIFIED Requirements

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
