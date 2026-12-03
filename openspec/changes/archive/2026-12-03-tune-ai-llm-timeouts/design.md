# Design

## Context

`internal/bot/google.go` 目前已透過 [`WithChatTimeout`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/google.go#L150-L158) 與 [`WithDecisionTimeout`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/google.go#L139-L147) 支援自訂逾時，預設值分別為 `DefaultChatTimeout = 4 * time.Second` 與 `DefaultDecisionTimeout = 2 * time.Second`；而 `cmd/qkmj/main.go` 的 `parseConfig` 與 `buildBotFactory` 尚未將這兩組逾時選項暴露為 CLI 旗標與環境變數（動機詳見 `proposal.md`）。

## Goals / Non-Goals

**Goals:**
- 將 `bot.DefaultChatTimeout` 調整為 `8 * time.Second`，提升 `gemini-4-hydrogen`（`thinkingLevel = "LOW"`）幹話生成在思考＋尾延遲情境下的成功率。
- 於 `cmd/qkmj` 新增 `--gemini-chat-timeout` / `QKMJ_GEMINI_CHAT_TIMEOUT`（預設 `bot.DefaultChatTimeout` = `8s`）與 `--gemini-decision-timeout` / `QKMJ_GEMINI_DECISION_TIMEOUT`（預設 `bot.DefaultDecisionTimeout` = `2s`），並透過 Go 標準庫 `time.ParseDuration` 與 `fs.DurationVar` 進行嚴格正數驗證。
- 在 `buildBotFactory` 中將解析後之逾時透傳至 `bot.WithDecisionTimeout` 與 `bot.WithChatTimeout`，並於 `initAI` 啟動日誌 `qkmj ai ready` 記錄 `decision_timeout` 與 `chat_timeout`。

**Non-Goals:**
- 不變更 `bot.DefaultDecisionTimeout`（維持 `2s`，保護同步出牌節奏並由本機啟發式即時備援）。
- 不變更 `bot.DefaultActionSubmitTimeout`（`3s`，內部牌桌 Actor RPC 逾時）或 `banterLoop` 防洗版／過時丟棄邏輯（`isJobStale` 已在 LLM 回傳後自動過濾過時回覆）。

## Decisions

### Decision 1：將 `DefaultChatTimeout` 由 `4s` 調升為 `8s`，維持 `DefaultDecisionTimeout` 為 `2s`
- **做法**：修改 `internal/bot/google.go` 之 `DefaultChatTimeout = 8 * time.Second`，並於 `GoogleClient` 新增唯讀存取子或於白箱／黑箱測試驗證預設逾時為 `8s`。
- **原因**：幹話生成跑在獨立非同步 goroutine，且 `postJSON` 以 `Bot` 可取消 `ctx` 衍生逾時 context，拉長至 `8s` 既不阻塞出牌也不拖慢關機；同時 `isJobStale` 可防止遲到訊息在換局或靜音後誤送。
- **備案考量**：連同 `DefaultDecisionTimeout` 一併拉長至 `8s` → 若外部決策 API 異常抖動，每手等待 8 秒才降級會明顯劣化打牌體感，故預設維持 `2s` 並透過旗標開放有需要者自行調整。

### Decision 2：`cmd/qkmj` 採用 `parseDurationEnv` + `flag.FlagSet.DurationVar` 並於啟動期驗證正數
- **做法**：
  - 於 `cmd/qkmj/main.go` 的 `appConfig` 新增 `geminiDecisionTimeout time.Duration` 與 `geminiChatTimeout time.Duration`。
  - 撰寫精簡輔助函式 `parseDurationEnv(name, raw string, fallback time.Duration) (time.Duration, error)`：若 `strings.TrimSpace(raw) == ""` 回傳 `fallback`；否則以 `time.ParseDuration` 解析並驗證 `> 0`，失敗回傳含環境變數名稱與原因之錯誤。
  - 以 `fs.DurationVar` 綁定 `--gemini-decision-timeout` 與 `--gemini-chat-timeout`，於 `fs.Parse(args)` 後再次驗證兩者皆 `> 0`（攔截命令列傳入 `0s` 或 `-1s`）。
  - 於 `buildBotFactory` 附加 `bot.WithDecisionTimeout(cfg.geminiDecisionTimeout)` 與 `bot.WithChatTimeout(cfg.geminiChatTimeout)`。
- **原因**：符合 `golang-design-patterns`「Fail fast — validate at boundaries」與既有 `parseConfig` 的「旗標覆寫環境變數、環境變數覆寫預設值」慣例；即使未設 `GEMINI_API_KEY`，錯誤的旗標或環境變數仍於啟動期立即被發現，不留到執行期才炸開。

## Risks / Trade-offs

- **[Risk] 既有測試若間接依賴 `DefaultChatTimeout == 4s` 可能失敗**
  → **Mitigation**：全庫搜尋確認既有測試均顯式注入 `WithChatTimeout(500*time.Millisecond)` 或 `WithChatTimeout(time.Second)`，不受預設值變更影響；本次另新增明確斷言驗證 `DefaultChatTimeout == 8 * time.Second` 及 `cmd/qkmj` 環境變數／旗標覆寫與無效值拒絕測試。
