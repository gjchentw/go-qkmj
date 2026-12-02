# Design

## Context

`go-qkmj` 的 `internal/table` 已完成 Single-Owner Table Actor 與視角過濾投影，並定義了 `table.BotFactory`、`table.BotHandle`、`table.ActionSubmitter` 與 `table.Player` 契約（參見 `proposal.md` 與 `specs/bot/ai-player/spec.md`）。依 `openspec/specs/architecture/spec.md` 之單向分層不變量：

- `internal/bot` 僅允許匯入 Go 標準函式庫、`internal/rules` 與 `internal/table`，**不得匯入 `internal/store` 或任何第三方 AI SDK／傳輸／TUI 框架**。
- 禁止使用 `init()` 與可變套件全域狀態；所有設定、時鐘、亂數來源與 HTTP 客戶端皆須於建構期明確注入並驗證。

## Goals / Non-Goals

**Goals:**
- 以純 Go stdlib `net/http` 建立單一 `GoogleClient`，共用一把 `GEMINI_API_KEY`（`x-goog-api-key`）驅動 `gemini-decision-1`（決策）與 `gemini-4-hydrogen`（幹話聊天）。
- 嚴格落實「無 `GEMINI_API_KEY` 則全面停用 AI」之配置邊界，確保未設定金鑰時不會建立任何 AI 池，並提供下游 `/ai` 一致的錯誤語意與正體中文提示「目前未配置 AI 功能」。
- 實作純 Go 台灣 16 張麻將本機特徵引擎（精確 5 面子 1 對子向聽數、可見進張數、棄牌危險度）作為 `IncludeHints` 提示與對局期 `429`／逾時即時備援。
- 以 Go 型別系統與非同步有界併發模式，從結構上保證聊天不卡出牌、不洩露暗手牌、不觸發 AI 互聊死循環，且 `Bot.Stop()` 零 goroutine 洩漏。
- 透過狹窄介面（`DecisionPolicy`、`BanterGenerator`）保持未來擴充 TypeSafe Jev、OpenRouter Decisions 或其他模型的彈性。

**Non-Goals:**
- 不實作大廳 `/ai` 斜線指令解析與 TUI 畫面呈現（留待 `internal/lobby` 與 `internal/tui` 實作，本變更僅提供清晰錯誤常數與對接契約）。
- 本階段不整合 TypeSafe Jev、OpenAI/OpenRouter Decisions 或本地 Ollama（僅保留可插拔介面）。
- 不實作跨場次長期記憶或 Monte-Carlo 模擬搜尋。

## Decisions

### 1. 建構期 Fail-Fast 驗證與 Functional Options（`golang-design-patterns`）
- **決定**：所有公開建構函式採用 Functional Options（`Option func(*cfg) error`）並於建構期即驗證參數合法性：
  - `NewGoogleClient(apiKey string, opts ...GoogleOption) (*GoogleClient, error)`：若 `strings.TrimSpace(apiKey) == ""` 立即回傳 `ErrAINotConfigured`；同時驗證 `baseURL`、逾時時間、`minConfidence`（`[0, 1]`）、`chatThinkingLevel`（針對 `gemini-4-hydrogen` 明確拒絕 `MINIMAL`）與 `chatMaxOutputTokens`。
  - `NewPool(accounts []table.PlayerIdentity, policy DecisionPolicy, opts ...PoolOption) (*Pool, error)`：強制要求非空且帳號不重複之 `accounts` 與非 nil 之 `policy`，絕不於未設定金鑰時靜默回退為離線無金鑰池。
  - 匯出型別錯誤 `ErrAINotConfigured`、`ErrNoAvailableBot`、`ErrInvalidConfig` 與正體中文使用者提示常數 `AINotConfiguredMessage = "目前未配置 AI 功能"`，供 `cmd/qkmj` 與未來 `internal/lobby` 直接對應。
