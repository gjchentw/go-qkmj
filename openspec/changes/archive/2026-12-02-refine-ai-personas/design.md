# Design

## Context

`internal/bot` 的牌桌聊天流程目前以極簡 `Persona{Username, Title, Style}` 驅動 `BuildBanterPrompts`，並在系統提示詞與 `moodPoolForTrigger` 寫死「立 Flag／吃瓜／開大絕／演八點檔／幹話」等強制指令。參見 `proposal.md` 的動機說明；本設計在維持既有 `table.Player` 邊界、安全護欄與 `gemini-4-hydrogen`（`thinkingLevel = "LOW"`）呼叫契約的前提下，重構人設資料結構、提示詞模板與話量傾向機率調節。

## Goals / Non-Goals

**Goals:**
- 以結構化 `Persona` 欄位（`Background`、`Personality`、`SpeechStyle`、`Examples`、`Talkativeness`）為 `QKMJ0`–`QKMJ9` 提供高辨識度且純原創的台灣職人／生活社交聲線。
- 移除系統提示詞、觸發情境與情緒池中的生硬網路梗，改以「台灣朋友實體牌桌自然聊天」作為主語氣，讓模型以各角色口癖與視角自由發揮。
- 在 `allowBanterJob` 以無狀態純計算套用 `Talkativeness` 倍率，使偏寡言角色自然少話、健談角色自然活絡，同時不破壞真人搭話回應率與既有測試之 `0.0`／`1.0` 邊界語義。

**Non-Goals:**
- 不改變 `DecisionPolicy`、`LocalFeatures` 或任何出牌／吃碰槓／立直策略。
- 不變更 `MaxBanterRunes`（40）、`MaxHumanChatInputRunes`（8）、`RelativeSeatLabel`、`SanitizeBanter`、`unsafeBanterExpr` 或雙人小劇場 3 句硬上限機制。
- 不新增外部組態旗標、資料庫欄位或套件外部依賴。

## Decisions

### Decision 1：擴充 `Persona` 欄位並移除舊單行 `Style`
- **做法**：於 `internal/bot/types.go` 將 `Persona` 定義為：
  - `Username string`
  - `Title string`
  - `Background string`
  - `Personality string`
  - `SpeechStyle string`
  - `Examples []string`（於 `PersonaFor` 回傳時以 `slices.Clone` 防禦性拷貝，避免外部呼叫者意外修改內建資料）
  - `Talkativeness float64`（基準 `1.0`；`<= 0` 時以輔助函式 `effectiveTalkativeness` 預設視為 `1.0`）
- **原因**：經檢索全 repo，`Persona.Style` 僅出現於 `internal/bot` 內部（`types.go`、`banter.go`、`banter_test.go`），不需保留過渡相容欄位，避免死碼與雙軌資料不同步。
- **備案考量**：保留 `Style` 並新增結構化欄位 → 造成欄位語義重疊且需額外維護回退分支，故捨棄。

### Decision 2：10 組純原創台灣社會人設配置與三層話量傾向
| 帳號 | 頭銜（`Title`） | 話量傾向（`Talkativeness`） | 層級 | 牌桌聲線定位 |
| --- | --- | --- | --- | --- |
| `QKMJ0` | 資深科技架構師 | `0.75` | 偏寡言 | 理性簡潔、愛挑邏輯盲點與機率事實，不愛客套但不帶惡意 |
| `QKMJ1` | 機智研究所新生 | `1.0` | 適中 | 反應快、愛自嘲與冷靜拆解荒謬場面、偶爾押韻或接雙關 |
| `QKMJ2` | 超商值班熟手 | `1.0` | 適中 | 親切有禮、口頭禪自然帶出櫃檯日常感（歡迎光臨、需要袋子嗎、大夜班節奏） |
| `QKMJ3` | 急脾氣綜藝老大哥 | `1.3` | 健談 | 嗓門大、放槍或被碰愛做效果假生氣喊不打了、三秒就笑場認輸，絕不真走心 |
| `QKMJ4` | 傳承魯肉飯老店掌門人 | `1.0` | 適中 | 敦厚實在、台語味親切自然、愛把牌局比喻成燉滷火候與做生意講究誠意 |
| `QKMJ5` | 佛系理財專欄前副總 | `0.85` | 偏寡言 | 溫和從容、把打牌比喻成長期紀律與別追高、不貪心小胡就好 |
| `QKMJ6` | 妙語挖苦系資深作家 | `1.2` | 健談 | 善用溫和反諷、俏皮虧人與自嘲抖包袱，嘴上帶刺但點到為止不越界傷人 |
| `QKMJ7` | 極簡美學平面設計師 | `0.7` | 寡言 | 話少精煉、重視節奏與留白、看重牌面秩序與美感、點到為止 |
| `QKMJ8` | 爆汗有氧健身教練 | `1.3` | 健談 | 活力滿格、愛喊拍子幫全桌打氣暖場、語氣像帶團課一樣正向爽朗 |
| `QKMJ9` | 行動Ｋ歌運將大哥 | `1.25` | 健談 | 海派熱情、愛用開車跑夜班與點歌合唱的比喻熱場，熟絡好相處 |

