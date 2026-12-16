# Tasks

## 1. 上游 `go-kittyd` 依賴對齊與 Telnet 協定層補強（TDD）

- [x] 1.1 確認 `go-kittyd` 之 `ws-session-subprotocol-info` 已完成並發布新版 tag，更新 `go-qkmj/go.mod` 與 `go.sum`（嚴禁加入 `replace` 指令），驗證 `GOWORK=off go test ./internal/adapter/web/...` 可編譯通過。
- [x] 1.2 [RED] 擴充 `internal/adapter/web/telnet_iac_test.go`，新增單元測試涵蓋：輸出 `telnetEscapeWriter` 將 `0xFF` 跳脫為 `0xFF 0xFF`（無 `0xFF` 零配置快路徑）、輸入 `telnetIACFilter` 啟用 NVT CR-NUL 正規化時將單幀與跨幀 `\r\x00` 轉為 `\r`（未啟用時原樣保留），以及初始協商位元組序列（`WILL ECHO`、`WILL SGA`、`DO NAWS`、`WILL BINARY`、`DO BINARY`）；執行 `go test ./internal/adapter/web` 確認失敗。
- [x] 1.3 [GREEN] 更新 `internal/adapter/web/telnet_iac.go` 實作 `telnetEscapeWriter`、`withIACNormalizeCRNUL` 與 `telnetInitNegotiation`；執行 `make test-race` 確認綠燈。

## 2. 純 VT100 逐列 Diff 渲染器與 Subprotocol 分流（TDD）

- [x] 2.1 [RED] 新增 `internal/adapter/web/telnet_vt100_test.go` 並擴充 `internal/adapter/web/bridge_test.go` 與 `internal/adapter/web/gateway_test.go`：
  - 驗證 `telnetVT100Model` 首幀送出 `\x1b[2J\x1b[H` 並逐列輸出、後續僅重繪變動列（`\x1b[<row>;1H<line>\x1b[0m\x1b[K`）、精準輸出硬體游標 `\x1b[<y+1>;<x+1>H` 與隱藏／顯示切換，且零 `?2026h`／`?2027h`／`?1049h`／`CHA`／`VPA`／`ECH` 序列；
  - 驗證 `WithTelnetMode(true)` 時 `TeaTerminal` 主動送出初始 IAC 協商、套用 `GlyphModeWide` + `ColorLevel16`（登入後即使帳號偏好為 `narrow`/`truecolor` 仍維持寬框與 16 色，零 `38;2;`／`48;2;`）、並正常轉發 `sessionCloser.Close`；
  - 驗證 `web.Gateway` 透過 `SessionFactoryWithInfo` 分流：`Sec-WebSocket-Protocol: telnet` 連線進入 Telnet 模式（收到初始 IAC + 寬框 16 色 VT100 畫面），未帶 subprotocol 的 `xterm.js` 連線不收到任何 IAC 位元組且維持原樣；
  - 執行 `go test ./internal/adapter/web` 確認失敗。
- [x] 2.2 [GREEN] 新增 `internal/adapter/web/telnet_vt100.go` 實作 `telnetVT100Model` 與純 VT100 逐列 diff 渲染器，並更新 `internal/adapter/web/bridge.go`（`WithTelnetMode`、`tea.WithoutRenderer()`、`telnetEscapeWriter`、初始 IAC 排入、`GlyphModeWide`+`ColorLevel16`）與 `internal/adapter/web/gateway.go`（掛載 `SessionFactoryWithInfo` 依 `info.Subprotocol` 分流）；執行 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 檢視新增與修改函式之圈複雜度、併發安全性、命名與 `use-modern-go` 風格，確認零 goroutine 洩漏與零冗餘配置；再跑 `make test-race`。

## 3. Pre-Archive 品質閘門與審查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`golangci-lint`（0 issues）與總覆蓋率（>= 90%）全數通過，且 `go.mod` 無本機 `replace` 指令。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical／High 發現。

## Workflow follow-up

- 審查與品質閘門全數通過後，執行 `openspec archive telnet-vt100-wide-compat --yes` 同步更新 `openspec/specs/adapter/web-gateway/spec.md` 並封存變更。
- 提交變更並推送至遠端分支，確認 `git status --short` 乾淨。