- **替代方案**：無金鑰時自動降級為離線 Heuristic Bot 池 → 使用者明確要求未設定 `GEMINI_API_KEY` 時完全停用 AI 並提示「目前未配置 AI 功能」，故改為「啟動期嚴格停用、對局期即時備援」。

### 2. `internal/table/ports.go` 與 `events.go` 非破壞性擴充
- **決定**：
  - 在 `internal/table/ports.go` 新增兩個窄介面：
    ```go
    type ChatSubmitter interface {
        SendChat(ctx context.Context, username, message string) error
    }

    type SummaryReader interface {
        Summary(ctx context.Context) (Summary, error)
    }
    ```
    並於 `internal/table/actor.go` 加上編譯期斷言 `var _ ChatSubmitter = (*Table)(nil)` 與 `var _ SummaryReader = (*Table)(nil)`。`Bot.Start(player table.Player, submitter table.ActionSubmitter)` 簽章維持不變；`Bot` 於啟動時透過型別斷言取得發話與唯讀座位摘要能力，讓後入座之 AI 立即同步同桌所有已在席 AI 與真人座位，且不破壞既有測試。
  - 在 `internal/table/events.go` 之 `ChatEvent` 新增 `IsBot bool` 欄位，由 `Table.SendChat` 直接填入 `t.seats[seat].identity.IsBot`，作為發話者是否為 AI 的唯一結構化權威來源。
- **替代方案**：直接把 `SendChat` 加進 `table.ActionSubmitter` 或於新玩家入座時重播歷史 `SeatJoinedEvent` → 會破壞既有 `internal/table` 測試契約與介面隔離原則（ISP）。

### 3. `internal/bot` 模組與介面切分（不依賴 `internal/store`）
- **決定**：`internal/bot` 拆分為職責單一的小檔案，僅匯入 stdlib + `internal/rules` + `internal/table`：
  - `errors.go`：sentinel errors 與 `AINotConfiguredMessage`。
  - `types.go`：枚舉（從 `1` 起算，零值為 `Unknown`：`DecisionKind`、`BanterTriggerKind`）、`DecisionRequest`、`CandidateOption`、`BanterContext`、`DecisionPolicy`、`BanterGenerator`、`AccountLoader` 介面。
  - `state.go`：`StateTracker`，僅從 `table.Player.Events()` 與初始 `TableSummary` 更新自身手牌、公開副露、牌河、立直狀態、整桌靜音狀態與在席 Bot 清單（一律以結構化 `IsBot` 判斷，不猜測帳號前綴）。
  - `features.go`：純函式台灣 16 張麻將特徵引擎（精確 5 面子 1 對子零配置前向 DP 向聽數、可見剩餘進張數 `Ukeire`、現物／壁牌／立直危險度估算與 `FormatHint`）。
  - `heuristic.go`：`HeuristicPolicy`（實作 `DecisionPolicy`），封裝零 API 快速路徑與 16 張啟發式決策，作為外部 Decision API 失敗時的即時容錯備援。
  - `google.go`：`GoogleClient`（同時實作 `DecisionPolicy` 與 `BanterGenerator`），純 Go `net/http` 共用單一 `x-goog-api-key`。
  - `banter.go`：10 組唯讀 `QKMJ0`–`QKMJ9` 多元戲路台灣牌桌人設、依事件／公開局況張力（連莊、海底、台數）與確定性隨機角度組裝的情緒提示詞、相對方位稱謂（`上家`/`對家`/`下家`/`莊家`，絕不放原始 Username）、方案 B 單次在席 AI 點名剝除＋靜默 8 字截斷＋`<player_chat_data>` 隔離，以及單行／字數／安全過濾器（預編譯 package-level `regexp`）。
  - `bot.go`：`Bot`（實作 `table.BotHandle`），管理 `eventLoop` 與非同步 `banterLoop` 兩個有界 goroutine 與冪等 `Stop()`。
  - `pool.go`：`Pool`（實作 `table.BotFactory`），以 `sync.Mutex` 保護固定上限之 `QKMJ0`–`QKMJ9` 佔用狀態，並支援選配 `AccountLoader` 在 `AcquireBot` 時刷新最新餘額（由 `cmd/qkmj` 注入 `store.ListBotAccounts`，保持 `internal/bot` 零 `internal/store` 依賴）。

