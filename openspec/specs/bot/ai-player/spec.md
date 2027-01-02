# bot/ai-player Specification

## Purpose

定義 `internal/bot` 的 AI 玩家執行期與外部 Google AI 雙引擎能力：涵蓋未配置 `GEMINI_API_KEY` 時全面停用 AI 與 `/ai` 提示、內建 `QKMJ0`–`QKMJ9` 帳號池生命週期、公平性與隱藏資訊隔離、以單一 `GEMINI_API_KEY` 同步驅動 `gemini-decision-1`（決策＋16 張本機特徵提示與對局期容錯備援）及 `gemini-4-hydrogen`（非同步多元友善情緒牌桌幹話、靜默 8 字防注入與防洗版／不洩牌安全護欄）。

## Requirements

### Requirement: 未配置 GEMINI_API_KEY 時全面停用 AI 功能
當系統未設定或提供空白的 `GEMINI_API_KEY` 時，系統 SHALL 完全停用所有 AI 機器人與 AI 功能，不建立任何 AI 帳號池亦不向牌桌注入 `BotFactory`。當使用者透過 `/ai` 或程式介面嘗試建構 Google AI 客戶端或召喚 AI 時，系統 MUST 拒絕操作、回傳明確型別錯誤，並提供正體中文提示訊息「目前未配置 AI 功能」。

#### Scenario: 未設定金鑰啟動伺服器後嘗試召喚 AI
- **WHEN** 節點於未設定 `GEMINI_API_KEY` 的環境下啟動，桌長嘗試於牌桌召喚 AI 機器人
- **THEN** 系統維持純真人模式運作、無任何可用 AI 機器人，召喚操作回傳未配置錯誤且向使用者顯示「目前未配置 AI 功能」

#### Scenario: 以空白金鑰建構 Google AI 客戶端失敗
- **WHEN** 呼叫端傳入空字串或僅含空白字元的 API Key 建構 Google AI 客戶端
- **THEN** 建構函式於建構期立即回傳未配置型別錯誤，不建立任何背景資源或發送外部請求

### Requirement: AI 帳號池配置、唯一性與優雅釋放
當 `GEMINI_API_KEY` 已正確配置時，AI 帳號池 SHALL 管理內建 `QKMJ0`–`QKMJ9` 機器人帳號並實作 `table.BotFactory` 介面；每次取得 AI 時 MUST 先過濾出所有未佔用且未位於排除清單的空閒帳號，再自該空閒候選集合中均勻隨機挑選 1 名配發（不依帳號順序配發），確保同一帳號不會重複入座。帳號池 SHALL 預設使用加密隨機初始化之亂數來源並提供可注入之 `rand.Source` 建構選項（傳入 `nil` MUST 回傳設定無效錯誤）。當 AI 被移出座位或牌桌解散時，系統 MUST 乾淨終止其所有 goroutine 並將帳號歸還池中重新納入後續隨機候選，且無任何 goroutine 洩漏。

#### Scenario: 依序取得不重複 AI 並於離桌後歸還重用
- **WHEN** 牌桌先後取得 3 名 AI 機器人，隨後移出其中 1 名並再次向帳號池申請 1 名 AI
- **THEN** 初次取得之 3 名 AI 帳號互不重複；被移出之 AI 乾淨停止並歸還池中後立即重新納入空閒候選並可再次被合法配置，且全過程於 `-race` 與 goroutine 洩漏檢查下零錯誤

#### Scenario: 帳號池耗盡時明確回報錯誤
- **WHEN** 池中所有可用 `QKMJ0`–`QKMJ9` 帳號皆已佔用或位於排除清單，呼叫端再次請求取得 AI
- **THEN** 帳號池立即回傳無可用 AI 錯誤且不影響已入座之其他 AI 運作

#### Scenario: 隨機挑選空閒 AI 入座且不依帳號順序配發
- **WHEN** 帳號池載入 `QKMJ0`–`QKMJ9` 共 10 名空閒 AI，桌長連續召喚 AI 入座（分別以注入之確定性亂數來源及預設加密隨機來源測試）
- **THEN** 帳號池自當前所有未佔用且未排除的空閒候選中均勻隨機抽選 1 名 AI（不固定依序配發 `QKMJ0`、`QKMJ1`、`QKMJ2`），同桌與跨桌皆不重複配發同一帳號，且所有空閒帳號皆有機會被選中

#### Scenario: 注入 nil 亂數來源於建構期回報錯誤
- **WHEN** 呼叫端透過 `WithPoolRNG(nil)` 建構 AI 帳號池
- **THEN** 建構函式立即回傳設定無效錯誤，不建立無效帳號池實例

### Requirement: 公平性與統一 Player 介面邊界
AI 機器人 SHALL 僅透過公開的 `table.Player` 事件串流、`table.ActionSubmitter` 與選配之 `table.ChatSubmitter` 與牌桌互動。AI 的所有出牌決策與牌桌聊天上下文 MUST 僅根據投遞至自身座位的視角過濾事件建立，MUST NOT 存取牌桌未匯出狀態、剩餘牌牆順序、他家未公開手牌、他家暗槓牌面或他家宣告選項。

#### Scenario: AI 僅憑自身視角事件完成完整牌局
- **WHEN** 1 名真人（或 4 名 AI）於真實 `table.Table` 進行多局 16 張台灣麻將對局
- **THEN** AI 僅消費自身 `Player.Events()` 並經由 `SubmitAction` 送出強型別合法動作，順利完成摸牌、吃碰槓、立直、胡牌與局間準備，從未讀取任何他家隱藏資訊

### Requirement: 單一金鑰驅動 Google Decisions API 決策與零 API 快速路徑
在已配置 `GEMINI_API_KEY` 時，AI 機器人 SHALL 使用單一 `x-goog-api-key` 呼叫 Google Decisions API（預設 `gemini-decision-2`，仍可由設定覆寫）自目前合法動作的封閉選項集合中選出決策，確保輸出 100% 為規則引擎接受之合法動作；送出之非空 `input` MUST 以換行符（`\n`）結尾以避免與 `instructions` 黏連。對於無策略分歧的強制動作（摸牌、局末準備、立直鎖定單一棄牌、強制可胡時機），AI SHALL 走零外部呼叫之快速路徑以節省延遲與額度。

#### Scenario: 非顯然決策透過 Decisions API 封閉選項選出合法棄牌
- **WHEN** AI 輪到出牌且手牌有多張不同合法棄牌候選，且外部 Google Decisions API 回傳其中一個合法選項鍵
- **THEN** 預設請求送往 `/v1beta/decisions` 並帶入 `model: "gemini-decision-2"` 與以 `\n` 結尾的 `input`，AI 將回傳選項鍵精確映射為對應 `rules.PlayerAction` 並提交至牌桌，不會產生非法牌面或幻覺動作

