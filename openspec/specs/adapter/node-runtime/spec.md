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
收到 `SIGINT`/`SIGTERM` 或任一必要監聽器啟動失敗時，`cmd/qkmj` MUST 依嚴格順序完成優雅關機：先停止接收新連線並關閉 `SSH Gateway`、`Web Gateway` 與 `Health Server`，等待活躍終端會話結束後，再依序執行 `Lobby.Close()` 與 `Store.Close()`。`Dockerfile` SHALL 暴露 `2222`、`8443`、`8081` 埠，`compose.yaml` SHALL 作為單節點範例（僅含 `rqlite-1` 與 `qkmj`，移除 `ha` profile）並映射對應埠號；`cmd/qkmj/arch_test.go` MUST 驗證分層邊界。

#### Scenario: 預設 Compose 啟動僅建立單節點 qkmj 與 rqlite
- **WHEN** 執行 `docker compose config --services`
- **THEN** 僅包含 `rqlite-1` 與 `qkmj`，不包含 `rqlite-2`、`rqlite-3`、`qkmj-2`、`qkmj-3` 或 `ha` profile 服務

#### Scenario: 收到終止訊號依序關閉閘道、大廳與資料庫
- **WHEN** 執行中之伺服器節點收到取消訊號
- **THEN** SSH、Web 與 Health 伺服器於逾時內先停止，接著關閉 `Lobby` 與 `Store`，零 goroutine 洩漏

### Requirement: 預設 motd.txt 與熱重載純文字 MOTD 讀取
儲存庫 SHALL 提供預設兩行 `motd.txt`（第 1 行 `※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：`，第 2 行 `https://github.com/gjchentw/go-qkmj`），每行顯示寬度皆不超過 74 欄以確保網址不折行。`cmd/qkmj` SHALL 提供 `--motd-file` 旗標與 `QKMJ_MOTD_FILE` 環境變數（預設 `"motd.txt"`，空字串停用，旗標優先）並熱重載讀取（上限 8 KiB、最多 16 列，過濾 ASCII 控制字元）；檔案缺失或讀取失敗時 MUST 僅記日誌並回傳空結果。

#### Scenario: 預設 motd.txt 兩行皆不超過 74 欄且網址獨立成行
- **WHEN** `newFileMOTDProvider` 讀取儲存庫預設 `motd.txt`
- **THEN** 回傳精確兩行 `※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：` 與 `https://github.com/gjchentw/go-qkmj`，且兩行皆遠低於 74 欄不折斷網址

#### Scenario: 更新 MOTD 檔案後新連線即時看到最新公告且不需重啟
- **WHEN** `cmd/qkmj` 以 `--motd-file` 指向暫存檔啟動，先後於檔案寫入 `"第一版公告"` 與 `"第二版公告\x1b[31m"` 並各建立一次連線
- **THEN** 兩次連線分別即時取得 `"第一版公告"` 與過濾跳脫控制字元後的 `"第二版公告[31m"`（不含 `\x1b`），無須重啟伺服器；刪除檔案或以 `--motd-file=""` 啟動時仍可正常進入大廳

### Requirement: AI 思考節奏倍率組態（--bot-think-scale / QKMJ_BOT_THINK_SCALE）
`cmd/qkmj` SHALL 提供 `--bot-think-scale` 命令列旗標與 `QKMJ_BOT_THINK_SCALE` 環境變數（旗標優先於環境變數，預設 `1.0`，合法區間 `0..3.0`），並於 `parseConfig` 階段拒絕非數字、負數、大於 `3.0`、`NaN` 或 `Inf` 之無效值。此倍率 MUST 透過 `bot.WithPoolBotOptions(bot.WithThinkScale(cfg.botThinkScale))` 透傳至伺服器 `NewGooglePool` 與 `--local-tui` 離線 AI 帳號池，並於啟動日誌與 `docs/deployment.md` 清楚記錄。

#### Scenario: 解析預設值、環境變數與命令列旗標優先序並拒絕無效倍率
- **WHEN** `parseConfig` 分別以（1）未設定、（2）`QKMJ_BOT_THINK_SCALE=0.5`、（3）`QKMJ_BOT_THINK_SCALE=0.5` 搭配 `--bot-think-scale=1.5`、（4）`--bot-think-scale=0`、（5）無效值（`-0.1`、`3.1`、`NaN`、`abc`）解析組態
- **THEN** （1）生效為 `1.0`、（2）為 `0.5`、（3）為 `1.5`、（4）為 `0.0`；（5）皆於 `parseConfig` 立即回傳錯誤中止啟動

### Requirement: qkmj mjrec 帳號管理 CLI 子指令
`cmd/qkmj` SHALL 支援 `qkmj mjrec <子指令>` CLI 入口（共用 `QKMJ_STORE_DRIVER`、`QKMJ_STORE_DSN`、`QKMJ_RQLITE_CONSISTENCY` 環境變數與對應旗標，且不啟動 SSH／Web／Health 伺服器），提供：`list`、`show <user>`、`resetpw <user> [--password <pw>]`、`setmoney <user> <amount>`、`setexp <user> <exp>`、`role <add|del> <user> <role>`、`ban <user>`、`unban <user>`、`delete <user> --yes` 與 `logs [user]`。`resetpw` 未指定 `--password` 時 MUST 以 `crypto/rand` 產生 12 字元臨時密碼並輸出一次；`delete` 未帶 `--yes` MUST 拒絕執行。

