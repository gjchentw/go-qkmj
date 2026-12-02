# Tasks

## 1. 牌桌發話埠擴充與 `internal/bot` 核心型別與視角追蹤

- [x] 1.1 於 `internal/table/ports.go` 與 `internal/table/actor.go` 新增窄介面 `ChatSubmitter` 與編譯期檢查 `var _ ChatSubmitter = (*Table)(nil)`；建立 `internal/bot/errors.go` 與 `internal/bot/types.go`（`ErrAINotConfigured`、`AINotConfiguredMessage = "目前未配置 AI 功能"`、`ErrNoAvailableBot`、`ErrInvalidConfig`、從 `1` 起算枚舉與 `DecisionPolicy`/`BanterGenerator`/`AccountLoader` 介面），撰寫單元測試驗證枚舉、錯誤與介面契約並確認 `make test-race` 通過。
- [x] 1.2 以 TDD 實作 `internal/bot/state.go`（`StateTracker`）與 `internal/bot/state_test.go`：僅消費 `table.Player.Events()` 之合法公開與自身私有事件，追蹤自身手牌／副露／花牌／立直狀態、四家公開牌河與副露、剩餘牌牆張數、整桌靜音旗標與在席 Bot 清單，驗證所有事件同步與隱藏資訊隔離且 `make test-race` 通過。

## 2. 台灣 16 張本機特徵引擎與啟發式備援策略

- [x] 2.1 以 TDD 實作 `internal/bot/features.go` 與 `internal/bot/features_test.go`：純函式計算台灣 16 張 5 面子 1 對子精確向聽數（胡牌 `-1`、聽牌 `0`、支援 0–5 組副露）、可見剩餘進張數（`Ukeire`）、現物／壁牌／立直棄牌危險度與 `FormatHint`，以表驅動測試驗證各種手牌與副露邊界並確認 `make test-race` 通過。
- [x] 2.2 以 TDD 實作 `internal/bot/heuristic.go` 與 `internal/bot/heuristic_test.go`（`HeuristicPolicy`）：覆蓋零 API 快速路徑（摸牌、局末準備、必胡、立直鎖定棄牌）與棄牌／自宣告／吃碰槓啟發式選擇，驗證所有情境 100% 產出通過 `rules.PlayerAction.Validate()` 的合法動作並確認 `make test-race` 通過。

## 3. Google AI API 單一金鑰雙引擎與幹話安全管道

- [x] 3.1 以 TDD 實作 `internal/bot/banter.go` 與 `internal/bot/banter_test.go`：建立 10 組唯讀 `QKMJ0`–`QKMJ9` 台灣麻將自嘲人設、禁止攜帶暗手牌且以 `<player_chat_data>` 隔離真人聊天之提示詞組裝，以及單行化、字數裁切與不當／污辱詞過濾器（預編譯 package-level regex），以表驅動測試驗證不洩牌、Prompt Injection 隔離與安全過濾並確認 `make test-race` 通過。
- [x] 3.2 以 TDD 實作 `internal/bot/google.go` 與 `internal/bot/google_test.go`（`GoogleClient`，純 Go stdlib `net/http`、共用單一 `x-goog-api-key`）：建構期驗證空白金鑰立即回傳 `ErrAINotConfigured` 並拒絕 `gemini-4-hydrogen` 使用 `MINIMAL`；實作 `POST /v1beta/decisions`（含 `IncludeHints` 預設開啟與可關閉開關、遇 `429`／逾時／非 200／非法選項鍵／低信心即時退回 `HeuristicPolicy`）與 `POST /v1beta/models/{chatModel}:generateContent`（顯式帶入 `thinkingLevel: "LOW"` 與 `maxOutputTokens: 1024`），以 `httptest.Server` 完整驗證各情境並確認 `make test-race` 通過。
- [x] 3.3 以 TDD 升級 `internal/bot/banter.go`、`internal/bot/types.go`、`internal/bot/state.go`、`internal/bot/bot.go` 與對應測試：實作方案 B「單次剝除開頭在席 AI 點名（含選配 `@` 與分隔符號；剝除後為空則保留原文）＋靜默截斷至 8 runes＋`HumanSender` 淨化」及隱形截斷系統提示規則；同步升級四重多元友善情緒系統（情境情緒弧線、10 組多元牌桌人設、由注入 `rng` 驅動的每則隨機情緒切入點、連莊／海底／胡牌台數公開張力），驗證各種點名與 Prompt Injection 邊界及多元情緒輸出並確認 `make test-race` 通過。
- [x] 3.4 以 TDD 補齊防冒充、零帳號名稱注入與受控雙人小劇場（`AI-A => AI-B => AI-A`）：於 `internal/table/events.go` 增補 `ChatEvent.IsBot`（由 `Table.SendChat` 填入）並於 `internal/table/ports.go`／`actor.go` 增補 `SummaryReader`；於 `internal/bot` 移除提示詞中之原始 `HumanSender` 改用相對方位稱謂（`上家`/`對家`/`下家`/`莊家`/`牌友`）、改以 `ChatEvent.IsBot` 為唯一權威判斷（移除 `"qkmj"` 前綴猜測）並於 `Bot.Start` 透過 `SummaryReader` 同步初始在席座位；新增 `BanterTriggerBotChat`、單段小劇場微視窗（`SkitLines`，單次提示詞最多含 1 則 8 字真人訊息）、真人單一首發回應者與 `AI-A => AI-B => AI-A` 硬上限 3 句協調（含 Functional Options：`WithMaxBotChatChain`、`WithBotReplyProbability`、`WithBotReplyDelay`，且 `AI-A` 收尾句放行自身冷卻），撰寫單元與多 AI 對話鏈整合測試確認零搶話、不破 8 字防線、第 3 句硬停且 `make test-race` 通過。