#### Scenario: 強制摸牌與局末準備不觸發外部 API 呼叫
- **WHEN** AI 收到 `DrawPromptEvent` 或 `WaitReadyEvent`
- **THEN** AI 立即經由快速路徑提交 `ActionDraw` 或 `ActionReady`，期間零次外部 HTTP 請求

#### Scenario: 可透過設定覆寫預設決策模型
- **WHEN** 運維或呼叫端透過 `QKMJ_GEMINI_DECISION_MODEL`、`--gemini-decision-model` 或 `WithDecisionModel` 指定其他模型（如 `gemini-decision-1`）
- **THEN** 請求改以指定模型送往 `/v1beta/decisions`；未設定時一律使用 `gemini-decision-2`

### Requirement: 16 張本機特徵提示與對局期即時備援
決策層 SHALL 以純 Go 計算台灣 16 張麻將之向聽數、有效進張、棄牌危險度與台數／大牌潛力，並於 `IncludeHints` 啟用時附於 Decision API 選項提示（鳴牌「過」選項嚴禁對已副露手牌輸出誤導性「保持門清」字樣）。送往 Decision API 的 `Instructions` MUST 體現均衡積極高台優先序（含早中巡大牌 +1 向聽容忍、門清與大牌鳴牌取捨、天聽／報聽權衡與他家立直攻守），並依實際是否含提示切換版本。外部呼叫失敗、逾時或低信心時 MUST 即時退回具同等高台風格之本機啟發式策略。

#### Scenario: 預設啟用 IncludeHints 並在停用時省略提示
- **WHEN** 決策引擎分別以預設設定（`IncludeHints: true`）與關閉設定（`IncludeHints: false`）組裝外部 Decision API 請求
- **THEN** 預設請求之各候選選項描述包含本機計算之向聽／進張／台數潛力／安全提示；關閉時僅傳遞純牌面與局況描述

#### Scenario: 外部 Decision API 遇 429 或逾時自動降級不中斷對局
- **WHEN** 對局進行中外部 Google Decisions API 回傳 HTTP `429`、逾時或無法解析之錯誤回應
- **THEN** AI 立即改採本機 16 張高台啟發式策略選出合法動作，牌局順暢推進且棋風一致

#### Scenario: 依是否附帶本機提示切換含明確優先順序之決策指示
- **WHEN** `GoogleClient` 分別送出含提示與無提示的 Decision API 請求
- **THEN** 兩版英文指示皆涵蓋均衡積極高台路線、門清／鳴牌紀律、天聽／報聽權衡與 `有他家已宣告立直` 攻守原則，且有提示版明確引用中括號本機提示字面並與引擎輸出保持契約一致

#### Scenario: 鳴牌過選項以中性現狀向聽提示且不含保持門清誤導文字
- **WHEN** 系統以 `includeHints: true` 建立鳴牌決策請求（無論是否已有副露，亦不論 `ClaimPass` 是否顯式傳入）
- **THEN** `claim_pass` 候選選項以 `現狀向聽<N>` 為核心並可附帶實際大牌潛力提示，絕不出現誤導性「保持門清」字樣

### Requirement: 單一金鑰非同步牌桌幹話聊天
AI 機器人 SHALL 共用同一把 `GEMINI_API_KEY` 呼叫 Google `generateContent`（預設模型 `gemini-3.8-flash`，顯式設定 `thinkingConfig.thinkingLevel = "LOW"`、足夠 `maxOutputTokens` 與預設 `8s` 請求逾時），在獨立非同步背景流程中針對高情緒牌局事件與真人聊天生成正體中文台灣麻將短句對話。聊天生成與出牌決策平行執行，僅允許在出牌前進行受上限約束之短暫等待（預設 `4s`），遇逾時、`429` 或錯誤時 MUST 立即放行決策並靜默略過而不卡住牌桌；建構期對預設 `gemini-3.8-flash` 模型 MUST 拒絕 `MINIMAL` 與 `XHIGH` 思考層級。

#### Scenario: 聊天 API 延遲或失敗完全不阻塞出牌決策
- **WHEN** 牌桌事件觸發聊天生成，同時聊天端點故意延遲超過等待上限（如超過 `4s`）或回傳 HTTP `429`
- **THEN** AI 於等待上限屆滿或錯誤發生後立即照常提交出牌、吃碰槓或局末準備動作，不阻塞或卡死牌桌，且失敗之聊天請求靜默略過並記錄結構化除錯／警告日誌

#### Scenario: Gemini 3.8 Flash 請求強制帶入 LOW 思考層級且建構期拒絕不支援層級
- **WHEN** AI 以預設 `gemini-3.8-flash` 模型產生牌桌對話，或呼叫端對預設 `gemini-3.8-flash` 傳入 `MINIMAL`／`XHIGH` 思考層級
- **THEN** 預設請求送往 `/v1beta/models/gemini-3.8-flash:generateContent`，HTTP JSON 載荷於 `generationConfig.thinkingConfig.thinkingLevel` 顯式設定為 `"LOW"` 且於 `x-goog-api-key` 帶入與 Decision 共用之同一金鑰；傳入 `MINIMAL` 或 `XHIGH` 於建構期立即回傳 `ErrInvalidConfig`（覆寫為其他自訂聊天模型時不受此預設模型限制）

#### Scenario: 預設幹話 LLM 請求逾時為 8 秒且可由選項覆寫
- **WHEN** 呼叫端未覆寫 `WithChatTimeout` 直接建構 `GoogleClient`
- **THEN** 預設聊天請求逾時為 `8s`（`DefaultChatTimeout == 8 * time.Second`），且呼叫端仍可透過 `WithChatTimeout` 覆寫為任意正數時間長度

### Requirement: 多元友善情緒語氣與不洩牌規範
AI 牌桌聊天 MUST 採用自然友善的台灣口語與道地台灣 16 張麻將用語（`QKMJ0`–`QKMJ9` 維持 10 位純原創台灣人設、精煉背景／個性／口吻、至少 1 句精華範例與 `Talkativeness` 三層級，嚴禁污辱、髒話、歧視或惡意挑釁）。系統提示詞 SHALL 維持精簡以降低 input token（所有內建角色之 `SystemInstruction` MUST `<= 380` 字元），涵蓋台灣麻將用語、不洩牌、單行 10–30 字、防注入、反重複與靜默截斷等核心規則，並搭配 `SanitizeBanter` 過濾不當詞與非台灣麻將術語。主動事件內部機率依 `Talkativeness` 調節且不影響真人搭話與邊界機率。

