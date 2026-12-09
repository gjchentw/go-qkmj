# Proposal

## Why

1. **牌桌聊天預設模型升級**：目前 AI 玩家非同步牌桌聊天預設使用 `gemini-4-hydrogen`（[`DefaultChatModel`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/google.go#L25)）。為取得更佳的中文語意理解、角色表現力與 Prompt Injection 防護能力，並兼顧 Flash 等級的延遲與成本效益，推薦將預設聊天模型切換為 **`gemini-3.8-flash`**（維持 `thinkingLevel = "LOW"`，並保留 `gemini-decision-1` 作為出牌決策引擎）。
2. **解決 AI 牌桌發言反覆雷同問題**：目前送給聊天模型的公開上下文過於單薄，造成 AI 容易反覆套用相同口頭禪與句型：
   - [`buildRulesBanterJob`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/bot.go#L559-L614) 的 `EventSummary` 過於籠統（例如鳴牌不講吃碰槓哪張牌與第幾副露；結算不講自摸／放槍、胡哪張牌、誰放槍與具體台型名稱）。
   - 缺少本局公開事件時間軸（近期吃碰槓、立直、補花）與本將跨局公開戰況（累計輸贏、連胡、連放槍走勢）。
   - `SkitLines` 僅在連續 AI 互接時保留最多 2 句且換局或真人插話即清空，AI 跨事件完全記不得自己與牌桌剛才說過什麼，導致反覆講重複的比喻與職業梗。
   - 同時必須堅守安全紅線：一般玩家（真人）的自由輸入仍維持**靜默前 8 個 runes 截斷、零原始帳號名稱、單次最多最新 1 則不拼接**，以零退讓地防堵 Prompt Injection；豐富度改由**完全可信的伺服器結構化牌局上下文**與**經淨化的 AI 自身近期發言記憶**提供。

## What Changes

- **預設聊天模型切換為 `gemini-3.8-flash`（`internal/bot`、`cmd/qkmj` 測試與規格）**：
  - 將 `bot.DefaultChatModel` 由 `"gemini-4-hydrogen"` 更新為 `"gemini-3.8-flash"`；維持 `DefaultDecisionModel = "gemini-decision-1"`、`DefaultChatThinkingLevel = "LOW"`、`DefaultChatMaxOutputTokens = 1024`、`DefaultChatTimeout = 8 * time.Second`。
  - 配合 `gemini-3.8-flash` 官方 API 規範（僅支援 `LOW`／`MEDIUM`／`HIGH`，不支援 `MINIMAL` 與 `XHIGH`），於 `NewGoogleClient` 建構期驗證預設 `gemini-3.8-flash` 拒絕 `MINIMAL` 與 `XHIGH`（自訂其他聊天模型時仍保留彈性）。
- **擴充完全可信的具體公開牌局細節（零隱藏資訊洩漏）**：
  - 鳴牌事件（`MeldDeclaredEvent`）納入具體吃／碰／明槓／加槓牌面與該家目前副露數；**暗槓（`MeldConcealedKong`）一律遮蔽牌面**，僅呈現「宣告暗槓」。
  - 立直事件（`RiichiDeclaredEvent`）區分「天聽立直」與一般「聽牌立直」。
  - 結算事件（`HandEndedEvent`）納入自摸／放槍／搶槓／花胡方式、胡牌牌面、放槍對象相對稱謂、核心台型清單（`ScoreResult.Fans`）與台數，流局則呈現對應公開流局摘要。
  - 提供本局牌面公開動態摘要（巡數階段、高副露數、多花牌、立直狀態）與本局近期公開大事時間軸（最近 5 筆以內）。
- **新增本將跨局公開戰況記憶與 AI 近期發言反重複記憶**：
  - `StateTracker` 跨局追蹤同一牌將內各家公開累計輸贏（`ScoreResult.Deltas`）、胡牌／放槍次數與連胡／連放槍走勢（於 `MatchStartedEvent`／`MatchAbortedEvent` 重置），以純相對稱謂產出單行公開戰況摘要。
  - `StateTracker` 維護有界的本桌近期 AI 公開發言緩衝（僅收錄 `e.IsBot == true` 並經 `SanitizeBanter` 淨化的安全短句，上限 6 句，跨局與真人插話不清空，於新將開始時重置），提供給所有聊天觸發情境作為 `<recent_ai_memory>` 反重複參考（與既有雙人小劇場 `SkitLines` 互補且自動去重）。
  - 調整系統與使用者提示詞：要求模型優先回應當下具體牌局細節與戰況、**嚴禁重複 `<recent_ai_memory>` 中已說過的句型／比喻／口頭禪**、職業人設梗偶爾點綴即可不必每句硬套，並於 `neutralizeRawText` 同步過濾 `<recent_ai_memory>` 標籤防範偽造注入。
  - **維持既有安全邊界不變**：真人聊天維持 `MaxHumanChatInputRunes = 8`、零原始帳號名稱、單次最多 1 則最新真人訊息不拼接，且 `BanterContext` 型別層仍完全排除暗手牌與聽牌明細。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，屬於既有 `bot/ai-player` 規格之模型升級與可信聊天上下文強化 -->

### Modified Capabilities
- `bot/ai-player`:
  - 將預設非同步牌桌聊天模型由 `gemini-4-hydrogen` 升級為 `gemini-3.8-flash`（顯式 `thinkingLevel = "LOW"`，建構期拒絕不支援之 `MINIMAL` 與 `XHIGH`）。
  - 擴充牌桌聊天可信公開上下文（具體吃碰槓／天聽／結算台型與勝負細節、本局公開事件時間軸、本將跨局公開戰況）與本桌近期 AI 發言反重複記憶，同時嚴守真人 8 字靜默截斷、單則最新不拼接與絕不洩露暗手牌之安全護欄。

## Impact

- 受影響套件與檔案：
  - `internal/bot/google.go`、`internal/bot/google_test.go`、`internal/bot/pool_test.go`
  - `internal/bot/types.go`、`internal/bot/state.go`、`internal/bot/state_test.go`
  - `internal/bot/bot.go`、`internal/bot/bot_test.go`
  - `internal/bot/banter.go`、`internal/bot/banter_test.go`
  - `cmd/qkmj/main_test.go`
- API 相容性：`BanterContext` 新增欄位皆為零值安全（optional），不破壞既有公開介面簽章；`DefaultChatModel` 變更為 `gemini-3.8-flash`（仍可透過 `QKMJ_GEMINI_CHAT_MODEL`／`--gemini-chat-model` 覆寫）。
- 零新增外部依賴，維持 `internal/bot` 純 Go 標準庫＋`internal/rules`＋`internal/table` 分層邊界。
