# Proposal

## Why

線上實際對局觀察到 AI 玩家經常出現「吃或碰了某張牌 `T`，下一步卻立刻把同一張 `T` 丟回海底」的不合理操作。根因在於：
1. 碰牌評估（`evaluatePongClaimGain`）未排除手牌已持有 3 張 `T`（暗刻）的狀況——若未選明槓，碰下第 4 張後會留下死絕的第 4 張孤張 `T`，`bestDiscardShanten` 依賴丟掉該張 `T` 維持向聽並靠役牌／大牌／聽牌加分硬碰，隨後棄牌必然丟出 `T`。
2. 吃牌評估與候選建構（`evaluateChowClaimGain`、`BuildClaimRequest`）未排除「吃完把同張 `T` 丟回」的零意義食替（例如手牌原本就有 `345萬`，吃 `4萬` 再丟 `4萬`）。
3. 棄牌階段（`BoardView`、`BuildDiscardRequest`、`decideDiscard`）未記錄剛吃／碰的牌面 `T`，也未在存在其他合法手牌時排除丟回同張。

本變更僅修正 `internal/bot` 之 AI 決策邏輯，不更動 `internal/rules`，保留人類玩家在原味 QKMJ 規則下的完整自由度。

## What Changes

- **吃／碰評估與候選源頭防護（`internal/bot/heuristic.go`）**：
  - 碰牌：手牌已持有 `>= 3` 張 `trigger`（暗刻）時，禁止啟發式選 `ClaimPong`（`evaluatePongClaimGain` 回傳 `0`），且 `BuildClaimRequest` 不將這種拆暗刻碰牌納入提供給 Decision API 的候選（想槓走 `ClaimKong`，不槓走 `ClaimPass`）。
  - 吃牌：新增 `bestDiscardShantenExcluding(concealed, meldCount, forbiddenTile)`，評估吃牌後向聽數時排除丟回 `trigger`（僅在「不丟同張 `trigger` 也能真正降向聽」時才視為有效吃牌）；若吃牌後唯一不惡化向聽的棄牌就是丟回 `trigger`，則啟發式評為 `0` 且 `BuildClaimRequest` 過濾掉該無效吃牌選項（避免 Gemini 誤選）。
- **剛鳴牌追蹤與棄牌雙重防呆（`internal/bot/types.go`、`state.go`、`heuristic.go`）**：
  - 在 `BoardView` 新增 `JustClaimedTile rules.Tile`：於 `StateTracker.applySelfMeld` 處理自身 `MeldChow`／`MeldPong` 時記錄 `claimedTile`；於自身出牌、摸牌、暗槓／明槓／加槓或新局重置時清除為 `TileInvalid`。
  - 在 `BuildDiscardRequest` 與 `HeuristicPolicy.decideDiscard` 中：當 `view.JustClaimedTile.Valid()` 且手牌尚有其他不同牌面之合法棄牌時，排除 `JustClaimedTile`（不納入棄牌候選，亦不讓啟發式或 Gemini 選出）；若整副手牌全為該同張牌（極端邊界）則保留合法選項避免無牌可打。

## Capabilities

### New Capabilities
（無）

### Modified Capabilities
- `bot/ai-player`: 新增「禁止 AI 吃碰後打同張（防無效鳴牌與食替）」需求，規範碰牌不拆既有暗刻、吃牌排除同張食替評估，以及吃／碰後棄牌在尚有他牌可打時不丟回同張。

## Impact

- 修改：`internal/bot/types.go`、`internal/bot/state.go`、`internal/bot/heuristic.go` 及對應單元測試（`state_test.go`、`heuristic_test.go`、`bot_test.go`）。
- 不影響：`internal/rules`、`internal/table`、`internal/lobby`、`internal/tui`、`internal/adapter/*`。