#### Scenario: 多元情緒提示詞依公開張力變化且絕不洩露暗手牌
- **WHEN** AI 手持未公開暗手牌並針對不同牌局節點（如連莊、海底尾聲、大小台胡牌／自摸、他家聽牌或真人閒聊）呼叫聊天模型
- **THEN** 送往聊天模型的精簡提示詞包含對應角色人設、精華範例、情緒切入角度、公開張力與公開牌局上下文，並明確指示避免重複近期發言與嚴禁洩牌，絕不包含 AI 自身暗手牌牌面或聽牌清單；模型回傳內容經單行化、字數上限裁切、不當詞與非台灣麻將術語過濾後才送出（若觸發過濾則靜默丟棄）

#### Scenario: 內建十位角色具備完整原創台灣社會人設與自然語氣範例
- **WHEN** 系統查詢 `QKMJ0`–`QKMJ9` 之內建人設並組裝聊天系統提示詞
- **THEN** 10 位角色皆具有唯一頭銜、非空精煉之背景、個性、說話方式、至少 1 句自然台灣口語與台灣麻將精華範例，及正值 `Talkativeness`（涵蓋偏寡言、適中、健談三層級）；所有內建角色組裝之系統提示詞長度皆 `<= 380` 個 Unicode 字元，且不包含真實公眾人物／品牌名稱、生硬網路套話或非台灣麻將術語

#### Scenario: 系統提示詞、事件摘要與輸出過濾嚴格執行台灣麻將談話用語
- **WHEN** 牌桌發生吃／碰／明槓／暗槓／加槓、聽牌、自摸／搶槓／胡牌／放槍或臭莊，或外部聊天模型回傳夾帶非台灣麻將專用術語（如「立直」「鳴牌」「副露」「放銃」「出銃」「榮和」「點炮」「放炮」「牌山」「牌河」「巡目」「振聽」「役滿」「滿貫」「跳滿」「倍滿」「寶牌」「點棒」「食糊」「食胡」「截胡」「流局滿貫」「糊牌」）之文字
- **THEN** 精簡系統提示詞明確要求使用台灣麻將慣用談話用語並禁止日／陸／港麻術語；事件摘要僅採用道地台灣說法（不出現「立直」「鳴牌」）；若模型輸出仍含上述非台灣麻將專用術語則由 `SanitizeBanter` 輸出過濾器靜默丟棄，同時正常台灣口語不受誤殺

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

### Requirement: 可信公開牌局細節、本將戰況與 AI 近期發言反重複記憶
AI 牌桌聊天提示詞 SHALL 納入伺服器端依視角過濾公開事件計算之精簡結構化上下文與 AI 反重複記憶，在控制 input token 同時維持對局連貫性：
1. **具體公開事件細節**：吃／碰／明槓／加槓呈現公開牌面與組數，暗槓一律遮蔽牌面；聽牌區分天聽與一般聽牌；結算呈現胡牌方式、胡牌牌面、相對稱謂、台數與主要台型（全台灣麻將用語）。
2. **本局公開動態與精簡時間軸**：`StateTracker` SHALL 維護本局有界公開事件時間軸（上限 `3` 筆，每局重置；補花依座位彙整）與即時公開摘要。
3. **本將跨局公開戰況**：跨局累計公開結算結果並以純相對稱謂產出單行摘要（新將／中止時重置）。
4. **AI 近期發言反重複記憶**：維護有界 AI 專屬公開發言緩衝（僅收錄 `IsBot == true`，上限 `4` 句，跨局保留、新將重置），帶入 `<recent_ai_memory>` 並自動去重，絕不混入真人歷史。

#### Scenario: 鳴牌與暗槓公開上下文精確呈現牌面並嚴格遮蔽暗槓牌面
- **WHEN** 上家碰「紅中」（累計第 2 組吃碰槓）且對家隨後宣告暗槓（`MeldConcealedKong`）
- **THEN** AI 產生的公開摘要與近期事件時間軸包含「上家碰了紅中（第 2 組吃碰槓）」與「對家宣告暗槓」，且提示詞中絕不出現任何暗槓牌面、自身暗手牌或非台灣麻將術語

#### Scenario: 結算事件提供自摸／放槍、胡張與台型清單並累計本將公開戰況
- **WHEN** 牌桌連續完成兩局結算，其中第二局為對家自摸「五萬」（5 台：門清自摸、平胡、莊家等，且對家連胡 2 把）
- **THEN** 結算聊天提示詞包含自摸方式、胡牌牌面「五萬」、台型清單與台數，以及以相對稱謂表達之本將累計戰況（含已打局數、連胡走勢與累計輸贏），全篇不含任何真人原始帳號名稱

#### Scenario: 跨局與主動牌局事件攜帶近期 AI 發言記憶且絕不混入多則真人訊息
- **WHEN** 本桌已發生超過 4 句 AI 對話（含自身先前發言）以及多則真人聊天，隨後進入新局並觸發鳴牌或結算聊天事件
- **THEN** 該次提示詞的 `<recent_ai_memory>` 保留最近最多 4 句經淨化之 AI 發言（標註自身先前提過之句子供模型避開重複），不包含先前累積之真人聊天歷史；且當進入新將（`MatchStartedEvent`）時，本將戰況與 AI 發言記憶一併重置

### Requirement: 受控雙人 AI 互接小劇場與單段微視窗連貫性
牌桌 AI 聊天 SHALL 支援口徑 A 之受控雙人對話小劇場（`AI-A => AI-B => AI-A`，同一串連續 AI 發言硬上限最多 `3` 句），並 MUST 以全域有序事件流達成確定性單一接話者協調：真人搭話時僅由被點名 AI（或無點名時確定性指派之單一 AI）作為 `AI-A` 首發；`AI-A` 發出第 `1` 句後僅順時針下一位在席 AI（`AI-B`）有資格於自然停頓後接第 `2` 句；`AI-B` 發出第 `2` 句後僅原發話者 `AI-A` 有資格收尾第 `3` 句（收尾放行 `AI-A` 自身剛發言之冷卻阻擋，但仍受整桌靜音、每局上限與硬上限約束）；達 `3` 句硬上限後所有 AI MUST 立即靜止直至下一則真人聊天或新局開始。每次互接呼叫 MUST 維持獨立無狀態請求並僅攜帶當段小劇場前 1–2 句之微視窗（且單次提示詞永遠最多只包含最新 1 則經 8 字截斷之真人訊息），兼顧上下文連貫與杜絕多輪分段拼接注入。

#### Scenario: 雙人小劇場依序完成 AI-A => AI-B => AI-A 並於第 3 句硬停
- **WHEN** 同桌有 3 名在席 AI（`QKMJ0`、`QKMJ1`、`QKMJ2`），`QKMJ0` 觸發第 1 句發言且後續接話條件皆通過
- **THEN** 僅 `QKMJ1` 接第 2 句（`QKMJ2` 不搶話），隨後僅 `QKMJ0` 攜帶前兩句微視窗完成第 3 句連貫收尾；第 3 句送出後整桌連續 AI 計數達硬上限 `3`，即使冷卻為 `0` 且機率為 `1.0` 所有 AI 亦不再發送第 4 句

