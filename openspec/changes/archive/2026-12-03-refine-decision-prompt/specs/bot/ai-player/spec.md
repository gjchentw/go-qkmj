# bot/ai-player Spec Delta

## MODIFIED Requirements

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
