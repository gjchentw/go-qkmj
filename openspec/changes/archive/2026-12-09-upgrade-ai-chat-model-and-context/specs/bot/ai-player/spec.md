# bot/ai-player Spec Delta

## MODIFIED Requirements

### Requirement: 單一金鑰非同步牌桌幹話聊天
AI 機器人 SHALL 共用同一把 `GEMINI_API_KEY` 呼叫 Google `generateContent`（預設模型 `gemini-3.8-flash`，顯式設定 `thinkingConfig.thinkingLevel = "LOW"`、足夠 `maxOutputTokens` 與預設 `8s` 請求逾時），在獨立非同步背景流程中針對高情緒牌局事件與真人聊天生成正體中文台灣麻將短句對話。聊天生成 MUST 絕不阻塞出牌決策，遇 `429`、逾時或錯誤時 MUST 靜默略過而不影響對局；建構期對預設 `gemini-3.8-flash` 模型 MUST 拒絕不支援之 `MINIMAL` 與 `XHIGH` 思考層級。

#### Scenario: 聊天 API 延遲或失敗完全不阻塞出牌決策
- **WHEN** 牌桌發生結算或真人搭話觸發聊天生成，同時聊天端點故意延遲數秒或回傳 HTTP `429`
- **THEN** AI 的出牌、吃碰槓與局末準備皆不受阻塞照常完成，且失敗之聊天請求靜默略過並記錄結構化除錯／警告日誌

#### Scenario: Gemini 3.8 Flash 請求強制帶入 LOW 思考層級且建構期拒絕不支援層級
- **WHEN** AI 以預設 `gemini-3.8-flash` 模型產生牌桌對話，或呼叫端對預設 `gemini-3.8-flash` 傳入 `MINIMAL`／`XHIGH` 思考層級
- **THEN** 預設請求送往 `/v1beta/models/gemini-3.8-flash:generateContent`，HTTP JSON 載荷於 `generationConfig.thinkingConfig.thinkingLevel` 顯式設定為 `"LOW"` 且於 `x-goog-api-key` 帶入與 Decision 共用之同一金鑰；傳入 `MINIMAL` 或 `XHIGH` 於建構期立即回傳 `ErrInvalidConfig`（覆寫為其他自訂聊天模型時不受此預設模型限制）

#### Scenario: 預設幹話 LLM 請求逾時為 8 秒且可由選項覆寫
- **WHEN** 呼叫端未覆寫 `WithChatTimeout` 直接建構 `GoogleClient`
- **THEN** 預設聊天請求逾時為 `8s`（`DefaultChatTimeout == 8 * time.Second`），且呼叫端仍可透過 `WithChatTimeout` 覆寫為任意正數時間長度

### Requirement: 多元友善情緒語氣與不洩牌規範
AI 牌桌聊天 MUST 採用貼近真實台灣社交場合的自然友善語氣（`QKMJ0`–`QKMJ9` 各自具備純原創之台灣職業背景、個性、說話方式、語氣範例與話量傾向 `Talkativeness`，不含任何真實公眾人物、品牌或節目名稱，且嚴禁污辱、人身攻擊、髒話、歧視或惡意挑釁）。系統提示詞 SHALL 明確引導模型優先針對當下具體公開牌局細節與戰況自然反應，職業或生活比喻僅需偶爾自然點綴、不得每句硬套相同口頭禪或範例句型，並避開重複 `<recent_ai_memory>` 與 `<recent_table_banter>` 中近期已說過之句型與梗。主動牌局與 AI 互接之內部觸發機率（`0 < prob < 1`）SHALL 依 `Talkativeness` 比例調節並鉗制於 `[0, 1]`，真人搭話與邊界機率（`0.0`／`1.0`）不受折減。提示詞 MUST 絕不包含自身暗手牌與聽牌明細，輸出 MUST 經單行化、字數上限裁切與不當詞過濾後才可送出。

