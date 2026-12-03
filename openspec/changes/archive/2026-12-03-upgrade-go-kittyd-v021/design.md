# Design

## Context

`go-qkmj` 的 `internal/adapter/web` 透過 `github.com/gjchentw/go-kittyd/frontend` 與 `github.com/gjchentw/go-kittyd/pkg/kittyd` 供應瀏覽器終端資產與 WebSocket 服務，並透過 `TeaTerminal` 以純進程內管線驅動 `bubbletea/v2`。參見 `proposal.md`；實機 Headless Chrome 驗收揭露兩個獨立根因：
1. `go-kittyd v0.2.0` 的 `esbuild 0.25.12` 降級 bug（`evanw/esbuild#4508`）已於上游 `go-kittyd v0.2.1` 根治。
2. `charm.land/bubbletea/v2` 在 `p.ttyInput == nil` 且非 Windows 時會啟用 `mapNl = true`（`tea.go:1206`），假設底層輸送具 POSIX PTY `ONLCR`（`\n` → `\r\n`，如同 `charm.land/ssh.NewPtyWriter`）；然而 `TeaTerminal` 直接將 `boundedWriter` 輸出送往 `xterm.js`（`convertEol: false`），導致裸 `\n` 不回車而把登入標題與提示列擠到最右側。

## Goals / Non-Goals

**Goals:**
- 將 `go.mod` / `go.sum` 的 `github.com/gjchentw/go-kittyd` 乾淨升級至 `v0.2.1`（不寫任何 `replace` 指令）。
- 在 `internal/adapter/web/bridge.go` 新增輕量 `onlcrWriter` 包裝 `boundedWriter`，將單獨 `\n` 轉為 `\r\n`（保留既有 `\r\n` 不重複、跨 chunk `\r` + `\n` 邊界安全、回傳原始 `len(p)` 遵守 `io.Writer` 契約、無 `\n` 時走零配置快速路徑）。
- 在 `internal/adapter/web/gateway_test.go` 新增內嵌前端 bundle 防呆測試，並於 `internal/adapter/web/bridge_test.go` 新增 `onlcrWriter` 單元測試與 `TeaTerminal` 輸出驗證。
- 以真實 TLS `go-qkmj` 伺服器（`GOWORK=off` 獨立編譯）搭配 Headless Chrome 實測 `https://localhost:8443`，以視覺截圖與 DOM/WebSocket 斷言確認 Console 零 `ReferenceError` 且登入畫面文字、框線與 `請輸入帳號：` 完整置中顯示。

**Non-Goals:**
- 不在 `go-kittyd` 的 `xterm.js` 強制開啟 `convertEol: true`（避免破壞 `OSCommandTerminal` 或真實 PTY 原始模式 TUI 應用）。
- 不修改 `internal/adapter/web` 的 TLS 憑證、Same-Origin CSWSH 或路由設計。
- 不修改 `go-qkmj` 其他相依套件版本。

## Decisions

### Decision 1：先在 `GOWORK=off` 跑 TDD RED，再升級 `go.mod` 轉 GREEN
- **做法**：於 `GOWORK=off` 下先驗證新增的 `TestGateway_ServedFrontendBundleHasNoRequestModeBug` 對鎖檔 `v0.2.0` 精準失敗，再執行 `GOWORK=off go get github.com/gjchentw/go-kittyd@v0.2.1 && GOWORK=off go mod tidy` 並以雙模式 `make test-race` 驗證轉綠。

### Decision 2：於 `TeaTerminal` 輸出層以 `onlcrWriter` 實作 POSIX PTY `ONLCR`（而非修改 `go-kittyd`）
- **做法**：於 `internal/adapter/web/bridge.go` 定義 `onlcrWriter{mu sync.Mutex, w io.Writer, prevCR bool}` 包裝 `boundedWriter` 並傳入 `tea.WithOutput(newONLCRWriter(outW))`：
  - 若 `len(p) == 0`，回傳 `0, nil`。
  - 若 `!bytes.Contains(p, []byte{'\n'})`，記錄 `prevCR = p[len(p)-1] == '\r'` 並直接透傳 `w.Write(p)`（零額外配置）。
  - 若含 `\n`，掃描 `p` 將每個未緊接在 `\r` 後的 `\n` 補上 `\r`，更新 `prevCR`，呼叫 `w.Write(buf)`，成功時回傳 `len(p), nil`（嚴格遵守 `io.Writer` 不可回傳大於 `len(p)` 之契約）。
- **原因**：問題出在 `TeaTerminal` 模擬 PTY 給 `bubbletea/v2` 卻未提供 POSIX `ONLCR`，與 `charm.land/ssh.NewPtyWriter` 定位完全一致；在 `bridge.go` 修復既維持 `go-kittyd` 通用純潔性，又能跨平台相容（Windows 上 `\r\n` 不會重複加 `\r`）。

### Decision 3：實機 Headless Chrome 視覺截圖 + DOM 驗證
- **做法**：以 `GOWORK=off go build` 編譯獨立 `qkmj` 二進位檔，於 `https://localhost:8443` 啟動自簽 TLS 服務，以 Headless Chrome 開啟並驗證：
  1. 零 `pageerror` / `ReferenceError`、零 `console.error`；
  2. `/ws` 成功建立並完成 DECRPM 2026/2027 回覆；
  3. 截圖視覺確認與 DOM 緩衝區皆完整顯示登入框線、節點名稱、歡迎訊息與 `請輸入帳號：` 提示列，無右側溢出錯位。

## Risks / Trade-offs

- **[Risk] 跨 chunk 寫入 `\r` 與 `\n` 若未記錄狀態會變成 `\r\r\n`**
  → **Mitigation**：`onlcrWriter` 以 `prevCR` 跨呼叫追蹤最後一個位元組是否為 `\r`，並以單元測試覆蓋跨 chunk 案例。
- **[Risk] `onlcrWriter` 回傳擴充後的 `len(buf)` 會違反 `io.Writer` 契約造成呼叫端 panic 或錯亂**
  → **Mitigation**：成功寫入後一律回傳原始 `len(p), nil`，錯誤時回傳 `0, err`，並以單元測試驗證回傳長度等於輸入長度。