#### Scenario: 真人連續發送多則 8 字訊息時微視窗絕不拼接多則真人輸入
- **WHEN** 真人連續發送多則 8 字訊息試圖跨輪拼接指令，隨後由單一首發 AI 與其搭檔互動
- **THEN** 每次送往聊天模型之提示詞最多僅包含最新 1 則經 8 字靜默截斷之真人訊息，不會累積先前真人歷史訊息；且每名 AI 僅使用自身獨立之系統提示詞人設

### Requirement: 節點啟動組態與純 Go 分層邊界
`cmd/qkmj` SHALL 支援透過環境變數與命令列旗標讀取 `GEMINI_API_KEY`、選配之決策模型、聊天模型、API Base URL 與 LLM 逾時（`QKMJ_GEMINI_CHAT_TIMEOUT`／`--gemini-chat-timeout` 預設 `8s`；`QKMJ_GEMINI_DECISION_TIMEOUT`／`--gemini-decision-timeout` 預設 `2s`），並於啟動期拒絕非正數或格式錯誤的逾時設定；金鑰值 MUST NOT 輸出至日誌或健康檢查端點。`internal/bot` MUST 僅匯入 Go 標準函式庫、`internal/rules` 與 `internal/table`，MUST NOT 匯入 `internal/store` 或任何第三方框架，且 MUST NOT 使用 `init()` 或可變全域狀態。

#### Scenario: 啟動組態正確分辨已配置與未配置金鑰且不洩露機密
- **WHEN** `cmd/qkmj` 分別於「未設 `GEMINI_API_KEY`」與「已設 `GEMINI_API_KEY`」兩種環境下啟動
- **THEN** 未設金鑰時日誌清楚回報 AI 停用且正常提供服務；已設金鑰時日誌顯示已啟用之模型名稱與生效逾時設定但絕不印出金鑰明文

#### Scenario: 透過環境變數與命令列旗標設定 AI 逾時並拒絕無效值
- **WHEN** 運維透過 `QKMJ_GEMINI_CHAT_TIMEOUT`／`--gemini-chat-timeout` 與 `QKMJ_GEMINI_DECISION_TIMEOUT`／`--gemini-decision-timeout` 覆寫合法正數時間長度，或傳入無效／非正數值（如 `0s`、`-1s`、`abc`）
- **THEN** 合法正數值依「命令列旗標優先於環境變數、環境變數優先於預設值」規則生效並透傳至 `GoogleClient`；無效或非正數值於 `parseConfig` 階段立即回傳錯誤中止啟動

### Requirement: 全節點同時可召喚 AI 玩家上限控制
系統 SHALL 支援以 `QKMJ_MAX_BOTS` 環境變數與 `--max-bots` 命令列旗標（旗標優先於環境變數，預設 `10`，允許整數 `0..10`）限制單一節點同時在席之 AI 玩家上限，於啟動期拒絕非整數、負數或大於 `10` 之無效值。當上限為 `1..10` 時，`bot.Pool` MUST 透過 `WithMaxActiveBots(limit)` 控管同時佔用上限（建構期拒絕 `<= 0` 或超出帳號池總數之值），同時維持從全部 `QKMJ0`–`QKMJ9` 角色中均勻隨機挑選；達上限時回傳 `ErrNoAvailableBot`，待 AI 離桌歸還後恢復名額。當上限為 `0` 時，`cmd/qkmj` MUST 停用 AI 召喚且不建立 AI 帳號池。

#### Scenario: 設定同時在席 AI 上限時仍從十位角色隨機抽選並於達上限時拒發
- **WHEN** `bot.Pool` 載入 `QKMJ0`–`QKMJ9` 共 10 名帳號並以 `WithMaxActiveBots(3)` 建構，牌桌連續申請 4 次 AI 後釋放其中 1 名再申請 1 次
- **THEN** 前 3 次均自全部 10 位角色中不重複隨機抽選成功，第 4 次立即回傳 `ErrNoAvailableBot`；釋放 1 名後再次申請可成功從剩餘 8 位空閒角色中隨機取得 1 名，且 `WithMaxActiveBots(0)`、負數或大於帳號總數於建構期即回傳 `ErrInvalidConfig`

#### Scenario: 透過 QKMJ_MAX_BOTS 與 --max-bots 控制節點 AI 上限並於 0 時停用 AI
- **WHEN** 運維分別以預設值、`QKMJ_MAX_BOTS=3`、`QKMJ_MAX_BOTS=3` 搭配 `--max-bots=2`、`QKMJ_MAX_BOTS=0`（含已設 `GEMINI_API_KEY` 或 `--local-tui`）以及無效值（`-1`、`11`、`abc`）解析組態與啟動節點
- **THEN** 預設上限為 `10`、`QKMJ_MAX_BOTS=3` 生效為 `3`、旗標 `--max-bots=2` 覆寫環境變數為 `2`；上限為 `0` 時節點不建立 AI 帳號池且 `/healthz` 回報 `"ai": "disabled"`（`/ai` 回報未配置 AI 功能）；無效值於 `parseConfig` 階段立即回傳錯誤中止啟動

### Requirement: 聊天模型明確設為空字串時關閉 AI 發言聊天功能
`cmd/qkmj` SHALL 透過 `LookupEnv` 語意區分 `QKMJ_GEMINI_CHAT_MODEL` 未設定與明確設為空字串：未設定時沿用預設 `gemini-3.8-flash` 開啟聊天；明確設為空字串／純空白（`QKMJ_GEMINI_CHAT_MODEL=""` 或 `--gemini-chat-model=""`，旗標優先於環境變數）時關閉 AI 牌桌發言聊天功能。`bot.WithChatModel` 接受空字串或純空白以停用聊天，此時 `GoogleClient.ChatEnabled()` MUST 回傳 `false`、`ChatModel()` 回傳 `""`、`GenerateBanter` 立即回傳 `"", nil`（零 HTTP 請求），且 `NewGooglePool` MUST 不掛載 `BanterGenerator`（不啟動 `banterLoop` goroutine），AI 仍正常透過決策模型進行對局。

