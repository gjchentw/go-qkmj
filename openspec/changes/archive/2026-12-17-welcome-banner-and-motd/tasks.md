# Tasks

## 1. 精簡 TUI 歡迎橫幅與 MOTD 顯示（TDD）

- [x] 1.1 [RED] 擴充 `internal/tui/render_lobby_test.go`，新增／更新測試驗證：
  - `FormatWelcomeBanner(version, nodeName)` 精確回傳 2 行（`連往 go-qkmj 節點 [<nodeName>]  (<version>)` 與 `歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）`），不含原作者姓名，且在 `GlyphModeNarrow` 與 `GlyphModeWide` 下每行顯示寬度皆 `<= 74` 欄；
  - `tui.NewModel` 搭配 `WithMOTDProvider` 時於 2 行歡迎橫幅下方隔一空列顯示 MOTD 各行；未設定或回傳空／全空白切片時不插入多餘空列；
  - 執行 `go test ./internal/tui` 確認失敗。
- [x] 1.2 [GREEN] 更新 `internal/tui/format.go`（`FormatWelcomeBanner`）、`internal/tui/types.go`（`WithMOTDProvider`）與 `internal/tui/model.go`（於啟動時呼叫提供者並附加 MOTD）；執行 `make test-race` 確認全套件綠燈。

## 2. 預設 `motd.txt`、閘道透傳與 `cmd/qkmj` 熱重載（TDD）

- [x] 2.1 [RED] 擴充 `internal/adapter/ssh/gateway_test.go`、`internal/adapter/web/bridge_test.go`、`internal/adapter/web/gateway_test.go` 與 `cmd/qkmj/main_test.go`：
  - 驗證 `ssh.WithMOTDProvider`、`web.WithMOTDProvider`、`web.WithBridgeMOTDProvider` 將動態 MOTD 內容渲染至新連線畫面；
  - 驗證 `parseConfig` 解析 `--motd-file` 與 `QKMJ_MOTD_FILE`（預設 `"motd.txt"`、明確空字串停用、旗標優先）；
  - 驗證 `newFileMOTDProvider` 熱重載更新（無須重啟）、超過 8 KiB／16 列安全截斷、過濾 `ESC`／`NUL` 等 ASCII 控制字元，以及檔案不存在時安全回傳 `nil` 不影響連線；
  - 執行 `go test ./internal/adapter/... ./cmd/qkmj` 確認失敗。
- [x] 2.2 [GREEN] 新增根目錄預設 `motd.txt`，實作 `ssh.WithMOTDProvider`、`web.WithMOTDProvider`、`web.WithBridgeMOTDProvider` 與 `cmd/qkmj/main.go` 之 `--motd-file`／`QKMJ_MOTD_FILE` 及 `newFileMOTDProvider`（注入 `--local-tui`、SSH 與 Web 閘道），並更新 `Dockerfile` 與 `compose.yaml` 納入 `/motd.txt`；執行 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 檢視命名、GoDoc、圈複雜度與 `use-modern-go` 風格，同步更新 `docs/deployment.md` 補上 `--motd-file`／`QKMJ_MOTD_FILE` 與預設 `motd.txt` 熱重載說明；再跑 `make test-race`。

## 3. Pre-Archive 品質閘門與審查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`golangci-lint`（0 issues）與總覆蓋率（>= 90%）全數通過，且 `go.mod` 無本機 `replace` 指令。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical／High 問題。

## Workflow follow-up

- 審查與品質閘門通過後，執行 `openspec archive welcome-banner-and-motd --yes` 同步更新 `openspec/specs/tui/table-canvas/spec.md` 與 `openspec/specs/adapter/node-runtime/spec.md` 並封存變更。
- 提交變更並推送至遠端分支，確認 `git status --short` 乾淨。
