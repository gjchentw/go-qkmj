# 維運與部署指南（Deployment & Operations Guide）

[← 返回首頁](../README.md) | [QKMJ 發展史](history.md) | [玩家手冊](player-guide.md) | [系統架構](architecture.md)

1996 年末，原版 QKMJ 主站客滿時需要仰賴手動開啟 port 7002 作為分流站；而在 2000 年代後期，預編譯的舊系統執行檔更面臨 `a.out → ELF → amd64` 與 Big5 終端環境的換代壓力。`go-qkmj` 設計為**零 CGO 單一靜態執行檔**與**可水平擴展的獨立節點**，支援從單機 SQLite 到 3 節點 `rqlite` Raft 高可用叢集的平滑部署。

---

## 一、快速部署方式

### 1. 本機／單機二進位執行

需求：Go 1.27+（編譯期），執行期無外部函式庫依賴。

```bash
# 編譯靜態執行檔
CGO_ENABLED=0 go build -trimpath -o ./bin/qkmj ./cmd/qkmj

# 以預設設定啟動（SQLite qkmj.db、SSH :2222、HTTPS/WSS :8443、Health :8081）
./bin/qkmj
```

### 2. Docker 單容器部署

專案提供多階段建置的 Distroless 非 root 容器映像（[Dockerfile](../Dockerfile)）：

```bash
docker build -t go-qkmj:local .

docker run -d --name go-qkmj \
  -p 2222:2222 \
  -p 8443:8443 \
  -p 8081:8081 \
  -v qkmj-data:/data \
  -e QKMJ_STORE_DRIVER=sqlite \
  -e QKMJ_STORE_DSN=/data/qkmj.db \
  -e QKMJ_NODE_NAME=taipei-1 \
  go-qkmj:local
```

> 專案 CI 亦會自動將多架構映像推送至 GitHub Container Registry：`ghcr.io/gjchentw/go-qkmj`。

### 3. Docker Compose：預設單節點與選用監控／未來叢集擴展

專案根目錄的 [compose.yaml](../compose.yaml) 為**可重現的單節點部署範例**，包含 `rqlite-1`（鎖定 `rqlite/rqlite:10.10.2`）與 `qkmj`（使用官方預編譯多架構映像 `ghcr.io/gjchentw/go-qkmj:edge` 搭配 `pull_policy: always`，無須本機編譯），並將選用的 **Grafana Alloy** 監控服務置於 `monitoring` profile。

> **注意**：`compose.yaml` 已精煉為單節點範例，**不再支援**舊版 `docker compose --profile ha`。若需多節點高可用叢集，請見下方「未來擴展為多節點叢集」說明。

#### 步驟 1：建立 `.env` 設定檔

所有服務環境變數皆透過 `env_file`（`path: .env`、`required: false`）注入。初次試跑可不建立 `.env` 直接以預設值啟動；正式或客製化部署建議先複製範本：

```bash
cp .env.example .env
```

[.env.example](../.env.example) 已依功能分組（rqlite、Store、Node、SSH、Web/TLS、Health/MOTD、Gemini AI、Grafana Alloy），必填項保留安全預設值，選填項預設以 `#` 註解：
- **安全注意事項**：`.env` 已列入 `.gitignore`，**切勿將包含 `GEMINI_API_KEY`、`GRAFANA_CLOUD_API_TOKEN` 或私鑰路徑的 `.env` 提交至版本控制**。
- **MOTD 路徑說明**：程式預設 `QKMJ_MOTD_FILE=motd.txt`，而容器映像將公告檔打包於 `/motd.txt`，因此 `.env.example` 與 `compose.yaml` 預設使用 `/motd.txt`。
- **rqlite Volume 權限與 10.10.2 注意事項**：`rqlite/rqlite:10.10.2` 以非 root 使用者 `rqlite`（`uid=1000`）執行，且 entrypoint 會自動附加 `DATA_DIR`（預設 `/rqlite/file/data`），因此 `compose.yaml` 將 named volume 掛載於 `/rqlite/file` 並省略結尾資料目錄參數；若改為宿主機 bind mount，請確認目錄對 `uid=1000` 具備寫入權限。

