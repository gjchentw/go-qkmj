# Tasks

## 1. 切換預設聊天模型為 `gemini-3.8-flash`（`internal/bot`、`cmd/qkmj`）

- [x] 1.1 （TDD RED → GREEN）於 `internal/bot/google_test.go`、`internal/bot/pool_test.go` 與 `cmd/qkmj/main_test.go` 更新與新增測試：驗證 `bot.DefaultChatModel == "gemini-3.8-flash"`、預設 `GenerateBanter` 請求送往 `/v1beta/models/gemini-3.8-flash:generateContent` 且顯式設定 `thinkingLevel = "LOW"`、`NewGoogleClient` 對預設 `gemini-3.8-flash` 拒絕 `MINIMAL` 與 `XHIGH` 思考層級（覆寫為其他自訂聊天模型時仍放行）、以及 `cmd/qkmj` 預設聊天模型與環境變數覆寫行為；更新 `internal/bot/google.go` 後執行 `make test-race` 通過。

## 2. 擴充 `StateTracker` 可信公開脈絡、本將戰況與 AI 近期發言緩衝

- [x] 2.1 （TDD RED → GREEN）於 `internal/bot/types.go` 擴充 `BanterContext` 之零值安全選用欄位（`TableSnapshot`、`RecentPublicEvents`、`MatchStanding`、`RecentBanter`）；於 `internal/bot/state_test.go` 新增表驅動測試驗證：
  - 本局公開事件時間軸上限 5 筆、記錄吃／碰／明槓／加槓牌面與副露數、**嚴格遮蔽暗槓牌面**（含自身與對手）、記錄天聽／一般立直與補花里程碑（同座補花去重更新不洗版），並於 `HandStartedEvent`／`MatchStartedEvent`／`MatchAbortedEvent` 正確清空；
  - `TablePublicSnapshot()` 正確呈現巡數階段、多副露、多花牌與立直狀態且純使用相對稱謂；
  - 本將跨局戰況跨 `HandStartedEvent` 累計已打局數、各座累計分差（`ScoreResult.Deltas`）、連胡與放槍次數並以純相對稱謂輸出 `MatchStandingSummary()`，於 `MatchStartedEvent`／`MatchAbortedEvent` 重置；
  - 本桌近期 AI 發言緩衝僅收錄 `ChatEvent.IsBot == true` 並經 `SanitizeBanter` 淨化之句子（上限 6 句、保留 `IsSelf` 標記）、跨局與真人發言不清空、於 `MatchStartedEvent`／`MatchAbortedEvent` 重置，且絕不收錄任何真人聊天內容亦不影響既有 `SkitLines` 雙人小劇場協調；
  於 `internal/bot/state.go` 實作並執行 `make test-race` 通過。

## 3. 擴充 `Bot` 觸發摘要與 `BuildBanterPrompts` 反重複／去模板化提示詞

- [x] 3.1 （TDD RED → GREEN）於 `internal/bot/bot_test.go` 新增測試驗證：`buildRulesBanterJob` 與 `buildHandEndedBanter` 針對鳴牌（吃／碰／明槓／加槓含牌面與副露數、暗槓絕不洩牌面）、立直（區分天聽與一般立直）、結算（自摸／放槍胡／搶槓胡／花胡、胡牌牌面、放槍對象相對稱謂、主要台型清單與台數）產出具體公開 `EventSummary`；且 `buildBanterJob` 在所有規則與聊天觸發事件中皆透傳 `TableSnapshot`、`RecentPublicEvents`、`MatchStanding` 與 `RecentBanter`；於 `internal/bot/bot.go` 實作並執行 `make test-race` 通過。
- [x] 3.2 （TDD RED → GREEN）於 `internal/bot/banter_test.go` 新增測試驗證：
  - `BuildBanterPrompts` 正確渲染 `牌面公開動態`、`本局近期公開事件`、`本將累計戰況` 與 `<recent_ai_memory>`（標註「你之前說過」並與 `<recent_table_banter>` 尾段自動去重），且各欄位零值時自動省略；
  - 系統提示詞包含「優先回應具體牌局與戰況、職業梗偶爾點綴勿每句硬套」及「嚴禁重複 `<recent_ai_memory>` 與 `<recent_table_banter>` 近期句型與梗」指引；
  - `neutralizeRawText` 同步淨化 `<recent_ai_memory>`／`</recent_ai_memory>` 標記，且真人聊天仍嚴格維持單次點名剝除、前 8 runes 靜默截斷、單則最新不拼接與零原始帳號名稱；
  - 擴充後之 `moodPoolForTrigger` 每種主要觸發皆提供多元自然台灣牌桌角度（無生硬網路套話、無公眾人物／品牌名）；
  於 `internal/bot/banter.go` 實作並執行 `make test-race` 通過。

## 4. 全域品質閘門與 5 軸程式碼審查

- [x] 4.1 執行 `make check`、`make coverage-check`（總覆蓋率 >= 90%）、`GOWORK=off make check` 與 `GOWORK=off make coverage-check` 全部通過；依 `code-review-and-quality` 完成完整 `git diff` 5 軸審查（0 Critical / 0 High），確認無 `go.mod` 本機 `replace` 與無任何隱藏資訊洩漏。

## Workflow follow-up

- 待使用者審核此規劃後，於後續明確指令執行 OpenSpec `apply` 實作，完成驗證後再行規格同步與歸檔。
