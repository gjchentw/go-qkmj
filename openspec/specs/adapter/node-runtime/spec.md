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
收到 `SIGINT`/`SIGTERM` 或任一必要監聽器啟動失敗時，`cmd/qkmj` MUST 依嚴格順序完成優雅關機：先停止接收新連線並關閉 `SSH Gateway`、`Web Gateway` 與 `Health Server`，等待活躍終端會話結束後，再依序執行 `Lobby.Close()` 與 `Store.Close()`。`Dockerfile` SHALL 暴露 `2222`、`8443`、`8081` 埠，`compose.yaml` SHALL 映射對應埠號並維持預設與 `--profile ha` 語法有效；`cmd/qkmj/arch_test.go` MUST 驗證 `internal/adapter/ssh` 與 `internal/adapter/web` 存在且嚴格遵守單向分層（禁止匯入 `internal/store` 或 `os/exec`）。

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

### Requirement: Compose 選用 monitoring profile 整合 Grafana Alloy
`compose.yaml` SHALL 透過 `profiles: ["monitoring"]` 提供選用 `alloy` 服務，掛載 `deploy/alloy/config.alloy` 範本於內網抓取 `qkmj:8081/metrics`（及 HA 節點 `qkmj-2:8081`、`qkmj-3:8081`）與 `rqlite-*:4001/metrics` 並 `remote_write` 至 Grafana Cloud；預設與 `--profile ha` 啟動 MUST NOT 依賴 `alloy` 或 Grafana Cloud 環境變數。

#### Scenario: 驗證預設、ha 與 monitoring 三種 Compose 啟動組態語法有效
- **WHEN** 分別執行 `docker compose config`、`docker compose --profile ha config` 與 `docker compose --profile monitoring config`
- **THEN** 三者皆通過 Compose 語法驗證，且僅 `monitoring` profile 包含 `alloy` 服務