#### Scenario: 未設定聊天模型維持預設開啟，明確設為空字串時停用聊天且旗標優先覆寫
- **WHEN** 分別測試四組設定：（1）未設 `QKMJ_GEMINI_CHAT_MODEL` 與旗標；（2）明確設 `QKMJ_GEMINI_CHAT_MODEL=""`（或 `"   "`）；（3）設 `QKMJ_GEMINI_CHAT_MODEL=""` 搭配 `--gemini-chat-model=gemini-2.5-flash`；（4）未設或設為預設值但傳入 `--gemini-chat-model=""`
- **THEN** （1）解析為 `gemini-3.8-flash` 開啟聊天；（2）與（4）解析為空字串關閉聊天；（3）由旗標覆寫為 `gemini-2.5-flash` 開啟聊天

#### Scenario: 聊天停用時 AI 正常決策打牌但零聊天 API 呼叫且不啟動 banterLoop
- **WHEN** 以 `WithChatModel("")` 建立 `GoogleClient` 並透過 `NewGooglePool` 取得 AI 參與牌局，期間發生胡牌與真人發言事件，亦直接呼叫 `GenerateBanter`
- **THEN** `GoogleClient.ChatEnabled()` 為 `false` 且 `ChatModel()` 為 `""`；AI 正常呼叫 Decisions API 出牌與完成動作，但完全不啟動 `banterLoop`、不向牌桌送出任何聊天訊息，且對 `generateContent` 端點發出零次 HTTP 請求（直接呼叫 `GenerateBanter` 亦立即回傳 `"", nil`）

### Requirement: 決策上下文包含完整公開捨牌與遮蔽暗槓之他家副露
`formatBoardContext` 組裝送往 Decisions API 的局況 `PromptText` 時，SHALL 依序納入本局完整公開捨牌河（不截斷為最後 8 張）以及各他家之公開副露（僅使用相對方位稱謂 `上家`／`對家`／`下家`，絕不包含玩家原始帳號名稱），且尾端以 `\n` 結尾。任何他家之暗槓（`MeldConcealedKong`）MUST 一律遮蔽牌面僅標示為「暗槓」，絕不外洩未公開牌面。

#### Scenario: 完整公開捨牌與他家副露呈現且嚴格遮蔽暗槓牌面
- **WHEN** 牌河已累積超過 8 張捨牌（例如 12 張），且下家有碰牌「一萬一萬一萬」、對家有 1 組暗槓（即使欄位內殘留牌面）
- **THEN** `PromptText` 依序保留全部 12 張捨牌、列出「下家：碰一萬一萬一萬」與「對家：暗槓」（絕不出現暗槓牌面），保留「警告：有他家已宣告立直」契約字樣，且字串以 `\n` 結尾

### Requirement: 本機精確聽牌台數與大牌潛力特徵
決策特徵層 SHALL 在聽牌（`ShantenAfter == 0`）時複用 `rules.Score` 精確計算可見剩餘聽張的預期台數與代表台型（含正花、莊家連莊、門清自摸、立直與首輪天聽），並在建構期（`ShantenAfter >= 1`）計算清一色、混一色、碰碰胡、三／四／五暗刻、小／大三元、小／大四喜、役牌刻子、一條龍、三色、平胡與斷么等大牌潛力。

#### Scenario: 聽牌候選顯示精確預估台數與代表台型
- **WHEN** 門清手牌切牌後進入聽牌且可胡混一色（含門清自摸與役牌）
- **THEN** 該候選的 `DiscardFeature.FormatHint()` 包含精確預估台數（如 `預估X-Y台`）與主要台型標籤（如 `混一色`），不需存取任何隱藏牌牆資訊

#### Scenario: 建構期候選識別清一色與碰碰胡等大牌潛力
- **WHEN** 尚在向聽 1–2 的手牌具備清一色、混一色或碰碰胡高台雛形
- **THEN** 保留大牌方向的棄牌選項提示包含對應大牌潛力與預估台數標籤，破壞大牌方向的選項則不標示該高台路線

### Requirement: 均衡積極高台棄牌與他家立直攻守權衡
`HeuristicPolicy` 與 Decision API 提示 SHALL 落實「均衡積極」策略：早中巡若某棄牌保留 4+ 台大牌路線（如清／混一色、碰碰胡、三暗刻、小大三元），允許容忍最多 +1 向聽差而不拆大牌；不對役牌對子／刻子盲目加棄牌分；場上有他家宣告立直時，己方已聽牌或具高台好形可選擇對攻，小牌遠向聽則優先打安全牌轉守。

#### Scenario: 早中巡為保留清一色大牌容忍多 1 向聽不拆主色
- **WHEN** 牌牆剩餘張數充足（早中巡），手牌可切掉單張他色雜牌維持向聽 2 的清一色路線，或切掉主色牌轉為向聽 1 的 0 台散牌
- **THEN** 本機啟發式策略選擇保留清一色路線而不為 0 台速和拆掉主色

#### Scenario: 遇他家立直時依自身牌值決定對攻或轉守
- **WHEN** 他家已宣告立直，情況 A 己方手牌為遠向聽低台散牌；情況 B 己方已聽牌且具高台大牌
- **THEN** 情況 A 優先棄出安全現物轉守；情況 B 優先維持聽牌高台張對攻不輕易棄和

### Requirement: 門清保護與高台鳴牌紀律
鳴牌評估（`evaluateClaimGain` 與 `BuildClaimRequest` 提示）SHALL 區分門清與副露成本：早中巡門清狀態下不得僅因降 1 向聽就為無台屁胡吃牌或無役碰牌；但若鳴牌可成就役牌刻子（中／發／白／圈風／門風）、推進高台大牌（混／清一色、碰碰胡、小大三元）或直接進入聽牌，SHALL 給予明確正評鼓勵鳴牌。

#### Scenario: 早中巡門清拒吃無台屁胡但果斷碰役牌或推進大牌
- **WHEN** 牌牆充足且自身仍為門清：情況 A 可吃一張普通數牌降向聽但無任何台型潛力；情況 B 可碰紅中／自風或吃進推進混一色／清一色／直接聽牌
- **THEN** 情況 A 本機啟發式選擇「過」以保護門清紅利；情況 B 選擇對應碰／吃推進高台或聽牌

### Requirement: 天聽必報與一般立直權衡
門清報聽選項（`riichi_*`）與 `HeuristicPolicy` SHALL 區分首輪天聽與一般立直：首輪未中斷且可宣告天聽（+8 台）時提示明確標註 `天聽+8台` 並強烈優先報聽；一般中盤門清聽牌時提示標註 `報聽+1台(鎖手牌)` 與精確台數，進張寬且無明顯高台升級空間時優先報聽，聽張過窄或尚有明顯大牌升級空間時保留不報聽彈性。

#### Scenario: 首輪天聽優先報聽且一般窄聽或高台改張空間可保留不報聽
- **WHEN** 情況 A 為首輪未中斷門清起手聽牌；情況 B 為中盤門清僅聽 1–2 張低台單騎且不報聽可保留改牌彈性
- **THEN** 情況 A 之 `riichi_*` 提示標註 `天聽+8台` 且啟發式果斷報聽；情況 B 啟發式選擇一般棄牌不鎖死手牌

