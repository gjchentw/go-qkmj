# Tasks: 對齊 QKMJ 0.95 聽牌宣告流程（手牌區按 5 切換＋出牌附帶宣告）

## 1. 規則層：出牌附帶宣告聽牌與無效私有通知（`internal/rules`）

- [x] 1.1 以 TDD 修改 `internal/rules/action.go`、`internal/rules/decompose.go`、`internal/rules/events.go` 與 `internal/rules/snapshot.go`：於 `PlayerAction` 新增 `DeclareRiichi bool` 並於 `Validate()` 拒絕非 `ActionDiscard` 攜帶 `DeclareRiichi`；移除 `SelfDeclareRiichi` 與 `SelfDeclarePromptEvent.CanRiichi`/`RiichiDiscardTiles`；新增純函式 `IsTenpai` 與私有事件 `RiichiRejectedEvent`；更新對應測試（`action_test.go`、`decompose_test.go`、`events_test.go`）後執行 `go test -race ./internal/rules` 驗證編譯與基礎單元測試通過
- [x] 1.2 以 TDD 修改 `internal/rules/turn.go`：新增 `ErrAlreadyRiichi`；移除 `buildSelfDeclarePrompt` 與 `enterPostMeldTurn` 的聽牌觸發（摸牌／吃碰後不再因聽牌進入 `PhaseWaitSelfDeclare`）；於 `applyDiscard` 實作先出牌再判定聽牌宣告（成立公開 `RiichiDeclaredEvent` 含首輪未中斷 `IsTianTing` 並鎖定摸切；打錯牌／過水中／可摸為 0／四槓待決則出牌照常並私下送出 `RiichiRejectedEvent`；已立直重送宣告回傳 `ErrAlreadyRiichi`）；更新並補齊 `internal/rules/turn_95p3_test.go` 後執行 `go test -race ./internal/rules` 通過

## 2. 牌桌自動摸打與 AI 決策適配（`internal/table`、`internal/bot`）

- [x] 2.1 更新 `internal/table/autoplay_test.go`（改以 `ActionDiscard{Tile, DeclareRiichi: true}` 宣告立直，並驗證立直成立後系統自動摸打與過水相公流程皆維持不變）並執行 `go test -race ./internal/table` 通過
- [x] 2.2 以 TDD 修改 `internal/bot/heuristic.go` 與 `internal/bot/state.go`（移除 `BuildSelfDeclareRequest` / `decideSelfDeclare` 的立直分支；於 `BuildDiscardRequest` 在未立直、非過水、門清且可摸張數 > 0 時以 `rules.FindRiichiDiscardTiles` 產生 `riichi_<tile>` 候選對應 `ActionDiscard{DeclareRiichi: true}`，並於 `HeuristicPolicy.decideDiscard` 保留 `ukeire >= 4` 立直策略）；更新並補齊 `internal/bot/heuristic_test.go` 與 `internal/bot/bot_test.go` 後執行 `go test -race ./internal/bot` 通過

## 3. TUI 0.95 聽牌按鍵流、宣告無效提示與多槓滑動子框（`internal/tui`）

- [x] 3.1 以 TDD 修改 `internal/tui/model.go`、`internal/tui/input.go` 與 `internal/tui/render_table.go`：(a) 新增 `pendingRiichi bool` 與 `TableRenderState.PendingRiichi`，移除 `SubChoiceRiichi`、`startOrSubmitRiichi` 與 `ActionBarState.CanRiichi`；(b) `ModePlay` 出牌階段（`PlaySubWaitThrow` 且未立直）按 `5` 切換 `pendingRiichi` 並維持游標於手牌 `A`–`Q`，出牌時帶入 `DeclareRiichi` 並清空；(c) `ModeAction` 自身宣告（未立直）按 `5` 或選「聽」送出 `SelfDeclarePass` 並切至出牌待確認聽牌，他家宣告視窗按 `5` 無效；(d) 處理 `RiichiRejectedEvent` 清除 `pendingRiichi` 並顯示「你目前沒有聽牌，聽牌宣告無效。」；(e) 為 `SubChoiceKong` 加入依選中項滑動之可視視窗避免多槓截斷；於 `model_test.go`、`model_edge_cases_test.go` 與 `render_table_test.go` 補齊完整測試後執行 `make test-race` 通過

## 4. 全專案品質閘門與規格驗證

- [x] 4.1 執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate align-riichi-95-discard-toggle --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
