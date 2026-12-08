# Tasks: 對齊 QKMJ 0.95 四項打牌細節

## 1. 規則層：吃牌副露吃進牌置中與胡牌張記錄（`internal/rules`）

- [x] 1.1 以 TDD 修改 `internal/rules/turn.go`：新增純函式 `orderChowTiles` 使 `ClaimChow` 成立建立之 `MeldChow.Tiles` 固定依 `[較小自家手牌, 吃進之牌, 較大自家手牌]` 排列；於 `internal/rules/turn_test.go` 覆蓋吃最小張、中間張、最大張及 `Meld.BaseTile()`／`Validate()`／快照同步測試後執行 `make test-race` 通過
- [x] 1.2 以 TDD 修改 `internal/rules/scoring.go`：於 `ScoreResult` 新增 `WinTile Tile` 並於 `buildScoreResult` 填入 `ctx.WinTile`；於 `internal/rules/scoring_test.go` 覆蓋放槍胡、自摸、搶槓胡與花牌特胡之 `WinTile` 欄位驗證後執行 `make test-race` 通過

## 2. 畫面渲染：四家吃牌置中與胡牌亮牌贏家新牌位（`internal/tui`）

- [x] 2.1 以 TDD 修改 `internal/tui/render_seats.go`：新增 `winnerRevealTile` 並調整 `renderSelfSeat` 與 `opponentHandCounts`，使放槍胡／搶槓胡與自摸亮牌時將贏家之非花牌 `Score.WinTile` 精確置於贏家獨立新牌位（自己 `(16,45)`、對家 `(0,11)`、下家 `(0,52)`、上家 `(17,2)`），花牌特胡不寫入新牌槽；於 `internal/tui/render_table_test.go` 補齊四家吃牌副露中央張與四家自摸／放槍胡亮牌新牌位測試後執行 `make test-race` 通過

## 3. 會話與按鍵狀態：開局／進牌游標預設最右與副露清空最近出牌框（`internal/tui`）

- [x] 3.1 以 TDD 修改 `internal/tui/model.go` 與 `internal/tui/input.go`：(a) 於 `NewModel`、`attachTable`、`HandStartedEvent`、`discardAtIndex`、`executeSelfDeclareChoice(0)` 與 `syncFromSnapshot`（由非 `PlaySubWaitThrow` 轉入 `PlaySubWaitThrow` 時）將選牌焦點預設至最右端新牌位 `(15,45)`，並確保已處於 `PlaySubWaitThrow` 時背景快照不覆蓋玩家手動 `←`/`→` 移動；(b) 於 `MeldDeclaredEvent` 清空 `m.lastDiscard` 清除右側最近出牌框；於 `internal/tui/model_edge_cases_test.go` 補齊完整互動與邊界測試後執行 `make test-race` 通過

## 4. 全專案品質閘門與規格驗證

- [x] 4.1 執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate align-gameplay-ux-95-details --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
