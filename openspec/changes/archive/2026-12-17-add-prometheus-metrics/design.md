# Design

## Context

`go-qkmj` 採嚴格單向分層架構（`cmd/qkmj/arch_test.go`）：`internal/rules`、`internal/store` 為無內部依賴的底層；`internal/table` 與 `internal/lobby` 為 Single-Owner Actor；`internal/adapter/ssh`（Wish v2）與 `internal/adapter/web`（Gin + go-kittyd）為終端閘道；`cmd/qkmj` 於 `--health-addr`（預設 `:8081`）透過標準庫 `net/http.ServeMux` 提供 `/healthz`。詳見 `proposal.md` 的動機與指標範圍。

## Goals / Non-Goals

**Goals:**
- 以輕量 MIT 授權套件 `github.com/VictoriaMetrics/metrics` 搭配獨立 `*metrics.Set` 提供符合 Prometheus text exposition (`0.0.4`) 的 `/metrics` 端點。
- 僅於 `go-qkmj` 暴露輕量即時指標（Availability、Operation 與牌局結算成敗／耗時），所有 scrape 讀取僅存取記憶體指標，達到 O(1) 延遲與零 DB／Actor 鎖競爭。
- 非即時的時窗統計（24h 完局數、尖峰人數趨勢、對外公開看板）交由 Grafana Cloud 透過 PromQL 計算與呈現。

**Non-Goals:**
- 不在 `go-qkmj` 實作定期資料庫統計查詢（包含全站 VIP 帳號分布快取快照），維持零定期 DB 統計負擔。
- 不納入登入結果分類、斷線原因分類與 Retention（DAU/WAU/MAU、D1/D7/D30 留存、首次事件漏斗），留待 Phase 2。
- 不納入 Growth Hacking（註冊來源、推薦邀請、活動歸因、A/B 實驗組別），留待 Phase 3。
- 不納入全域 HTTP request middleware、Go runtime/process default collectors 或在 `go-qkmj` 內代理 rqlite 叢集指標。
- 不於 `--health-addr` 加 Bearer Token 或掛載至 `:8443`；於 `compose.yaml` 透過 `profiles: ["monitoring"]` 提供選用 `alloy` 服務與 `deploy/alloy/config.alloy`，於內網抓取 `:8081/metrics` 與 `rqlite:4001/metrics` 後 `remote_write` 上傳 Grafana Cloud。

## Decisions

### 1. 指標套件選型：選擇方案 B（`github.com/VictoriaMetrics/metrics`，MIT 授權）
- **方案比較**：
  - **方案 B（選用）**：於 `internal/metrics` 使用 `github.com/VictoriaMetrics/metrics`（MIT License，零外部傳遞依賴），並建立獨立 `*metrics.Set` 控制輸出範圍（不呼叫預設全域 `WritePrometheus`，以免混入 Go runtime/process 指標）。牌局結算耗時使用 `set.NewPrometheusHistogram(...)` 輸出 Prometheus classic `le` buckets，並以 `metrics.ExposeMetadata(true)` 輸出 `# HELP` / `# TYPE`。
  - **方案 A（Go 標準庫手寫）**：因首版確定納入 `qkmj_hand_settlement_duration_seconds` Histogram，手寫 bucket 與 exposition 成本較高，故改採方案 B。
  - **方案 C（`github.com/prometheus/client_golang`）**：Apache-2.0，但依賴樹較重，首版無 `*Vec` 或 exemplar 需求。
- **未量測聲明**：方案 A/B/C 的實機 binary size 增量、scrape allocations 與熱路徑 benchmark 於提案階段尚未實測，實作階段將針對 `internal/metrics` 補齊 `testing.B` 基準測試與 `le` bucket 輸出驗證。

### 2. 架構分層與注入方式：`internal/metrics` 葉節點套件
- 新增 `internal/metrics` 並於 `cmd/qkmj/arch_test.go` 註冊為葉節點（`allowedInternalImports["metrics"] = nil`，亦列為 core-safe 套件禁止匯入傳輸/UI 框架）。
- `Registry` 透過選項（如 `WithMetrics(r *metrics.Registry)`）注入 `lobby.Lobby`、`table.Table`、`ssh.Gateway`、`web.Gateway`；未注入時所有更新方法為 no-op（nil-safe），確保既有單元測試與 `--local-tui` 無須強制建立 Registry。

### 3. Availability 探測設計
- `Store.Ping(ctx context.Context) error` 執行 `SELECT 1`（走既定 SQLite 或 rqlite failover）。
- `cmd/qkmj` 啟動背景 `runStoreProbeLoop(ctx, st, reg, ...)`：
  - **Store Probe**：每 `15s`（單次 timeout `2s`）呼叫 `st.Ping`。成功設 `qkmj_dependency_ready{dependency="store"}=1`，失敗設 `0`。
  - **Node Ready**：閘道與 Lobby 就緒後設為 `1`；若 Store probe 失敗則降為 `0`；收到 `SIGINT`/`SIGTERM` 開始關機時立即設為 `0`。
