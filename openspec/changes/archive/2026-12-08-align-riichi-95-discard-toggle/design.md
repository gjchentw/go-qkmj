# Design: 對齊 QKMJ 0.95 聽牌宣告流程（手牌區按 5 切換＋出牌附帶宣告）

## Context

詳見 `proposal.md` 的動機說明。既有架構中：
- `internal/rules` 採純函式有限狀態機（`TurnEngine`），目前將立直放在 `PhaseWaitSelfDeclare` 透過 `SelfDeclarePromptEvent{CanRiichi, RiichiDiscardTiles}` 與 `SelfDeclareRiichi` 運作，導致每手進聽（含吃碰後）都強迫先進入動作列；
- `internal/tui` 複用列 15–17 的 13 欄右側子框繪製 `SubChoiceRiichi`，每張棄牌佔 5–6 欄，超過 2 張候選即截斷爆版；
- `internal/bot` 透過 `BoardView` 嚴格遵循公平視角（已具備 `Concealed`、`OwnMelds`、`SelfRiichi`、`PassedWin`、`DrawableRemaining`），於 `BuildSelfDeclareRequest` 產出立直選項。

本設計將聽牌宣告完整遷回 QKMJ 0.95 原版之「出牌附帶宣告（`ActionDiscard{DeclareRiichi: true}`）＋手牌區按 `5` 切換待確認」模式，同時維持 `go-qkmj` 的公平版隱藏資訊邊界（立直絕不揭露他家暗手）。

## Goals / Non-Goals

**Goals:**
- 以型別邊界消除二義性：規則層僅保留單一合法立直入口 `ActionDiscard{Tile, DeclareRiichi: true}`，並透過 `PlayerAction.Validate()` 拒絕非出牌動作攜帶 `DeclareRiichi: true`。
- 完整對齊 QKMJ 0.95p5 `qkmj-rules/ready-declaration` 與 `qkmj-ux/ready-declaration`：
  - 摸牌／吃碰後不因聽牌打斷出牌節奏；
  - 出牌階段按 `5` 切換待確認「聽」反白、直接在手牌 `A`–`Q` 選打任意牌；
  - 自身宣告（自摸／暗槓／加槓／九么九）模式按 `5` 視同放棄自身宣告並切換為待確認聽牌；
  - 出牌後宣告無效時牌照常打出並僅私下通知當事人 `RiichiRejectedEvent`。
- 維持 `internal/bot`（本機啟發式與 Google Decisions API）既有立直戰術品質（門清且有效進張 `ukeire >= 4`），無任何公平性退化。
- 一併消除 `SubChoiceKong`（多組槓）在 13 欄子框內的截斷風險。

**Non-Goals:**
- 不開放 0.95 原版「立直後偷看三家暗手」行為（持續堅守 `AGENTS.md` 公平遊戲不變量）。
- 不變更立直／天聽計台規則（門清立直 1 台、首輪未中斷天聽 8 台、副露聽牌鎖定摸切不計立直台，見 `rules/scoring`）。
- 不變更系統自動摸打（`internal/table` auto-play）與四家立直棒渲染座標。

## Decisions

### 1. 規則動作與事件契約：移除 `SelfDeclareRiichi`，改用 `ActionDiscard.DeclareRiichi` 與 `RiichiRejectedEvent`

- **決定**：
  - `PlayerAction` 新增 `DeclareRiichi bool`；`PlayerAction.Validate()` 在 `Kind != ActionDiscard && DeclareRiichi` 時回傳 `ErrInvalidAction`。
  - 新增錯誤哨兵 `ErrAlreadyRiichi = errors.New("seat has already declared riichi")`。
  - 移除 `SelfDeclareRiichi`、`SelfDeclarePromptEvent.CanRiichi` 與 `SelfDeclarePromptEvent.RiichiDiscardTiles`（`SelfDeclareKind` 為純進程內列舉，無持久層相容負擔）。
  - 新增純函式 `IsTenpai(concealed []Tile, melds []Meld) bool`（與 `FindRiichiDiscardTiles` 共用核心 `hasAnyWinningTile` 計數檢查，避免重複邏輯）。
  - 新增私有事件 `RiichiRejectedEvent{Seat Seat}`（`AudiencePrivate`, `TargetSeat() == Seat`）。
