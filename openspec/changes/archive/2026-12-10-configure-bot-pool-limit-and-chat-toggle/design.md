# Design

## Context

詳見 [proposal.md](proposal.md) 之成本控管動機與需求。檢視現行程式結構可知：

1. **AI 帳號池（`internal/bot/pool.go`）**：`Pool` 載入資料庫內建 `QKMJ0`–`QKMJ9` 共 10 名帳號，每次 `AcquireBot` 於 `reserveAccount` 鎖內自所有未佔用（`!p.inUse[lower]`）且未排除（`!excluded[lower]`）之候選中均勻隨機挑選 1 名。目前沒有與帳號池總數分離的「同時在席上限」控管。
2. **Google AI 客戶端與聊天掛載（`internal/bot/google.go`、`pool.go`、`bot.go`）**：
   - `WithChatModel` 目前對空字串回傳 `ErrInvalidConfig`。
   - `NewGooglePool` 無條件將 `client` 以 `WithBanterGenerator(client)` 注入每個生成的 `Bot`。
   - `Bot.Start`（`internal/bot/bot.go:301`）與事件處理（`bot.go:379`）皆已以 `b.banter != nil` 作為總開關——只要未掛載 `BanterGenerator`，`Bot` 完全不會啟動 `banterLoop` goroutine 也不會組裝任何聊天事件工作。
3. **節點啟動組態（`cmd/qkmj/main.go`）**：
   - `parseConfig` 目前接受 `getenv func(string) string`（即 `os.Getenv`），無法區分環境變數「未設定」與「明確設為空字串 `""`」，導致 `cmp.Or(getenv("QKMJ_GEMINI_CHAT_MODEL"), bot.DefaultChatModel)` 會把刻意清空的 `QKMJ_GEMINI_CHAT_MODEL=""` 靜默回填成 `gemini-3.8-flash`。

## Goals / Non-Goals

**Goals:**
- 以最小、正交的設計為 `bot.Pool` 加入同時在席上限（`WithMaxActiveBots`），完整保留 10 位台灣角色的隨機挑選體驗。
- 以 `os.LookupEnv` 語意讓 `QKMJ_GEMINI_CHAT_MODEL`／`--gemini-chat-model` 明確設為空字串時關閉 AI 聊天，且在 `Bot` 層完全不啟動 `banterLoop` goroutine、零聊天 API 呼叫、零額外費用。
- 維持「CLI 旗標 > 環境變數 > 預設值」一致優先權與啟動期嚴格驗證（Fail Fast）。

**Non-Goals:**
- 不動態增減資料庫內建的 `QKMJ0`–`QKMJ9` 帳號列（資料庫永遠維持 10 位內建帳號以確保人設與戰績穩定）。
- 不變更 `QKMJ_GEMINI_DECISION_MODEL` 的非空驗證語意（決策模型仍須為非空模型名稱；若欲完全關閉 AI 決策，請清空 `GEMINI_API_KEY` 或設 `QKMJ_MAX_BOTS=0`）。
- 不改動 `internal/table`、`internal/lobby`、`internal/store` 或 `internal/tui`。

## Decisions

### Decision 1: 在 `bot.Pool` 以獨立 `maxActive` 控管同時在席上限（不截斷帳號清單）
- **決策**：
  - 於 `internal/bot/pool.go` 匯出 `const DefaultMaxBots = 10`，新增 `WithMaxActiveBots(limit int) PoolOption` 與存取方法 `(p *Pool) MaxActive() int`。
  - 建構期驗證：若呼叫 `WithMaxActiveBots(limit)` 時 `limit <= 0` 或於 `NewPool` 中 `limit > len(cleaned)`，立即回傳 `ErrInvalidConfig`。未指定時預設 `maxActive = len(cleaned)`（向下相容）。
  - 於 `reserveAccount` 鎖內檢查：
    ```go
    if len(p.inUse) >= p.maxActive {
        return table.PlayerIdentity{}, "", false
    }
    ```
  - 當 `cmd/qkmj` 解析到 `cfg.maxBots == 0` 時，`initBotPool`／`initAI` 直接記錄 `"qkmj ai disabled"`（`reason="max_bots is 0"`）並回傳 `nil, false, nil`，不建置 `GoogleClient` 亦不建置 `Pool`（包含 `--local-tui` 模式亦尊重顯式 `--max-bots=0`）。
- **理由**：即使將上限調降為 `3` 節省費用，玩家每次召喚 AI 仍能隨機遇到 10 位不同性格的台灣角色，同時保證全節點最多僅會有 3 位 AI 同時消耗 API 額度；`0` 時直接不分配客戶端資源並與未設定 `GEMINI_API_KEY` 共用一致的停用路徑。
- **考慮過之替代方案**：
  - *截斷 `identities[:cfg.maxBots]` 再傳入 `NewPool`*：被否決；會導致永遠只能抽到 `QKMJ0..QKMJ{N-1}`，破壞隨機抽選角色池的體驗。
  - *允許 `WithMaxActiveBots(0)` 建空運作池*：被否決；在 `maxBots == 0` 時連 `GoogleClient` 都不應建立，直接於 `cmd/qkmj` 停用最乾淨且與 `/healthz` `"ai": "disabled"` 一致。

