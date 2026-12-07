# Design

## Context

詳見 [proposal.md](file:///home/antigravity/gjchentw/go-qkmj/openspec/changes/fix-post-meld-last-drawn-tile/proposal.md)。

在現行 [`internal/rules/turn.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go) 中，`TurnEngine.lastDrawnTile` 僅於發牌起手（莊家第 17 張）與摸牌／補牌時寫入，但於棄牌與狀態轉移時未歸零。同時 [`privateViewFor`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/snapshot.go#L106-L115) 只要 `e.currentTurn == seat && e.phase != PhaseWaitDraw && e.phase != PhaseHandEnded` 即直接輸出 `pv.LastDrawn = e.lastDrawnTile`，導致吃／碰後進入 `PhaseWaitDiscard` 的玩家收到上一位對手的暗摸牌。

在 TUI 層，[`splitSelfHand`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go#L39-L57) 已具備正確的退化（fallback）邏輯：當暗牌數滿足 `len%3 == 2` 且 `LastDrawn == TileInvalid` 時，全部暗牌依序遞增排序，並將排序最右邊那張牌置於 `(15, 45)` 預選棄牌格，既與 [`shell-and-inputs/spec.md`](file:///home/antigravity/gjchentw/go-qkmj/openspec/specs/tui/shell-and-inputs/spec.md#L39) 一致，亦維持左側副露與暗牌之間的 2 欄間距。

## Goals / Non-Goals

**Goals:**
- 建立明確的 `TurnEngine.lastDrawnTile` 不變量：僅於 `currentTurn` 本人剛取得摸牌／補牌／莊家第 17 張（含 `PhaseWaitSelfDeclare` 與由 `SelfDeclarePass` 轉入之 `PhaseWaitDiscard`）為有效牌，其餘所有階段與轉移（棄牌後、等待摸牌、吃／碰後等待出牌、局末）一律為 `TileInvalid`。
- 徹底消除吃／碰後對他家暗摸牌的隱藏資訊外洩。
- 透過規則層與 TUI 層迴歸測試驗證吃／碰後手牌遞增排序與 `(15, 45)` 預選格的正確性。

**Non-Goals:**
- 不變更 TUI 吃／碰後的 `col 45` 版面結構與游標預設位置（已確認採用方案 A，維持既有 `splitSelfHand` fallback 排版）。
- 不修改 `internal/bot` 狀態機（[`internal/bot/state.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/bot/state.go#L494) 已於 `DiscardedEvent` 自行清零 `LastDrawn`，且規則層修正後快照亦完全一致）。

## Decisions

### 1. 在狀態轉移點顯式清除 `e.lastDrawnTile = TileInvalid`

在 [`internal/rules/turn.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go) 中於以下三處轉移點清除 `e.lastDrawnTile = TileInvalid`：
1. [`executeDiscard`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L509-L532)：棄牌完成當下即清除，使 `PhaseWaitClaims` 期間任何座位（包含出牌者本人）都不會看到過期的 `LastDrawn`。
2. [`enterWaitDraw`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L692-L700)：每次輪到某家等待摸牌（含暗槓、加槓、明槓後等待補牌）皆清除，確保進入下一輪前無殘留狀態。
3. [`enterWaitDiscard`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L702-L708)：該函式僅由吃牌（`ClaimChow`）與碰牌（`ClaimPong`）轉移呼叫，顯式清除以作為防禦性保證；相對地，`SelfDeclarePass`（[`turn.go:369-371`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L369-L371)）不經過 `enterWaitDiscard`，天然保留本人剛摸進的 `e.lastDrawnTile`。

**替代方案考量**：
- *僅在 TUI 的 `MeldDeclaredEvent` 忽略 `LastDrawn`*：遭拒。這只是掩蓋 UI 症狀，無法堵住 `HandSnapshotFor` 將對手暗摸牌外洩給吃／碰玩家（及 AI Bot）的安全與公平性漏洞。
- *僅在 `snapshot.go` 依 phase 隱藏*：不足。`PhaseWaitDiscard` 同時存在「摸牌後待出牌」（應保留 `LastDrawn`）與「吃／碰後待出牌」（不應有 `LastDrawn`）兩種來源，必須在 `TurnEngine` 狀態機層級正確維護 `e.lastDrawnTile` 生命週期。

### 2. TUI 維持方案 A（不改動渲染程式碼，僅新增迴歸測試）

確認 [`splitSelfHand`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go#L39-L57) 在 `LastDrawn == TileInvalid` 且 `len(concealed)%3 == 2` 時，會將暗牌嚴格遞增排序並將 `cp[len(cp)-1]` 放置於 `(15, 45)` 預選格，且與 [`selectableSelfTiles`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/input.go#L501-L511) 及 [`syncFromSnapshot`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/model.go#L665) 完全同步。透過使用真實 `rules.TurnEngine` 吃／碰後快照驅動 `RenderTableCanvas` 的迴歸測試，可端對端鎖定此不變量。

## Risks / Trade-offs

- **立直摸切檢查（[`turn.go:503`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L503)）與自摸結算（[`turn.go:373`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go#L373)）依賴 `e.lastDrawnTile`**：
  - 緩解方式：兩者皆僅於「摸牌／補牌／莊家起手」後、`executeDiscard` 之前執行；立直玩家無法吃／碰，且 `SelfDeclarePass` 不會清除 `e.lastDrawnTile`。將以既有全套立直／自摸測試加上新增之 `SelfDeclarePass` 快照測試共同驗證。
- **加槓搶槓視窗（`startAddedKong`）**：
  - 緩解方式：玩家宣告加槓時進入 `PhaseWaitClaims`（`ClaimWindowRobKong`），期間 `e.currentTurn` 仍為宣告者本人；待無人搶槓後 `finalizeAddedKong` 呼叫 `enterWaitDraw` 即清除 `e.lastDrawnTile`，不會外洩給其他三家。
