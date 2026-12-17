# adapter/prometheus-metrics Specification

## Purpose

定義 `go-qkmj` 第一階段 Prometheus `/metrics` 端點、獨立 `VictoriaMetrics/metrics` Set 收集器、背景 `Store.Ping` 探測、純記憶體營運指標與牌局結算指標契約。

## Requirements

### Requirement: Prometheus text exposition 端點與獨立 Set 隔離
`internal/metrics` SHALL 使用獨立 `*metrics.Set`（`github.com/VictoriaMetrics/metrics`）控制輸出範圍並輸出 Prometheus text exposition (`0.0.4`) 格式，回應標頭 MUST 為 `Content-Type: text/plain; version=0.0.4; charset=utf-8`。`/metrics` 讀取路徑 MUST 僅讀取記憶體指標，不得查詢資料庫、進入 Lobby/Table Actor 或暴露 Go runtime/process 指標與敏感識別標籤。

#### Scenario: /metrics 回傳有效 Prometheus 文本格式且不觸發 DB 與 Actor
- **WHEN** Prometheus 或 Grafana Alloy 對 `--health-addr` 送出 `GET /metrics`
- **THEN** 回傳 HTTP 200、`Content-Type: text/plain; version=0.0.4; charset=utf-8` 與含 `# HELP`、`# TYPE` 之合法指標，且不含 `go_*`/`process_*` 與資料庫查詢

### Requirement: 節點與 Store 可用性指標及背景探測
`internal/metrics` SHALL 暴露 `qkmj_node_ready`（Gauge，值域 `0` 或 `1`）與 `qkmj_dependency_ready{dependency="store"}`（Gauge，值域 `0` 或 `1`）。`qkmj_dependency_ready{dependency="store"}` MUST 由低頻背景探測器定期呼叫 `Store.Ping`（預設每 `15s`、單次逾時 `2s`）更新；`qkmj_node_ready` 於執行期健康就緒時為 `1`，關機開始或 Store 不可達時為 `0`。

#### Scenario: Store 探測失敗與恢復時即時反映於就緒指標
- **WHEN** 背景探測呼叫 `Store.Ping` 失敗，隨後於下一週期恢復成功
- **THEN** 失敗期間 `qkmj_dependency_ready{dependency="store"}` 與 `qkmj_node_ready` 為 `0`，恢復後轉為 `1`

### Requirement: 閘道、大廳與牌桌即時營運指標
系統 SHALL 於狀態轉移點更新下列單節點 Gauge：`qkmj_web_sessions_active`、`qkmj_web_sessions_capacity`、`qkmj_ssh_sessions_active`、`qkmj_ssh_sessions_capacity`、`qkmj_lobby_human_sessions_active`、`qkmj_tables_active{state="open|playing|other"}` 與 `qkmj_table_seats_occupied{kind="human|bot"}`。`qkmj_lobby_human_sessions_active` 僅計算此節點已登入真人會話（不含 AI bot）。

#### Scenario: 開桌、入座與加載 Bot 即時更新營運 Gauge
- **WHEN** 真人玩家透過 Web 連線登入大廳、開桌並加入 1 名 AI Bot
- **THEN** `qkmj_web_sessions_active=1`、`qkmj_lobby_human_sessions_active=1`、`qkmj_tables_active{state="open"}=1`、`qkmj_table_seats_occupied{kind="human"}=1`、`qkmj_table_seats_occupied{kind="bot"}=1`

### Requirement: 牌局結算最終結果與耗時 Histogram 指標
`internal/table` SHALL 於 `persistSettlement` 完成後記錄最終結算結果 `qkmj_hand_settlements_total{result="success|failure"}`（Counter）與耗時 `qkmj_hand_settlement_duration_seconds`（MUST 使用 `NewPrometheusHistogram()` 輸出含 `le` 標籤之 Prometheus classic buckets）。每局結算僅記錄一次最終結果，且不得於 labels 放入 `hand_id`、`table_id` 或錯誤全文。

#### Scenario: 結算成功與失敗各記錄一次 Counter 並輸出 le buckets
- **WHEN** 一局結算成功費時 `12ms`，另一局結算失敗
- **THEN** `qkmj_hand_settlements_total{result="success"}` 與 `{result="failure"}` 各遞增 `1`，且 `qkmj_hand_settlement_duration_seconds_bucket{le=...}` 正確累計