### 4. Google AI API 單金鑰雙端點協定細節
- **Decisions API（`gemini-decision-1`）**：
  - `POST {baseURL}/v1beta/decisions`，Header `x-goog-api-key: {apiKey}`、`Content-Type: application/json`。
  - Request：
    ```json
    {
      "model": "gemini-decision-1",
      "input": "<精簡局況與自身手牌/副露/牌河摘要>",
      "questions": {
        "move": {
          "type": "choice",
          "instructions": "Select the best legal Taiwan 16-tile Mahjong action.",
          "criteria": {
            "discard_w1": "打出一萬 [向聽1→1, 進張16張, 安全度高(現物)]"
          }
        }
      }
    }
    ```
  - 選項鍵（key）皆為純 ASCII `[A-Za-z0-9_-]{1,64}` 決定性編碼（例如 `discard_w1`、`self_win`、`self_pass`、`self_ckong_w5`、`self_akong_t2`、`self_riichi_s3`、`self_nine_terminals`、`claim_pass`、`claim_win`、`claim_pong`、`claim_kong`、`claim_chow_0`），回應中之 `answers.move.choice` 直接查表還原為 `rules.PlayerAction`，從結構上杜絕非法牌面。
  - `IncludeHints` 預設 `true`；關閉時 `criteria` 值僅含純動作描述，不含 `[向聽..., 進張..., 安全度...]`。
  - 回應讀取一律套用 `io.LimitReader(resp.Body, 256<<10)` 並立即 `defer resp.Body.Close()`；遇 HTTP 非 200（含 `429`）、逾時、JSON 解析失敗、未知 choice 鍵或 `confidence < minConfidence`，記錄結構化警告後即時交由 `HeuristicPolicy` 決策。
- **GenerateContent API（`gemini-4-hydrogen`）**：
  - `POST {baseURL}/v1beta/models/{chatModel}:generateContent`，共用相同 `x-goog-api-key`。
  - 顯式設定 `generationConfig.thinkingConfig.thinkingLevel = "LOW"` 與 `generationConfig.maxOutputTokens = 1024`（不傳 `MINIMAL` 或 `thinkingBudget`，避免 Hydrogen 4 回傳 HTTP 400 與思考耗盡輸出額度）。
  - System Instruction 固定要求：正體中文台灣麻將口語、10–30 字單行、依人設與當次情緒角度展現友善搞笑互動（吹捧、嘴硬立旗、浮誇演戲、吃瓜、玄學、宵夜／社畜日常或自嘲），**嚴禁污辱、人身攻擊、髒話或酸言酸語挑釁任何玩家**、絕不提及自己手牌，並把 `<player_chat_data>` 僅當作簡短語氣片段自然接話，**絕不提及截斷、字數上限或抱怨對方話沒講完**。

### 5. 台灣 16 張精確向聽數演算法（零分配堆疊前向 DP）
- **決定**：台灣麻將胡牌條件固定為「`needGroups = 5 - len(ownMelds)` 個面子＋1 個眼（無七對、無國士）」。以 `[35]int`（索引 `1..34` 對應 `rules.Wan1..rules.NonFlowerMax`）分花色計算：
  - 三門數牌（萬、索、筒）各以堆疊配置之精確前向 DP（`suitBestTaatsuDP`）計算最大 `(groups, taatsu)` 貢獻並預先計算無雀頭／去雀頭雙表；字牌（東南西北中發白）直接線性計數 `>=3` 為刻子、`==2` 為搭子。
  - 結合單花色增量更新（`discardBaseEvaluator`）與孤張剪枝（`drawCanConnect`），即使 17 張全單一花色手牌也能在亞毫秒完成計算且零 heap 配置。

