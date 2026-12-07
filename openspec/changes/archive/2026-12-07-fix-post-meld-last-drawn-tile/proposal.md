# Proposal

## Why

玩家在吃牌或碰牌後進入等待出牌階段（`PhaseWaitDiscard`）時，手牌排序偶爾會異常，最右邊準備棄牌的預選格（`col 45`）會出現原本排在手牌中間的牌，導致玩家按 `Enter`/`Space` 時誤丟錯牌。根因是 [`internal/rules/turn.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go) 的 `TurnEngine.lastDrawnTile` 在棄牌與吃／碰轉移後從未清除，不僅使 [`privateViewFor`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/snapshot.go) 將前一位對手的暗摸牌外洩給吃／碰玩家（違反隱藏資訊隔離不變量），當吃／碰玩家剛好持有同款牌時，更會讓 TUI 的 [`splitSelfHand`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go) 把該張中間牌硬抽到最右格。

## What Changes

- 修正 `internal/rules` 回合引擎中 `lastDrawnTile` 的生命週期：於棄牌（`executeDiscard`）、進入等待摸牌（`enterWaitDraw`）以及吃／碰後進入等待出牌（`enterWaitDiscard`）時，將 `lastDrawnTile` 重設為 `TileInvalid`。
- 維持摸牌（含補花／補槓補牌）、莊家起手第 17 張、以及摸牌後於自身宣告階段按「過」（`SelfDeclarePass`）進入出牌時保留真正本人摸進之 `LastDrawn`。
- 補齊 `internal/rules` 單元與快照隔離測試（驗證棄牌後、吃／碰後 `Private.LastDrawn == TileInvalid` 且絕不外洩對手暗摸牌，並驗證 `SelfDeclarePass` 與立直鎖定摸切不受影響），以及 `internal/tui` 端對端渲染迴歸測試（驗證吃／碰後暗牌嚴格遞增排序且最右張穩定落在 `(15, 45)` 預選位）。

## Capabilities

### New Capabilities

（無）

### Modified Capabilities

- `rules/turn-cycle`: 明確規範回合引擎 `Private.LastDrawn` 之生命週期，要求棄牌、進入 `WaitDraw` 與吃／碰後進入 `WaitDiscard` 時清除 `LastDrawn`（回傳 `TileInvalid`），絕不殘留或外洩他家先前摸進之暗牌；同時於摸牌後放棄自身宣告（`SelfDeclarePass`）進入 `WaitDiscard` 時保留本人摸進牌。

## Impact

- 影響套件：`internal/rules`（[`turn.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn.go)、[`snapshot_test.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/snapshot_test.go)／[`turn_test.go`](file:///home/antigravity/gjchentw/go-qkmj/internal/rules/turn_test.go)）與 `internal/tui`（僅新增迴歸測試，不需改動既有的 [`splitSelfHand`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go) 方案 A 行為）。
- 外部 API、資料庫結構與網路協定皆無破壞性變更；同時修復 `internal/table` 與 `internal/bot` 經由 `HandSnapshotFor` 取得快照時的隱藏資訊外洩問題。