#### 步驟 2：啟動預設單節點並驗證 `/healthz`

```bash
# 預設單節點：啟動 rqlite-1 (10.10.2) + qkmj (edge)
# 對外埠位：SSH 2222 / Web HTTPS/WSS 8443 / Health & Metrics 8081 / rqlite 4001
docker compose up -d

# 檢查節點健康狀態與版本資訊
curl http://localhost:8081/healthz
```

#### 切換至固定版本映像（生產環境推薦）

`compose.yaml` 預設追蹤 `ghcr.io/gjchentw/go-qkmj:edge`（每次啟動由 `pull_policy: always` 檢查最新 `main` 建置）。若生產環境需鎖定版本，可將 `qkmj` 的 `image` 改為特定語意化標籤並將 `pull_policy` 改為 `if_not_present`（或移除）：

```yaml
  qkmj:
    image: ghcr.io/gjchentw/go-qkmj:v0.2.0
    pull_policy: if_not_present
```

#### 選用監控：啟用 Grafana Alloy（`--profile monitoring`）

若要將指標推送至 Grafana Cloud，請於 `.env` 取消註解並填入 `GRAFANA_CLOUD_PROM_URL`、`GRAFANA_CLOUD_PROM_USER` 與 `GRAFANA_CLOUD_API_TOKEN`，再以 `monitoring` profile 啟動：

```bash
docker compose --profile monitoring up -d
```

- 未啟用 `monitoring` profile 時，單節點啟動完全不依賴 Grafana Cloud 設定。
- 若啟用 `--profile monitoring` 但未設定上述三個變數，`qkmj` 與 `rqlite-1` 仍會正常運作，而 `alloy` 容器日誌會明確記錄 `remote_write` 端點或驗證錯誤（可用 `docker compose --profile monitoring logs alloy` 排查）。

#### 未來擴展為多節點叢集（Cluster）

每個 `go-qkmj` 節點皆維護各自獨立的記憶體內 Lobby 與 Table Actor，僅在帳號認證、偏好讀寫與單局結算（`SettleHand`）時對 `rqlite` 發出語意原子批次交易，避免高頻心跳寫入造成 Raft 瓶頸。

當單節點流量成長、需要擴展為 3 節點 `rqlite` Raft 叢集時，請參考 `.env.example` 中註解保留的叢集變數（預設註解、不影響單節點啟動）並建立獨立的 `compose.override.yaml`：
1. 為每個 `rqlite` 節點設定唯一的 `NODE_ID`、`HTTP_ADV_ADDR` 與 `RAFT_ADV_ADDR`。
2. `rqlite 10.10.2` 的叢集加入與自動引導係透過 CLI 旗標設定：於新增節點的 `command:` 加上 `-join=http://rqlite-1:4001`（或全節點統一使用 `-bootstrap-expect=3 -join=...`）。
3. 將 `qkmj` 的 `QKMJ_STORE_DSN` 更新為以逗號分隔的所有 rqlite 節點位址（例如 `http://rqlite-1:4001,http://rqlite-2:4001,http://rqlite-3:4001`），並為額外 `qkmj` 節點設定獨立的 `QKMJ_NODE_NAME`。

---

## 二、CLI 旗標與環境變數完整對照

所有設定皆可透過命令列旗標或環境變數注入；當兩者同時指定時，**命令列旗標優先於環境變數**（核對自 [cmd/qkmj/main.go](../cmd/qkmj/main.go)）。

### 基礎與執行模式

