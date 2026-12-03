# Tasks

## 1. `internal/bot/heuristic.go`：修正鳴牌「過」選項提示用語並統一建構路徑

- [x] 1.1 （TDD RED → GREEN）於 `internal/bot/heuristic_test.go` 新增測試驗證 `BuildClaimRequest` 於 `includeHints: true`（涵蓋 `Prompt.Options` 顯式含 `ClaimPass` 與省略 `ClaimPass` 觸發 fallback 兩種情境，以及已副露／門清狀態）時，`claim_pass` 的 `Hint` 一律為 `現狀向聽<N>` 且不含 `保持門清`，於 `includeHints: false` 時 `Hint` 為空字串；於 `internal/bot/heuristic.go` 抽出 `newClaimPassOption` 並套用於兩處路徑，執行 `make test-race` 通過。

## 2. `internal/bot/google.go`：明確優先順序之 Decision API 指示文字與字面契約測試

- [x] 2.1 （TDD RED → GREEN）於 `internal/bot/google_test.go` 新增測試驗證：(1) `IncludeHints: true` 且選項含提示時 `Questions["move"].Instructions` 使用含中括號提示與三段優先順序之英文常數 `decisionInstructionsWithHints`；(2) `IncludeHints: false` 或所有選項皆無 `Hint` 時使用無提示版英文常數 `decisionInstructionsWithoutHints`（不含 `bracketed hint`，仍保有三段優先順序與 `有他家已宣告立直` 例外）；(3) 字面契約測試驗證 `decisionInstructionsWithHints` 與 `decisionInstructionsWithoutHints` 所引用之字面（`聽牌`、`向聽`、`有效進張`、`有他家已宣告立直`）與 `DiscardFeature.FormatHint()` 及 `formatBoardContext` 真實輸出一致；於 `internal/bot/google.go` 實作兩組具名常數與 `decideRemote` 切換邏輯，執行 `make test-race` 通過。

## 3. 全域品質閘門與 5 軸程式碼審查

- [x] 3.1 執行 `openspec validate refine-decision-prompt --strict`、`make check`、`make coverage-check`（總覆蓋率 >= 90%）、`GOWORK=off make check`、`GOWORK=off make coverage-check` 全部通過，並依 `code-review-and-quality` 完成完整 `git diff` 5 軸審查（0 Critical / 0 High），確認無 `go.mod` 本機 `replace`。

## Workflow follow-up

- 待使用者審核實作完成後，依序執行 spec 同步、變更歸檔、提交與推送。
