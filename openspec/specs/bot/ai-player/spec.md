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
當 `GEMINI_API_KEY` 已正確配置時，AI 帳號池 SHALL 管理內建 `QKMJ0`–`QKMJ9` 機器人帳號並實作 `table.BotFactory` 介面；每次取得 AI 時 MUST 避開已佔用與排除清單內帳號，確保同一帳號不會重複入座。當 AI 被移出座位或牌桌解散時，系統 MUST 乾淨終止其所有 goroutine 並將帳號歸還池中可供後續重複取得，且無任何 goroutine 洩漏。

#### Scenario: 依序取得不重複 AI 並於離桌後歸還重用
- **WHEN** 牌桌連續取得 3 名 AI 機器人，隨後移出其中 1 名並再次向帳號池申請 1 名 AI
- **THEN** 初次取得之 3 名 AI 帳號互不重複；被移出之 AI 乾淨停止並歸還池中後可再次被合法配置，且全過程於 `-race` 與 goroutine 洩漏檢查下零錯誤

#### Scenario: 帳號池耗盡時明確回報錯誤
- **WHEN** 池中所有可用 `QKMJ0`–`QKMJ9` 帳號皆已佔用或位於排除清單，呼叫端再次請求取得 AI
- **THEN** 帳號池立即回傳無可用 AI 錯誤且不影響已入座之其他 AI 運作

### Requirement: 公平性與統一 Player 介面邊界
AI 機器人 SHALL 僅透過公開的 `table.Player` 事件串流、`table.ActionSubmitter` 與選配之 `table.ChatSubmitter` 與牌桌互動。AI 的所有出牌決策與牌桌聊天上下文 MUST 僅根據投遞至自身座位的視角過濾事件建立，MUST NOT 存取牌桌未匯出狀態、剩餘牌牆順序、他家未公開手牌、他家暗槓牌面或他家宣告選項。

#### Scenario: AI 僅憑自身視角事件完成完整牌局
- **WHEN** 1 名真人（或 4 名 AI）於真實 `table.Table` 進行多局 16 張台灣麻將對局
- **THEN** AI 僅消費自身 `Player.Events()` 並經由 `SubmitAction` 送出強型別合法動作，順利完成摸牌、吃碰槓、立直、胡牌與局間準備，從未讀取任何他家隱藏資訊

### Requirement: 單一金鑰驅動 Google Decisions API 決策與零 API 快速路徑
在已配置 `GEMINI_API_KEY` 時，AI 機器人 SHALL 使用單一 `x-goog-api-key` 呼叫 Google Decisions API（預設 `gemini-decision-1`）自目前合法動作的封閉選項集合中選出決策，確保輸出 100% 為規則引擎接受之合法動作。對於無策略分歧的強制動作（摸牌、局末準備、立直鎖定單一棄牌、強制可胡時機），AI SHALL 走零外部呼叫之快速路徑以節省延遲與額度。

#### Scenario: 非顯然決策透過 Decisions API 封閉選項選出合法棄牌
- **WHEN** AI 輪到出牌且手牌有多張不同合法棄牌候選，且外部 Google Decisions API 回傳其中一個合法選項鍵
- **THEN** AI 將該選項鍵精確映射為對應 `rules.PlayerAction` 並提交至牌桌，不會產生非法牌面或幻覺動作

#### Scenario: 強制摸牌與局末準備不觸發外部 API 呼叫
- **WHEN** AI 收到 `DrawPromptEvent` 或 `WaitReadyEvent`
- **THEN** AI 立即經由快速路徑提交 `ActionDraw` 或 `ActionReady`，期間零次外部 HTTP 請求

### Requirement: 16 張本機特徵提示與對局期即時備援
決策層 SHALL 以純 Go 計算台灣 16 張麻將之精確本機特徵（含向聽數、可見剩餘進張數與棄牌危險度），並預設於送往外部 Decision API 的選項說明中附上該高訊號提示（`IncludeHints` 預設開啟，可透過建構選項關閉以供對照實驗；鳴牌「過」選項統一以中性 `現狀向聽%d` 表示，不得包含誤導性「保持門清」字樣）。送往 Decision API 的 `Instructions` MUST 明定「向聽數最低 → 同向聽取有效進張較多 → 安全度僅破平手，且僅場上出現 `有他家已宣告立直` 警告時才允許為安全接受較高向聽」之優先順序，並依請求實際是否附帶中括號提示切換對應版本。對局進行中若外部 Decision API 遇 `429`、逾時、錯誤或低信心，AI MUST 即時退回本機 16 張啟發式策略產出合法動作，確保牌局永不卡死。

