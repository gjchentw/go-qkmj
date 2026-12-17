# 可觀測性與 Grafana Cloud 串接指南

`go-qkmj` 內建輕量 Prometheus `/metrics` 端點，僅暴露純記憶體即時狀態與低頻 `Store.Ping` 就緒探測，不在遊戲節點內執行定期資料庫統計查詢；所有非即時的時窗聚合（24 小時完局數、尖峰曲線、對外公開看板）皆交由 **Grafana Cloud** 透過 PromQL 計算與呈現。

---

## 1. 端點架構與安全邊界

- **掛載位置**：`GET /metrics` 僅掛載於 `--health-addr` / `QKMJ_HEALTH_ADDR`（預設 `:8081`），與 `/healthz` 共用同一個內部 HTTP listener，不新增第二個 listener。
- **嚴格隔離**：`/metrics` **不會**掛載於玩家向 `--web-addr`（`:8443`）WebSocket 閘道；正式環境請勿將 `:8081` 與 rqlite `:4001` 暴露至公網，僅供本機或 Docker Compose 內網的 **Grafana Alloy** 抓取。
- **不暴露清單**：
  - 不暴露密碼、API Key、DB DSN、username、account ID、session ID、table ID、hand ID、IP、raw URL 或錯誤全文。
  - 使用獨立 `VictoriaMetrics/metrics` `Set`，不暴露 Go runtime（`go_*`）與作業系統程序（`process_*`）預設指標。
  - `/metrics` scrape 路徑為 O(1) 記憶體讀取，嚴禁查詢資料庫、進入 Lobby/Table Actor 或掃描牌桌。

---

## 2. 指標清單（Phase 1）

| 指標名稱 | 型別 | Labels | 說明 |
|---|---|---|---|
| `qkmj_node_ready` | Gauge | 無 | 節點可服務就緒狀態（`1`=就緒；Store 失敗或開始關機時立即設為 `0`） |
| `qkmj_dependency_ready` | Gauge | `dependency="store"` | 背景每 `15s`（`2s` 逾時）執行 `Store.Ping`（`SELECT 1`）的結果（`0` 或 `1`） |
| `qkmj_web_sessions_active` | Gauge | 無 | 目前活躍 WebSocket 終端連線數 |
| `qkmj_web_sessions_capacity` | Gauge | 無 | Web Gateway 設定之最大同時連線數上限 |
| `qkmj_ssh_sessions_active` | Gauge | 無 | 目前活躍 SSH PTY 終端連線數 |
| `qkmj_ssh_sessions_capacity` | Gauge | 無 | SSH Gateway 設定之最大同時連線數上限 |
| `qkmj_lobby_human_sessions_active` | Gauge | 無 | 此節點已登入大廳之真人會話數（不含 AI Bot） |
| `qkmj_tables_active` | Gauge | `state="open\|playing\|other"` | 此節點各狀態牌桌數 |
| `qkmj_table_seats_occupied` | Gauge | `kind="human\|bot"` | 此節點牌桌目前佔用座位數（區分真人與 AI Bot） |
| `qkmj_hand_settlements_total` | Counter | `result="success\|failure"` | 牌局結算最終成功／失敗累計次數（每局僅記最終結果） |
| `qkmj_hand_settlement_duration_seconds` | Histogram | `le`（classic buckets） | 牌局結算持久化耗時（秒） |

> **多節點（HA）語意提醒**：`sum(qkmj_lobby_human_sessions_active)` 代表全叢集同時在線真人會話數，不可宣稱為去重後的 unique player；`rqlite` 的 quorum／leader 健康由獨立 `rqlite` scrape target 負責，`up == 1` 僅代表網路可達，不代表叢集健康。

---

## 3. 串接 Grafana Cloud 步驟（使用 Compose `monitoring` Profile）

本專案已於 `compose.yaml` 內建選用 `profiles: ["monitoring"]` 的 `alloy` 服務，並提供 [`deploy/alloy/config.alloy`](../deploy/alloy/config.alloy) 範本，於內網抓取 `qkmj:8081/metrics` 與 `rqlite-1:4001/metrics` 後透過 `remote_write` 加密上傳至 Grafana Cloud。

### 步驟 1：取得 Grafana Cloud 憑證