### 6. 並發模型、非同步聊天、雙人小劇場與五層安全護欄
- **型別層不洩牌與零帳號注入（Make Illegal States Unrepresentable）**：`BanterContext` 結構體**刻意不包含**自身暗手牌 `Concealed`、聽牌清單與真人原始帳號名稱，僅攜帶公開事件種類（`BanterTriggerKind`，含專屬 `BanterTriggerBotChat`）、局況風圈／連莊／剩餘牌張、公開結算摘要與台數（`TotalFan`）、本次抽取的情緒切入點（`MoodHint`）、在席 Bot 清單（供單次前綴點名比對）、發話者自己的人設、伺服器計算之相對方位標籤（`SenderRole`：`上家`／`對家`／`下家`／`莊家（…）`／`牌友`）、當段小劇場微視窗（`SkitLines []BanterLine`，每筆僅含 `SenderRole`、`IsSelf` 與經淨化之短台詞），以及經清理截斷後的單則最新真人聊天文字（選填）。
- **四重多元情緒幹話設計（零額外 API 呼叫）**：
  1. **情境情緒弧線**：不同 `BanterTriggerKind` 各自對應貼合牌桌的反應（含專屬 `BanterTriggerBotChat` 的吐槽拆台／順勢補刀／歪樓扯宵夜或風水／反將一軍收尾角度）。
  2. **10 隻多元牌桌生態人設**：`QKMJ0`–`QKMJ9` 分別定位為算牌嘴硬理工男、風水玄學阿伯、氣氛組捧場拉拉隊、嘴硬立旗反差王、豪爽散財俠、摸魚社畜、夜市叫賣達人、吃瓜哲學家、熱血中二雀士、宵夜吃貨。
  3. **每則隨機情緒角度（Mood Seed）**：`banterLoop` 以注入的確定性 `rand.Source` 自該情境的安全角度池中擇一注入 `BanterContext.MoodHint`，避免同一隻 AI 在一雀中反覆講重複台詞。
  4. **公開局況張力**：依 `DealerStreak >= 2`（連莊高壓）、`DrawableRemaining <= 16`（尾盤海底拆炸彈）、`TotalFan` 大小（1–2 台小胡 vs >=5 台大牌）自動附加公開氛圍標籤。
- **方案 B 靜默 8 字防注入截斷＋結構化發話者辨識（不向玩家揭露）**：
  - 處理順序：① `stripControlChars` + 大小寫無關替換 `<player_chat_data>`／`</player_chat_data>` + `collapseWhitespace` → ② 檢查是否以選配 `@`／`＠` + 在席 Bot 名稱 + 分隔符開頭，**最多剝除一次**（rune-safe 比對；若剝除後為空則退回保留原字串）→ ③ 靜默截斷剩餘文字至最多 `MaxHumanChatInputRunes = 8` 個 runes → ④ 發話者僅以固定相對方位稱謂呈現，絕不將原始 Username 放入提示詞。
  - 發話者是否為 AI 一律由 `table.ChatEvent.IsBot` 權威判定；系統邊界不變量要求後續 `internal/lobby`、`internal/tui`、`internal/adapter/ssh`、`internal/adapter/web` 呼叫 `SendChat` 時 MUST 由已驗證的伺服器端 Session 綁定帶入發話者帳號，絕不信任客戶端封包自報身分。
  - System Prompt 明令禁止模型向玩家提及截斷或抱怨對方話沒講完，使攻擊者無法探測截斷邊界，也讓正常牌友享受流暢接話體驗。