### Requirement: 牌局進展驅動之 AI 心情波動追蹤
`StateTracker` SHALL 維護有界之純 Go 心情狀態（心情指數 `Score` 鉗制於 `[-100, +100]`、情緒區間 `MoodLevel`、最近波動幅度 `Delta`、走勢 `Trend` 與不洩牌原因 `Reason`），僅依自身視角事件即時更新：進牌使牌形推進或連順時升溫，連輪未推進時降溫（已進聽等待期採溫和微降）；自己吃／碰／明槓／加槓／暗槓與補花時推升心情；他家吃碰槓或宣告聽牌時施加壓力；局末胡牌／放槍／臭莊大幅調整，新局保留前局衰減餘溫，新將或中止時歸零。

#### Scenario: 進牌推進與連輪卡關驅動心情正負波動
- **WHEN** AI 於牌局中連續兩次摸牌皆實質縮短牌形距離（向聽下降），隨後又連續多輪摸牌皆無任何進展
- **THEN** 進牌推進階段 `MoodSnapshot.Score` 與 `Delta` 顯著為正、`Trend` 反映手感升溫；連輪卡關階段 `Delta` 轉負且 `Score` 逐步回落至低迷／緊繃區間，全程僅使用自身視角事件且不存取牌牆順序

#### Scenario: 自己吃碰槓與補花推升心情並記錄不洩牌原因
- **WHEN** AI 自己完成吃牌、碰牌（含役牌碰）、明槓／加槓／暗槓或補花
- **THEN** 心情指數即時正向波動並重置連輪卡關計數，`Reason` 採用自然台灣麻將用語描述節奏升溫；暗槓事件之 `Reason` 絕不包含暗槓牌面

#### Scenario: 跨局衰減保留餘溫並於新將重置歸零
- **WHEN** AI 在第 1 局胡大牌（或放槍）後進入第 2 局（`HandStartedEvent`），隨後再開啟新將（`MatchStartedEvent` 或 `MatchAbortedEvent`）
- **THEN** 第 2 局開局時 `Score` 保留前局同向但衰減後之溫和餘溫（絕對值上限 `25`）且重置本局卡關／連順計數；進入新將或中止牌局時心情狀態完全歸零

### Requirement: 自己吃碰槓與顯著進牌波動觸發牌桌對話
`BanterTriggerKind` SHALL 擴充 `BanterTriggerSelfMeld`（`self_meld`）與 `BanterTriggerDrawSwing`（`draw_swing`）：當 AI 自身完成吃／碰／槓時，`Bot` SHALL 建構 `self_meld` 對話工作（暗槓嚴格遮蔽牌面）；當 AI 自身摸牌引發顯著正向突破（如連續進牌推進或大幅升溫）或連續卡關里程碑（第 4 輪、第 7 輪）時，`Bot` SHALL 建構 `draw_swing` 對話工作。普通無顯著波動的摸牌 MUST NOT 觸發對話，且所有新觸發一律受既有冷卻時間、每局發言上限、機率與整桌靜音護欄約束。

#### Scenario: AI 自身吃碰槓觸發 self_meld 對話且暗槓嚴格遮蔽牌面
- **WHEN** AI 自己碰出「紅中」或宣告暗槓（`MeldConcealedKong`）且符合發言頻率護欄
- **THEN** `Bot` 產生 `BanterTriggerSelfMeld` 對話工作；碰「紅中」摘要呈現公開碰牌事實與組數，暗槓摘要僅記「自己宣告暗槓」且絕不外洩任何牌面

#### Scenario: 顯著進牌推進或連輪卡關觸發 draw_swing 且普通摸牌不洗版
- **WHEN** AI 先後經歷（1）單次無實質推進的普通摸牌、（2）連續進牌推進或重大突破摸牌、（3）連續第 4 輪卡關摸牌
- **THEN** （1）不產生對話工作；（2）與（3）分別產生正向與負向 `BanterTriggerDrawSwing` 對話工作，其 `EventSummary` 僅描述抽象手感起伏且絕不包含摸進牌面、精確向聽數或未公開聽牌事實；所有發言仍受冷卻與每局上限節流

### Requirement: 即時心情波動注入聊天提示詞與不洩牌護欄
`BanterContext` SHALL 攜帶值型別 `Mood MoodSnapshot`（型別層級排除暗手牌、聽牌清單與精確向聽數），所有對話觸發皆填入當下心情快照。`BuildBanterPrompts` 與心情感知語氣選擇器 SHALL 在 `Mood` 有效時將情緒區間、走勢與抽象原因呈現於使用者提示詞並挑選與心情一致的切入角度；系統提示詞 MUST 指示模型僅以心情調整口吻與態度，嚴禁透露手牌、聽張、向聽數、未公開聽牌狀態或朗讀系統心情數值，且所有心情描述與語氣池 MUST 僅使用台灣麻將慣用詞。

#### Scenario: 聊天提示詞融入當下心情波動且絕不外洩手牌或聽張
- **WHEN** AI 在進牌順手升溫、自己碰牌氣勢上來、或連輪卡關低迷等狀態下，因進牌波動、自己吃碰、他家報聽或真人搭話組裝聊天提示詞
- **THEN** 使用者提示詞包含精簡之內心情緒與手感描述（反映情緒區間、走勢與抽象原因，且不印出系統數值）並挑選與當下心情相符之切入角度；系統提示詞明文禁止洩露手牌、聽張、向聽數與朗讀心情數值；整個提示詞絕不出現自身暗手牌牌面、聽張或非台灣麻將術語

#### Scenario: 零值 MoodSnapshot 維持向後相容且不干擾既有提示格式
- **WHEN** 舊呼叫端或測試以未填入 `Mood`（零值 `MoodSnapshot`）的 `BanterContext` 呼叫 `BuildBanterPrompts`
- **THEN** 提示詞省略空的心情區塊並照常組裝其餘局況、記憶與防注入區塊，不發生錯誤或輸出殘缺標籤

### Requirement: 類人類分級思考冷卻與耗時折抵
AI 機器人提交合法動作前 SHALL 依動作類型套用分級思考冷卻（基準倍率 `DefaultThinkScale = 1.0`）：摸牌 `0.4s–0.8s`、打牌 `1.2s–2.6s`、吃碰槓／報聽／選吃 `0.8s–1.6s`、胡／自摸 `0.6s–1.0s`、局間準備 `1.2s`，並 MUST 扣除本次決策計算（含外部 Decision API 往返）已耗用時間，避免雙重延遲。建構選項 `WithThinkScale(scale)` SHALL 接受 `[0, 3.0]`（超出區間或 NaN/Inf 回傳 `ErrInvalidConfig`）；`0` 停用所有思考延遲與發言後停頓，且等待期間 MUST 回應 `ctx.Done()` 立即中止。

