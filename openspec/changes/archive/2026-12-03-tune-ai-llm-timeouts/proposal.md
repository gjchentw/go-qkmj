# Proposal

## Why

目前 AI 玩家呼叫非同步牌桌幹話模型（預設 `gemini-4-hydrogen`，啟用 `thinkingLevel = "LOW"`）的預設請求逾時 [`DefaultChatTimeout`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/google.go#L33) 為 `4s`。在思考模型加上跨區網路尾延遲下，4 秒容易觸發逾時導致 AI 幹話被靜默略過；且 `cmd/qkmj` 尚未提供命令列旗標或環境變數以於部署期微調 LLM 逾時。

## What Changes

- **調升預設幹話 LLM 逾時至 `8s`（`internal/bot`）**：
  - 將 `bot.DefaultChatTimeout` 由 `4 * time.Second` 調整為 `8 * time.Second`；出牌決策同步主路徑的 `bot.DefaultDecisionTimeout` 維持 `2 * time.Second`（確保逾時即時降級至本機啟發式、不拖慢對局節奏）。
- **新增 AI LLM 逾時啟動組態旗標與環境變數（`cmd/qkmj`）**：
  - 新增 `--gemini-chat-timeout` / `QKMJ_GEMINI_CHAT_TIMEOUT`（Go duration 格式，預設 `8s`）與 `--gemini-decision-timeout` / `QKMJ_GEMINI_DECISION_TIMEOUT`（Go duration 格式，預設 `2s`），於啟動解析期驗證必須為合法正數時間長度，並於 `buildBotFactory` 透傳至 `bot.WithChatTimeout` 與 `bot.WithDecisionTimeout`。
  - 啟動日誌 `qkmj ai ready` 一併記錄實際生效之 `decision_timeout` 與 `chat_timeout` 便於觀測。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，屬於既有 AI 玩家規格之逾時預設與啟動組態擴充 -->

### Modified Capabilities
- `bot/ai-player`: 將非同步牌桌幹話 LLM 預設逾時由 `4s` 調升為 `8s`，並擴充 `cmd/qkmj` 啟動組態支援以環境變數與命令列旗標設定聊天與決策 LLM 逾時（非正數或格式錯誤於啟動期拒絕）。

## Impact

- 受影響套件與檔案：
  - `internal/bot/google.go`、`internal/bot/google_test.go`
  - `cmd/qkmj/main.go`、`cmd/qkmj/main_test.go`
- 零外部相依新增，不影響既有出牌決策同步主路徑、不阻塞打牌與關機流程（`Bot.Stop()` 與 `Lobby.Close()` 皆透過可取消 context 即時中止進行中的 HTTP 請求）。