### Decision 2: `WithChatModel("")` 明確停用聊天，並於 `NewGooglePool` 條件掛載 `BanterGenerator`
- **決策**：
  - 修改 `internal/bot/google.go` 之 `WithChatModel(model string)`：允許 `strings.TrimSpace(model) == ""` 將 `c.chatModel = ""`（不再對空字串回傳 `ErrInvalidConfig`）。
  - 新增 `(c *GoogleClient) ChatEnabled() bool { return c.chatModel != "" }`。
  - 在 `(c *GoogleClient) GenerateBanter(ctx, req)` 開頭加入防禦性短路：若 `c.chatModel == ""` 立即回傳 `"", nil`（不組裝提示詞、不發送 HTTP 請求）。
  - 在 `NewGooglePool`（`internal/bot/pool.go`）僅於 `client.ChatEnabled()` 為真時才加入 `WithPoolBotOptions(WithBanterGenerator(client))`。
- **理由**：
  - 當 `chatModel == ""` 時，`Bot.banter` 維持 `nil`，`Bot.Start` 直接不建立 `banterLoop` goroutine，`onTableEvent` 也在入口短路跳過 `buildBanterJob`，從根本達到零背景 goroutine 與零 API 成本。
  - `GoogleClient.GenerateBanter` 本身的短路提供第二道防線，即使有呼叫端直接使用 `GoogleClient` 也不會對空路徑 `/v1beta/models/:generateContent` 發送無效請求。
  - 現有 `google.go:246` 對 `DefaultChatModel` 的 thinking level 檢核在 `cfg.chatModel == ""` 時天然不觸發，無須特例。
- **考慮過之替代方案**：
  - *保留 `WithChatModel("")` 報錯、另增 `WithChatDisabled()` 選項*：被否決；與使用者「設定模型為空字串即關閉聊天」的心智模型相比多一層轉換分支，直接讓 `WithChatModel("")` 表達停用更簡潔直覺。

### Decision 3: `cmd/qkmj` 改採 `envLookupFunc`（`os.LookupEnv`）區分「未設定」與「設為空字串」
- **決策**：
  - 於 `cmd/qkmj/main.go` 定義 `type envLookupFunc func(string) (string, bool)`（實務呼叫傳入 `os.LookupEnv`），並提供輔助函式 `lookupEnvString(lookup envLookupFunc, key string) string` 供其他一般環境變數維持既有 `cmp.Or(strings.TrimSpace(...), default)` 行為。
  - 對 `QKMJ_GEMINI_CHAT_MODEL` 採用存在性判定：
    ```go
    defaultChatModel := bot.DefaultChatModel
    if rawChatModel, ok := lookupEnv("QKMJ_GEMINI_CHAT_MODEL"); ok {
        defaultChatModel = strings.TrimSpace(rawChatModel)
    }
    ```
    再交由 `fs.StringVar(&cfg.geminiChatModel, "gemini-chat-model", defaultChatModel, ...)` 解析旗標，天然達成四種組合全部正確：
    1. 環境變數未設、未傳旗標 → `bot.DefaultChatModel`（開啟聊天）。
    2. 環境變數設 `""`（或純空白）、未傳旗標 → `""`（關閉聊天）。
    3. 環境變數設 `""`、傳 `--gemini-chat-model=foo` → `"foo"`（旗標覆寫開啟）。
    4. 環境變數未設或設非空、傳 `--gemini-chat-model=""` → `""`（旗標覆寫關閉）。
  - 新增 `parseIntRangeEnv("QKMJ_MAX_BOTS", raw, bot.DefaultMaxBots, 0, bot.DefaultMaxBots)` 解析 `QKMJ_MAX_BOTS`，並以 `fs.IntVar(&cfg.maxBots, "max-bots", defaultMaxBots, ...)` 解析旗標，解析後再次檢查 `0 <= cfg.maxBots <= bot.DefaultMaxBots`。
  - 啟動結構化日誌於 `initAI` 記錄 `max_bots`、`chat_enabled` 與 `chat_model`（絕不記錄 `GEMINI_API_KEY`）。
- **理由**：`os.LookupEnv` 是 Go 標準庫區分「未宣告」與「顯式設空」的慣用做法，無須引進魔術字元（如 `"none"` 或 `"off"`），完全符合使用者需求。

## Risks / Trade-offs

- **[Risk] Docker Compose 中若以 `${QKMJ_GEMINI_CHAT_MODEL:-}` 寫法傳遞環境變數，會把宿主主機「未設定」誤轉成容器內「空字串」而意外關閉聊天**
  → **Mitigation**：`compose.yaml` 本身未設定 `QKMJ_GEMINI_*` 環境變數，維持不硬塞 `:-` 空值；若運維在自訂 `compose.yaml` 透傳此變數，須使用無冒號語法 `${QKMJ_GEMINI_CHAT_MODEL-gemini-3.8-flash}` 或直接於有需要關閉時才在 `environment` 顯式指定 `QKMJ_GEMINI_CHAT_MODEL: ""`。
- **[Risk] 既有單元測試 `TestGoogleClient_OptionsAccessorsAndEdgeCases` 曾斷言 `WithChatModel("")` 回傳 `ErrInvalidConfig`**
  → **Mitigation**：此為刻意規格演進（已於 proposal 與 delta spec 明確記錄），實作階段將同步更新該測試案例以驗證 `WithChatModel("")` 合法建立停用聊天的 `GoogleClient`，並保留 `WithDecisionModel("  ")` 回傳 `ErrInvalidConfig` 之檢查。
- **[Risk] 既有 `cmd/qkmj` 測試（4 支測試檔）直接呼叫 `parseConfig`／`runWith*` 傳入 `func(string) string`**
  → **Mitigation**：統一收斂為 `envLookupFunc` 並於 `cmd/qkmj` 測試共用 `emptyEnv`／`envFromMap` 輔助函式，範圍僅限同套件內部（未匯出 API），不影響外部套件。