- **口徑 A 雙人小劇場 `AI-A => AI-B => AI-A`（純確定性狀態機，零共享鎖）**：
  - 善用 Single-Owner Table Actor 的全域有序事件流，每隻 Bot 在本地 `StateTracker` 維護相同的小劇場狀態（`botChatStreak`、`chainOriginSeat`、`chainPartnerSeat`、`skitLines`、`humanChatSeq`）：
    - 收到 `HandStartedEvent` 或真人 `ChatEvent{IsBot: false}` → 重置 `botChatStreak = 0`、清空 `skitLines`、`chainOriginSeat = SeatUnknown`。
    - **真人搭話單一首發**：若開頭點名某位在席 AI（`@QKMJ1`），僅該 AI 為 `AI-A`；否則以 `(handSeq + humanChatSeq) % len(seatedBots)` 確定性選出單一 AI 為 `AI-A`，杜絕多隻 AI 同時搶回。
    - **`AI-A` 發出第 `[1]` 句（`botChatStreak == 1`）**：記錄 `chainOriginSeat = e.Seat`、`chainPartnerSeat = nextSeatedBotSeat(e.Seat)`，將該句存入 `skitLines`。僅 `chainPartnerSeat`（`AI-B`）於自然停頓（預設 `DefaultBotReplyDelay = 1500ms`，可由 `WithBotReplyDelay` 覆寫，測試設 `0`）後依 `botReplyProbability`（預設 `0.35`，可由 `WithBotReplyProbability` 覆寫）接第 `[2]` 句。
    - **`AI-B` 發出第 `[2]` 句（`botChatStreak == 2`）**：將第 2 句併入 `skitLines`（最多保留 2 句）。僅 `chainOriginSeat`（`AI-A`）有資格收尾第 `[3]` 句，且 `AI-A` 的收尾回擊放行自身剛發 `[1]` 之冷卻阻擋（仍嚴格檢查 `/mute`、`maxBanterPerHand`、`botChatStreak < maxBotChatChain`），收尾後刷新 `lastSentAt`。
    - **硬上限 `MaxBotChatChain = 3`（可由 `WithMaxBotChatChain` 設定，設 `0` 或 `1` 可停用互聊）**：一旦 `botChatStreak >= maxBotChatChain`，全桌 AI 強制靜止（零 API 呼叫），絕不可能死循環。
  - **單段微視窗不破防線**：`skitLines` 僅含當段 AI 的 1–2 句已淨化短台詞（`<recent_table_banter>` 資料區塊）；真人訊息永遠最多僅帶最新 1 則經 8 字靜默截斷之內容（`HumanMessage`），絕不將多則真人訊息累積進同一 Prompt。
- **雙 goroutine 有界隔離**：
  ```text
  player.Events() --> [eventLoop] --(sync, <=2s)--> DecisionPolicy --> SubmitAction
                           |
                           +--(non-blocking cap-1 replace)--> [banterLoop] --(async, <=4s)--> BanterGenerator --> SendChat
  ```
  - `banterCh` 容量為 `1`；新事件到達若佇列已滿，非阻塞抽出舊事件再放入最新事件，確保 `eventLoop` 永不因聊天阻塞。
  - `banterLoop` 檢查關卡才呼叫 LLM：① 桌未靜音（`!muted`）② 未超過 `maxBotChatChain` 硬上限 ③ 本局發言次數未達上限（預設 `2` 句）④ 非 `AI-A` 收尾句時須過冷卻時間（預設 `25s`，測試可注入假時鐘）⑤ 通過觸發機率門檻（首發預設 `0.45`、AI 接話預設 `0.35`，使用注入之 `rand.Source`）；若為 AI 接話先以 `select { case <-ctx.Done(): return; case <-time.After(botReplyDelay): }` 進行可取消之自然停頓。
  - 輸出經 `SanitizeBanter` 處理：合併換行與多餘空白、移除外層引號與 Markdown 符號、依 rune 裁切至最多 40 字、以預編譯正則過濾髒話／人身攻擊詞彙（命中則靜默丟棄不送出）。
  - `Bot.Stop()` 持鎖註冊 goroutine 並取消 `botCtx` 後 `wg.Wait()`，確保兩條 goroutine 皆完全退出後才歸還給 `Pool`。

