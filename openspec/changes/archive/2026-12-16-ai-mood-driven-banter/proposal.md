# Proposal

## Why

目前 AI 玩家的牌桌對話存在兩個痛點：第一，對話僅由少數靜態公開里程碑觸發且 `MoodHint` 完全靠亂數抽取，既未追蹤 AI 自身的進牌順暢度、連輪卡關或自己吃／碰／槓帶來的節奏變化，也未將即時心情起伏傳遞給聊天 LLM，導致發言與牌局走向關聯度偏低；第二，每次聊天呼叫的 `SystemInstruction`（約 935 字，含 696 字冗長固定規則與 ~220 字人設敘述／雙例句）加上 `UserPrompt`（中盤約 350–450 字）合計約 1,300 字，input token 消耗過高。本變更一併導入「牌局進展驅動之心情波動」與「人設不減色之 Prompt 高壓縮精簡」，讓 AI 發言緊扣牌局走向同時將單次聊天 input token 總量大幅壓降約 60%。

## What Changes

- **新增 AI 心情狀態與波動追蹤器（`MoodTracker` / `MoodSnapshot`）**：於 `StateTracker` 內部以純 Go 追蹤每名 AI 玩家在牌局中的抽象心情指數（有界範圍 `[-100, +100]`）、情緒區間（低迷／緊繃／平穩／順手／火熱）、最近一次波動幅度（`Delta`）、走勢描述（`Trend`）與不洩牌抽象原因（`Reason`）。
  - 依自身**進牌進展**（透過 `Shanten16`／`bestDiscardShanten` 偵測連續進牌推進、關鍵突破或連輪無進張卡關）、**自己吃／碰／明槓／加槓／暗槓**（區分役牌碰、吃碰加速、開槓氣勢與暗槓零牌面外洩）、**自己補花**、**他家吃碰槓／報聽壓力**與**胡牌／放槍／流局結算**即時驅動心情波動。
  - 新局開始時僅保留前局結算心情之溫和衰減餘溫（絕對值上限 `25`），新將開始時歸零。
- **擴充牌局進展驅動之對話觸發事件**：
  - 新增 `BanterTriggerSelfMeld`（`self_meld`）：AI 自身完成吃／碰／明槓／加槓／暗槓時納入既有頻率與靜音護欄觸發牌桌短評（暗槓嚴格遮蔽牌面）。
  - 新增 `BanterTriggerDrawSwing`（`draw_swing`）：AI 自身進牌發生顯著正向突破（如連續進牌推進或心情大幅躍升）或連續卡關里程碑（第 4／7 輪）時觸發有感短評，並嚴格禁止出現摸進牌面、精確向聽數或未公開聽牌事實。
- **即時心情波動注入所有聊天 LLM 提示詞**：
  - `BanterContext` 新增結構化、型別層級絕不含暗手牌與聽張的 `Mood MoodSnapshot` 欄位，所有對話觸發皆攜帶當下心情快照。
  - `PickBanterMoodWithState` 與 `BuildBanterPrompts` 整合即時心情狀態與波動方向，於提示詞呈現自然中文情緒與手感（不印出系統數值）並挑選與心情一致的切入角度。
- **保留 10 位鮮明人設並高壓縮聊天 Prompt 降低 Input Token**：
  - 維持 `QKMJ0`–`QKMJ9` 全部 10 位獨特台灣職業頭銜、個性差異與 `Talkativeness` 三層級，將 `Background`／`Personality`／`SpeechStyle` 精煉為高密度短句，並將每位角色語氣範例由 2 句精簡為 **1 句精華例句**（同步更新規格「至少 2 句」為「至少 1 句」）。
  - 大幅濃縮 `SystemInstruction` 固定規則（696 → ~190 字），完整保留台灣麻將口語要求、友善防辱罵、嚴禁洩牌／聽張／向聽與朗讀心情數值、單行 10–30 字、防標籤注入／反重複與隱形 8 字截斷規則，將冗長 24 詞禁用術語清單交由既有 `SanitizeBanter` 程式過濾器兜底，並以單元測試鎖定 `SystemInstruction` 字數上限（`<= 380` runes）。
  - 精簡 `UserPrompt` 欄位標籤、觸發說明、切入短語與結尾提示句，並將本局近期公開事件上限由 `5` 筆微縮為 `3` 筆、`<recent_ai_memory>` 由 `6` 句微縮為 `4` 句。

## Capabilities

### New Capabilities

（無新增獨立 capability；本變更擴充並修訂既有 `bot/ai-player` 規格。）

### Modified Capabilities

- `bot/ai-player`:
  1. 新增 AI 依進牌、自己吃／碰／槓與場上壓力追蹤抽象心情波動、支援 `self_meld` 與 `draw_swing` 對話觸發，並將不洩牌之即時心情波動注入提示詞與語氣選擇。
  2. 修訂 `多元友善情緒語氣與不洩牌規範` 與 `可信公開牌局細節、本將戰況與 AI 近期發言反重複記憶`：精簡 10 位人設欄位與範例句數（至少 1 句精華範例）、精簡系統與使用者提示詞（設 `<= 380` 字上限護欄）並將近期事件／AI 記憶視窗調整為 3 筆／4 句以顯著節省 input token。

## Impact

- **受影響程式碼**：僅限 `internal/bot` 套件（`types.go`、`state.go`、`bot.go`、`banter.go`、新增 `mood.go` 及對應單元測試），無需修改 `internal/rules`、`internal/table`、`internal/store` 或外部 API 協定。
- **既有介面與測試調整**：
  - `BanterTriggerKind` 尾端新增 `BanterTriggerSelfMeld`、`BanterTriggerDrawSwing`，既有常數值與字串不變。
  - `BanterContext` 新增選填值型別欄位 `Mood MoodSnapshot`（零值安全相容）。
  - `Persona` 結構不變，`Examples` 改為每位角色 1 句精煉範例；`maxHandPublicEvents` 調整為 `3`、`maxRecentAILines` 調整為 `4`；對應更新 `banter_test.go`、`state_test.go`、`bot_test.go`。
- **效能與成本**：心情計算為純 Go 微秒級運算；單次聊天請求之 `SystemInstruction + UserPrompt` 預計由 ~1,330 字降至 ~510 字（約節省 60%+ input token），同時保留完整防洗版、防注入與不洩牌護欄。
