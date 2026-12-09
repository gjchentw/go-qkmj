# Proposal

## Why

目前 `internal/bot` 的牌桌聊天提示詞與事件摘要混入日本麻將用語（如「立直」「鳴牌」「牌山」「那巡」「切」等），且系統提示詞與輸出過濾器未明文約定採用台灣 16 張麻將牌桌談話用語並排除日麻／中國大陸／港麻用語，導致 AI 玩家在聊天室容易說出不符合台灣麻將習慣的術語。此外，`Pool.AcquireBot` 目前以固定順序從 `QKMJ0` 起線性掃描選取空閒 AI，造成每張新開牌桌幾乎總是召喚 `QKMJ0`、`QKMJ1`、`QKMJ2`，其餘七位角色（`QKMJ3`–`QKMJ9`）鮮少登場，大幅削弱十位原創台灣牌友人設的多樣性與牌桌趣味。

## What Changes

- **全面統一 AI 聊天為道地台灣麻將談話用語**：
  - 於 `BuildBanterPrompts` 系統提示詞中明文規範台灣 16 張麻將牌桌慣用談話用語（如：聽牌／報聽、吃／碰／明槓／暗槓／加槓、放槍、胡牌、開胡、自摸、門清自摸、臭莊／流局、牌牆／海底、連莊／連 N 拉 N、幾台、過水、跟張、打安全牌、打／拆／丟、這手／這幾輪），並明確禁止使用日麻、中國大陸或港式麻將術語（如：立直、鳴牌、副露、放銃、出銃、榮和、點炮、放炮、牌山、牌河、巡目、振聽、役滿、滿貫、寶牌、點棒、幾番、食糊、截胡、和牌、糊牌）。
  - 全面清理內建 10 位角色範例句（`builtInPersonas`）、情緒切入池（`moodPoolForTrigger`）、情境說明（`banterTriggerDescription`）、公開張力摘要（`publicTensionSummary`）與 `Bot` 事件摘要（`buildRulesBanterJob`、`buildHandEndedBanter`）中殘留的非台灣麻將用語，並依 `rules.MeldKind` 與 `rules.WinKind` 精確產出「吃牌／碰牌／明槓／暗槓／加槓」與「自摸／胡牌／搶槓」等道地台灣牌桌摘要。
  - 於 `SanitizeBanter` 新增無誤判風險的非台灣麻將術語防線：若外部模型仍意外吐出日麻／中國大陸／港麻專用術語，靜默丟棄該句而不送出至牌桌。
  - （註：供機器決策引擎 `gemini-decision-1` 內部閱讀且不對玩家顯示之 `DecisionPolicy` 英文提示與規則字面維持不變，以確保既有決策品質與向後相容。）
- **召喚 AI 時從空閒 AI 隨機挑選（不依順序）**：
  - 修改 `bot.Pool.reserveAccount`，於鎖內收集所有未佔用（`!inUse`）且未在排除清單（`!excluded`）的空閒 AI 帳號，以均勻隨機分布從中抽選 1 位配發入桌，徹底取代原本固定從 `QKMJ0` 依序線性掃描的作法。
  - 新增建構選項 `WithPoolRNG(src rand.Source) PoolOption`（`nil` 回傳 `ErrInvalidConfig`），預設使用由 `crypto/rand` 種子的亂數來源以確保多桌／重啟皆具不可預測之均勻隨機性，同時讓單元測試可注入確定性 `rand.Source` 驗證隨機挑選、唯一性、排除與歸還行為。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更屬於既有 `bot/ai-player` capability 的行為演進。）

### Modified Capabilities

- `bot/ai-player`:
  - 調整「AI 帳號池配置、唯一性與優雅釋放」需求：改為自所有未佔用且未排除的空閒 AI 中均勻隨機挑選，而非依帳號順序配發，並支援可注入 `rand.Source`（預設加密隨機初始化）。
  - 調整「多元友善情緒語氣與不洩牌規範」需求：強制 AI 牌桌聊天之系統提示詞、角色範例、情境與事件摘要及輸出過濾全面採用道地台灣 16 張麻將談話用語，並禁止與過濾日麻／中國大陸／港式麻將術語。

## Impact

- **受影響程式碼**：
  - `internal/bot/banter.go`、`internal/bot/banter_test.go`
  - `internal/bot/bot.go`、`internal/bot/bot_test.go`
  - `internal/bot/pool.go`、`internal/bot/pool_test.go`
- **API 影響**：
  - `internal/bot` 新增選配函式選項 `WithPoolRNG(src rand.Source) PoolOption`（完全向後相容，既有 `NewPool` / `NewGooglePool` 呼叫端如 `cmd/qkmj` 無需修改即自動享有隨機挑選空閒 AI）。
  - 不影響 `internal/rules`、`internal/table`、`internal/lobby`、`internal/store`、`internal/tui` 或任何通訊協定／資料庫結構。
- **依賴影響**：無新增任何外部依賴（僅使用 Go 標準函式庫 `crypto/rand` 與 `math/rand/v2`）。
