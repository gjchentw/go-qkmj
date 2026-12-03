# Proposal

## Why

目前 `internal/bot` 內建的 10 位 AI 玩家（`QKMJ0`–`QKMJ9`）僅以單行網路標籤定義人設，且系統提示詞與情緒池強制灌入過多「立 Flag／吃瓜／開大絕／演八點檔／幹話」等生硬網路梗，導致不同 AI 在牌桌上的說話聲線趨同、不夠貼近真實台灣社交場合的自然牌桌交談。透過為 10 位內建 AI 建立鮮明、純原創的台灣各行各業社會人設（涵蓋背景、個性、說話口癖、自然語例與話量傾向），能顯著提升單人或混合開桌時的陪伴感與互動多樣性，同時完整保留既有的公平性、防注入與不洩牌安全邊界。

## What Changes

- **重構 `Persona` 結構體**（`internal/bot/types.go`）：從單一 `Style` 欄位擴充為 `Username`、`Title`、`Background`、`Personality`、`SpeechStyle`、`Examples []string` 與 `Talkativeness float64`，取代舊有單行風格欄位（`internal/bot` 套件內部型別重構）。
- **重寫 `QKMJ0`–`QKMJ9` 10 組純原創台灣職人／生活人設**（`internal/bot/banter.go`）：
  - 涵蓋資深科技架構師、機智研究所新生、超商值班熟手、急脾氣綜藝老大哥、傳承魯肉飯老店掌門人、佛系理財專欄前副總、妙語挖苦系資深作家、極簡美學平面設計師、爆汗有氧健身教練與行動Ｋ歌運將大哥。
  - 全數採純原創化撰寫，程式碼、註解與提示詞皆不包含任何真實公眾人物姓名、商業品牌或節目名稱。
- **改寫牌桌聊天提示詞與情境切入池**（`internal/bot/banter.go`）：
  - 系統提示詞改以「真實台灣朋友牌桌自然交談」為主軸，注入各角色的背景、個性、說話方式與 2 句語氣範例，移除強制性的網路梗與浮誇幹話指示。
  - 更新 `moodPoolForTrigger` 與 `banterTriggerDescription`，改用自然台灣牌桌社交語氣（如寒暄、輕鬆自嘲、笑鬧起鬨、順勢打圓場等），讓模型優先依各角色聲線自然發揮。
- **加入角色話量傾向機率調節**（`internal/bot/bot.go`）：
  - 在 `allowBanterJob` 中，對主動牌局事件與 AI 互接的內部機率（`0 < prob < 1`）套用 `Persona.Talkativeness` 倍率（偏寡言 `0.7`–`0.85`、適中 `1.0`、健談 `1.2`–`1.3`，並鉗制於 `[0, 1]`）。
  - 真人主動搭話（`BanterTriggerHumanChat`）與外部顯式設定之極端機率（`0.0` 停用／`1.0` 必觸發）不受 `Talkativeness` 折減影響，確保真人對話不冷場且測試確定性不變。
- **既有安全與架構護欄完全維持不變**：保留 `MaxBanterRunes = 40`、靜默 8 字截斷（`MaxHumanChatInputRunes = 8`）、零原始帳號名稱注入（僅用相對方位稱謂）、不洩露暗手牌與聽牌、不當詞過濾、`AI-A => AI-B => AI-A` 最多 3 句硬上限、整桌靜音短路與 `DecisionPolicy` 出牌邏輯。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，本次調整屬於既有 bot/ai-player 規格之行為更新 -->

### Modified Capabilities
- `bot/ai-player`: 更新 AI 牌桌聊天之人設豐富度、自然台灣社交牌桌語氣規範與各角色話量傾向（`Talkativeness`）調節行為。

## Impact

- 受影響套件與檔案：
  - `internal/bot/types.go`（`Persona` 欄位擴充）
  - `internal/bot/banter.go`（`builtInPersonas`、`PersonaFor`、`moodPoolForTrigger`、`banterTriggerDescription`、`BuildBanterPrompts`）
  - `internal/bot/bot.go`（`allowBanterJob` 話量傾向機率調節與事件摘要文字微調）
  - `internal/bot/banter_test.go`、`internal/bot/bot_test.go`（單元與行為測試更新與新增）
- 無新增外部依賴，不影響 `internal/rules`、`internal/table`、`internal/lobby`、`internal/store`、`internal/tui`、`internal/adapter/*` 或 `cmd/qkmj`。