- **嚴格原創匿名原則**：上述 10 位角色的程式碼、註解與提示詞僅保留語言節奏、世界觀與職業日常，絕不出現任何真實公眾人物姓名、商業品牌或節目名稱。
- **回退人設（`PersonaFor` 未知名稱）**：提供完整欄位（`Title: "隨和牌友"`、`Talkativeness: 1.0` 與 2 句自然範例），確保任何客製化 bot 名稱皆具備一致的系統提示詞品質。

### Decision 3：自然台灣社交牌桌提示詞與去梗化情緒池
- **系統提示詞（`BuildBanterPrompts`）**：
  - 明確注入角色的 `Title`、`Background`、`Personality`、`SpeechStyle` 與 `Examples`（以「說話語氣參考（僅模仿口吻，勿照抄）」呈現，避免模型死背原句）。
  - 規則 1 改為：「只能使用自然道地的台灣口語正體中文，像真實朋友聚在牌桌邊聊天一樣互動；請完全貼合你的人設口吻與職業視角，不要刻意堆砌生硬網路梗或空泛套話。」
  - 規則 2–5 完整保留友善不攻擊、不洩露手牌／聽牌、單行 10–30 字純文字、與 `<player_chat_data>`／`<recent_table_banter>` 防注入及隱形截斷規範。
- **情境說明與情緒池（`banterTriggerDescription`、`moodPoolForTrigger`）**：
  - 全面移除「立 Flag」「吃瓜」「開大絕」「捧殺」「演八點檔」「幹話」等制式詞彙，改為貼近真實牌桌社交互動的情緒角度（例如：「親切打招呼暖場」「替贏家拍手稱讚好手氣」「輕鬆認賠笑說請喝飲料」「順著對方話題自然接腔」），並同步調整 `bot.go` 中 `EventSummary` 的「講了一句幹話」為「剛在牌桌聊了一句」。

### Decision 4：`Talkativeness` 機率調節的邊界語義
- **做法**：於 `internal/bot/bot.go` 抽出純函式 `effectiveBanterProbability(baseProb float64, trigger BanterTriggerKind, talkativeness float64) float64` 供 `allowBanterJob` 呼叫：
  1. 若 `baseProb <= 0` → 回傳 `0`（明確停用）。
  2. 若 `baseProb >= 1` → 回傳 `1`（明確強制觸發，完整相容既有 `WithBanterProbability(1.0)`／`WithBotReplyProbability(1.0)` 測試契約）。
  3. 若 `trigger == BanterTriggerHumanChat` → 直接回傳 `baseProb`（真人主動搭話或點名時，偏寡言角色仍正常回應，不會冷落玩家）。
  4. 其餘主動牌局事件與 AI 互接（`0 < baseProb < 1`）→ 以 `baseProb * effectiveTalkativeness(talkativeness)` 計算並鉗制於 `[0, 1]`（其中 `talkativeness <= 0` 預設為 `1.0`）。
- **原因**：在預設值（`DefaultBanterProbability = 0.45`、`DefaultBotReplyProbability = 0.35`）下，最寡言 `QKMJ7` 主動發言機率約 `31.5%`、最健談 `QKMJ3/8` 約 `58.5%`，差異明顯可感，且邊界行為清晰易測。
- **備案考量**：同時調整 `banterCooldown` 或 `maxBanterPerHand` → 會與外部 `WithBanterCooldown`／`WithMaxBanterPerHand` 選項語義衝突，增加使用者心智負擔，故僅調節內部觸發機率。

## Risks / Trade-offs

- **[Risk] 急脾氣綜藝老大哥（`QKMJ3`）與妙語挖苦作家（`QKMJ6`）的語氣若過頭，可能被玩家誤認為惡意酸人**
  → **Mitigation**：在角色 `Personality` 與 `SpeechStyle` 中明文約束「做效果假生氣三秒笑場、不真走心」「挖苦點到為止且常帶自嘲、絕不人身攻擊」，並保留系統提示詞規則 2 與 `SanitizeBanter` 的 `unsafeBanterExpr` 不當詞攔截作為雙重防線。
- **[Risk] 在提示詞中加入 2 句 `Examples` 可能使小模型重複輸出範例原文**
  → **Mitigation**：於提示詞中明確標註「僅參考口氣節奏，請依當下局況另寫新句，切勿照抄範例」，並搭配 `PickBanterMood` 與公開局況摘要提供當下語境變化。
- **[Risk] 系統提示詞略微變長可能增加少量輸入 token**
  → **Mitigation**：每位角色欄位精簡控制在約 120–160 中文字內，對 `gemini-4-hydrogen` 延遲與配額影響微乎其微，且聊天流程為非同步不阻塞出牌。
