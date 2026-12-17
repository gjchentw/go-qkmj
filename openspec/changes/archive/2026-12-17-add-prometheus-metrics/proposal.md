# Proposal

## Why

目前 `go-qkmj` 僅於 `--health-addr`（預設 `:8081`）提供靜態 JSON `/healthz`，缺乏可供 Prometheus／Grafana Cloud（經內網 Grafana Alloy）採集的可用性（Availability）與即時營運（Operation）指標。為維持 `go-qkmj` 本身極致輕量、零定期資料庫統計查詢，本提案僅於 `go-qkmj` 暴露純記憶體即時指標與低頻 `Store.Ping` 就緒探測，所有非即時的歷史趨勢、時窗統計與對外公開看板皆交由 Grafana Cloud 透過 PromQL 計算與呈現。

## What Changes

- **新增輕量指標核心套件 `internal/metrics`（方案 B：`github.com/VictoriaMetrics/metrics`，MIT 授權）**：
  - 使用獨立 `*metrics.Set` 控制輸出範圍，搭配固定低基數標籤（`dependency`、`state`、`kind`、`result`）與 `NewPrometheusHistogram()`（輸出標準 `le` buckets），不暴露 Go runtime/process default collectors。
- **掛載 `/metrics` 於既有 Health Listener（`--health-addr` / `QKMJ_HEALTH_ADDR`）與選用 Grafana Alloy 編排**：
  - 維持不新增第二個 HTTP listener、不將 `/metrics` 暴露於玩家向 `:8443` Web Gateway、不加 Bearer Token（由內網 Grafana Alloy 抓取後 `remote_write` 上傳）。
  - 於 `compose.yaml` 新增選用 `profiles: ["monitoring"]` 的 `alloy` 服務與 `deploy/alloy/config.alloy` 範本，透過環境變數提供 Grafana Cloud `remote_write` 憑證，不影響預設與 `ha` 啟動。
  - `/metrics` scrape 路徑嚴格禁止查詢 DB、進入 Lobby/Table Actor 或掃描牌桌，僅讀取純記憶體指標。
- **第一階段（Phase 1）純記憶體 Availability、Operation 與結算可靠性指標**：
  - `qkmj_node_ready`、`qkmj_dependency_ready{dependency="store"}`（背景每 `15s` 探測 `Store.Ping`）。
  - `qkmj_web_sessions_active`、`qkmj_web_sessions_capacity`、`qkmj_ssh_sessions_active`、`qkmj_ssh_sessions_capacity`。
  - `qkmj_lobby_human_sessions_active`、`qkmj_tables_active{state="open|playing|other"}`、`qkmj_table_seats_occupied{kind="human|bot"}`。
  - `qkmj_hand_settlements_total{result="success|failure"}`（Counter）與 `qkmj_hand_settlement_duration_seconds`（Prometheus classic Histogram）。
- **刻意不納入與延後項目**：
  - **移除全站 VIP 資料庫快照**：不在 `go-qkmj` 執行定期 `GROUP BY` 帳號統計查詢，保持零定期 DB 統計負擔；非即時統計由 Grafana Cloud 或外部維運工具處理。
  - **Phase 2（延後）**：登入結果分類、斷線原因分類與留存（DAU/WAU/MAU、D1/D7/D30、首次事件漏斗，缺歷史欄位）。
  - **Phase 3（暫不實作）**：成長駭客（註冊來源／推薦／活動／A/B 組別，無對應資料來源）。

## Capabilities

### New Capabilities
- `adapter/prometheus-metrics`: 定義 `internal/metrics`（`VictoriaMetrics/metrics` 獨立 `Set`）、`/metrics` Prometheus text exposition 端點、背景 `Store.Ping` 探測、純記憶體營運指標與牌局結算成敗／耗時契約。

### Modified Capabilities
- `adapter/node-runtime`: 擴充 `cmd/qkmj` `--health-addr` HTTP server 掛載 `GET /metrics` 與背景 `Store.Ping` 生命週期（於優雅關機時停止），並於 `cmd/qkmj/arch_test.go` 註冊 `internal/metrics` 分層規則。
- `architecture`: 於單向分層白名單註冊 `internal/metrics` 葉節點套件（不匯入任何 `internal/*` 與傳輸／UI 框架）。

## Impact

- **受影響套件**：
  - `go.mod` 新增 `github.com/VictoriaMetrics/metrics`（MIT License，零外部傳遞依賴）
  - 新增 `internal/metrics`
  - 修改 `internal/store`（僅新增輕量 `Ping` `SELECT 1` 探測）
  - 修改 `internal/lobby`、`internal/table`、`internal/adapter/ssh`、`internal/adapter/web`（注入可選 metrics recorder 並於狀態轉移與結算點更新指標）
  - 修改 `cmd/qkmj/main.go`、`cmd/qkmj/arch_test.go`
  - 文件更新：新增 `docs/observability.md`（Grafana Cloud 完整串接維運指南：Token/URL 取得、`monitoring` profile 啟動與排錯、**公開玩家 Dashboard** 與**內部維運 Dashboard** 之建議 Panel 與 PromQL、不暴露清單及 Phase 2/3 延後項目），並於 `docs/deployment.md` 連結。
- **不相容變更**：無。
