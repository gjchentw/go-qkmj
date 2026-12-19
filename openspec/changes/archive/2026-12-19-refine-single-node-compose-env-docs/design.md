# Design: 精煉單節點 Compose 部署範例與環境設定文件

## 1. Single-Node Compose Topology

精煉後的 `compose.yaml` 僅包含三個服務（預設啟動前兩者，`alloy` 為選用）：
1. `rqlite-1`：`rqlite/rqlite:10.10.2`，單節點 Raft store，掛載 named volume `rqlite1-data:/rqlite/file/data`，開放 `4001:4001`，保留 `/readyz` healthcheck。
2. `qkmj`：`ghcr.io/gjchentw/go-qkmj:edge`（`pull_policy: always`），`depends_on: rqlite-1 (service_healthy)`，映射 `2222:2222`（SSH）、`8443:8443`（Web HTTPS/WSS）、`8081:8081`（Health/Metrics），`restart: unless-stopped`。
3. `alloy`：`grafana/alloy:v1.8.3`，`profiles: ["monitoring"]`，掛載 `./deploy/alloy/config.alloy:/etc/alloy/config.alloy:ro`，透過 `env_file` 讀取 Grafana Cloud 憑證。

移除 `rqlite-2`、`rqlite-3`、`qkmj-2`、`qkmj-3`、`ha` profile 與 `rqlite2-data`、`rqlite3-data`。

## 2. qkmj Edge Image 與 Pull Policy

- `qkmj` 使用 `image: ghcr.io/gjchentw/go-qkmj:edge` 搭配 `pull_policy: always`，確保每次 `docker compose up -d` 皆檢查並拉取最新 `main` 分支建置的多架構映像（`linux/amd64`、`linux/arm64`）。
- 固定版本替代方案：於 `docs/deployment.md` 說明可將映像標籤改為特定語意化版本（例如 `ghcr.io/gjchentw/go-qkmj:v0.2.0`）並將 `pull_policy` 改為 `if_not_present` 或移除。

## 3. rqlite 10.10.2 相容性與 Volume 權限

- **CLI / Env 相容性**：`rqlite/rqlite:10.10.2` 的 `docker-entrypoint.sh` 在 `command` 以 `-` 開頭時會自動於結尾附加 `DATA_DIR`（預設 `/rqlite/file/data`），因此 `compose.yaml` **不得**再手動傳入結尾 `/rqlite/file/data` 參數（否則報 `arguments after data directory are not accepted`）。支援 `NODE_ID`、`DATA_DIR`、`HTTP_ADDR`、`RAFT_ADDR`、`HTTP_ADV_ADDR`、`RAFT_ADV_ADDR` 環境變數。
- **Healthcheck**：映像內建 `/usr/bin/wget`（無 `curl`），使用 `wget -qO- http://127.0.0.1:4001/readyz` 驗證就緒。
- **Volume 權限**：映像以非 root `rqlite`（`uid=1000`）執行，僅 `/rqlite/file` 預先建立且屬 `rqlite:rqlite`；故改掛載 `rqlite1-data:/rqlite/file` 讓 Docker 自動繼承擁有權，並於 `docs/deployment.md` 提醒 bind mount 需確保 `uid=1000` 可寫。

## 4. `.env`、`.env.example` 與 Compose Variable Interpolation 責任邊界

- **`.env.example`（進版控）**：唯一的文件化設定範本，包含所有 required 與 optional（註解）變數與安全預設值，**嚴禁包含任何真實密碼、API key 或 token**。
- **`.env`（不進版控，加入 `.gitignore`）**：使用者執行 `cp .env.example .env` 後的本機實際設定檔。
- **Compose `env_file` 與 Interpolation**：
  - `compose.yaml` 各服務統一使用 `env_file: [{ path: .env, required: false }]` 將 `.env` 變數直接注入容器環境。
  - 選用 `required: false` 使初次體驗者無需建立 `.env` 即可啟動預設單節點；需要自訂或啟用 Alloy 時再建立 `.env`。
  - 避免在 `compose.yaml` 重複撰寫大量 `environment:` interpolation，僅在容器需要固定預設值或非環境變數覆寫時保留最小必要設定。

