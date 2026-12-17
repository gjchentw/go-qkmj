# Delta Spec: bot/ai-player

## MODIFIED Requirements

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

## ADDED Requirements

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
