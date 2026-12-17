# Design

## Context

`internal/tui/format.go` 的 `FormatWelcomeBanner(version, nodeName)` 目前直接將原版作者姓名放於歡迎畫面；在未獲原作者明確同意前，這對原作者可能造成冒犯。本設計將內建歡迎橫幅精簡為客觀 2 行，並以儲存庫預設 `motd.txt` 搭配可熱重載的 MOTD 機制呈現開源重製與專案／發展史連結（動機見 `proposal.md - Why`）。

## Goals / Non-Goals

**Goals:**
- 將 `FormatWelcomeBanner` 精簡為不涉及原作者姓名的 2 行客觀資訊，並透過預設 `motd.txt` 提供開源重製與原始碼／發展史連結。
- 透過依賴注入（`func() []string`）實作經典 `news.txt` 風格的熱重載 MOTD，維持 `internal/tui` 零檔案 I/O 耦合與既有單向分層不變量。
- 確保 MOTD 檔案讀取有界（8 KiB / 16 列）且過濾危險終端控制字元，避免大檔案或惡意 ANSI 跳脫序列破壞 80×24 畫布。

**Non-Goals:**
- 不實作資料庫持久化 MOTD 或遊戲內管理員即時編輯 MOTD 指令。
- 不修改登入後的 `FormatLoginGreeting` 問候語與 VIP 等級顯示格式。
- 不修改 `internal/rules`、`internal/table`、`internal/lobby` 或 `internal/store`。

## Decisions

### 1. 精簡 2 行歡迎橫幅 + 預設 `motd.txt`

- **`FormatWelcomeBanner(version, nodeName)`**：
  ```text
  連往 go-qkmj 節點 [<nodeName>]  (<version>)
  歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）
  ```
- **儲存庫預設 `motd.txt`**：
  ```text
  ※ 本站為開源重製作品，原始碼與 QKMJ 發展史：https://github.com/gjchentw/go-qkmj
  ```
- 兩者於 `GlyphModeNarrow` 與 `GlyphModeWide` 下皆控制在 74 欄以內，無不自然折行；站長可自由修改或掛載自訂 `motd.txt` 而不需重新編譯。

### 2. MOTD 注入介面：`func() []string`（跨層零 I/O 耦合）

- `internal/tui` 新增 `WithMOTDProvider(fn func() []string) Option`（`nil` 視為不啟用）。
- `internal/adapter/ssh.Gateway` 新增 `WithMOTDProvider(fn func() []string) Option`。
- `internal/adapter/web.Gateway` 新增 `WithMOTDProvider(fn func() []string) Option`，`TeaTerminal` 新增 `WithBridgeMOTDProvider(fn func() []string) BridgeOption`。
- 每個新連線建立 `tui.Model` 時即時呼叫一次提供者；若回傳非空白行，於 2 行歡迎橫幅下方插入一空列後逐行 `appendMessage`。

### 3. `cmd/qkmj` 熱重載純文字 MOTD 讀取器與容器預設

- CLI 旗標 `--motd-file` 與環境變數 `QKMJ_MOTD_FILE`：
  - 未設定環境變數時預設為 `"motd.txt"`（對齊 `--store-dsn` 預設 `"qkmj.db"` 慣例）。
  - 若明確設定 `QKMJ_MOTD_FILE=""` 或 `--motd-file=""` 則完全停用（零檔案 I/O）。
- `newFileMOTDProvider(path string, logger *slog.Logger) func() []string` 實作安全邊界：
  - 每次呼叫開啟檔案並以 `io.LimitReader(f, maxMOTDBytes)` 限制最多讀取 `8192` 位元組。
  - 正規化 `\r\n` → `\n` 並逐行切分，最多保留 `16` 列，並裁切尾部純空白列。
  - 過濾所有 ASCII 控制字元（`< 0x20` 與 `0x7F`，`\t` 轉為兩個空白），避免 `ESC`（`0x1B`）注入任意終端跳脫序列。
  - 檔案不存在或無法讀取時記錄 `Debug`／`Warn` 日誌並回傳 `nil`，絕不影響啟動或連線。
- **容器支援**：`Dockerfile` 複製 `motd.txt` 至 `/motd.txt`（`WORKDIR /` 下預設 `"motd.txt"` 即可命中，亦於 `compose.yaml` 明確標註 `QKMJ_MOTD_FILE: ${QKMJ_MOTD_FILE:-/motd.txt}` 方便維運者以 volume 掛載自訂公告檔）。

## Risks / Trade-offs

- **[風險] 測試在非 repo 根目錄執行時找不到預設 `motd.txt`** → **緩解**：檔案不存在時 `newFileMOTDProvider` 靜默降級回傳 `nil`，不影響任何現有或新測試。
- **[風險] 既有測試對 `FormatWelcomeBanner` 檢查 `len(lines) >= 3`** → **緩解**：`internal/tui/render_lobby_test.go:105` 目前斷言 `len(lines) < 3`，實作階段須同步更新該測試為精確 2 行驗證。
