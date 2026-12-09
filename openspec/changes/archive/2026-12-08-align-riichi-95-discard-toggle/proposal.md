# Proposal: 對齊 QKMJ 0.95 聽牌宣告流程（手牌區按 5 切換＋出牌附帶宣告）

## Why

目前 `go-qkmj` 將立直（聽牌宣告）設計在出牌前的 `PhaseWaitSelfDeclare` 並複用右側列 15–17 的 13 欄子框列出棄牌候選（如 `1二筒 2三筒 3四筒 4五筒`），超過 2 張可聽棄牌即超出框寬被截斷，且玩家手牌每輪進聽都會被迫先在動作列按 `0`（無）才能正常出牌。改採 QKMJ 0.95 原版流程（出牌時按 `5` 切換待確認「聽」、直接在 17 張手牌 `A`–`Q` 選牌打出並由規則端驗證）可徹底根除子框溢位並恢復零干擾的原版打牌節奏。

## What Changes

- **規則層出牌附帶宣告聽牌（`internal/rules`）**：
  - **BREAKING（內部 Go 型別）**：於 `PlayerAction` 新增 `DeclareRiichi bool`（僅 `ActionDiscard` 合法），並移除 `SelfDeclareRiichi`、`SelfDeclarePromptEvent.CanRiichi` 與 `SelfDeclarePromptEvent.RiichiDiscardTiles`。
  - 新增純函式 `IsTenpai(concealed, melds)` 與私有事件 `RiichiRejectedEvent{Seat}`。
  - 摸牌後與吃／碰後不再因聽牌而進入 `PhaseWaitSelfDeclare`；於 `WaitDiscard` 收到 `ActionDiscard{DeclareRiichi: true}` 時先完成出牌再驗證是否符合聽牌宣告條件（非過水、可摸張數 > 0、非四槓和待決且剩餘暗手聽牌）：成立則公開 `RiichiDeclaredEvent`（含首輪未中斷 `IsTianTing`）並鎖定後續摸切；不成立則牌照常打出並僅私下送出 `RiichiRejectedEvent`；已立直者重複宣告則拒絕並維持狀態不變。
- **AI 決策層改於出牌階段評估立直（`internal/bot`）**：
  - `BuildSelfDeclareRequest` 移除 `self_riichi_*` 選項；改於 `BuildDiscardRequest`（未立直、非過水、門清且可摸張數 > 0 時）以本機 `rules.FindRiichiDiscardTiles` 產生 `riichi_<tile>` 候選（對應 `ActionDiscard{Tile, DeclareRiichi: true}`），`HeuristicPolicy.decideDiscard` 保留既有的 `ukeire >= 4` 立直策略。
- **TUI 完整對齊 0.95 聽牌按鍵與畫面（`internal/tui`）**：
  - 移除 `SubChoiceRiichi` 與 `startOrSubmitRiichi`；於 `Model` 新增本地待確認狀態 `pendingRiichi`。
  - `ModePlay` 出牌階段（`PlaySubWaitThrow` 且未立直）按 `5` 切換 `pendingRiichi`（`(14,74)`「聽」反白，再按 `5` 取消），游標保留在手牌 `A`–`Q` 上，照常左右選牌或字母鍵出牌即附帶 `DeclareRiichi: true`。
  - `ModeAction` 自身宣告期間（未立直）按 `5` 或選「聽」確認視同先送 `SelfDeclarePass`（若可自摸則依規則進入過水）並切換至出牌待確認聽牌；他家出牌宣告視窗按 `5` 無作用。
  - 收到私有 `RiichiRejectedEvent` 時清除待確認「聽」反白並於左下訊息區提示「你目前沒有聽牌，聽牌宣告無效。」。
  - 同步為右側子框 `SubChoiceKong`（多組暗槓／加槓）加上依選中項之滑動顯示視窗，避免極端多槓情況下選中項遭截斷。

## Capabilities

### New Capabilities

<!-- 無新增能力，全部屬於既有規格之行為對齊 -->

### Modified Capabilities

- `rules/game-model`: 玩家動作詞彙改為「出牌可附帶宣告聽牌」並自自身宣告移除立直；私有資訊移除可立直棄牌提示並納入宣告無效私有通知
- `rules/turn-cycle`: 自身宣告不再因聽牌觸發；改於 `WaitDiscard` 出牌附帶驗證聽牌宣告，成立公開 `RiichiDeclaredEvent`、無效則出牌照常並私下通知 `RiichiRejectedEvent`
- `tui/table-canvas`: 動作列「聽」三態改為常態／出牌待確認反白／宣告成立常駐反白；左下訊息區處理 `RiichiRejectedEvent` 私有說明；右側子框移除 `SubChoiceRiichi` 並為多組槓提供無截斷滑動顯示
- `tui/shell-and-inputs`: 實作 0.95 出牌按 `5` 切換待確認聽牌、手牌 `A`–`Q` 直接出牌附帶宣告，以及自身宣告模式按 `5` 視同放棄自身宣告並進入待確認聽牌

## Impact

- 影響套件與檔案：
  - `internal/rules`: `action.go`, `decompose.go`, `events.go`, `snapshot.go`, `turn.go` 與對應單元測試（含 `turn_95p3_test.go`）
  - `internal/table`: `autoplay_test.go`（更新測試中宣告立直改送 `ActionDiscard{DeclareRiichi: true}`）
  - `internal/bot`: `heuristic.go`, `heuristic_test.go`, `bot_test.go`, `google_client_test.go`（若有引述 `SelfDeclareRiichi`）
  - `internal/tui`: `model.go`, `input.go`, `render_table.go`, `model_test.go`, `model_edge_cases_test.go`, `render_table_test.go`
- 層級與不變量：`internal/rules` 維持純函式無 I/O；立直維持公平版不揭露他家暗手；不影響資料庫結構或外部網路協定。
