# Design

## Context

`internal/bot/google.go` 的 [`decideRemote`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/google.go#L321-L369) 目前固定傳送單句無優先順序的 `Instructions`，而 `internal/bot/heuristic.go` 的 [`BuildClaimRequest`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/heuristic.go#L492-L582) 在 `case rules.ClaimPass` 輸出 `保持門清/現狀向聽%d`（且第 562–572 行防禦性補齊的 `claim_pass` 在 `includeHints == true` 時漏設 `Hint`）。動機與 29 局面實測數據見 `proposal.md`。

## Goals / Non-Goals

**Goals:**
- 以兩組具名常數清楚分離「有本機提示」與「無本機提示」兩種 Decision API 指示文字，兩者皆明定 `(1) 最低向聽 → (2) 最大進張 → (3) 安全破平手` 與 `有他家已宣告立直` 例外。
- 修正 `BuildClaimRequest` 兩處 `claim_pass` 路徑，於 `includeHints == true` 時統一輸出中性 `現狀向聽%d`，徹底移除「保持門清/」。
- 以離線單元測試鎖定 `Instructions` 與 `FormatHint`／`formatBoardContext` 間的字面契約（`聽牌`、`向聽`、`有效進張`、`有他家已宣告立直`），防止日後改字面時悄悄脫鉤。

**Non-Goals:**
- 不變更決策流程、快速路徑或本機啟發式演算法（`HeuristicPolicy` / `EvaluateDiscard` / `Shanten16`）。
- 不新增呼叫真實外部 Google API 的自動化迴歸測試或手動評測腳本（依使用者決策僅以離線單元測試保障契約）。

## Decisions

### Decision 1：依實際是否附加提示（`c.includeHints && hasAnyHint`）切換兩組英文指示常數
- **做法**：
  - 於 `internal/bot/google.go` 定義兩個未匯出套件常數：
    - `decisionInstructionsWithHints`：採用已於 29 個對照局面實測達標且於對手立直時仍理性棄和的英文指示：
      ```text
      Choose the single strongest legal Taiwan 16-tile Mahjong action. Each option ends with a bracketed hint computed by the game engine; trust it. Priority: (1) the lowest shanten after the action (聽牌 beats 向聽1, 向聽1 beats 向聽2, and for claims prefer the option whose 向聽 number drops); (2) at equal shanten, the larger 有效進張; (3) safety only breaks ties. Exception: only when the input contains the warning 有他家已宣告立直 may you choose a safer option with a higher shanten. Never give up a lower shanten for safety when no opponent has declared riichi.
      ```
    - `decisionInstructionsWithoutHints`：不提及中括號提示，但維持完全一致的三段優先順序與立直例外：
      ```text
      Choose the single strongest legal Taiwan 16-tile Mahjong action. Priority: (1) the lowest shanten after the action; (2) at equal shanten, the larger number of useful draws (ukeire); (3) safety only breaks ties. Exception: only when the input contains the warning 有他家已宣告立直 may you choose a safer option with a higher shanten. Never give up a lower shanten for safety when no opponent has declared riichi.
      ```
  - 於 `decideRemote` 組裝 `criteria` 時追蹤 `hasHints := false`（當 `c.includeHints && opt.Hint != ""` 成立時設為 `true`），再依 `hasHints` 挑選對應指示常數。
- **原因**：
  - 當 `WithIncludeHints(false)` 或呼叫端組裝了沒有 `Hint` 的請求時，不會要求模型信任根本不存在的中括號提示，同時維持相同的攻守優先序，使 `IncludeHints` 對照實驗能純粹量測「本機數值提示」本身的貢獻，而非被舊版被動指示混淆。
  - 採用英文版而非中文版，因實測顯示英文版在對手立直且聽牌張標示「危險高」時仍會選擇棄和（機率 0.75），符合「只有對手立直才考慮棄和」需求。

### Decision 2：統一 `BuildClaimRequest` 兩處 `claim_pass` 選項建構
- **做法**：
  - 於 `internal/bot/heuristic.go` 抽出內部輔助函式 `newClaimPassOption(seat rules.Seat, baseShanten int, includeHints bool) CandidateOption`，於 `includeHints == true` 時設定 `Hint: fmt.Sprintf("現狀向聽%d", baseShanten)`。
  - 在 `case rules.ClaimPass:` 與 `if !hasClaimPass(opts)` 兩處皆呼叫 `newClaimPassOption`，確保行為一致且零重複程式碼。
- **原因**：消除既有「已有副露仍顯示保持門清」的事實錯誤與保守偏誤，並順手補齊防禦性補齊分支遺漏 `Hint` 的不一致。

### Decision 3：以離線單元測試鎖定字面契約
- **做法**：
  - 於 `internal/bot/google_test.go` 擴充測試驗證：
    1. `IncludeHints: true` 且選項含 `Hint` 時，送出的 `Questions["move"].Instructions == decisionInstructionsWithHints`。
    2. `IncludeHints: false` 與「`IncludeHints: true` 但選項皆無 `Hint`」兩種情況下，送出的 `Questions["move"].Instructions == decisionInstructionsWithoutHints`，且不含 `bracketed hint`。
    3. 契約測試：實際呼叫 `DiscardFeature{ShantenAfter: 0}.FormatHint()`、`DiscardFeature{ShantenAfter: 1}.FormatHint()` 與 `formatBoardContext`（帶他家立直）產生真實字串，驗證 `decisionInstructionsWithHints` 引用的字面（`聽牌`、`向聽`、`有效進張`、`有他家已宣告立直`）與 `decisionInstructionsWithoutHints` 引用的 `有他家已宣告立直` 皆真實出現在對應輸出中。
  - 於 `internal/bot/heuristic_test.go` 驗證 `BuildClaimRequest`（包含顯式 `ClaimPass` 與省略 `ClaimPass` 觸發 fallback 兩種情境，以及有／無副露）在 `includeHints: true` 時 `claim_pass` 皆輸出 `現狀向聽<N>` 且絕不含 `保持門清`，於 `includeHints: false` 時 `Hint == ""`。

## Risks / Trade-offs

- **[Risk] 未來若有人修改 `FormatHint` 或 `formatBoardContext` 的中文名詞，指示文字可能失去對齊**
  → **Mitigation**：由 Decision 3 的字面契約單元測試在 `make test-race` / CI 階段立即抓出不一致，強迫修改者同步更新指示常數。
- **[Risk] 既有 `google_test.go` 或 `heuristic_test.go` 若對舊提示文字有斷言需同步檢查**
  → **Mitigation**：已透過全庫搜尋確認無任何既有測試斷言 `保持門清` 或舊版 `Instructions` 字串，改動完全向後相容。