| CLI 旗標 | 環境變數 | 預設值 | 說明 |
|---|---|---|---|
| `--version` | — | `false` | 印出版本、commit 與建置時間後結束 |
| `--local-tui` | — | `false` | 本機互動模式：在當前終端啟動內嵌大廳與 AI 陪打，不開啟網路閘道 |
| `--node-name` | `QKMJ_NODE_NAME` | 隨機 Docker 風格名稱 | 顯示於歡迎畫面與 `/healthz` 的節點名稱 |
| `--bootstrap-admin` | `QKMJ_BOOTSTRAP_ADMIN` | `""` | 啟動時將指定已存在帳號賦予 `admin` 權限 |
| `--health-addr` | `QKMJ_HEALTH_ADDR` | `:8081` | HTTP `/healthz` 監聽位址（設為空字串停用） |
| `--motd-file` | `QKMJ_MOTD_FILE` | `motd.txt` | 連線歡迎畫面下方之純文字 MOTD 公告檔路徑（預設隨 repo／映像附帶 `motd.txt`，每次新連線即時熱重載，上限 8 KiB／16 列；明確設為空字串停用） |

### 儲存後端（SQLite / rqlite）

| CLI 旗標 | 環境變數 | 預設值 | 說明 |
|---|---|---|---|
| `--store-driver` | `QKMJ_STORE_DRIVER` | `sqlite` | 儲存驅動：`sqlite` 或 `rqlite` |
| `--store-dsn` | `QKMJ_STORE_DSN` | `qkmj.db` | SQLite 檔案路徑／`:memory:`，或以逗號分隔的 rqlite HTTP URL（如 `http://rqlite-1:4001,http://rqlite-2:4001`） |
| `--rqlite-consistency` | `QKMJ_RQLITE_CONSISTENCY` | `weak` | rqlite 讀取一致性層級：`none`、`weak` 或 `strong` |

### SSH 終端閘道

| CLI 旗標 | 環境變數 | 預設值 | 說明 |
|---|---|---|---|
| `--ssh-addr` | `QKMJ_SSH_ADDR` | `:2222` | SSH 閘道監聽位址（設為空字串停用） |
| `--ssh-host-key-path` | `QKMJ_SSH_HOST_KEY_PATH` | `""` | 選配本機 SSH Host Key 檔案路徑；未指定時自動產生並持久化於儲存後端，確保多節點共享同一指紋 |

### Web HTTPS / WSS 終端閘道（強制 TLS）

| CLI 旗標 | 環境變數 | 預設值 | 說明 |
|---|---|---|---|
| `--web-addr` | `QKMJ_WEB_ADDR` | `:8443` | Web HTTPS/WSS 閘道監聽位址（設為空字串停用） |
| `--web-tls-cert` | `QKMJ_WEB_TLS_CERT` | `""` | PEM 格式 TLS 憑證檔案路徑（須與 `--web-tls-key` 成對提供） |
| `--web-tls-key` | `QKMJ_WEB_TLS_KEY` | `""` | PEM 格式 TLS 私鑰檔案路徑；未提供時自動於記憶體產生自簽 ECDSA P-256 憑證 |
| `--web-tls-hosts` | `QKMJ_WEB_TLS_HOSTS` | `""` | 以逗號分隔的額外自簽憑證 SAN DNS 名稱或 IP |
| `--web-allowed-origins` | `QKMJ_WEB_ALLOWED_ORIGINS` | `""` | 選配 WebSocket `Origin` 白名單（逗號分隔）；預設空值允許任意 Origin（因採 TUI 互動登入、無瀏覽器 Cookie 認證，方便第三方 BBS WSS 客戶端連線） |

### Gemini AI 玩家（選配）