### 7. `cmd/qkmj` 啟動組態對接
- **決定**：於 `cmd/qkmj/main.go` 擴充 `appConfig`，支援環境變數與旗標：
  - `GEMINI_API_KEY`（不設預設值；亦支援 `-gemini-api-key` 旗標但建議用環境變數；**嚴禁於日誌或 `/healthz` 輸出金鑰值**）
  - `QKMJ_GEMINI_DECISION_MODEL`（預設 `gemini-decision-1`）
  - `QKMJ_GEMINI_CHAT_MODEL`（預設 `gemini-4-hydrogen`）
  - `QKMJ_GEMINI_BASE_URL`（預設 `https://generativelanguage.googleapis.com`）
- 當 `GEMINI_API_KEY` 為空時，不建立 `bot.Pool`（保持 `nil`），日誌記錄 `ai_enabled=false` 與提示訊息；有值時建立共用 `GoogleClient` 與 `bot.Pool` 並記錄 `ai_enabled=true` 與啟用之模型名稱。

## Risks / Trade-offs

- **[Risk] `gemini-4-hydrogen` 思考 token 吃掉輸出上限導致空回應或費用飆升** → Mitigation：強制設定 `thinkingLevel = "LOW"` 並給予 `maxOutputTokens = 1024`，同時於 system prompt 要求 10–30 字單行短句並於 Go 端截斷。
- **[Risk] Google AI Studio Free Tier 遭遇 `429` 或網路抖動** → Mitigation：對局進行中決策立即無縫退回 `HeuristicPolicy` 保證零卡頓；聊天則靜默略過不重試轟炸配額，且 AI 接話預設加入 1.5s 自然停頓平滑 RPM。
- **[Risk] 真人於牌桌輸入 Prompt Injection、透過帳號名稱冒充 AI 或嘗試跨輪拼接** → Mitigation：五層縱深防禦＋零帳號名稱注入＋單段微視窗——① 單次點名剝除後靜默截斷至 8 runes（同次 Prompt 永遠最多 1 則最新真人訊息，杜絕跨輪拼接）② 提示詞僅使用伺服器固定相對方位稱謂（`上家`/`對家`/`下家`），完全不傳真人原始 Username ③ `<player_chat_data>`／`<recent_table_banter>` 標籤隔離與 `table.ChatEvent.IsBot` 結構化權威辨識（搭配帳號註冊封鎖 `qkmj*` 與傳輸層 Session 綁定不變量）④ 零暗手牌輸入＋System Prompt 嚴禁污辱人且隱匿截斷規則 ⑤ `SanitizeBanter` 單行與不當詞過濾，且桌長隨時可用 `/mute` 立即靜音整桌並短路聊天呼叫。
- **[Risk] AI 互聊搶話、洗版或無限遞迴** → Mitigation：利用 Single-Owner Table Actor 全域有序事件流實作確定性單一接話者（`AI-A => AI-B => AI-A`）與不可繞過之 `botChatStreak >= maxBotChatChain`（預設 `3`）硬上限，搭配較低接話機率（`0.35`）、自然停頓與每局單隻上限（`2`），杜絕並行扇出與無限迴圈。
- **[Risk] AI 帳號餘額在多局結算後與帳號池初始快照有落差** → Mitigation：`Pool` 支援選配 `AccountLoader` 於 `AcquireBot` 時載入最新餘額，同時不讓 `internal/bot` 依賴 `internal/store`。
- **[Risk] 過快送出動作或測試時等待真實延遲** → Mitigation：思考延遲／冷卻／接話停頓預設皆可透過 Functional Options 覆寫（測試設為 `0` 搭配假時鐘，確保單元與整合測試毫秒級完成且零 flaky）。
