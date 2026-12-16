# Tasks

## 1. 切換預設決策模型為 `gemini-decision-2` 與 Input 換行分隔（TDD）

- [x] 1.1 [RED] 更新 `internal/bot/google_test.go` 與 `cmd/qkmj/main_test.go`：斷言 `bot.DefaultDecisionModel == "gemini-decision-2"`、預設 Decisions API 請求帶入 `"gemini-decision-2"`、可透過 `QKMJ_GEMINI_DECISION_MODEL`／`--gemini-decision-model`／`WithDecisionModel` 覆寫（如退回 `gemini-decision-1`），以及非空 `PromptText` 送出為 `input` 時必以 `\n` 結尾（空字串維持空字串）；確認新測試失敗。
- [x] 1.2 [GREEN] 更新 `internal/bot/google.go`：將 `DefaultDecisionModel` 改為 `"gemini-decision-2"`（同步更新註解），新增 `ensureTrailingNewline` 並於 `decideRemote` 套用至 `decisionsRequest.Input`；執行 `make test-race` 確認綠燈。

## 2. 決策局況上下文補齊完整公開捨牌與他家公開副露（TDD）

- [x] 2.1 [RED] 於 `internal/bot/heuristic_test.go` 新增表格驅動測試，涵蓋：超過 8 張（例如 12 張）捨牌依序完整輸出、他家公開副露以相對稱謂（`下家`／`對家`／`上家`）呈現且暗槓（`MeldConcealedKong`）即使殘留牌面亦嚴格遮蔽僅輸出「暗槓」、保留 `警告：有他家已宣告立直` 字樣，以及 `formatBoardContext` 輸出尾端為 `\n`；確認測試失敗。
- [x] 2.2 [GREEN] 修改 `internal/bot/heuristic.go`：`formatBoardContext` 輸出完整公開捨牌、新增純輔助函式 `appendOpponentMelds` 與 `formatPublicMeldForDecision` 呈現他家公開副露並遮蔽暗槓、尾端補上 `\n`；執行 `make test-race` 確認綠燈。
- [x] 2.3 [REFACTOR] 整理新增輔助函式，確保低圈複雜度與 `use-modern-go` 風格，再執行 `make test-race`。

## 3. Pre-Archive 品質閘門與收尾

- [x] 3.1 執行 `make check` 與 `GOWORK=off make check`，確認 `fmt-check`、`vet`、`lint` 與覆蓋率全數通過，且 `go.mod` 無 `replace` 指令。
- [x] 3.2 對完整 `git diff` 執行 `code-review-and-quality` 五軸審查並解決所有 Critical／High 問題。
- [x] 3.3 封存 `upgrade-ai-decision-model-v2`（同步更新 `openspec/specs/bot/ai-player/spec.md`）、提交並推送。