## 4. AI 執行期（`Bot`）、帳號池（`Pool`）與真實牌桌整合

- [x] 4.1 以 TDD 實作 `internal/bot/bot.go` 與 `internal/bot/bot_test.go`（實作 `table.BotHandle`）：雙 goroutine 有界隔離（`eventLoop` 同步決策＋容量 1 覆蓋式非同步 `banterLoop`）、實作整桌靜音短路、禁止回覆其他 AI 聊天、冷卻時間與每局發言次數上限及冪等 `Stop()` 零洩漏，驗證聊天延遲或 `429` 完全不阻塞出牌且 `make test-race` 通過。
- [x] 4.2 以 TDD 實作 `internal/bot/pool.go` 與 `internal/bot/pool_test.go`（實作 `table.BotFactory`）：管理 `QKMJ0`–`QKMJ9` 唯一配置、耗盡回報 `ErrNoAvailableBot`、回收重用與選配 `AccountLoader` 餘額刷新；並撰寫真實 `table.Table` 端對端整合測試（含 1 真人 + 3 AI 多局開打與結算、無 `BotFactory` 拒收、離桌與關桌零洩漏），確認 `make test-race` 通過。

## 5. `cmd/qkmj` 啟動組態接線與預歸檔品質驗證

- [x] 5.1 以 TDD 擴充 `cmd/qkmj/main.go` 與 `cmd/qkmj/main_test.go`：支援 `GEMINI_API_KEY`、`QKMJ_GEMINI_DECISION_MODEL`、`QKMJ_GEMINI_CHAT_MODEL`、`QKMJ_GEMINI_BASE_URL` 與對應旗標；未設定金鑰時維持無 AI 模式（不建立 `bot.Pool`），已設定時建構共用 `GoogleClient` 與 `bot.Pool`（透過 `store.ListBotAccounts` 注入），並驗證日誌與 `/healthz` 絕不洩露金鑰明文且 `make test-race` 通過。
- [x] 5.2 執行完整架構與預歸檔品質門檻：驗證 `go list -f '{{.Imports}}' ./internal/bot` 僅含 stdlib、`internal/rules`、`internal/table`，執行 `make check`、`make coverage-check`（總覆蓋率 >= 80%）、`GOWORK=off make check` 與 `CGO_ENABLED=0 go build ./cmd/qkmj`，並完成全 `git diff` 五軸 `code-review-and-quality` 審查。

## Workflow follow-up

- 待使用者審核確認實作完成並下達歸檔指令後，同步 `bot/ai-player` 至 `openspec/specs/`、歸檔 `add-ai-bot` 並提交推送至遠端倉庫。