- **責任邊界**：`rqlite` 原生提供 `/readyz`、`/status` 與監控端點，Grafana Alloy / Prometheus 應設定獨立 `rqlite` scrape job，不由 `go-qkmj` 代轉。

### 4. Operation 與結算指標更新點
- **Web/SSH Gateway**：`web.Gateway` 與 `ssh.Gateway` 於會話建立／結束與啟動設定時同步更新 `qkmj_web_sessions_*` / `qkmj_ssh_sessions_*`。
- **Lobby 真人會話數**：僅於 `registerSession`（新增非重複 slot 時 `+1`）、`removeSessionLocked`（`-1`）與 `shutdownAll`（歸零）更新 `qkmj_lobby_human_sessions_active`（bot 不進 Lobby）。
- **牌桌狀態與座位佔用**：`Table` 於 `NewTable`、`startMatch`、`handleSettlementFailure`、入離座／Bot 增減與 `Close` 精準轉移 `qkmj_tables_active{state="open|playing|other"}` 與 `qkmj_table_seats_occupied{kind="human|bot"}`。
- **牌局結算最終成敗與耗時**：於 `Table.persistSettlement`（[settlement.go](file:///home/antigravity/gjchentw/go-qkmj/internal/table/settlement.go#L138-L150)）包裹計時與結果判定；成功時 `qkmj_hand_settlements_total{result="success"}` `+1`、失敗時 `{result="failure"}` `+1`，並以 `ObserveDuration(start)` 寫入 `qkmj_hand_settlement_duration_seconds`（僅記錄最終結果，不含中間重試）。

### 5. Grafana Cloud 維運文件與建議指標性 Dashboard
- **維運手冊（`docs/observability.md`，並於 `docs/deployment.md` 連結）**：
  1. **GC 串接步驟**：說明於 Grafana Cloud 建立具最小 `metrics:write` 權限之 Access Policy Token、設定 `GRAFANA_CLOUD_PROM_URL`／`GRAFANA_CLOUD_PROM_USER`／`GRAFANA_CLOUD_API_TOKEN`、以 `docker compose --profile monitoring up -d`（或搭配 `--profile ha`）啟動 `alloy`，以及透過 `up{job="qkmj"}` 與 `up{job="rqlite"}` 驗證資料送達。
  2. **建議 Dashboard 1 — 公開玩家熱度與穩定度看板（Grafana Cloud Public Dashboard）**：
     - 即時在線真人數：`sum(qkmj_lobby_human_sessions_active)`
     - 即時開桌與激戰桌數：`sum by (state) (qkmj_tables_active)`
     - 真人 vs AI 在桌人數：`sum by (kind) (qkmj_table_seats_occupied)`
     - 24 小時累計完局數：`sum(increase(qkmj_hand_settlements_total{result="success"}[24h]))`
     - 服務可用率（24h %）：`avg_over_time(qkmj_node_ready[24h]) * 100`
  3. **建議 Dashboard 2 — 內部維運與容量告警看板（Ops Dashboard）**：
     - 節點與 Store 就緒：`min(qkmj_node_ready)`、`min(qkmj_dependency_ready{dependency="store"})`
     - Web / SSH 連線容量使用率：`qkmj_web_sessions_active / qkmj_web_sessions_capacity`、`qkmj_ssh_sessions_active / qkmj_ssh_sessions_capacity`
     - 牌局結算失敗率與 P95 耗時：`sum(rate(qkmj_hand_settlements_total{result="failure"}[5m]))`、`histogram_quantile(0.95, sum by (le) (rate(qkmj_hand_settlement_duration_seconds_bucket[5m])))`
     - rqlite 目標存活：`up{job="rqlite"}`
- **Phase 2（登入／斷線分類與 Retention）**：登入結果分類、固定分類斷線原因留待 Phase 2；DAU/WAU/MAU、D1/D7/D30 留存與首登／首桌／首局漏斗因現有 `accounts` 缺 `first_login_at`、`first_table_at`、`first_hand_at` 及每日活躍紀錄表，明確延後。
- **Phase 3（Growth Hacking）**：產品目前無推薦碼、活動歸因或 A/B 實驗資料表，待未來產品功能落地後再以固定 enum（`organic|referral|campaign|unknown`）設計。

## Risks / Trade-offs

- **[Risk] `VictoriaMetrics/metrics` 預設若使用全域 Set 會混入多餘指標** → 強制使用獨立 `metrics.NewSet()` 並僅在 `/metrics` handler 呼叫 `set.WritePrometheus(w)`；於單元測試驗證輸出不包含未註冊之全域或 runtime 指標。
- **[Risk] Table 狀態計數器在異常提早結束或多次 `Close()` 時可能出現漂移（drift）** → 在 `Table.Close()` 檢查防重入旗標，確保每張桌與每個座位只扣減一次；並撰寫並發與異常關閉單元測試驗證最終計數歸零。