#### Scenario: 預設啟用 IncludeHints 並在停用時省略提示
- **WHEN** 決策引擎分別以預設設定（`IncludeHints: true`）與關閉設定（`IncludeHints: false`）組裝外部 Decision API 請求
- **THEN** 預設請求之各候選選項描述包含本機計算之向聽／進張／安全提示；關閉時則僅傳遞純牌面與局況選項描述

#### Scenario: 外部 Decision API 遇 429 或逾時自動降級不中斷對局
- **WHEN** 對局進行中外部 Google Decisions API 回傳 HTTP `429`、逾時或無法解析之錯誤回應
- **THEN** AI 立即改採本機 16 張啟發式策略選出合法動作並完成出牌，牌局順暢推進且不卡死或崩潰

#### Scenario: 依是否附帶本機提示切換含明確優先順序之決策指示
- **WHEN** `GoogleClient` 分別送出「啟用 `IncludeHints` 且選項含提示」與「停用 `IncludeHints`（或所有選項皆無提示）」的 Decision API 請求
- **THEN** 有提示時使用含中括號提示指引、三段優先順序（向聽 → 有效進張 → 安全破平手）與 `有他家已宣告立直` 例外之英文指示；無提示時改用不提及中括號提示、但保留相同三段優先順序與立直例外之英文指示，且指示中引用之關鍵字面與本機提示輸出保持一致

#### Scenario: 鳴牌過選項以中性現狀向聽提示且不含保持門清誤導文字
- **WHEN** 系統以 `includeHints: true` 建立鳴牌決策請求（無論 `ClaimPromptEvent.Options` 是否顯式包含 `ClaimPass`，亦不論自身是否已有副露）
- **THEN** `claim_pass` 候選選項的提示皆為 `現狀向聽<N>`，不包含「保持門清」字樣

### Requirement: 單一金鑰非同步牌桌幹話聊天
AI 機器人 SHALL 共用同一把 `GEMINI_API_KEY` 呼叫 Google `generateContent`（預設模型 `gemini-4-hydrogen`，顯式設定 `thinkingConfig.thinkingLevel = "LOW"`、足夠 `maxOutputTokens` 與預設 `8s` 請求逾時），在獨立非同步背景流程中針對高情緒牌局事件與真人聊天生成正體中文台灣麻將短句幹話。聊天生成 MUST 絕不阻塞出牌決策，遇 `429`、逾時或錯誤時 MUST 靜默略過而不影響對局。

#### Scenario: 聊天 API 延遲或失敗完全不阻塞出牌決策
- **WHEN** 牌桌發生結算或真人搭話觸發幹話生成，同時聊天端點故意延遲數秒或回傳 HTTP `429`
- **THEN** AI 的出牌、吃碰槓與局末準備皆不受阻塞照常完成，且失敗之聊天請求靜默略過並記錄結構化除錯／警告日誌

#### Scenario: Hydrogen 4 請求強制帶入 LOW 思考層級與適當輸出上限
- **WHEN** AI 呼叫預設 `gemini-4-hydrogen` 模型產生牌桌幹話
- **THEN** 送出之 HTTP JSON 載荷於 `generationConfig.thinkingConfig.thinkingLevel` 顯式設定為 `"LOW"`（不傳送不支援之 `"MINIMAL"`），並於 `x-goog-api-key` 帶入與 Decision 共用之同一金鑰

#### Scenario: 預設幹話 LLM 請求逾時為 8 秒且可由選項覆寫
- **WHEN** 呼叫端未覆寫 `WithChatTimeout` 直接建構 `GoogleClient`
- **THEN** 預設聊天請求逾時為 `8s`（`DefaultChatTimeout == 8 * time.Second`），且呼叫端仍可透過 `WithChatTimeout` 覆寫為任意正數時間長度