| CLI 旗標 | 環境變數 | 預設值 | 說明 |
|---|---|---|---|
| `--gemini-api-key` | `GEMINI_API_KEY` | `""` | Google AI API Key；未設定時自動安全停用所有 AI 玩家 |
| `--max-bots` | `QKMJ_MAX_BOTS` | `10` | 單一節點允許同時在線之 AI 上限（範圍 `0..10`，設為 `0` 停用） |
| `--bot-think-scale` | `QKMJ_BOT_THINK_SCALE` | `1.0` | AI 類人類思考冷卻與「說完話再出牌」節奏倍率（範圍 `0..3.0`；`1.0` 約為真人 3/4 速度，`0` 停用思考延遲） |
| `--bot-personas-file` | `QKMJ_BOT_PERSONAS_FILE` | `""` | 選配 YAML／JSON 外部 AI 人設覆寫檔路徑（預設空字串不啟用；範本見 [deploy/bot-personas.example.yaml](../deploy/bot-personas.example.yaml)，完整維運與創作指南見 [docs/bot-personas.md](bot-personas.md)） |
| `--gemini-decision-model` | `QKMJ_GEMINI_DECISION_MODEL` | `gemini-decision-2` | 出牌與吃碰槓胡決策模型 ID（Google Decisions API） |
| `--gemini-chat-model` | `QKMJ_GEMINI_CHAT_MODEL` | `gemini-3.8-flash` | 牌桌閒聊模型 ID（明確設為空字串可停用 AI 閒聊但保留打牌決策） |
| `--gemini-base-url` | `QKMJ_GEMINI_BASE_URL` | `https://generativelanguage.googleapis.com` | Google AI API 端點位址 |
| `--gemini-decision-timeout` | `QKMJ_GEMINI_DECISION_TIMEOUT` | `2s` | 單次決策 API 逾時時間（須為正數） |
| `--gemini-chat-timeout` | `QKMJ_GEMINI_CHAT_TIMEOUT` | `8s` | 單次牌桌閒聊 API 逾時時間（須為正數） |

> **安全提醒**：請透過環境變數或 Secret Manager 注入 `GEMINI_API_KEY`，避免直接寫入命令列參數或版控檔案。
>
> **自訂 AI 人設說明**：指定 `--bot-personas-file`（或 `QKMJ_BOT_PERSONAS_FILE`）後，支援 YAML 與標準 JSON 針對 `QKMJ0`–`QKMJ9` 做部分角色／部分欄位覆寫（檔案上限 `64 KiB`、組合後系統提示詞上限 `480` 字元、4 條核心安全與台灣麻將用語規則不可覆寫）。啟動時無論是否設定 `GEMINI_API_KEY` 皆嚴格驗證（fail-fast）；執行期於每次 Bot 入座自動檢查異動熱重載，若事後改壞檔案則記 `WARN` 並沿用上一份有效設定。在 Docker 主機使用 `vim`/`sed -i` 熱編輯時，建議改以目錄掛載（如 `./config:/etc/qkmj:ro` 並設 `QKMJ_BOT_PERSONAS_FILE=/etc/qkmj/bot-personas.yaml`）以避免單檔 bind-mount 綁定舊 inode。詳細熱重載驗收、排錯表、避雷詞彙與創作範例請見 **[docs/bot-personas.md](bot-personas.md)**。

---

## 三、TLS 憑證與反向代理設定

`go-qkmj` 的 Web 閘道強制啟用 TLS 1.2+，支援兩種上線模式：

1. **直接掛載憑證（推薦正式站點）**：透過 Let's Encrypt／Certbot 取得憑證後設定 `QKMJ_WEB_TLS_CERT` 與 `QKMJ_WEB_TLS_KEY`。
2. **反向代理（Nginx / Caddy）轉發至本機自簽 `:8443`**：
   - 若前端使用 Nginx／Caddy 終止外部 TLS，務必正確轉發 WebSocket 升級標頭與 **`Sec-WebSocket-Protocol`**，否則 Waterball／PttChrome 等 BBS WSS Telnet 客戶端將無法觸發 `telnet` subprotocol 協商。

Nginx 轉發關鍵設定範例：

