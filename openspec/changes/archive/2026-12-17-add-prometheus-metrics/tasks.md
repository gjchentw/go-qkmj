# Tasks

## 1. 依賴引入、架構邊界與 `internal/metrics` 核心套件

- [x] 1.1 於 `go.mod` 引入 `github.com/VictoriaMetrics/metrics`（MIT 授權），並於 `cmd/qkmj/arch_test.go` 註冊 `metrics` 葉節點套件（`allowedInternalImports["metrics"] = nil` 與 `corePackages["metrics"] = true`），驗證 `go test -race ./cmd/qkmj -run TestArchitecture` 通過
- [x] 1.2 實作 `internal/metrics`（使用獨立 `*metrics.Set`、`metrics.ExposeMetadata(true)` 與 `NewPrometheusHistogram`），提供 Availability、Operation 與結算成敗／耗時更新 API 及 HTTP `Handler()`（`Content-Type: text/plain; version=0.0.4; charset=utf-8`）；撰寫並發 race 測試、classic `le` buckets 輸出驗證測試與 `BenchmarkWritePrometheus`／熱路徑基準測試，驗證 `go test -race ./internal/metrics` 與 `go test -bench=. ./internal/metrics` 通過

## 2. `internal/store` 就緒探測

- [x] 2.1 依 TDD 新增 `Store.Ping(ctx)`（執行 `SELECT 1`）並覆蓋 SQLite 與 rqlite failover 測試，驗證 `go test -race ./internal/store` 通過

## 3. 閘道、Table 與 Lobby 狀態轉移及結算埋點

- [x] 3.1 於 `internal/adapter/web` 與 `internal/adapter/ssh` 注入可選 `metrics.Registry`，覆蓋連線建立、達到上限拒絕與關閉歸零之並發測試，驗證 `go test -race ./internal/adapter/...` 通過
- [x] 3.2 於 `internal/table` 注入可選 `metrics.Registry`，於 `NewTable`、`startMatch`、`handleSettlementFailure`、入離座／Bot 增減及 `Close()`（防重入扣減）精準更新 `qkmj_tables_active` 與 `qkmj_table_seats_occupied`，並於 `persistSettlement` 記錄 `qkmj_hand_settlements_total{result="success|failure"}` 與 `qkmj_hand_settlement_duration_seconds`；覆蓋異常關閉與並發測試，驗證 `go test -race ./internal/table` 通過
- [x] 3.3 於 `internal/lobby` 注入可選 `metrics.Registry`（並透傳至 `tableOpts`）且於 `registerSession`、`removeSessionLocked`、`shutdownAll` 更新 `qkmj_lobby_human_sessions_active`，驗證 `go test -race ./internal/lobby` 通過

## 4. `cmd/qkmj` 整合、背景 Probe 與部署文件

- [x] 4.1 擴充 `cmd/qkmj/main.go`：`startHealthServer` 掛載 `GET /metrics`、啟動背景 Store probe（`15s` 週期、`2s` 逾時），並於優雅關機時立即設 `qkmj_node_ready=0` 後停止背景任務；補齊整合測試與 goroutine 洩漏檢查，驗證 `go test -race ./cmd/qkmj` 通過
- [x] 4.2 於 `compose.yaml` 新增 `profiles: ["monitoring"]` 之 `alloy` 服務並建立 `deploy/alloy/config.alloy` 範本（透過 `GRAFANA_CLOUD_PROM_URL`、`GRAFANA_CLOUD_PROM_USER`、`GRAFANA_CLOUD_API_TOKEN` 環境變數 `remote_write`），驗證 `docker compose config`、`docker compose --profile ha config` 與 `docker compose --profile monitoring config` 皆通過
- [x] 4.3 新增 `docs/observability.md` 並於 `docs/deployment.md` 連結，完整記載：Grafana Cloud 憑證取得與 `monitoring` profile 啟動／排錯流程、`--health-addr` `/metrics` 與 `rqlite` 獨立 target 說明、**公開玩家 Dashboard** 與**內部維運 Dashboard** 之建議 Panel 與 PromQL、不暴露清單及 Phase 2/3 延後項目

## 5. 全系統驗證

- [x] 5.1 執行完整驗證：`make check`（`fmt-check`、`vet`、`lint`、`test-coverage`）、`GOWORK=off make check` 與 `docker compose` config 驗證，確認全數通過且覆蓋率達標（>= 90.0%）；若環境具 `promtool` 則執行 `promtool check metrics` 驗證輸出格式