#### Scenario: 依動作類型套用縮放後之思考冷卻並折抵決策 API 耗時
- **WHEN** AI 以正值 `thinkScale` 執行打牌動作，且決策器已耗費部分時間回傳結果
- **THEN** 動作送出前總耗時至少達目標思考冷卻時間（扣除已耗決策時間後補足餘額，不重複疊加）；若決策本身耗時已大於目標冷卻，則不再額外等待

#### Scenario: WithThinkScale 設為 0 停用延遲且無效倍率於建構期遭拒
- **WHEN** 呼叫端以 `WithThinkScale(0)` 建構 AI，或傳入負數、大於 `3.0`、`NaN` 之倍率
- **THEN** `WithThinkScale(0)` 使 AI 零思考延遲立即提交動作；無效倍率於建構期回傳 `ErrInvalidConfig`

### Requirement: 說完話再出牌之有界同步對齊
當 AI 準備提交 `ActionDiscard`、`ActionClaim`（含選吃）、`ActionSelfDeclare` 或 `ActionReady`（不含 `ActionDraw`），且自身有排隊或執行中之牌桌聊天工作時，在 `thinkScale > 0` 且 `banterWaitTimeout > 0` 下，AI SHALL 等待自身該次聊天工作完成（預設上限 `DefaultBanterWaitTimeout = 4s`，可由 `WithBanterWaitTimeout` 覆寫，`0` 停用等待、負值回傳 `ErrInvalidConfig`）。若發言實際送出，MUST 額外等待 `DefaultPostBanterBeat`（`400ms * thinkScale`）再送出動作；等待發言耗時 MUST 計入本次思考冷卻不重複疊加。

#### Scenario: AI 說完話後經短暫停頓再送出棄牌
- **WHEN** AI 於自身回合觸發牌桌幹話，且聊天模型於等待上限內成功回覆並送出聊天訊息
- **THEN** `SendChat` 嚴格先於對應之 `SubmitAction` 完成，兩者間隔至少達縮放後之 `DefaultPostBanterBeat`，且等待聊天耗時已折抵入該回合思考冷卻

#### Scenario: 聊天逾時、失敗或 context 取消時不卡桌
- **WHEN** AI 觸發聊天但聊天端點延遲超過 `banterWaitTimeout`、回傳錯誤，或 AI 離桌使 `ctx` 取消
- **THEN** 逾時或錯誤時 AI 立即放行並提交合法動作（不加額外發言後停頓）；`ctx` 取消時立即結束等待並優雅停止，零 goroutine 洩漏與零資料競態

### Requirement: 禁止 AI 吃碰後打同張（防無效鳴牌與食替）
`internal/bot` SHALL 僅於 AI 決策層防堵吃／碰後打出同張牌，不修改 `internal/rules`：手牌已持有三張同牌（暗刻）時，AI MUST NOT 選擇 `ClaimPong`（想槓走 `ClaimKong`，不槓走 `ClaimPass`）；吃牌評估 MUST 排除丟回剛吃同張 `trigger` 計算向聽進展，無效同張食替不納入候選。`StateTracker` SHALL 於 `BoardView.JustClaimedTile` 記錄剛吃／碰之牌面（出牌、摸牌、開槓或新局即清除），且 `BuildDiscardRequest` 與 `HeuristicPolicy` 在尚有他牌可打時 MUST 排除丟回該同張。

#### Scenario: 手持暗刻遇到第 4 張時不拆暗刻硬碰再丟回
- **WHEN** AI 手牌已持有三張同牌（如三張紅中或三張五萬），他家打出第 4 張並提供 `ClaimPong`、`ClaimKong`、`ClaimPass`
- **THEN** `BuildClaimRequest` 不將 `claim_pong` 列為候選且 `HeuristicPolicy` 不會選擇 `ClaimPong`，避免碰後把第 4 張孤張立刻丟出

#### Scenario: 吃牌若須丟回同張才不退步則拒絕吃牌
- **WHEN** AI 手牌已含完整順子（如三四五萬），上家打出四萬提供 `ClaimChow`
- **THEN** `evaluateChowClaimGain` 以排除丟回四萬計算向聽後回傳 `0`，且 `BuildClaimRequest` 不納入仰賴丟回四萬之無效吃牌選項

#### Scenario: 剛吃碰後棄牌於尚有他牌時絕不丟回同張且極端單牌仍合法
- **WHEN** AI 完成自身吃牌或碰牌進入棄牌階段，`BoardView.JustClaimedTile` 為該吃／碰牌面；另測試手牌僅剩與 `JustClaimedTile` 相同牌面之極端情況
- **THEN** 尚有其他合法手牌時，`BuildDiscardRequest` 與 `HeuristicPolicy` 皆排除 `JustClaimedTile`；手牌僅剩同張時仍保留合法棄牌選項且出牌後清除 `JustClaimedTile`

### Requirement: 胡牌勝負關係人精準觸發與自摸防洗版協調
當牌局發生胡牌結算（`HandEndedEvent{Reason: HandEndWin}` 且 `Score != nil`）時，`internal/bot` SHALL 僅由勝負關係人建立結算評論工作：放槍／搶槓／七搶一（`!Score.WinKind.IsAllPay()`）時僅贏家與放槍／被搶者觸發，旁觀 AI MUST NOT 發話；自摸／八仙過海（`Score.WinKind.IsAllPay()`）時由贏家（若為 AI）與最多 1 名由 `StateTracker.IsDesignatedAllPayLoser(Score.Winner)` 確定性選出之付錢輸家 AI 發言。勝負關係人結算評論 SHALL 繞過一般中盤冷卻與每局上限，命中單項 `>= 2` 台番種、門清／門清自摸、戲劇胡牌情境、高連莊或大牌高台（`TotalFan >= 5`）時提高觸發率（至少 `0.90`），純 0–1 台普通屁胡維持一般自然機率，且一律 MUST 嚴格遵守整桌靜音與 `banterProbability == 0` 停用護欄。

#### Scenario: 放槍時僅贏家與放槍者 AI 評論且旁觀 AI 保持靜默
- **WHEN** 牌桌由玩家 A 胡玩家 B 放槍（`WinDiscard`），且同桌有旁觀 AI（玩家 C、玩家 D）
- **THEN** 贏家（若為 AI）建立 `BanterTriggerHandWon`、放槍者（若為 AI）建立 `BanterTriggerHandDealtIn` 評論工作；旁觀 AI C 與 D 不建立胡牌結算評論工作

