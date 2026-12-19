# Design: 放槍胡牌時自牌河移除該放槍張

## 1. 狀態轉移修正（`internal/rules/turn.go`）

在 `TurnEngine.resolveDiscardClaim` 中：
```go
case ClaimWin:
    e.popLastDiscard()
    return e.finishHandByWin(WinDiscard, res.Winner, triggerSeat, tile)
```
- `e.popLastDiscard()` 移除剛被打出並引發放槍宣告視窗的最後一張牌。
- `finishHandByWin` 仍接收 `winTile = tile` 進行台數計算與亮牌（`Score.WinTile` 顯示於贏家獨立胡牌位），同時 `HandSnapshot.Discards` 已不再包含該張牌，TUI 牌河即自動不再顯示它。
- 注意：`resolveRobKongClaim`（搶槓胡）之 `kongTile` 未曾進入 `e.discards`，不可呼叫 `popLastDiscard()`；`res.IsTripleRon`（一炮三響流局）無人撿走該牌，維持不變。

## 2. 測試策略（`internal/rules/turn_test.go`）

- 新增測試：先讓座次打出一張安全牌留在牌河（`len(Discards) == 1`），接著下一家打出放槍張（`len(Discards) == 2`），贏家宣告 `ClaimWin` 後驗證 `len(eng.Discards()) == 1` 且僅保留第一張安全牌，放槍張已自牌河移除。