#### Scenario: 透過 qkmj mjrec 完成查詢、重設密碼、調整籌碼經驗與安全刪除
- **WHEN** 維運人員透過 `qkmj mjrec` 依序對指定 SQLite 資料庫執行 `list --min-balance 10000`、`resetpw alice`（不帶 `--password`）、`setmoney alice 88000`、`setexp alice 25000`、`show alice`、`delete alice`（未帶 `--yes`）與 `delete alice --yes`
- **THEN** `list` 輸出符合條件帳號；`resetpw` 產生隨機 12 字元臨時密碼並使其生效；`setmoney` 與 `setexp` 落盤並可於 `show` 見到最新數值與 VIP 等級；未帶 `--yes` 的 `delete` 遭拒且帳號保留，帶 `--yes` 後乾淨刪除帳號並回傳退出碼 0

#### Scenario: qkmj mjrec 支援離線角色與封鎖管理及稽核日誌查詢
- **WHEN** 維運人員執行 `qkmj mjrec role add bob moderator`、`qkmj mjrec ban bob --duration 2h --reason 測試封鎖`、`qkmj mjrec logs bob` 與 `qkmj mjrec unban bob`
- **THEN** 各指令成功更新資料庫並於 `logs` 呈現完整稽核軌跡，且全過程不啟動任何網路監聽埠

### Requirement: Health Server 掛載 /metrics 與背景監控生命週期
`cmd/qkmj` 的 `--health-addr`（`QKMJ_HEALTH_ADDR`）HTTP server SHALL 同時提供 `GET /healthz` 與 `GET /metrics`，不新增第二個 HTTP listener，且 MUST NOT 將 `/metrics` 掛載於玩家向 `--web-addr`（`:8443`）gateway。啟動閘道後應啟動 Store probe 背景 goroutine，並於優雅關機時先將 `qkmj_node_ready` 設為 `0` 再取消背景任務，確保零 goroutine 洩漏。

#### Scenario: 優雅關機時停止背景探測任務且無洩漏
- **WHEN** 伺服器收到 `SIGINT` 或 `SIGTERM` 開始關機流程
- **THEN** `qkmj_node_ready` 立即設為 `0`，背景 Store probe goroutine 於閘道關閉前完全結束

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

### Requirement: 外部 AI 人設 YAML/JSON 設定檔與熱重載（--bot-personas-file / QKMJ_BOT_PERSONAS_FILE）
`cmd/qkmj` SHALL 提供 `--bot-personas-file` 旗標與 `QKMJ_BOT_PERSONAS_FILE` 環境變數（旗標優先於環境變數，預設空字串不啟用外部覆寫）。只要指定非空路徑，無論是否已設定 `GEMINI_API_KEY`，啟動階段 MUST 立即讀取（上限 `64 KiB`）、以嚴格 YAML/JSON 解析頂層 `personas:` map（拒絕未知欄位與未知角色名）並通過 `internal/bot` 安全驗證（fail-fast）；執行期每次 `Pool.AcquireBot` SHALL 檢查檔案變更並熱重載，若事後改壞或檔案暫不可讀則記 warning 日誌並沿用上一份有效設定。

#### Scenario: 啟動階段嚴格驗證並於無 GEMINI_API_KEY 時仍 fail-fast
- **WHEN** 以 `--bot-personas-file` 指向不存在檔案、含未知欄位（如 `speechStyle`）、未知角色（`QKMJ10`）或超過 480 字元上限之 YAML 檔啟動，即使未設定 `GEMINI_API_KEY`
- **THEN** 啟動階段立即回傳明確錯誤中止，不會靜默忽略設定錯誤

#### Scenario: 執行期熱重載更新人設且壞檔不中斷服務
- **WHEN** 節點以合法 YAML 人設檔啟動後，先將 `QKMJ0` 稱號更新為合法新值並觸發 `AcquireBot`，再刻意將檔案改壞為非法 YAML 後再次觸發 `AcquireBot`
- **THEN** 第一次 `AcquireBot` 即時套用最新稱號；第二次改壞後記錄 warning 日誌並安全沿用前一份有效設定，不回傳錯誤也不影響對局

#### Scenario: 支援標準 JSON 格式與部分欄位覆寫
- **WHEN** 站長透過 `QKMJ_BOT_PERSONAS_FILE` 指定合法 JSON 格式之部分覆寫檔（僅覆寫 `QKMJ3` 的 `title` 與 `talkativeness`）
- **THEN** 解析器成功載入並僅覆寫 `QKMJ3` 對應欄位，其餘欄位與角色保留內建預設

### Requirement: 內建 10 組人設範例檔、維運與創作文件同步
儲存庫 SHALL 提供 `deploy/bot-personas.example.yaml` 完整範例檔（含繁體中文欄位說明註解與完整 `QKMJ0`–`QKMJ9` 內建人設），並以自動化單元測試驗證該檔案可通過嚴格載入器解析且內容與 `bot.DefaultPersonas()` 完全一致。儲存庫 SHALL 提供正體中文專章 `docs/bot-personas.md`（涵蓋 Docker 目錄掛載熱重載、`docker logs` 驗收與排錯對照表、480 字元預算拆解、`SanitizeBanter` 避雷詞彙、`talkativeness` 體感配比、主題覆寫範例與外部 LLM 輔助生成 Prompt），並於 `.env.example`、`compose.yaml`、`docs/deployment.md`、`README.md` 與 `README.en.md` 同步連結與說明。

#### Scenario: 範例檔與程式內建 10 組人設保持完全同步
- **WHEN** 執行 `cmd/qkmj` 單元測試載入 `deploy/bot-personas.example.yaml`
- **THEN** 檔案通過嚴格解析與驗證，且解析出之 10 組 `Persona` 與 `bot.DefaultPersonas()` 逐欄一致
