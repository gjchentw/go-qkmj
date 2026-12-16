## MODIFIED Requirements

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

## ADDED Requirements

### Requirement: 決策上下文包含完整公開捨牌與遮蔽暗槓之他家副露
`formatBoardContext` 組裝送往 Decisions API 的局況 `PromptText` 時，SHALL 依序納入本局完整公開捨牌河（不截斷為最後 8 張）以及各他家之公開副露（僅使用相對方位稱謂 `上家`／`對家`／`下家`，絕不包含玩家原始帳號名稱），且尾端以 `\n` 結尾。任何他家之暗槓（`MeldConcealedKong`）MUST 一律遮蔽牌面僅標示為「暗槓」，絕不外洩未公開牌面。

#### Scenario: 完整公開捨牌與他家副露呈現且嚴格遮蔽暗槓牌面
- **WHEN** 牌河已累積超過 8 張捨牌（例如 12 張），且下家有碰牌「一萬一萬一萬」、對家有 1 組暗槓（即使欄位內殘留牌面）
- **THEN** `PromptText` 依序保留全部 12 張捨牌、列出「下家：碰一萬一萬一萬」與「對家：暗槓」（絕不出現暗槓牌面），保留「警告：有他家已宣告立直」契約字樣，且字串以 `\n` 結尾