- **事件順序（`applyDiscard`）**：
  1. 若 `e.riichi[seat]` 且 `action.DeclareRiichi` → 回傳 `ErrAlreadyRiichi`（狀態不變）。
  2. 若 `e.riichi[seat]` 且 `action.Tile != e.lastDrawnTile` → 回傳 `ErrRiichiLocked`。
  3. 驗證 `action.Tile` 在 `e.concealed[seat]` 內（否則 `ErrTileNotInHand`）。
  4. 於改寫 `e.hasDiscarded[seat]` **之前**先擷取 `firstRound := !e.anyMeldDeclared && !e.hasDiscarded[seat]`，再移除該牌並完成一般出牌狀態更新與產生 `DiscardedEvent`。
  5. 若 `action.DeclareRiichi`：
     - 檢查 `!e.passedWin[seat] && e.wall.DrawableRemaining() > 0 && !e.pendingFourKongsDraw && IsTenpai(e.concealed[seat], e.melds[seat])`；
     - 成立：設 `e.riichi[seat] = true`、`e.tianTing[seat] = firstRound`，緊接在 `DiscardedEvent` 後附上公開 `RiichiDeclaredEvent{Seat: seat, IsTianTing: firstRound}`；
     - 不成立：不更動 `e.riichi`，緊接在 `DiscardedEvent` 後附上私有 `RiichiRejectedEvent{Seat: seat}`。
  6. 接續建立出牌宣告視窗（`buildDiscardClaimWindow`）或推進下一回合（`advanceAfterNoClaim`）。
- **替代方案考量**：
  - *保留 `SelfDeclareRiichi` 並存*：會造成兩套宣告路徑與雙重驗證邏輯，且仍會打斷進聽玩家的出牌節奏，違反「消除多餘分支」設計原則，故不採用。

### 2. AI 決策層：移至 `BuildDiscardRequest` 與 `HeuristicPolicy.decideDiscard`

- **決定**：
  - `BuildSelfDeclareRequest` 與 `HeuristicPolicy.decideSelfDeclare` 移除立直相關程式碼。
  - `BuildDiscardRequest(view, includeHints)` 在 `!view.SelfRiichi && !view.PassedWin && view.DrawableRemaining > 0 && isConcealedOwnMelds(view.OwnMelds)` 時，使用 `rules.FindRiichiDiscardTiles(view.Concealed, ownMeldsToRules(view.OwnMelds))` 計算合法立直棄牌集合，並在 `DecisionRequest.Options` 中為每張可立直棄牌額外加入 `Key: "riichi_" + tileASCIIKey(t)`、`Label: "打出<牌>並宣告聽牌"`、`Action: ActionDiscard{Seat, Tile: t, DeclareRiichi: true}`。
  - `HeuristicPolicy.decideDiscard(req)` 先檢查 `req.Options` 中 `Action.DeclareRiichi == true` 之候選，若存在 `Ukeire >= 4` 者則優先取進張最高者宣告立直；否則走原有一般棄牌評分。
  - 所有資料完全來自 AI 自身 `BoardView`，維持 100% 公平資訊隔離。

### 3. TUI 狀態機與按鍵：`Model.pendingRiichi` 與 95p5 按鍵流

