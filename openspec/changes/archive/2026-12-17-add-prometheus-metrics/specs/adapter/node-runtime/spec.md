# Spec Delta

## ADDED Requirements

### Requirement: Health Server 掛載 /metrics 與背景監控生命週期
`cmd/qkmj` 的 `--health-addr`（`QKMJ_HEALTH_ADDR`）HTTP server SHALL 同時提供 `GET /healthz` 與 `GET /metrics`，不新增第二個 HTTP listener，且 MUST NOT 將 `/metrics` 掛載於玩家向 `--web-addr`（`:8443`）gateway。啟動閘道後應啟動 Store probe 背景 goroutine，並於優雅關機時先將 `qkmj_node_ready` 設為 `0` 再取消背景任務，確保零 goroutine 洩漏。

#### Scenario: 優雅關機時停止背景探測任務且無洩漏
- **WHEN** 伺服器收到 `SIGINT` 或 `SIGTERM` 開始關機流程
- **THEN** `qkmj_node_ready` 立即設為 `0`，背景 Store probe goroutine 於閘道關閉前完全結束

### Requirement: Compose 選用 monitoring profile 整合 Grafana Alloy
`compose.yaml` SHALL 透過 `profiles: ["monitoring"]` 提供選用 `alloy` 服務，掛載 `deploy/alloy/config.alloy` 範本於內網抓取 `qkmj:8081/metrics`（及 HA 節點 `qkmj-2:8081`、`qkmj-3:8081`）與 `rqlite-*:4001/metrics` 並 `remote_write` 至 Grafana Cloud；預設與 `--profile ha` 啟動 MUST NOT 依賴 `alloy` 或 Grafana Cloud 環境變數。

#### Scenario: 驗證預設、ha 與 monitoring 三種 Compose 啟動組態語法有效
- **WHEN** 分別執行 `docker compose config`、`docker compose --profile ha config` 與 `docker compose --profile monitoring config`
- **THEN** 三者皆通過 Compose 語法驗證，且僅 `monitoring` profile 包含 `alloy` 服務
