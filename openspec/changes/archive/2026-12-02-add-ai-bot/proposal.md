# Proposal

## Why

`go-qkmj` 已完成規則引擎（`internal/rules`）、持久化層（`internal/store`）與牌桌執行期（`internal/table`），接著需要實作 `internal/bot` 讓桌長在湊不足 4 名真人時能主動召喚 AI 玩家補位開打。相較於用生成式 LLM 直接硬吐出牌 JSON（易幻覺、延遲高且費用昂貴），採用單次前向推論的外部 Decision AI（Google `gemini-decision-1`）搭配 Go 本機 16 張麻將特徵計算可確保 100% 合法動作與低延遲，再以同一把 `GEMINI_API_KEY` 同步驅動 `gemini-4-hydrogen`（`thinkingLevel: "LOW"`）提供友善不污辱人且具多元情緒弧線的台灣牌桌幹話情緒價值，兼顧對局體驗、強韌防注入與極簡維運。

## What Changes

- 新增 `internal/bot` 套件，實作 `table.BotFactory` 與 `table.BotHandle` 契約，管理內建 `QKMJ0`–`QKMJ9` AI 玩家帳號池（不重複配位、離桌與關桌時乾淨回收並保證零 goroutine 洩漏）。
- 嚴格實作「未配置 `GEMINI_API_KEY` 則完全停用 AI」邊界：啟動或建構時若未設定 `GEMINI_API_KEY`，系統不註冊任何 AI 池與 AI 功能，召喚 AI（含未來 `/ai` 指令）一律回傳型別錯誤與正體中文提示「目前未配置 AI 功能」。
- 新增零外部 SDK 依賴的 Google AI API 客戶端（純 Go stdlib `net/http`，共用單一 `x-goog-api-key` 與明確逾時控制），同時提供：
  - **決策引擎（`DecisionPolicy`）**：呼叫 `POST /v1beta/decisions`（預設 `gemini-decision-1`）自合法動作封閉集合中擇一，預設附上 Go 本機計算之台灣 16 張麻將特徵提示（`IncludeHints: true`，向聽數、有效進張、危險度），並保留關閉開關供對照實驗；對局中單次 API 若遇 `429`／逾時／網路或安全錯誤，自動即時備援至本機 16 張 `HeuristicPolicy` 確保牌局永不卡死。
  - **牌桌幹話引擎（`BanterGenerator`）**：呼叫 `POST /v1beta/models/{chatModel}:generateContent`（預設 `gemini-4-hydrogen`、`thinkingConfig.thinkingLevel = "LOW"`），於獨立非同步 worker 中依高情緒牌局節點、公開局況張力、多樣化人設與隨機情緒切入點生成 10–30 字台灣麻將友善幹話（涵蓋吹捧、嘴硬立旗、浮誇演戲、吃瓜、玄學、宵夜社畜日常與自嘲，嚴禁污辱人）；支援受控的**雙人小劇場 `AI-A => AI-B => AI-A`（單串硬上限 3 句、單段微視窗保持連貫、不累積多輪真人歷史、確定性單一接話者杜絕搶話）**，並內建「單次點名剝除＋靜默截斷至前 8 字（且不向玩家透露）」、零帳號名稱注入（改用相對方位稱謂）、`ChatEvent.IsBot` 結構化權威辨識、`<player_chat_data>` 隔離、冷卻時間、每局次數上限、整桌靜音短路、禁止洩露暗手牌與輸出內容安全護欄。
- 於 `internal/table/ports.go` 增補窄介面 `ChatSubmitter`（`*table.Table` 原生即滿足，非破壞性擴充），供 `internal/bot` 透過公開邊界發送牌桌聊天且自動受整桌靜音治理約束。
- 於 `cmd/qkmj` 接入 `GEMINI_API_KEY` 與選配模型／端點環境變數及旗標解析：有設定時記錄 AI 就緒狀態，未設定時明確記錄 AI 停用並維持無 AI 模式啟動。

## Capabilities

### New Capabilities
- `bot/ai-player`: 定義 `internal/bot` AI 玩家池、Google AI API 單一金鑰雙引擎（`gemini-decision-1` 決策 + `gemini-4-hydrogen` 多元友善牌桌幹話）、未配置金鑰停用邊界、16 張本機特徵與即時容錯備援，以及公平性、靜默 8 字防注入與防洗版安全不變量。

### Modified Capabilities
（無既定規格需求變更；`internal/table/ports.go` 僅新增既有 `Table.SendChat` 方法之窄介面宣告 `ChatSubmitter`，不改變 `table/table-actor` 既有行為契約。）

## Impact

- **新增套件**：`internal/bot`（僅依賴 Go stdlib、`internal/rules`、`internal/table`，絕不匯入 `internal/store` 或任何傳輸／TUI 框架）。
- **輕量擴充**：`internal/table/ports.go` 與 `internal/table/actor.go`（新增 `ChatSubmitter` 介面與編譯期檢查 `var _ ChatSubmitter = (*Table)(nil)`）；`cmd/qkmj/main.go`（新增 `GEMINI_API_KEY` 與選配 AI 參數解析與狀態啟動）。
- **外部依賴**：零新增 `go.mod` 第三方相依，維持 `CGO_ENABLED=0` 純 Go 編譯與 `GOWORK=off make check` 通過。
- **向下游銜接**：為後續 `internal/lobby` 與 `internal/tui` 的 `/ai` 指令提供明確錯誤語意（`ErrAINotConfigured` / `table.ErrBotFactoryNotConfigured` → 「目前未配置 AI 功能」）。