```nginx
location / {
    proxy_pass https://127.0.0.1:8443;
    proxy_ssl_verify off;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header Sec-WebSocket-Protocol $http_sec_websocket_protocol;
    proxy_read_timeout 3600s;
}
```

---

## 四、健康檢查與監控

`go-qkmj` 於 `--health-addr`（預設 `:8081`）與 Web 閘道 `:8443` 皆提供 `GET /healthz`，回傳結構化 JSON：

```json
{
  "status": "ok",
  "version": "v1.0.0",
  "node": "qkmj-node-1",
  "driver": "rqlite",
  "ai": "enabled"
}
```

- 建議僅於內網暴露 `:8081`，作為 Kubernetes `readinessProbe`／`livenessProbe` 或 Docker Compose `healthcheck` 目標。
- Web 閘道預設限制單節點最高同時在線 **256** 個互動工作階段，並針對慢速消費者啟用有界輸出佇列與背壓剔除（預設逾時 `5s`），防止單一異常連線耗盡伺服器記憶體。

---

## 五、離線／遠端帳號管理工具（`qkmj mjrec`）

致敬原版 QKMJ 的 `mjrec` 管理工具，`go-qkmj` 直接內建 `qkmj mjrec` CLI 子指令，共用 `QKMJ_STORE_DRIVER`、`QKMJ_STORE_DSN`、`QKMJ_RQLITE_CONSISTENCY` 環境變數與對應旗標，同時支援本機 SQLite 與遠端 `rqlite` 叢集，且不會啟動任何網路監聽埠：

```bash
# 查看所有子指令說明
./bin/qkmj mjrec help

# 查詢高籌碼帳號或目前被封鎖的帳號（預設排除內建 AI 機器人 QKMJ0..QKMJ9）
./bin/qkmj mjrec list --min-balance 50000
./bin/qkmj mjrec list --banned

# 檢視單一帳號詳細戰績、VIP 等級與近期稽核紀錄
./bin/qkmj mjrec show alice

# 協助忘記密碼的玩家重設密碼（未指定 --password 時以 crypto/rand 產生 12 字元臨時密碼並輸出一次）
./bin/qkmj mjrec resetpw alice
./bin/qkmj mjrec resetpw alice --password newTempPass123

# 調整籌碼／經驗值（含稽核日誌）
./bin/qkmj mjrec setmoney alice 50000 --reason "異常回補"
./bin/qkmj mjrec setexp alice 10000 --reason "資料校正"

# 離線管理角色、封鎖與稽核日誌
./bin/qkmj mjrec role add alice moderator --reason "值班管理員"
./bin/qkmj mjrec ban baduser --duration 7d --reason "惡意洗版"
./bin/qkmj mjrec unban baduser
./bin/qkmj mjrec logs --limit 20

# 刪除真人帳號與關聯資料（強制 --yes 防誤刪；禁止刪除內建機器人）
./bin/qkmj mjrec delete olduser --yes
```

在 Docker／`rqlite` 環境中可直接透過 `docker exec` 執行：

```bash
docker exec go-qkmj /qkmj mjrec resetpw alice
```

> **維運提醒**：`resetpw`、`ban`、`list`、`show`、`logs` 可隨時安全執行；若欲對**正在線上**的玩家執行 `setmoney`、`setexp` 或 `delete`，建議先由線上管理員 `/kill <玩家>` 踢下線或於維護視窗操作，避免牌局結算覆寫剛調整的數值。

---

## 9. 可觀測性與 Grafana Cloud 串接

`--health-addr`（預設 `:8081`）同時提供 `GET /healthz` 與 `GET /metrics`（Prometheus text exposition `0.0.4`），並於 `compose.yaml` 提供選用 `profiles: ["monitoring"]` 的 **Grafana Alloy** 服務。

完整的 Grafana Cloud 憑證設定、啟動排錯，以及建議的**公開玩家熱度 Dashboard** 與**內部維運 Dashboard** PromQL，請見 [docs/observability.md](./observability.md)。


