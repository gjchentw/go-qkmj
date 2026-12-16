# Tasks

## 1. AI 心情狀態機與波動追蹤模組（TDD）

- [x] 1.1 [RED] 新增 `internal/bot/mood_test.go` 並擴充 `internal/bot/types_test.go`，以表格驅動測試驗證：`MoodLevel` 與 `MoodSnapshot` 零值／區間分類與邊界鉗制 `[-100, +100]`、`BanterTriggerSelfMeld`（`self_meld`）與 `BanterTriggerDrawSwing`（`draw_swing`）的 `Valid()`／`String()`、進牌連續推進升溫與連輪卡關降溫（含已進聽等待期溫和微降與主動拆牌基準同步）、自己吃／碰（含役牌碰）／明槓／加槓／暗槓與補花的正波動與不洩暗槓牌面、他家吃碰槓／報聽壓力與胡牌／放槍／臭莊結算，以及跨局衰減餘溫（`[-25, +25]`）與新將歸零；執行 `go test ./internal/bot` 確認新測試失敗。
- [x] 1.2 [GREEN] 於 `internal/bot/types.go` 擴充 `BanterTriggerSelfMeld`、`BanterTriggerDrawSwing`、`MoodLevel`、`MoodSnapshot` 與 `BanterContext.Mood`，新增 `internal/bot/mood.go` 實作純 Go 心情狀態機，並串接至 `internal/bot/state.go`（同步更新 `maxHandPublicEvents = 3`、`maxRecentAILines = 4` 及 `state_test.go` 對應視窗斷言，提供 `MoodSnapshot()` 與 `LastDrawSwing()`）；執行 `make test-race` 確認綠燈。

## 2. 進牌／自己吃碰觸發、人設與聊天 Prompt 高壓縮（TDD）

- [x] 2.1 [RED] 擴充並對齊 `internal/bot/bot_test.go` 與 `internal/bot/banter_test.go`：
  - 更新 `TestBot_RulesBanterMilestonesAndDelayCancel` 中既有「self meld ignored」斷言為 `BanterTriggerSelfMeld`，並驗證自己吃／碰／明槓／加槓／暗槓的 `EventSummary`（暗槓絕不外洩牌面）與攜帶即時 `Mood` 快照；
  - 新增 `BanterTriggerDrawSwing` 測試：驗證普通無推進摸牌不產生對話工作、連續進牌推進與第 4／7 輪卡關分別產生正負向 `draw_swing` 對話工作且摘要不含摸進牌面／向聽數／未公開聽牌字眼，且受既有冷卻、每局上限與靜音護欄約束；
  - 更新 `TestPersonaForUsername`、`TestBuildBanterPrompts_NaturalTaiwaneseVoiceAndNoMemeCliches` 與 `TestBuildBanterPrompts_TaiwanMahjongTerminologyOnly` 以驗證 10 位精煉人設（各至少 1 句精華範例）、精簡系統規則與所有內建角色之 `SystemInstruction <= 380 runes` 字數上限護欄；
  - 新增 `BuildBanterPrompts` 與 `PickBanterMoodWithState` 測試：驗證有效 `MoodSnapshot` 渲染精簡內心情緒且不印出系統數值、系統提示詞禁止洩牌與朗讀數值、順逆切入角度與心情一致、零值 `MoodSnapshot` 向後相容、以及全部新語氣池與心情文案零非台灣麻將術語；
  - 執行 `go test ./internal/bot` 確認新測試失敗。
- [x] 2.2 [GREEN] 更新 `internal/bot/bot.go`（`buildBanterJob` 注入 `tracker.MoodSnapshot()`、`buildRulesBanterJob` 處理自身 `MeldDeclaredEvent` → `BanterTriggerSelfMeld` 與顯著 `TileDrawnEvent` → `BanterTriggerDrawSwing`、`processBanterJob` 改呼叫 `PickBanterMoodWithState`）與 `internal/bot/banter.go`（精簡 10 位 `builtInPersonas` 欄位與單句精華範例、壓縮 `buildBanterSystemPrompt` 規則至 `<= 380` runes、緊湊化 `buildBanterUserPrompt` 與觸發／切入短語、新增 `PickBanterMoodWithState` 與 `Mood` 呈現）；執行 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 檢視新增與修改函式之圈複雜度、命名與 `use-modern-go` 風格，實測精簡前後 `sysPrompt`／`userPrompt` 字數降幅並確認無洩牌字串殘留；執行 `make test-race` 確認全套件綠燈。

## 3. Pre-Archive 品質閘門與審查

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`golangci-lint`（0 issues）與總覆蓋率（>= 90%）全數通過，且 `go.mod` 無本機 `replace` 指令。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查（Correctness、Readability、Architecture、Security、Performance），解決所有 Critical／High 發現。

## Workflow follow-up

- 審查與品質閘門全數通過後，執行 `openspec archive ai-mood-driven-banter --yes` 同步更新 `openspec/specs/bot/ai-player/spec.md` 並封存變更。
- 提交變更並推送至遠端分支，確認 `git status --short` 乾淨。
