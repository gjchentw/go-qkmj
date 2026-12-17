# Proposal

## Why

目前玩家連上 `go-qkmj` 時，大廳啟動歡迎橫幅（`FormatWelcomeBanner`）直接將原版作者姓名列於歡迎畫面上；考量本專案未獲原作者正式同意，在重製作品的歡迎畫面主動掛上原作者姓名可能造成冒犯與越界。因此應將內建歡迎橫幅精簡為純粹客觀的 2 行節點與重製作品資訊，並將開源重製與原始碼／發展史連結移至可替換的預設 MOTD 純文字檔，同時補齊原版 QKMJ 伺服器（`mjgps.c` `news.txt`）經典的熱重載 MOTD 公告功能。

## What Changes

- **精簡連線歡迎橫幅（`internal/tui`）**：
  - 更新 `FormatWelcomeBanner(version, nodeName)` 為客觀精簡的 2 行文案（移除原作者姓名）：
    ```text
    連往 go-qkmj 節點 [<nodeName>]  (<version>)
    歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）
    ```
- **新增熱重載純文字 MOTD 公告與預設 `motd.txt`（`motd.txt`、`internal/tui`、`internal/adapter/ssh`、`internal/adapter/web`、`cmd/qkmj`、`Dockerfile`）**：
  - 於儲存庫根目錄新增預設 MOTD 檔案 `motd.txt`，預設內容為：
    ```text
    ※ 本站為開源重製作品，原始碼與 QKMJ 發展史：https://github.com/gjchentw/go-qkmj
    ```
  - `internal/tui` 新增 `WithMOTDProvider(fn func() []string)` 選項（維持 `internal/tui` 零檔案系統 I/O 耦合）；建立 `tui.Model` 時若提供者回傳非空行，於歡迎橫幅下方以空白分隔列附加顯示。
  - `internal/adapter/ssh`、`internal/adapter/web`（`Gateway` 與 `TeaTerminal`）新增對應 `WithMOTDProvider`／`WithBridgeMOTDProvider` 注入選項並轉發至 `tui.NewModel`。
  - `cmd/qkmj` 新增 `--motd-file` CLI 旗標與 `QKMJ_MOTD_FILE` 環境變數（預設 `"motd.txt"`，明確設為空字串時停用）；啟用時於每次新連線即時熱重載讀取指定純文字檔（上限 8 KiB、最多 16 列、過濾不安全 ASCII 控制字元），檔案不存在或無法讀取時僅記 Debug/Warn 日誌並略過，絕不阻斷啟動或玩家連線。
  - `Dockerfile` 納入預設 `/motd.txt`（`compose.yaml` 預設對齊 `/motd.txt` 並支援外部掛載覆寫熱重載）。
- **同步維運文件**：
  - 於 `docs/deployment.md` 補上 `--motd-file`／`QKMJ_MOTD_FILE` 與預設 `motd.txt` 熱重載說明。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更擴充既有 `tui/table-canvas` 與 `adapter/node-runtime` 規格。）

### Modified Capabilities

- `tui/table-canvas`: 精簡連線歡迎橫幅為客觀 2 行（不於歡迎畫面掛名原作者）並新增選配 MOTD 公告於歡迎橫幅下方顯示之需求。
- `adapter/node-runtime`: 新增預設 `motd.txt`、`--motd-file`／`QKMJ_MOTD_FILE` 組態、有界熱重載純文字讀取與注入至 `--local-tui`、SSH、Web 閘道之需求。

## Impact

- **受影響檔案**：
  - 根目錄：新增 `motd.txt`；更新 `Dockerfile`、`compose.yaml`
  - `internal/tui/format.go`、`internal/tui/types.go`、`internal/tui/model.go` 及對應測試
  - `internal/adapter/ssh/gateway.go`、`internal/adapter/web/bridge.go`、`internal/adapter/web/gateway.go` 及對應測試
  - `cmd/qkmj/main.go` 及對應測試
  - `docs/deployment.md`
- **架構與相容性**：不修改 `internal/rules`、`internal/table`、`internal/lobby` 或 `internal/store`；若目標 `motd.txt` 不存在則安全降級不顯示公告，對既有部署 100% 向下相容。