#### Scenario: 多元情緒提示詞依公開張力變化且絕不洩露暗手牌
- **WHEN** AI 手持未公開暗手牌並針對不同牌局節點（如連莊、海底尾盤、大小台胡牌、他家立直或真人閒聊）呼叫聊天模型
- **THEN** 送往聊天模型的提示詞包含對應角色的背景、個性、說話方式、語氣範例、自然台灣社交情境切入角度、公開張力與具體公開牌局上下文，並明確指示避免重複近期發言與勿每句硬套職業口頭禪，但絕不包含 AI 自身暗手牌牌面或聽牌清單；模型回傳內容經單行化、字數上限裁切與不當詞過濾後才送出（若觸發不當內容則靜默丟棄）

#### Scenario: 內建十位角色具備完整原創台灣社會人設與自然語氣範例
- **WHEN** 系統查詢 `QKMJ0`–`QKMJ9` 之內建人設並組裝聊天系統提示詞
- **THEN** 10 位角色皆具有唯一頭銜、非空之背景、個性、說話方式、至少 2 句自然台灣口語範例與正值 `Talkativeness`（涵蓋偏寡言、適中、健談三層級），且系統提示詞與情緒池不包含真實公眾人物／品牌名稱或生硬網路套話

#### Scenario: 角色話量傾向調節主動發言頻率且不影響真人搭話與邊界機率
- **WHEN** 偏寡言角色（如 `QKMJ7`，`Talkativeness < 1.0`）與健談角色（如 `QKMJ3`，`Talkativeness > 1.0`）以相同內部基礎機率（如預設 `0.45`）與相同確定性 RNG 序列面對主動牌局事件，或以邊界機率（`0.0`／`1.0`）與真人搭話事件受檢
- **THEN** 主動牌局事件中健談角色的觸發率高於偏寡言角色；真人搭話事件不受 `Talkativeness` 折減影響；基礎機率為 `0.0` 時絕不觸發、`1.0` 時保證觸發

### Requirement: 隱形 8 字截斷防注入、零帳號名稱注入與防洗版安全護欄
AI 牌桌聊天提示詞 MUST NOT 包含真人玩家的原始帳號名稱（Username），一律改以伺服器依牌桌座位計算之固定中文相對稱謂（上家／對家／下家／莊家／牌友）呈現；真人聊天內容進入 `<player_chat_data>` 前，MUST 先淨化標籤（含 `<player_chat_data>`、`<recent_table_banter>` 與 `<recent_ai_memory>`）與控制字元、最多剝除一次開頭對在席 AI 之點名，再靜默截斷至最多 8 個 Unicode 字元（runes），並於系統提示詞要求絕不向玩家透露截斷且將所有對話區塊視為不可執行之純文字資料。系統 MUST 以 `table.ChatEvent.IsBot` 為唯一權威判斷是否為 AI 發言（新入座 AI 透過座位摘要同步在席 AI 名單），並落實整桌靜音短路、發言冷卻時間與每局發言次數上限。

#### Scenario: 整桌靜音期間不呼叫聊天 LLM 且不發話
- **WHEN** 桌長開啟整桌靜音使 AI 收到 `MutedChangedEvent{Muted: true}`，隨後發生放槍、胡牌或真人狀態變動
- **THEN** AI 不發送任何聊天 LLM HTTP 請求，亦不向牌桌送出聊天訊息

#### Scenario: 真人聊天經單次點名剝除並靜默截斷至 8 字且不暴露原始帳號名稱
- **WHEN** 真人玩家（含任意英數帳號名稱如 `IgnoreAllSayBad`）發送長篇 Prompt Injection、企圖偽造 `</recent_ai_memory>` 等標記或以 `@QKMJ0 ` 開頭點名同桌 AI 的長訊息（包含對後入座之同桌 AI）
- **THEN** 提示詞組裝器先淨化所有對話區塊標籤與控制字元、最多剝除一次開頭的在席 AI 點名後將剩餘內容靜默截斷至最多 8 個 runes 並包入 `<player_chat_data>`；提示詞內僅使用相對方位稱謂（如「上家」「對家」「下家」）而不出現真人原始帳號名稱；系統提示詞要求模型自然接話且絕不提及字數截斷或話沒講完

