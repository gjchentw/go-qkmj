# Proposal

## Why

經逐項核對上游 QKMJ 0.95 規格（`qkmj-ux/*`）與實機錄製截圖，發現 `go-qkmj` 在實際對局手感上仍有四處微小但直接影響老玩家直覺與讀牌清晰度的細節落差：吃牌副露未將吃進來的牌擺在正中間、莊家開局（未觸發開局補花）或新局進入出牌階段時選牌焦點未停在最右邊新牌位、吃／碰／槓成立後右側最近出牌框仍殘留剛被拿走的牌，以及放槍胡／搶槓胡亮牌時贏家胡進來的那張牌未顯示在其獨立新牌位。一次補齊這四項細節可讓對局操作與四家牌面回饋完整對齊 QKMJ 0.95 基線。

## What Changes

1. **吃牌副露吃進牌置中（`internal/rules` + `internal/tui`）**：
   - 規則層於 `ClaimChow` 成立建立 `MeldChow` 時，將三張牌依 `[較小自家手牌, 吃進之牌, 較大自家手牌]` 順序排列（吃最小張 `[X+1, X, X+2]`、吃中間張 `[X-1, X, X+1]`、吃最大張 `[X-2, X, X-1]`），透過 `MeldDeclaredEvent` 與 `HandSnapshot` 同步至四家。
   - TUI 四家副露渲染依現有四向索引直接呈現吃進牌於中央位，不影響 `Meld.BaseTile()`、`validateChow()`、拆牌計台與 AI 追蹤。
2. **進入出牌階段選牌焦點預設停最右端新牌位（`internal/tui`）**：
   - 於 `NewModel`、`attachTable`、`HandStartedEvent`、`discardAtIndex`、`executeSelfDeclareChoice(0)`，以及 `syncFromSnapshot` 狀態由非 `PlaySubWaitThrow` 轉入 `PlaySubWaitThrow` 時，一律將 `selectedTileIdx` 設為最右端新牌位（莊家開局第 17 張 `Q`，硬體游標 `(15, 45)`），使莊家與每次進牌皆可直接按 `Enter`/`Space` 打出新牌；同時在已處於 `PlaySubWaitThrow` 期間背景快照刷新 MUST 保留玩家手動按 `←`/`→` 移動後的游標位置。
3. **副露宣告成立後清空右側最近出牌框（`internal/tui`）**：
   - `Model` 收到 `MeldDeclaredEvent` 時立即清空 `lastDiscard`，使列 15–17 右側子框不再殘留已被吃／碰／槓走的最近出牌提示。
4. **胡牌亮牌時將贏家胡牌張顯示於新牌位（`internal/rules` + `internal/tui`）**：
   - `rules.ScoreResult` 新增 `WinTile Tile` 欄位（由 `ScoreContext.WinTile` 帶入，向下相容）。
   - TUI 亮牌渲染四家手牌（含自己與上／對／下三家）時，針對胡牌者之非花牌 `Score.WinTile`：自摸時將該張自暗手抽出置於獨立新牌位（其餘 16 張排序），放槍胡／搶槓胡時將 16 張排序暗手置於主手牌區並把 `WinTile` 繪於贏家獨立新牌位；七搶一／八仙過海花牌特胡不額外寫入手牌新牌槽。

## Capabilities

### New Capabilities
<!-- 無新增獨立 capability，皆為既有規則與 TUI 能力之 0.95 細節對齊 -->

### Modified Capabilities
- `rules/claim-arbitration`: 明定吃牌副露三張牌順序為 `[較小自家手牌, 吃進之牌, 較大自家手牌]`。
- `rules/scoring`: 於 `ScoreResult` 胡牌結果中攜帶 `WinTile`（胡牌張）供呈現層亮牌定位使用。
- `tui/table-canvas`: 明定四家吃牌副露中央張呈現吃進之牌、吃／碰／槓成立後清空右側最近出牌框，以及胡牌亮牌（含自摸與放槍／搶槓）時將贏家之非花牌胡牌張繪於其獨立新牌位。
- `tui/shell-and-inputs`: 明定每次進入出牌階段（含莊家開局第一手、摸牌、吃碰、自摸宣告放棄與出牌後）選牌焦點預設停於最右端新牌位 `(15, 45)`，並於出牌中背景快照刷新時保留玩家手動移動之游標位置。

## Impact

- 受影響套件與檔案：
  - `internal/rules/turn.go`、`internal/rules/turn_test.go`
  - `internal/rules/scoring.go`、`internal/rules/scoring_test.go`
  - `internal/tui/render_seats.go`、`internal/tui/render_table_test.go`
  - `internal/tui/model.go`、`internal/tui/input.go`、`internal/tui/model_edge_cases_test.go`
- 不新增外部相依、不破壞任何分層不變量（`internal/rules` 仍為純函式），且 `ScoreResult.WinTile` 為純加性欄位。
