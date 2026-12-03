# Tasks

## 1. `internal/bot`：調整預設幹話 LLM 逾時至 `8s`

- [x] 1.1 （TDD RED → GREEN）於 `internal/bot/google_test.go` 新增測試驗證 `DefaultChatTimeout == 8 * time.Second`、`DefaultDecisionTimeout == 2 * time.Second` 與未指定選項時 `NewGoogleClient` 採用該預設值（並保留 `WithChatTimeout`／`WithDecisionTimeout` 覆寫行為）；將 `internal/bot/google.go` 之 `DefaultChatTimeout` 更新為 `8 * time.Second`，執行 `make test-race` 通過。

## 2. `cmd/qkmj`：新增 AI LLM 逾時旗標與環境變數組態

- [x] 2.1 （TDD RED → GREEN）於 `cmd/qkmj/main_test.go` 新增測試覆蓋 `QKMJ_GEMINI_CHAT_TIMEOUT`／`--gemini-chat-timeout` 與 `QKMJ_GEMINI_DECISION_TIMEOUT`／`--gemini-decision-timeout` 的預設值（`8s`／`2s`）、環境變數讀取、旗標覆寫環境變數、無效或非正數時間長度（`0s`、`-1s`、`invalid`）於 `parseConfig` 拒絕，以及 `buildBotFactory`／`initAI` 正確透傳逾時與記錄日誌（且絕不洩漏 `GEMINI_API_KEY`）；於 `cmd/qkmj/main.go` 實作 `parseDurationEnv`、旗標綁定、驗證與 `GoogleOption` 透傳，執行 `make test-race` 通過。

## 3. 全域品質閘門與 5 軸程式碼審查

- [x] 3.1 執行 `openspec validate tune-ai-llm-timeouts --strict`、`make check`、`make coverage-check`（總覆蓋率 >= 90%）、`GOWORK=off make check`、`GOWORK=off make coverage-check` 全部通過，並依 `code-review-and-quality` 完成完整 `git diff` 5 軸審查（0 Critical / 0 High），確認無 `go.mod` 本機 `replace`。

## Workflow follow-up

- 待使用者審核實作完成後，依序執行 spec 同步、變更歸檔、提交與推送。
