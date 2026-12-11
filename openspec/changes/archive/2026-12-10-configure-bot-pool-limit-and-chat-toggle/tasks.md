# Tasks

## 1. AI 帳號池同時在席上限（`internal/bot/pool.go`）

- [x] 1.1 （RED → GREEN）於 `internal/bot/pool_test.go` 新增單元測試，驗證 `WithMaxActiveBots`：（a）建構期拒絕 `0`、負數及超過帳號總數之值並回傳 `ErrInvalidConfig`；（b）未設定時預設上限等於帳號總數（`DefaultMaxBots == 10`）；（c）設為 `3` 時從全部 `QKMJ0`–`QKMJ9` 10 位角色隨機不重複配發，第 4 次申請立即回傳 `ErrNoAvailableBot`，釋放 1 名後再次申請可成功從剩餘空閒角色中隨機取得；於 `internal/bot/pool.go` 實作 `DefaultMaxBots`、`WithMaxActiveBots`、`MaxActive()` 與 `reserveAccount` 上限檢查，執行 `make test-race` 通過。

## 2. 聊天模型空字串停用 AI 發言聊天（`internal/bot/google.go`、`pool.go`）

- [x] 2.1 （RED → GREEN）更新並新增 `internal/bot/google_test.go` 測試，驗證 `WithChatModel("")` 與 `WithChatModel("   ")` 合法建立 `GoogleClient` 且 `ChatEnabled() == false`、`ChatModel() == ""`，呼叫 `GenerateBanter` 立即回傳 `"", nil` 且對測試 HTTP 伺服器發出零次請求（同時 `Decide` 仍正常呼叫 Decisions API，且 `WithDecisionModel("  ")` 仍回傳 `ErrInvalidConfig`）；於 `internal/bot/google.go` 實作 `WithChatModel` 空值停用、`ChatEnabled()` 與 `GenerateBanter` 短路，執行 `make test-race` 通過。
- [x] 2.2 （RED → GREEN）於 `internal/bot/pool_test.go` 新增測試，驗證透過 `NewGooglePool` 傳入 `WithChatModel("")` 取得之 AI 機器人不會掛載 `BanterGenerator`（對聊天事件與胡牌事件零聊天 HTTP 請求且不送出任何桌內聊天），同時仍可正常參與對局決策並於釋放後零 goroutine 洩漏；於 `internal/bot/pool.go` 修改 `NewGooglePool` 僅在 `client.ChatEnabled()` 為真時掛載 `WithBanterGenerator(client)`，執行 `make test-race` 通過。

## 3. 節點組態與執行期串接（`cmd/qkmj/main.go`）

- [x] 3.1 （RED → GREEN）於 `cmd/qkmj/main_test.go`（及同步調整同套件測試檔之 `envLookupFunc` 輔助呼叫）新增組態解析與優先權測試，驗證：（a）`QKMJ_MAX_BOTS`／`--max-bots` 預設 `10`、支援 `0..10`、旗標優先於環境變數，並於 `parseConfig` 拒絕 `-1`、`11`、`abc` 等無效值；（b）`QKMJ_GEMINI_CHAT_MODEL` 未設定時預設 `gemini-3.8-flash`，明確設為 `""` 或 `"   "` 時解析為 `""` 停用聊天，且 `--gemini-chat-model=""` 與 `--gemini-chat-model=<model>` 皆優先覆寫環境變數；於 `cmd/qkmj/main.go` 改採 `envLookupFunc`（`os.LookupEnv`）並實作 `parseIntRangeEnv` 與對應旗標驗證，執行 `make test-race` 通過。
- [x] 3.2 （RED → GREEN）於 `cmd/qkmj/main_test.go` 與 `cmd/qkmj/local_tui_test.go` 新增整合測試，驗證：（a）`QKMJ_MAX_BOTS=0`（即使已設 `GEMINI_API_KEY` 或啟用 `--local-tui`）不建立 AI 池且 `/healthz` 回報 `"ai": "disabled"`；（b）`QKMJ_MAX_BOTS=2` 時 Google AI 池與 `--local-tui` 本機池皆最多允許同時召喚 2 位 AI，第 3 次召喚回報無可用 AI；（c）`QKMJ_GEMINI_CHAT_MODEL=""` 時節點正常啟用 AI 決策但啟動日誌顯示 `chat_enabled=false` 且零聊天 API 請求；於 `cmd/qkmj/main.go` 串接 `initBotPool`、`initAI`、`buildBotFactory`、`buildLocalBotFactory` 與啟動日誌，執行 `make test-race` 通過。

## 4. 整合驗證與品質閘門

- [x] 4.1 執行完整品質閘門 `make check`、`make coverage-check` 與 `GOWORK=off make check`，確認零 lint 錯誤、零資料競態、架構邊界測試通過且測試覆蓋率達標（`>= 90%`）。
- [x] 4.2 針對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），確認零 Critical / High 問題。

## Workflow follow-up

- 實作並通過品質閘門後，同步 delta spec 至主規格並歸檔變更 `configure-bot-pool-limit-and-chat-toggle`。
