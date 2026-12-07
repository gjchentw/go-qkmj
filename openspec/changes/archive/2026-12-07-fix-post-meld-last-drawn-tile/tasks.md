# Tasks

## 1. 規則引擎 `LastDrawn` 生命週期修正（TDD）

- [x] 1.1 在 `internal/rules/snapshot_test.go` 新增失敗測試（RED），涵蓋：吃牌與碰牌進入 `PhaseWaitDiscard` 後（含吃／碰者手牌持有與前一家暗摸牌同款牌之情境），吃／碰者與其餘三家之 `HandSnapshotFor(seat).Private.LastDrawn` 皆須為 `TileInvalid`；棄牌進入 `PhaseWaitClaims` 當下四家 `Private.LastDrawn` 皆為 `TileInvalid`；以及摸牌觸發 `PhaseWaitSelfDeclare` 後選擇 `SelfDeclarePass` 進入 `PhaseWaitDiscard` 仍須保留本人 `LastDrawn`。執行 `go test ./internal/rules/...` 確認紅燈重現問題。
- [x] 1.2 在 `internal/rules/turn.go` 之 `executeDiscard`、`enterWaitDraw` 與 `enterWaitDiscard` 清除 `e.lastDrawnTile = TileInvalid`（GREEN），並執行 `make test-race` 確認全專案測試（含立直、自摸、暗槓、加槓與新增快照隔離測試）全數通過。

## 2. TUI 吃／碰後手牌排序端對端迴歸測試

- [x] 2.1 在 `internal/tui/render_table_test.go` 新增整合 `rules.MatchEngine`／`rules.TurnEngine` 快照的迴歸測試：模擬上家摸進一張與自己手牌重複之中間牌後打出可吃／可碰之牌，自己吃或碰後渲染 `RenderTableCanvas` 並驗證手牌由左至右嚴格遞增排序、最右邊 `(15, 45)` 預選格為排序最後一張牌而非上家暗摸牌，執行 `make test-race` 確認通過。

## 3. 整合驗證與品質閘門

- [x] 3.1 執行 `make check`、`GOWORK=off make check` 與 `make coverage-check`，並針對完整 `git diff` 完成 5 軸程式碼審查（Correctness、Readability、Architecture、Security、Performance），確保零阻塞問題。

## Workflow follow-up

- 實作並通過所有品質閘門後，執行 spec 同步與歸檔（`openspec archive`）。
