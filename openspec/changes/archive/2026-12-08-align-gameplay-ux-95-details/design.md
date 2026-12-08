# Design: 對齊 QKMJ 0.95 四項打牌細節

## Context

本變更收斂四項經由上游 `qkmj` 0.95 規格與 C 原版實機截圖比對確認的實戰手感落差：
1. 吃牌副露將吃進之牌置於正中間（`qkmjclient/checkscr.c:387-420`、`play-107-chow-seat{1..4}.txt`）。
2. 每次進入出牌階段（含莊家開局第一手、摸牌、吃碰、自摸放棄與出牌後）選牌游標預設停於最右端新牌位（`qkmjclient/qkmj.c:491`、`cursors.tsv` `play-102-throw-default` `(15,45)`）。
3. 吃／碰／槓成立後清空右側最近出牌框（`screen-matrix:220`、`play-107-chow-seat2.txt`）。
4. 胡牌亮牌時將贏家胡進的非花牌顯示在其獨立新牌位（`screen-matrix:294`）。

## Goals / Non-Goals

- **Goals**：
  - 維持 `internal/rules` 嚴格純函式邊界，單點修正吃牌副露順序與 `ScoreResult.WinTile`。
  - 確保 TUI 四家牌區、右側子框與選牌焦點狀態機在所有路徑（含開局無補花、重連快照、手動左右選牌後快照刷新、自摸／放槍／搶槓／花牌特胡）皆精確且無副作用。
- **Non-Goals**：
  - 不改變 `go-qkmj` 既有刻意差異（立直不透視他家暗手、預檢合法立直棄牌選單、Server-Side TUI、AI／自治／VIP 擴充）。
  - 不變更外部相依或 `table` / `lobby` / `store` 介面。

## Decisions

### Decision 1: 在 `internal/rules/turn.go` 統一排列 `MeldChow.Tiles = [otherLow, claimed, otherHigh]`

- 新增純函式 `orderChowTiles(chow [3]Tile, claimed Tile) []Tile`：
  - 找出 `chow` 中不等於 `claimed` 的兩張暗手牌（因 `chow` 來自 `ComputeChowOptions` 已升冪排序，兩張順序自然為 `otherLow < otherHigh`；若未排序仍保底以 `min`/`max` 排列）。
  - 回傳 `[]Tile{otherLow, claimed, otherHigh}`：
    - 吃最小張（例：5、6 吃 4）→ `[5, 4, 6]`
    - 吃中間張（例：4、6 吃 5）→ `[4, 5, 6]`
    - 吃最大張（例：4、5 吃 6）→ `[4, 6, 5]`
- **相容性確認**：
  - `Meld.BaseTile()` 使用 `slices.Min(m.Tiles)`、`validateChow` 先 clone 再 sort、`meldToGroup` 透過 `BaseTile()` 建構順子、`bot.StateTracker` 以值比對 `t == claimedTile`，全部不受非遞增順序影響。
  - `internal/tui/render_seats.go` 四家副露已對齊原版 `draw_epk(card1, card2, card3)` 索引映射（自家左→右、下家下→上、對家右→左、上家上→下），無須修改座標公式，中央位天然呈現 `Tiles[1]`。

### Decision 2: 統一出牌游標重置於「進入 `PlaySubWaitThrow` 邊緣」與開局／出牌重置點

- 定義常數 `rightmostTileSlot = 99`（或語意化輔助方法 `m.resetTileSelectionToRightmost()`，設為 `99` 並在渲染／同步時自動 clamp 至 `total - 1`）：
  1. `NewModel`、`attachTable`、`HandStartedEvent`、`discardAtIndex`、`DiscardedEvent`（自己出牌）、`handleTileDrawn`、`MeldDeclaredEvent`（自己吃／碰）與 `executeSelfDeclareChoice(0)`（非立直放棄自摸宣告進入出牌）皆呼叫 `m.resetTileSelectionToRightmost()`。
  2. `syncFromSnapshot` 記錄進入前的 `wasWaitThrow := m.playSub == PlaySubWaitThrow`；當快照使 `m.playSub` 由非 `PlaySubWaitThrow` 轉入 `PlaySubWaitThrow` 時，將 `m.selectedTileIdx = max(0, total-1)`；若原本已處於 `PlaySubWaitThrow`，僅做邊界 clamp 而不覆寫玩家手動 `←`/`→` 移動後的游標。