#### Scenario: 自摸時贏家與確定性單一付錢輸家 AI 評論不洗版
- **WHEN** 牌桌發生自摸（`WinSelfDraw`）或八仙過海（`WinEightImmortals`），且場上有 3 名付錢的 AI 輸家
- **THEN** 僅由 `IsDesignatedAllPayLoser(winner)` 確定性選出之 1 名付錢輸家 AI 建立 `BanterTriggerHandLost`（`AllPayLoss: true`）評論工作，其餘 2 名付錢 AI 保持靜默

#### Scenario: 勝負關係人於高台／門清／戲劇結算繞過冷卻與上限，普通小胡維持自然機率
- **WHEN** 某 AI 在本局已達 `maxBanterPerHand` 且仍在 `banterCooldown` 內，隨後成為含單項 `>= 2` 台番種（如平胡／碰碰胡）、門清或槓上開花胡牌之贏家或放槍者；另測試純 0–1 台普通屁胡
- **THEN** 未靜音且 `banterProbability > 0` 時，兩者皆繞過中盤冷卻與每局上限，其中具特殊台／門清／戲劇張力者套用高觸發機率（`>= 0.90`）、純 0–1 台普通屁胡維持依角色話量調節之自然機率；整桌靜音或 `banterProbability == 0` 時仍嚴格阻擋不發話

### Requirement: 高台番種（>= 2 台）、門清與戲劇性胡牌亮點之勝負情緒評論
`internal/bot` SHALL 從 `ScoreResult` 依番種台數降序整理主要番種以保留最高台代表番種不遭截斷，將單項 `Fan.Points >= 2` 視為高台／代表牌型亮點，並納入且區分門清張力（`FanConcealed` 門清藏牌偷胡、`FanConcealedSelfDraw` 門清自摸不求人一摸三）與戲劇情境（海底摸月／河底撈魚最後一張、槓上開花、搶槓胡、天胡／地胡／人胡／天聽、七搶一／八仙過海、高連莊與總台數 `>= 5` 大牌／`>= 8` 超級大牌）。提示詞焦點欄、情緒角度、結算收尾指示與 `moodTracker.onHandEnded` SHALL 明確區分贏家、放槍者與被自摸付錢輸家三種立場，引導 AI 針對特殊台、牌型、門清或戲劇狀況做出具體情緒反應，且被自摸付錢輸家 MUST 呈現實質負向心情與對應輸家語氣，絕不誤稱「慶幸沒放槍」。

#### Scenario: 單項 >= 2 台代表番種、門清與海底／槓上開花明確呈現在提示詞並引導針對焦點反應
- **WHEN** 牌局以超過 5 項番種且含單項 `>= 2` 台番種（如清一色 8 台或平胡 2 台）、門清／門清自摸，搭配海底摸月（`FanLastTileSelfDraw`）或槓上開花（`FanKongFlowerWin`）胡牌結算
- **THEN** 結算摘要依台數降序保留最高台代表番種不遭截斷，提示詞清楚標註「最高台」、門清張力與對應戲劇亮點，並要求從贏家或輸家立場直接針對該特殊台／牌型／戲劇狀況做出情緒評論

#### Scenario: 被自摸付錢輸家的心情與語氣真實反映輸局而非慶幸沒放槍
- **WHEN** 他家自摸或八仙過海胡牌使 AI 付錢輸局
- **THEN** `moodTracker.onHandEnded` 對該 AI 施加實質負向心情波動（大牌扣幅更深），且該 AI 的情境摘要、情緒切入角度與心情原因均反映被自摸付錢之無奈／懊惱，絕不出現「慶幸沒放槍」字樣

### Requirement: 可注入之 AI 人設解析器與部分覆寫合併驗證
`internal/bot` SHALL 提供 `DefaultPersonas()`、`WithPersona(Persona)`、`WithPersonaResolver(PersonaResolver)` 及 `PersonaOverride` 合併驗證函式（如 `MergePersonaOverrides`），且 `Pool.AcquireBot` MUST 於每次建構 `Bot` 時透過注入之解析器取得最新 `Persona`（未設定時退回 `PersonaFor`）。覆寫鍵名 SHALL 大小寫不敏感對應內建 `QKMJ0`–`QKMJ9`，未指定之角色或未填欄位保留內建預設；未知帳號名、重複大小寫鍵名、`Talkativeness` 超出 `[0.1, 2.0]` 或 NaN／Inf MUST 回傳包裝 `ErrInvalidConfig` 之錯誤。

#### Scenario: 部分覆寫單一角色部分欄位並保留其餘內建預設
- **WHEN** 僅針對 `qkmj0` 覆寫 `Title` 與 `SpeechStyle`，未覆寫 `Background`、`Personality`、`Examples`、`Talkativeness` 及其他 9 位角色
- **THEN** 合併結果中 `QKMJ0` 套用新 `Title` 與 `SpeechStyle` 且保留其餘內建欄位，`QKMJ1`–`QKMJ9` 維持完整內建預設

#### Scenario: 拒絕未知角色名、大小寫重複鍵名與非法健談度
- **WHEN** 以 `QKMJ10`、同時含 `QKMJ0` 與 `qkmj0`，或 `Talkativeness = -0.5`／`2.5`／`NaN` 呼叫合併驗證
- **THEN** 一律回傳包裝 `ErrInvalidConfig` 的明確錯誤

#### Scenario: Pool.AcquireBot 每次入座動態解析最新人設
- **WHEN** `Pool` 注入 `WithPersonaResolver` 且執行期間解析器切換回傳新人設後呼叫 `AcquireBot`
- **THEN** 新建 `Bot` 使用最新解析之 `Persona`（含對應 `Talkativeness` 與提示詞內容）

### Requirement: 自訂人設消毒與系統提示詞安全上限（480 字元）
自訂 `Persona` 合併驗證 SHALL 清除控制字元、將換行摺疊為單行空白、拒絕空白 `Title` 或單欄超限，並確認以 `BuildBanterPrompts` 組合後之 `SystemInstruction` 不超過 `MaxCustomBanterSystemPromptRunes`（`480` 字元；內建 10 組人設仍維持 `MaxBanterSystemPromptRunes = 380` 字元上限）。4 條核心安全與台灣麻將用語規則 MUST 永遠由程式碼固定附加，外部人設資料不得覆寫或關閉。

#### Scenario: 自訂人設超過 480 字元上限遭拒絕且保留安全規則
- **WHEN** 站長提供超長 `Background` 與 `Personality` 使組合後 `SystemInstruction` 超過 `480` 字元
- **THEN** 合併驗證回傳包裝 `ErrInvalidConfig` 之超限錯誤；合規自訂人設（`<= 480` 字元）則順利通過且 `SystemInstruction` 仍完整包含 4 條核心規則與台灣麻將用語禁令
