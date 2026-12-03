# bot/ai-player Spec Delta

## MODIFIED Requirements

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

### Requirement: 節點啟動組態與純 Go 分層邊界
`cmd/qkmj` SHALL 支援透過環境變數與命令列旗標讀取 `GEMINI_API_KEY`、選配之決策模型、聊天模型、API Base URL 與 LLM 逾時（`QKMJ_GEMINI_CHAT_TIMEOUT`／`--gemini-chat-timeout` 預設 `8s`；`QKMJ_GEMINI_DECISION_TIMEOUT`／`--gemini-decision-timeout` 預設 `2s`），並於啟動期拒絕非正數或格式錯誤的逾時設定；金鑰值 MUST NOT 輸出至日誌或健康檢查端點。`internal/bot` MUST 僅匯入 Go 標準函式庫、`internal/rules` 與 `internal/table`，MUST NOT 匯入 `internal/store` 或任何第三方框架，且 MUST NOT 使用 `init()` 或可變全域狀態。

#### Scenario: 啟動組態正確分辨已配置與未配置金鑰且不洩露機密
- **WHEN** `cmd/qkmj` 分別於「未設 `GEMINI_API_KEY`」與「已設 `GEMINI_API_KEY`」兩種環境下啟動
- **THEN** 未設金鑰時日誌清楚回報 AI 停用且正常提供服務；已設金鑰時日誌顯示已啟用之模型名稱與生效逾時設定但絕不印出金鑰明文

#### Scenario: 透過環境變數與命令列旗標設定 AI 逾時並拒絕無效值
- **WHEN** 運維透過 `QKMJ_GEMINI_CHAT_TIMEOUT`／`--gemini-chat-timeout` 與 `QKMJ_GEMINI_DECISION_TIMEOUT`／`--gemini-decision-timeout` 覆寫合法正數時間長度，或傳入無效／非正數值（如 `0s`、`-1s`、`abc`）
- **THEN** 合法正數值依「命令列旗標優先於環境變數、環境變數優先於預設值」規則生效並透傳至 `GoogleClient`；無效或非正數值於 `parseConfig` 階段立即回傳錯誤中止啟動
