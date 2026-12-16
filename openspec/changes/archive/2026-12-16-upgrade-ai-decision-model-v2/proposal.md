## Why

Google 於 2026-12-15 正式推出 **Gemini Decision 2（`gemini-decision-2`）**，實測與官方規格對照現有 `go-qkmj` 程式碼後，評估結論為**完全可行且強烈建議直接切換預設決策模型**：

1. **協定與費用 100% 無痛相容**：沿用完全相同的 `POST /v1beta/decisions` 端點、`x-goog-api-key` 驗證標頭與 `choice` JSON 請求／回應結構；定價維持 `$0.10 / 1M input tokens`、`輸出免費（0 output tokens）`，單次請求共享輸入只計費一次。
2. **棋力、中文理解與延遲同步升級**：Decision Index 由 66 升至 79（+13 分），多步驟攻守推理、中文牌面與 256K 長上下文細節抓取顯著強化；端到端延遲降至 `120–170 ms`，可明顯改善三家 AI 同桌的出牌流暢度。
3. **無 Decision 1 寫死門檻相容風險**：盤點 [`internal/bot/google.go`](../../../internal/bot/google.go) 確認現行預設 `minConfidence = 0.0`，並未寫死吃／碰或棄和機率門檻，因此切換模型不會觸發門檻失準；既有 `WithMinConfidence` 仍保留供後續自戰（self-play）校準使用。
4. **對照官方 Decisions API 最佳實踐盤點出兩項實際缺口**：
   - **文字區塊缺少分隔符**：官方明定 Decisions API 會直接串接相鄰的 `input` 與 `instructions` 且不自動補空白。目前 `formatBoardContext` 尾端為 `任務：請選擇打出一張手牌`（無 `\n`），且 `decideRemote` 原樣送出 `Input`，導致送出內容直接與 `Choose the single strongest...` 黏連。
   - **公開局況上下文過度精簡**：`formatBoardContext` 目前僅截取最後 8 張捨牌（`view.River`），且完全省略已在 `BoardView` 中的他家公開副露（`view.PublicMelds`），未能發揮 Decision 2 讀取完整海底牌與副露以權衡攻守的優勢。
   - **已符合最佳實踐項目（無須改動）**：所有選項 Key（`discard_*`、`riichi_*`、`self_*`、`claim_*`、`chow_*`）均採明確 ASCII 語意命名、不含 `none_of_the_above` 類位置依賴名稱；單次請求已透過共享輸入平行評分所有合法候選動作。

## What Changes

- **預設決策模型切換為 `gemini-decision-2`（`internal/bot/google.go`、`cmd/qkmj/main_test.go`）**：
  - 將 `bot.DefaultDecisionModel` 由 `"gemini-decision-1"` 升級為 `"gemini-decision-2"`。
  - 保留 `WithDecisionModel`、`QKMJ_GEMINI_DECISION_MODEL` 與 `--gemini-decision-model` 覆寫能力，運維可隨時切回 `gemini-decision-1` 或指定其他決策模型。
- **遵循 Decisions API 文字區塊分隔符規範（`internal/bot/google.go`、`internal/bot/heuristic.go`）**：
  - `formatBoardContext` 輸出尾端補上 `\n`。
  - `GoogleClient.decideRemote` 於組裝 `decisionsRequest.Input` 時，若非空且尾端非換行符，自動補上 `\n`，確保任何自訂 `DecisionRequest.PromptText` 皆不會與 `Instructions` 黏連。
- **補齊決策上下文之完整公開捨牌與他家公開副露（`internal/bot/heuristic.go`）**：
  - `formatBoardContext` 改為依序呈現本局完整公開捨牌河（`view.River`），不再截斷為最後 8 張。
  - 納入各他家公開副露（`view.PublicMelds`，僅採相對稱謂 `上家`／`對家`／`下家`，絕不含原始帳號名稱）；**暗槓（`MeldConcealedKong`）一律遮蔽牌面僅呈現「暗槓」**，嚴守公平性與隱藏資訊隔離不變量。
- **更新離線測試與規格（`internal/bot/*_test.go`、`cmd/qkmj/main_test.go`、`openspec/specs/bot/ai-player/spec.md`）**：
  - 鎖定預設模型 `gemini-decision-2`、環境變數／旗標覆寫、`Input` 尾端 `\n` 分隔保證、完整海底牌與公開副露（含暗槓遮蔽）輸出契約。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
- `bot/ai-player`：
  - 更新「單一金鑰驅動 Google Decisions API 決策與零 API 快速路徑」，將預設決策模型切換為 `gemini-decision-2` 並明定非空 `Input` 尾端換行分隔規範。
  - 新增「決策上下文包含完整公開捨牌與遮蔽暗槓之他家副露」，明確規範公開資訊呈現與隱藏資訊保護邊界。

## Impact

- 受影響檔案：
  - `internal/bot/google.go`、`internal/bot/google_test.go`
  - `internal/bot/heuristic.go`、`internal/bot/heuristic_test.go`
  - `cmd/qkmj/main_test.go`
- 不變更公開介面簽章、不變更 `WithMinConfidence` 預設值（維持 `0.0`）、不變更 `DefaultDecisionTimeout`（維持 `2s`）、不變更本機啟發式規則策略、零新增外部相依。
