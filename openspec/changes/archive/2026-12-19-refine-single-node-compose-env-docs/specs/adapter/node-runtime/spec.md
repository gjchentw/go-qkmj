# Delta for adapter/node-runtime

## MODIFIED Requirements

### Requirement: 嚴格優雅關機順序與容器編排更新
收到 `SIGINT`/`SIGTERM` 或任一必要監聽器啟動失敗時，`cmd/qkmj` MUST 依嚴格順序完成優雅關機：先停止接收新連線並關閉 `SSH Gateway`、`Web Gateway` 與 `Health Server`，等待活躍終端會話結束後，再依序執行 `Lobby.Close()` 與 `Store.Close()`。`Dockerfile` SHALL 暴露 `2222`、`8443`、`8081` 埠，`compose.yaml` SHALL 作為單節點範例（僅含 `rqlite-1` 與 `qkmj`，移除 `ha` profile）並映射對應埠號；`cmd/qkmj/arch_test.go` MUST 驗證分層邊界。

#### Scenario: 預設 Compose 啟動僅建立單節點 qkmj 與 rqlite
- **WHEN** 執行 `docker compose config --services`
- **THEN** 僅包含 `rqlite-1` 與 `qkmj`，不包含 `rqlite-2`、`rqlite-3`、`qkmj-2`、`qkmj-3` 或 `ha` profile 服務

#### Scenario: 收到終止訊號依序關閉閘道、大廳與資料庫
- **WHEN** 執行中之伺服器節點收到取消訊號
- **THEN** SSH、Web 與 Health 伺服器於逾時內先停止，接著關閉 `Lobby` 與 `Store`，零 goroutine 洩漏

## REMOVED Requirements

### Requirement: Compose 選用 monitoring profile 整合 Grafana Alloy
**Reason**: 移除 `ha` profile 後改為單節點 `monitoring` profile 規範。
**Migration**: 改由新增之 `Compose 單節點選用 monitoring profile 整合 Grafana Alloy` 取代。

## ADDED Requirements

### Requirement: Compose 單節點選用 monitoring profile 整合 Grafana Alloy
`compose.yaml` SHALL 透過 `profiles: ["monitoring"]` 提供選用 `alloy` 服務，掛載 `deploy/alloy/config.alloy` 範本於內網抓取 `qkmj:8081/metrics` 與 `rqlite-1:4001/metrics` 並 `remote_write` 至 Grafana Cloud；預設單節點啟動 MUST NOT 依賴 `alloy` 或 Grafana Cloud 環境變數。

#### Scenario: 驗證預設與 monitoring 兩種 Compose 啟動組態語法有效
- **WHEN** 分別執行 `docker compose config --quiet` 與 `docker compose --profile monitoring config --quiet`
- **THEN** 兩者皆通過語法驗證，且僅 `monitoring` profile 包含 `alloy` 服務

#### Scenario: 啟用 Alloy 但缺少 Grafana Cloud 憑證時提供可診斷錯誤
- **WHEN** 使用者執行 `docker compose --profile monitoring up -d` 但 `.env` 未設定 `GRAFANA_CLOUD_*`
- **THEN** `qkmj` 與 `rqlite-1` 正常運作，且 `alloy` 容器日誌明確回報 remote_write 端點或驗證失敗原因

### Requirement: Compose 使用 GHCR edge 映像與鎖定 rqlite 10.10.2
`compose.yaml` 的 `qkmj` 服務 MUST 使用 `ghcr.io/gjchentw/go-qkmj:edge` 搭配 `pull_policy: always`（不使用本地 `Dockerfile` build）；`rqlite-1` 服務 MUST 鎖定使用 `rqlite/rqlite:10.10.2` 並通過 `/readyz` 健康檢查。

#### Scenario: qkmj 使用 edge 映像且 rqlite 鎖定 10.10.2
- **WHEN** 檢視 `compose.yaml` 並啟動 `docker compose up -d qkmj`
- **THEN** `qkmj` 拉取 `ghcr.io/gjchentw/go-qkmj:edge` 啟動且 `curl http://localhost:8081/healthz` 回傳 `200`，`rqlite-1` 使用 `rqlite/rqlite:10.10.2` 並達 `healthy`

### Requirement: 透過 env_file 注入環境變數並提供 .env.example
`compose.yaml` 各服務 SHALL 統一透過 `env_file`（`path: .env`、`required: false`）注入環境變數，避免大量 inline `environment` 定義。專案根目錄 MUST 提供 `.env.example`（依功能分組、區分 required 與註解的 optional、含註解之 rqlite 叢集範例，且不含任何真實密碼或 token），並將 `.env` 加入 `.gitignore`。

#### Scenario: 未建立 .env 與複製 .env.example 後皆可正確解析組態
- **WHEN** 分別在無 `.env` 檔案及複製 `.env.example` 為 `.env` 後執行 `docker compose config --quiet`
- **THEN** 兩者皆通過驗證，且註解掉的 rqlite cluster 變數不影響單節點啟動

### Requirement: 正體中文單節點部署與維運文件
`docs/deployment.md`（及 `README.md` 快速開始）SHALL 以正體中文清楚區分「預設單節點」與「選用監控／未來叢集擴展」，涵蓋 `edge` 映像、固定版本切換、`rqlite:10.10.2`、`.env` 建立與安全注意事項、`/healthz` 檢查、Alloy 啟用與叢集參數轉換說明。

#### Scenario: 部署文件涵蓋完整單節點、監控與安全說明
- **WHEN** 維運者依 `docs/deployment.md` 操作單節點部署與選用 Alloy 監控
- **THEN** 文件包含所有必要指令、主要環境變數用途說明與憑證安全提醒