- **決定**：
  - 於 `Model` 新增 `pendingRiichi bool`（純前端本機待確認旗標，於 `TableRenderState.PendingRiichi` 傳給畫布渲染器）；移除 `SubChoiceRiichi`、`startOrSubmitRiichi` 與 `ActionBarState.CanRiichi`。
  - **`ModePlay`（`handlePlayKey`）**：
    - 處於 `PlaySubWaitThrow` 且 `!m.isSelfRiichi()` 時，按 `'5'` 切換 `m.pendingRiichi = !m.pendingRiichi`（游標留在原手牌位置不跳動）。
    - `discardAtIndex` 讀取並立即清零 `m.pendingRiichi`，將其寫入 `ActionDiscard{DeclareRiichi: declareRiichi}`。
    - 於 `PlaySubWait`、`PlaySubWaitDraw` 或已立直時，按 `'5'` 無作用。
  - **`ModeAction`（`availableActionIndices` / `executeSelfDeclareChoice`）**：
    - 當 `m.pendingSelf != nil && !m.isSelfRiichi()`（自身宣告視窗，例如自摸／暗槓／加槓／九么九），將 `5` 納入可選動作（動作列列 14 之「聽」於未待確認時不預先反白，避免無謂暗示；按 `5` 或移至 `5` 按 `Enter`/`Space` 皆有效）：
      - 執行 `m.finishActionMode()`、進入 `m.playSub = PlaySubWaitThrow`、`m.resetTileSelectionToRightmost()`、設定 `m.pendingRiichi = true`，並送出 `ActionSelfDeclare{SelfDeclare: SelfDeclarePass}`。
      - 若當時 `CanSelfWin == true`，規則層受理 `SelfDeclarePass` 會自動記為過水，玩家隨後帶 `DeclareRiichi: true` 出牌即依規則收到 `RiichiRejectedEvent`，完整重現 95p5「詢問自摸時按 5」行為。
    - 當 `m.pendingClaim != nil`（他家出牌宣告視窗），`5` 不列入可用動作，按 `5` 無效。
  - **清理時機**：`attachTable`、`detachTable`、`HandStartedEvent`、`HandSettledEvent`、`MatchAbortedEvent`、`SettlementFailedEvent`、`DiscardedEvent`（self）、`RiichiDeclaredEvent`（self）與 `RiichiRejectedEvent`（self）皆重置 `m.pendingRiichi = false`。
  - **渲染回饋**：
    - `actionBarAvailability`：`avail[5] = noOverlay && (state.PendingRiichi || selfRiichi)`。
    - 收到私有 `rules.RiichiRejectedEvent`（`e.Seat == m.viewerSeat`）：清除 `m.pendingRiichi = false` 並呼叫 `m.appendMessage("你目前沒有聽牌，聽牌宣告無效。", true, false)`。

### 4. 右側子框多組槓滑動視窗（`renderSubChoiceLabels`）

- **決定**：
  - `SubChoiceChow` 維持精確的 `col = 61 + 4*k` 佈局（最多 3 組永不溢位）。
  - `SubChoiceKong` 在總顯示寬度超過可用寬度（`13` 欄，欄 61–73）時，以 `sc.Selected` 決定可視起始索引（從選中項起或包含選中項之連續切片，確保選中項與游標恆完整落在欄 61–73 內），並在未顯示全部選項的左／右端以緊湊指示或不截斷選中項方式呈現。

## Risks / Trade-offs

- **[Risk] 既有測試中大量使用 `SelfDeclareRiichi` 與等待 `SelfDeclarePromptEvent{CanRiichi: true}`**
  → Mitigation：在 `tasks.md` 明確逐層更新 `internal/rules/turn_95p3_test.go`、`internal/table/autoplay_test.go`、`internal/bot/*_test.go`、`internal/tui/*_test.go`，以完整 `make test-race` 驗證零遺漏。
- **[Risk] `ModeAction` 自身宣告時若玩家尚未按下 `5`，列 14 「聽」不反白，玩家移游標至 `5` 時如何辨識？**
  → Mitigation：列 13 數字 `'5'` 在游標移到 `5` 時會反白粗體且硬體游標停在 `(13, 74)`，雙重指示明確無誤；且平時不反白列 14 「聽」才不會讓玩家誤以為已經進入待確認或已宣告聽牌（與 `qkmj-ux/ready-declaration` 三態定義完全一致）。
- **[Risk] 規則端 `DiscardedEvent` 與 `RiichiDeclaredEvent` 的順序改變（從先立直再出牌改為先出牌再立直）是否影響 `table` auto-play 或 `bot` 事件追蹤？**
  → Mitigation：逐一檢查 `internal/table/actor.go`（僅在整個 `Apply` 回傳之事件批次處理完後才觸發 `scheduleAutoPlayIfNeeded`）與 `internal/bot/state.go`（分別處理 `DiscardedEvent` 與 `RiichiDeclaredEvent`，彼此無順序耦合），並以 `autoplay_test.go` 與端對端測試驗證。
