# bot/ai-player Spec Delta

## ADDED Requirements

### Requirement: 全節點同時可召喚 AI 玩家上限控制
系統 SHALL 支援以 `QKMJ_MAX_BOTS` 環境變數與 `--max-bots` 命令列旗標（旗標優先於環境變數，預設 `10`，允許整數 `0..10`）限制單一節點同時在席之 AI 玩家上限，於啟動期拒絕非整數、負數或大於 `10` 之無效值。當上限為 `1..10` 時，`bot.Pool` MUST 透過 `WithMaxActiveBots(limit)` 控管同時佔用上限（建構期拒絕 `<= 0` 或超出帳號池總數之值），同時維持從全部 `QKMJ0`–`QKMJ9` 角色中均勻隨機挑選；達上限時回傳 `ErrNoAvailableBot`，待 AI 離桌歸還後恢復名額。當上限為 `0` 時，`cmd/qkmj` MUST 停用 AI 召喚且不建立 AI 帳號池。

#### Scenario: 設定同時在席 AI 上限時仍從十位角色隨機抽選並於達上限時拒發
- **WHEN** `bot.Pool` 載入 `QKMJ0`–`QKMJ9` 共 10 名帳號並以 `WithMaxActiveBots(3)` 建構，牌桌連續申請 4 次 AI 後釋放其中 1 名再申請 1 次
- **THEN** 前 3 次均自全部 10 位角色中不重複隨機抽選成功，第 4 次立即回傳 `ErrNoAvailableBot`；釋放 1 名後再次申請可成功從剩餘 8 位空閒角色中隨機取得 1 名，且 `WithMaxActiveBots(0)`、負數或大於帳號總數於建構期即回傳 `ErrInvalidConfig`

#### Scenario: 透過 QKMJ_MAX_BOTS 與 --max-bots 控制節點 AI 上限並於 0 時停用 AI
- **WHEN** 運維分別以預設值、`QKMJ_MAX_BOTS=3`、`QKMJ_MAX_BOTS=3` 搭配 `--max-bots=2`、`QKMJ_MAX_BOTS=0`（含已設 `GEMINI_API_KEY` 或 `--local-tui`）以及無效值（`-1`、`11`、`abc`）解析組態與啟動節點
- **THEN** 預設上限為 `10`、`QKMJ_MAX_BOTS=3` 生效為 `3`、旗標 `--max-bots=2` 覆寫環境變數為 `2`；上限為 `0` 時節點不建立 AI 帳號池且 `/healthz` 回報 `"ai": "disabled"`（`/ai` 回報未配置 AI 功能）；無效值於 `parseConfig` 階段立即回傳錯誤中止啟動

### Requirement: 聊天模型明確設為空字串時關閉 AI 發言聊天功能
`cmd/qkmj` SHALL 透過 `LookupEnv` 語意區分 `QKMJ_GEMINI_CHAT_MODEL` 未設定與明確設為空字串：未設定時沿用預設 `gemini-3.8-flash` 開啟聊天；明確設為空字串／純空白（`QKMJ_GEMINI_CHAT_MODEL=""` 或 `--gemini-chat-model=""`，旗標優先於環境變數）時關閉 AI 牌桌發言聊天功能。`bot.WithChatModel` 接受空字串或純空白以停用聊天，此時 `GoogleClient.ChatEnabled()` MUST 回傳 `false`、`ChatModel()` 回傳 `""`、`GenerateBanter` 立即回傳 `"", nil`（零 HTTP 請求），且 `NewGooglePool` MUST 不掛載 `BanterGenerator`（不啟動 `banterLoop` goroutine），AI 仍正常透過決策模型進行對局。

#### Scenario: 未設定聊天模型維持預設開啟，明確設為空字串時停用聊天且旗標優先覆寫
- **WHEN** 分別測試四組設定：（1）未設 `QKMJ_GEMINI_CHAT_MODEL` 與旗標；（2）明確設 `QKMJ_GEMINI_CHAT_MODEL=""`（或 `"   "`）；（3）設 `QKMJ_GEMINI_CHAT_MODEL=""` 搭配 `--gemini-chat-model=gemini-2.5-flash`；（4）未設或設為預設值但傳入 `--gemini-chat-model=""`
- **THEN** （1）解析為 `gemini-3.8-flash` 開啟聊天；（2）與（4）解析為空字串關閉聊天；（3）由旗標覆寫為 `gemini-2.5-flash` 開啟聊天

#### Scenario: 聊天停用時 AI 正常決策打牌但零聊天 API 呼叫且不啟動 banterLoop
- **WHEN** 以 `WithChatModel("")` 建立 `GoogleClient` 並透過 `NewGooglePool` 取得 AI 參與牌局，期間發生胡牌與真人發言事件，亦直接呼叫 `GenerateBanter`
- **THEN** `GoogleClient.ChatEnabled()` 為 `false` 且 `ChatModel()` 為 `""`；AI 正常呼叫 Decisions API 出牌與完成動作，但完全不啟動 `banterLoop`、不向牌桌送出任何聊天訊息，且對 `generateContent` 端點發出零次 HTTP 請求（直接呼叫 `GenerateBanter` 亦立即回傳 `"", nil`）
