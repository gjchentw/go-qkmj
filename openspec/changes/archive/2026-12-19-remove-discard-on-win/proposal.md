# Proposal: 放槍胡牌時自牌河移除該放槍張 (`remove-discard-on-win`)

## Why

目前在 `internal/rules/turn.go` 的 `resolveDiscardClaim` 中，吃（`ClaimChow`）、碰（`ClaimPong`）、明槓（`ClaimKong`）皆會呼叫 `e.popLastDiscard()` 將被宣告的棄牌自牌河（`e.discards`）移除；然而放槍胡（`ClaimWin`）分支卻漏未呼叫 `e.popLastDiscard()`。

這導致玩家放槍、贏家將該張牌撿進獨立胡牌張位置（`Score.WinTile`）顯示後，牌河（海底）仍同時殘留同一張放槍牌，造成一張牌在畫面上重複出現。

## What Changes

1. **規則引擎修正（`internal/rules/turn.go`）**：
   - 於 `resolveDiscardClaim` 的 `case ClaimWin:` 中呼叫 `e.popLastDiscard()`，再執行 `e.finishHandByWin(WinDiscard, res.Winner, triggerSeat, tile)`。
   - 搶槓胡（`resolveRobKongClaim`）之牌來自加槓者暗手而非牌河，故維持不變。
2. **單元測試（`internal/rules/turn_test.go`）**：
   - 驗證放槍胡成立後，`eng.Discards()`（及 `HandSnapshot.Discards`）不再包含該張放槍牌，且先前的棄牌仍完整保留。

## Capabilities

### Modified Capabilities
- `rules/turn-cycle`：更新「等待出牌與宣告結果轉移」規格，明確規範放槍胡牌時須將該張放槍牌自牌河移除。

## Impact

- **受影響檔案**：`internal/rules/turn.go`、`internal/rules/turn_test.go`。
- **In-Scope**：`ClaimWin` 自牌河移除最後一張棄牌與對應測試。
- **Out-of-Scope**：不影響自摸、搶槓胡、一炮三響流局或 TUI 渲染邏輯（TUI 原本即依 `Snapshot.Discards` 繪製牌河）。