## 5. 環境變數分組（`.env.example`）

1. **rqlite（Single-Node & Commented Cluster）**：
   - 單節點：`NODE_ID=rqlite-1` 等預設註解或說明；叢集範例（`# RQLITE_JOIN=...` / 多節點 `-join`、`NODE_ID`、`HTTP_ADV_ADDR`、`RAFT_ADV_ADDR`）預設註解，不影響單節點啟動。
2. **qkmj — Store（Required）**：`QKMJ_STORE_DRIVER=rqlite`、`QKMJ_STORE_DSN=http://rqlite-1:4001`、`QKMJ_RQLITE_CONSISTENCY=weak`。
3. **qkmj — Node（Optional）**：`QKMJ_NODE_NAME=qkmj-node-1`、`# QKMJ_BOOTSTRAP_ADMIN=`。
4. **qkmj — SSH（Required / Optional）**：`QKMJ_SSH_ADDR=:2222`、`# QKMJ_SSH_HOST_KEY_PATH=`。
5. **qkmj — Web / TLS（Required / Optional）**：`QKMJ_WEB_ADDR=:8443`、`# QKMJ_WEB_TLS_CERT=`、`# QKMJ_WEB_TLS_KEY=`、`# QKMJ_WEB_TLS_HOSTS=`、`# QKMJ_WEB_ALLOWED_ORIGINS=`。
6. **qkmj — Health & MOTD（Required / Optional）**：`QKMJ_HEALTH_ADDR=:8081`、`QKMJ_MOTD_FILE=/motd.txt`（註明程式碼預設為 `motd.txt`，容器內路徑為 `/motd.txt`）。
7. **qkmj — Gemini AI（Optional，預設註解）**：`# GEMINI_API_KEY=`、`# QKMJ_MAX_BOTS=10`、`# QKMJ_BOT_THINK_SCALE=1.0`、`# QKMJ_GEMINI_DECISION_MODEL=`、`# QKMJ_GEMINI_CHAT_MODEL=`、`# QKMJ_GEMINI_BASE_URL=`、`# QKMJ_GEMINI_DECISION_TIMEOUT=`、`# QKMJ_GEMINI_CHAT_TIMEOUT=`。
8. **Grafana Alloy Monitoring（Optional，啟用 `--profile monitoring` 時必填）**：`# GRAFANA_CLOUD_PROM_URL=`、`# GRAFANA_CLOUD_PROM_USER=`、`# GRAFANA_CLOUD_API_TOKEN=`。未設定時，預設單節點啟動完全不受影響；若啟用 `monitoring` profile 但未設定這三項，Alloy `remote_write` 會因缺少端點與憑證而無法推送指標（可於 `docker compose logs alloy` 診斷）。

## 6. 文件更新策略與 Migration / Rollback

- **`docs/deployment.md`（正體中文）**：重構 Compose 章節，明確區分「預設單節點啟動」、「選用 Grafana Alloy 監控（`--profile monitoring`）」與「未來擴展為多節點叢集」，並說明 edge image、固定版本切換、rqlite 10.10.2、`.env` 安全注意事項與 `/healthz` 驗證。
- **`README.md` 與 `docs/observability.md`**：同步移除 `--profile ha` 範例。
- **Rollback**：若需回退，透過 `git checkout` 還原 `compose.yaml` 與文件即可，既有 `rqlite1-data` volume 資料不受影響。

## 7. Verification Plan

- `docker compose config --quiet`（預設單節點）與 `docker compose --profile monitoring config --quiet` 通過語法檢查。
- 確認 `docker compose --profile ha config` 不再有 `ha` 服務。
- `docker compose up -d qkmj` 成功拉取 `ghcr.io/gjchentw/go-qkmj:edge` 並啟動，`curl http://localhost:8081/healthz` 回傳 HTTP 200。
- `rqlite-1`（`10.10.2`）healthcheck 顯示 `healthy`。
- 檢查 `ghcr.io/gjchentw/go-qkmj:edge` manifest 支援 `linux/amd64` 與 `linux/arm64`。
- 執行 `make check` 確保 repository 品質閘門全數通過。