1. 登入 [Grafana Cloud Portal](https://grafana.com/) → 選擇您的 Stack → 進入 **Prometheus** 卡片點擊 **Details**。
2. 記下以下兩個欄位：
   - **Remote Write Endpoint** → 作為 `GRAFANA_CLOUD_PROM_URL`（例如 `https://prometheus-prod-XX-prod-XX.grafana.net/api/prom/push`）
   - **Username / Instance ID**（純數字）→ 作為 `GRAFANA_CLOUD_PROM_USER`
3. 前往 **Security → Access Policies** 建立最小權限 Token：
   - Scope 僅勾選 `metrics:write`。
   - 建立 Token 後複製值作為 `GRAFANA_CLOUD_API_TOKEN`。

### 步驟 2：設定環境變數並啟動

於專案根目錄建立 `.env`（切勿提交至 Git）：

```env
GRAFANA_CLOUD_PROM_URL=https://prometheus-prod-XX-prod-XX.grafana.net/api/prom/push
GRAFANA_CLOUD_PROM_USER=123456
GRAFANA_CLOUD_API_TOKEN=glc_xxxxxxxxxxxxxxxxxxxx
```

啟動單節點 + Grafana Alloy：

```bash
docker compose --profile monitoring up -d
```

若為 3 節點 HA 部署，先取消 [`deploy/alloy/config.alloy`](../deploy/alloy/config.alloy) 中 `qkmj-2`、`qkmj-3`、`rqlite-2`、`rqlite-3` 的註解，再執行：

```bash
docker compose --profile ha --profile monitoring up -d
```

### 步驟 3：驗證資料送達與排錯

1. 檢查 Alloy 容器日誌是否無認證或網路錯誤：
   ```bash
   docker compose --profile monitoring logs -f alloy
   ```
2. 進入 Grafana Cloud → **Explore** → 選擇 Prometheus 資料源，查詢：
   - `up{job=~"prometheus.scrape.(qkmj|rqlite)"}`（確認目標為 `1`）
   - `qkmj_node_ready`（確認為 `1`）
3. **常見排錯**：
   - `401 Unauthorized`：確認 `GRAFANA_CLOUD_PROM_USER` 為純數字 Instance ID，且 Token 具備 `metrics:write` 權限。
   - `qkmj_node_ready` 為 `0`：檢查 `qkmj_dependency_ready{dependency="store"}` 與 `rqlite` 容器健康狀態。

---

## 4. 建議的指標性 Dashboard

建議於 Grafana Cloud 建立兩份儀表板：**對外公開看板**（展示站台人氣與穩定度，吸引玩家進場）與**內部維運看板**（容量預警與結算品質監控）。

### Dashboard 1：公開玩家熱度與穩定度看板（Grafana Cloud Public Dashboard）

> 可透過 Grafana Cloud 內建 **Share → Public dashboard** 產生唯讀連結置於官網或公告頁。

| Panel 名稱 | 建議圖表型態 | PromQL | 呈現目的 |
|---|---|---|---|
| 即時在線真人數 | Stat + Time series | `sum(qkmj_lobby_human_sessions_active)` | 展示當下真實活人牌友與尖峰成長曲線（已排除 AI Bot） |
| 即時開桌與激戰桌數 | Stacked bar / Time series | `sum by (state) (qkmj_tables_active)` | 區分 `playing`（對戰中）與 `open`（缺咖等開局），吸引玩家補位 |
| 真人 vs AI 在桌比例 | Bar gauge / Pie | `sum by (kind) (qkmj_table_seats_occupied)` | 公開透明呈現真人與 AI 佔比，建立真實社群信任感 |
| 24 小時累計完局數 | Stat | `round(sum(increase(qkmj_hand_settlements_total{result="success"}[24h])))` | 以實際完局量證明場次活絡、不是掛網空城 |
| 24 小時服務可用率 | Stat（Unit: `%`） | `avg(avg_over_time(qkmj_node_ready[24h])) * 100` | 展示伺服器長期穩定，讓玩家放心投入戰績 |

### Dashboard 2：內部維運與容量告警看板（Ops Dashboard）

| Panel 名稱 | 建議圖表型態 | PromQL | 建議告警門檻 |
|---|---|---|---|
| 節點與 Store 就緒 | State timeline | `min(qkmj_node_ready)` 與 `min(qkmj_dependency_ready{dependency="store"})` | `< 1` 持續 `1m` 即告警 |
| Web 連線容量使用率 | Gauge / Time series | `qkmj_web_sessions_active / qkmj_web_sessions_capacity` | `> 0.8` 準備水平擴容 |
| SSH 連線容量使用率 | Gauge / Time series | `qkmj_ssh_sessions_active / qkmj_ssh_sessions_capacity` | `> 0.8` 準備水平擴容 |
| 牌局結算失敗速率 | Time series | `sum(rate(qkmj_hand_settlements_total{result="failure"}[5m]))` | `> 0` 立即排查資料庫寫入 |
| 牌局結算 P95 耗時 | Time series（Unit: `s`） | `histogram_quantile(0.95, sum by (le) (rate(qkmj_hand_settlement_duration_seconds_bucket[5m])))` | `> 0.5s` 檢查 rqlite Raft 延遲 |
| rqlite 目標存活 | Stat | `min(up{job="prometheus.scrape.rqlite"})` | `< 1` 檢查 rqlite 節點狀態 |

---

## 5. 刻意不納入與後續規劃（Phase 2 / Phase 3）

- **刻意不納入（維持輕量）**：
  - 不在 `go-qkmj` 內執行定期資料庫統計查詢（如全站 VIP 等級分布快照）；所有非即時統計交由 Grafana Cloud 或離線工具處理。
  - 不掛載全域 HTTP request middleware 與 Go runtime/process 指標。
- **Phase 2（延後）**：
  - 固定分類登入結果、固定分類斷線原因。
  - DAU／WAU／MAU、D1／D7／D30 留存與首登／首桌／首局漏斗（需先於資料庫新增 `first_login_at`、`first_table_at`、`first_hand_at` 欄位及每日去重活躍表，不得由累計欄位推算）。
- **Phase 3（暫不實作）**：
  - 註冊來源（`organic|referral|campaign|unknown`）、推薦邀請轉換與 A/B 成長實驗（待產品端具備對應資料來源後再設計）。