- **效果**：
  - 莊家第 1 局（不論開局有無補花）、第 2+ 局開局、重連直接進入 `PhaseWaitDiscard`、以及每次摸牌／吃碰後，焦點 100% 落在最右端新牌位（莊家開局為 `Q` `(15,45)`）。
  - 玩家出牌前按 `←`/`→` 選牌時，若他家聊天或背景觸發快照刷新，游標絕不會亂跳回最右邊。

### Decision 3: `MeldDeclaredEvent` 清除 `m.lastDiscard`

- 於 `internal/tui/model.go` 的 `applyRulesTurnEvent` 處理 `case rules.MeldDeclaredEvent:` 時，與 `TileDrawnPublicEvent` 一致執行 `m.lastDiscard = nil`。
- 吃／碰／明槓／暗槓／加槓宣告成立後，列 15–17 右側子框立即清空（除非有更高優先序之自宣告子選單或 `6九`）。

### Decision 4: `ScoreResult.WinTile` 驅動四家亮牌之贏家獨立新牌槽

- 在 `internal/rules/scoring.go`：
  - `ScoreResult` 新增 `WinTile Tile` 欄位，於 `buildScoreResult` 填入 `ctx.WinTile`。
- 在 `internal/tui/render_seats.go`：
  - 新增純函式 `winnerRevealTile(state TableRenderState, seat rules.Seat) rules.Tile`：當 `state.Settled != nil && state.Settled.Reason == rules.HandEndWin && state.Settled.Score != nil && state.Settled.Score.Winner == seat` 且 `Score.WinTile.Valid() && !Score.WinTile.IsFlower()` 時回傳 `Score.WinTile`，否則回傳 `rules.TileInvalid`。
  - **自家（`renderSelfSeat`）**：若 `winTile.Valid()`：
    - 若暗手為 17 張（自摸，`len%3 == 2`），將 `winTile` 作為 `lastDrawn` 傳入 `splitSelfHand`，精確把胡進那張抽到 `(16,45)`。
    - 若暗手為 16 張（放槍胡／搶槓胡，`len%3 == 1`），`hand` 排序顯示於主手牌區，並將 `extra = winTile`、`hasExtra = true` 繪於 `(16,45)`（因處於結算疊加層不顯示選牌高亮，代號列依現有規則無反白）。
  - **他家（`opponentHandCounts` 接收 `winTile rules.Tile`）**：
    - 當 `snap.Revealed[seat]` 存在且 `winTile.Valid()`：
      - 若 `len(tiles)%3 == 2`（自摸）：移除一張 `winTile` 後將其餘排序，並把 `winTile` 附加在最後一位作為新牌位（`hasNew = true`），避免僅取排序最大張而誤放他張。
      - 若 `len(tiles)%3 == 1`（放槍胡／搶槓胡）：將既有暗手排序後附加 `winTile` 作為新牌位（`hasNew = true`），使對家 `(0,11)`、下家 `(0,52)`、上家 `(17,2)` 皆準確亮出胡牌張。
    - 七搶一／八仙過海因 `WinTile.IsFlower()`（或無效）不注入新牌槽。

## Risks / Trade-offs

- **既有測試檢查 `MeldChow.Tiles` 順序**：`internal/rules/turn_test.go` 或 `snapshot_test.go` 中若有假設吃最小／最大張仍為遞增順序之斷言，需於 TDD 階段同步檢視並更新為吃進牌置中契約。
- **`ScoreResult` 結構新增欄位**：為純加性欄位，不影響既有不指定 `WinTile` 的 struct literal 測試；`Score()` 呼叫方自動獲得 `WinTile`。
