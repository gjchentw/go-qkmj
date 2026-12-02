# adapter/node-runtime Specification

## Purpose

定義 `cmd/qkmj` Composition Root 之完整節點執行期組裝、CLI／環境變數組態、SSH 主機金鑰解析（Store 預設與檔案覆寫）、嚴格優雅關機順序，以及 `Dockerfile`、`compose.yaml` 與架構依賴邊界驗證契約。

## Requirements

### Requirement: 雙閘道節點組態與 SSH 主機金鑰解析
`cmd/qkmj` SHALL 保留既有 `--local-tui`、`--version` 與 `--health-addr` 行為，並新增 SSH（`--ssh-addr` 預設 `:2222`、`--ssh-host-key-path` 選填）與 Web TLS（`--web-addr` 預設 `:8443`、`--web-tls-cert`、`--web-tls-key`、`--web-tls-hosts`、`--web-allowed-origins`）旗標與對應 `QKMJ_*` 環境變數（地址設為空即停用該閘道）。未設 `--ssh-host-key-path` 時 MUST 自 `store.GetOrCreateServerKey` 持久化載入或建立 Ed25519 主機金鑰；有設時改讀取或以 `0600` 建立指定 PEM 檔案。

#### Scenario: 預設模式同時啟動 SSH、Web TLS 與健康檢查並持久保留 SSH 指紋
- **WHEN** `cmd/qkmj` 以預設伺服器模式啟動於具持久化 SQLite 檔案之設定，重啟後再次啟動
- **THEN** SSH 閘道、Web HTTPS/WSS 閘道與 `/healthz` 皆成功就緒，且兩次啟動紀錄之 SSH SHA-256 fingerprint 完全一致

#### Scenario: 跨入口 SSH 與 Web 玩家於同一節點同桌互動
- **WHEN** 玩家 A 經由 SSH 連線、玩家 B 經由 WebSocket（`wss://<host>/`）連線至同一 `cmd/qkmj` 實例，雙方登入後共同進入同一牌桌
- **THEN** 兩者共用同一個 `Lobby` 與 `Table` Actor 並即時收到對方入座與對話事件

### Requirement: 嚴格優雅關機順序與容器編排更新
收到 `SIGINT`/`SIGTERM` 或任一必要監聽器啟動失敗時，`cmd/qkmj` MUST 依嚴格順序完成優雅關機：先停止接收新連線並關閉 `SSH Gateway`、`Web Gateway` 與 `Health Server`，等待活躍終端會話結束後，再依序執行 `Lobby.Close()` 與 `Store.Close()`。`Dockerfile` SHALL 暴露 `2222`、`8443`、`8081` 埠，`compose.yaml` SHALL 映射對應埠號並維持預設與 `--profile ha` 語法有效；`cmd/qkmj/arch_test.go` MUST 驗證 `internal/adapter/ssh` 與 `internal/adapter/web` 存在且嚴格遵守單向分層（禁止匯入 `internal/store` 或 `os/exec`）。

#### Scenario: 收到終止訊號依序關閉閘道、大廳與資料庫
- **WHEN** 執行中之伺服器節點收到取消訊號
- **THEN** SSH、Web 與 Health 伺服器於逾時內先停止，接著關閉 `Lobby` 與 `Store`，零 goroutine 洩漏