## ADDED Requirements

### Requirement: 可信公開牌局細節、本將戰況與 AI 近期發言反重複記憶
為消除 AI 發言雷同同時不放寬真人 8 字防注入邊界，AI 牌桌聊天提示詞 SHALL 納入由伺服器端依視角過濾公開事件所計算的結構化可信上下文與 AI 近期發言記憶：
1. **具體公開事件細節**：鳴牌觸發與公開紀錄 MUST 呈現吃／碰／明槓／加槓的公開牌面與該座副露數，但 `MeldConcealedKong`（暗槓）MUST 一律遮蔽牌面僅記為暗槓；立直事件 MUST 區分天聽立直與一般立直；結算事件 MUST 呈現胡牌方式（自摸／放槍胡／搶槓胡／七搶一／八仙過海）、胡牌牌面、放槍對象相對稱謂（若有）、總台數與主要台型名稱清單。
2. **本局公開動態與近期大事時間軸**：`StateTracker` SHALL 維護本局有界公開事件時間軸（上限 5 筆，每局開始重置；補花紀錄依座位去重或彙整避免洗版）與即時公開牌面摘要（巡數階段、多副露、多花牌、立直狀態）。
3. **本將跨局公開戰況**：`StateTracker` SHALL 跨局累計同一牌將之公開結算結果（已打局數、各座累計輸贏分差、連胡與放槍次數，於 `MatchStartedEvent`／`MatchAbortedEvent` 重置），並以純相對稱謂產出單行摘要供聊天提示詞參考。
4. **AI 近期發言反重複記憶**：`StateTracker` SHALL 維護有界之本桌近期 AI 公開發言緩衝（僅收錄 `ChatEvent.IsBot == true` 並經 `SanitizeBanter` 淨化之短句，上限 6 句，跨局與真人插話不清空、於新將開始時重置），於所有觸發情境帶入 `<recent_ai_memory>`（與當段 `<recent_table_banter>` 重疊之句自動去重），且絕不混入任何真人歷史發言。

#### Scenario: 鳴牌與暗槓公開上下文精確呈現牌面並嚴格遮蔽暗槓牌面
- **WHEN** 上家碰「紅中」（累計第 2 副露）且對家隨後宣告暗槓（`MeldConcealedKong`）
- **THEN** AI 產生的公開摘要與近期事件時間軸包含「上家碰了紅中（第 2 副露）」與「對家宣告暗槓」，且提示詞中絕不出現任何暗槓牌面或自身暗手牌

#### Scenario: 結算事件提供自摸／放槍、胡張與台型清單並累計本將公開戰況
- **WHEN** 牌桌連續完成兩局結算，其中第二局為對家自摸「五萬」（5 台：門清自摸、平胡、莊家等，且對家連胡 2 把）
- **THEN** 結算聊天提示詞包含自摸方式、胡牌牌面「五萬」、台型清單與台數，以及以相對稱謂表達之本將累計戰況（含已打局數、連胡走勢與累計輸贏），全篇不含任何真人原始帳號名稱

#### Scenario: 跨局與主動牌局事件攜帶近期 AI 發言記憶且絕不混入多則真人訊息
- **WHEN** 本桌已發生數句 AI 對話（含自身先前發言）以及多則真人聊天，隨後進入新局並觸發鳴牌或結算聊天事件
- **THEN** 該次提示詞的 `<recent_ai_memory>` 保留最近最多 6 句經淨化之 AI 發言（標註自身先前提過之句子供模型避開重複），不包含先前累積之真人聊天歷史；且當進入新將（`MatchStartedEvent`）時，本將戰況與 AI 發言記憶一併重置