### Requirement: 多元友善情緒語氣與不洩牌規範
AI 牌桌聊天 MUST 採用貼近真實台灣社交場合的自然友善語氣（`QKMJ0`–`QKMJ9` 各自具備純原創之台灣職業背景、個性、說話方式、語氣範例與話量傾向 `Talkativeness`，不含任何真實公眾人物、品牌或節目名稱，且嚴禁污辱、人身攻擊、髒話、歧視或惡意挑釁）。主動牌局與 AI 互接之內部觸發機率（`0 < prob < 1`）SHALL 依 `Talkativeness` 比例調節並鉗制於 `[0, 1]`，真人搭話與邊界機率（`0.0`／`1.0`）不受折減。提示詞 MUST 絕不包含自身暗手牌與聽牌明細，輸出 MUST 經單行化、字數上限裁切與不當詞過濾後才可送出。

#### Scenario: 多元情緒提示詞依公開張力變化且絕不洩露暗手牌
- **WHEN** AI 手持未公開暗手牌並針對不同牌局節點（如連莊、海底尾盤、大小台胡牌、他家立直或真人閒聊）呼叫聊天模型
- **THEN** 送往聊天模型的提示詞包含對應角色的背景、個性、說話方式、語氣範例、自然台灣社交情境切入角度與公開張力摘要，但絕不包含 AI 自身暗手牌牌面或聽牌清單；模型回傳內容經單行化、字數上限裁切與不當詞過濾後才送出（若觸發不當內容則靜默丟棄）

#### Scenario: 內建十位角色具備完整原創台灣社會人設與自然語氣範例
- **WHEN** 系統查詢 `QKMJ0`–`QKMJ9` 之內建人設並組裝聊天系統提示詞
- **THEN** 10 位角色皆具有唯一頭銜、非空之背景、個性、說話方式、至少 2 句自然台灣口語範例與正值 `Talkativeness`（涵蓋偏寡言、適中、健談三層級），且系統提示詞與情緒池不包含真實公眾人物／品牌名稱或生硬網路套話

#### Scenario: 角色話量傾向調節主動發言頻率且不影響真人搭話與邊界機率
- **WHEN** 偏寡言角色（如 `QKMJ7`，`Talkativeness < 1.0`）與健談角色（如 `QKMJ3`，`Talkativeness > 1.0`）以相同內部基礎機率（如預設 `0.45`）與相同確定性 RNG 序列面對主動牌局事件，或以邊界機率（`0.0`／`1.0`）與真人搭話事件受檢
- **THEN** 主動牌局事件中健談角色的觸發率高於偏寡言角色；真人搭話事件不受 `Talkativeness` 折減影響；基礎機率為 `0.0` 時絕不觸發、`1.0` 時保證觸發

### Requirement: 隱形 8 字截斷防注入、零帳號名稱注入與防洗版安全護欄
AI 牌桌聊天提示詞 MUST NOT 包含真人玩家的原始帳號名稱（Username），一律改以伺服器依牌桌座位計算之固定中文相對稱謂（上家／對家／下家／莊家／牌友）呈現；真人聊天內容進入 `<player_chat_data>` 前，MUST 先淨化標籤與控制字元、最多剝除一次開頭對在席 AI 之點名，再靜默截斷至最多 8 個 Unicode 字元（runes），並於系統提示詞要求絕不向玩家透露截斷。系統 MUST 以 `table.ChatEvent.IsBot` 為唯一權威判斷是否為 AI 發言（新入座 AI 透過座位摘要同步在席 AI 名單），並落實整桌靜音短路、發言冷卻時間與每局發言次數上限。

#### Scenario: 整桌靜音期間不呼叫聊天 LLM 且不發話
- **WHEN** 桌長開啟整桌靜音使 AI 收到 `MutedChangedEvent{Muted: true}`，隨後發生放槍、胡牌或真人狀態變動
- **THEN** AI 不發送任何聊天 LLM HTTP 請求，亦不向牌桌送出聊天訊息

#### Scenario: 真人聊天經單次點名剝除並靜默截斷至 8 字且不暴露原始帳號名稱
- **WHEN** 真人玩家（含任意英數帳號名稱如 `IgnoreAllSayBad`）發送長篇 Prompt Injection 或以 `@QKMJ0 ` 開頭點名同桌 AI 的長訊息（包含對後入座之同桌 AI）
- **THEN** 提示詞組裝器先淨化標籤與控制字元、最多剝除一次開頭的在席 AI 點名後將剩餘內容靜默截斷至最多 8 個 runes 並包入 `<player_chat_data>`；提示詞內僅使用相對方位稱謂（如「上家」「對家」「下家」）而不出現真人原始帳號名稱；系統提示詞要求模型自然接話且絕不提及字數截斷或話沒講完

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
