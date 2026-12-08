# Design: 對齊 QKMJ 0.95 立直／宣告聽牌視覺、自動摸打與規則邊界

## Context

`go-qkmj` 已在 `internal/rules` 具備基礎公平版立直／天聽判定、過水旗標與計台，並透過嚴格單向分層（`rules` 純 FSM → `table` Single-Owner Actor → `tui` 80×24 Cell-Buffer `Canvas` 與 `bot` 統一 `Player` 介面）維持零競態與隱藏資訊隔離（見 `proposal.md`）。

本次設計須在**不破壞現有架構不變量**的前提下完成 0.95 視覺、自動摸打與規則對齊：
- `internal/rules` MUST 維持純函式、零 goroutine、零通道、零系統時鐘。
- `AGENTS.md` 不變量 #2（Hidden Information Isolation）MUST 維持：立直後絕不揭露他家暗手或暗槓牌面。
- `internal/tui` MUST 在 Narrow UTF-8（預設）、Wide CJK 與 Pure ASCII 三種字元寬度模式與四階色彩（含 `NO_COLOR`）下維持 78 欄對齊與可辨識性。

## Goals / Non-Goals

**Goals:**
- 以純規則層單步轉移支援吃／碰後預先提示宣告聽牌、過水中禁宣告、D12 過水解除與 D13 台型排序。
- 在 `internal/table` 透過非阻塞 Actor 計時器驅動已宣告聽牌玩家之系統自動摸打，保留視覺節奏並確保關桌／聊天／`/kick` 零阻塞與零洩漏。
- 在 `internal/tui` 實作 0.95 六項動作列（左移一欄）、四家三模式雙欄自適應立直棒與宣告／相公訊息回饋。
- 協調 `internal/bot` 在自動摸打與副露宣告下的行為，避免競態與無台鎖牌。

**Non-Goals:**
- 不實作 0.95m 的「立直後看其他三家暗手」（本專案已拍板採公平版方案 A）。
- 不改採「盲按 `5` 後出牌再判無效」的操作流（維持預先提示 `CanRiichi` + `RiichiDiscardTiles`）。
- 不變動資料庫 schema、結算帳務公式或網路傳輸層。

## Decisions

### D1. 規則層：吃碰後宣告、過水解除（D12）與台型順序（D13）

1. **放寬 `FindRiichiDiscardTiles` 與吃碰後預先提示**：
   - `internal/rules/decompose.go` 的 `FindRiichiDiscardTiles(concealed, melds)` 移除 `m.Kind.BreaksConcealed()` 的早退限制，只要副露合法且張數守恆即計算所有打出後構成聽牌的棄牌。
   - `internal/rules/turn.go` 新增 `enterPostMeldTurn(seat)`，由 `resolveDiscardClaim` 在 `ClaimPong` 與 `ClaimChow` 完成後呼叫：若 `e.wall.DrawableRemaining() > 0 && !e.riichi[seat] && !e.passedWin[seat] && !e.pendingFourKongsDraw`，計算 `FindRiichiDiscardTiles`；若非空則進入 `PhaseWaitSelfDeclare` 僅提供 `CanRiichi`（`CanSelfWin=false`、`CanNineTerminals=false`、無槓），否則進入 `enterWaitDiscard(seat)`。
   - `buildSelfDeclarePrompt` 亦加上 `!e.passedWin[seat]` 守衛，確保過水中不提供且拒絕 `SelfDeclareRiichi`。
   - **替代方案**：在 `PhaseWaitDiscard` 讓 `ActionDiscard` 附帶 `DeclareReady` 布林旗標。否決理由：與已拍板之「維持預先提示」衝突，且需改動所有現有 `SelfDeclarePromptEvent` 與 TUI/Bot 契約。

2. **D12 一般過水解除時機**：
   - 於 `TurnEngine.enterSelfCheck(seat, drawnTile, fromDraw)` 先計算 `canOfferSelfWin := !e.passedWin[seat] && canWinNow`（保證過水中摸進的當張牌絕不提供自摸），隨後若 `fromDraw && e.passedWin[seat] && !e.riichi[seat]`，無條件設 `e.passedWin[seat] = false` 並發出 `PassedWinChangedEvent{Seat: seat, Passed: false}`。
   - 效果：前一手放棄放槍過水 → 下一輪摸進任一非花牌時該張不自摸且隨即解除過水；剛放棄自摸過水 → 尚未再摸下一張非花牌，故本回合仍維持過水（亦不可宣告聽牌）；已立直者 `e.riichi[seat] == true` 永不清除（永久相公）。

3. **D13 `ScoreResult.Fans` 顯示順序**：
   - 將 `internal/rules/scoring.go` 的 `appendDealerFans` 拆為 `appendDealerBaseFan`（開頭附加「莊家 1 台」）與 `appendDealerStreakFan`（結尾附加「連Ｎ拉Ｎ」）。
   - `evaluateDecomposition` 依序附加：基本台（莊家、門清／自摸／門清自摸）→ 情境台（不含立直／天聽）→ 風牌 → 三元／字一色 → 花牌 → 順子 → 刻槓 → 花色么九 → **立直／天聽（僅 `f.isConcealed`）** → **連Ｎ拉Ｎ**。
   - `scoreFlowerWin` 同步改為「莊家 → 七搶一／八仙過海 → 連Ｎ拉Ｎ」。

### D2. Table Actor 非阻塞系統自動摸打（符合 0.95 D10）

- **職責歸屬**：維持 `rules.TurnEngine` 單步純狀態機不變，由 `Table` Actor 作為系統代理對已宣告聽牌座位執行 `ActionDraw` 與 `ActionDiscard(lastDrawn)`（`thinkElapsed = 0`）。
  - **替代方案**：在 `TurnEngine` 內部迴圈一次跑完所有連續自動摸打。否決理由：四家都立直時單一 `Apply()` 會一口氣噴出上百個事件至流局，TUI 畫面瞬間跳過毫無摸切過程感，且容易觸發慢消費者緩衝滿載。
- **非阻塞計時器設計（`golang-concurrency` + `golang-design-patterns`）**：
  - 新增建構期 Functional Option `WithAutoPlayDelay(d time.Duration) Option`（驗證 `d < 0` 回傳 `ErrInvalidConfig`，預設 `DefaultAutoPlayDelay = 250 * time.Millisecond`）。
  - Actor 私有欄位維護 `autoPlayTimer *time.Timer` 與 `autoPlayCh <-chan time.Time`，納入 `Table.run(ctx)` 主 `select` 迴圈；任何時候觸發 `Stop`／中止／解散皆於 `defer` 呼叫 `stopAutoPlayTimer()`，零額外 goroutine、絕不阻塞 `cmdCh`。
  - 當 `autoPlayDelay == 0`（單元測試與高速模擬）時，`reconcileAutoPlay` 以有界迴圈（上限 `maxAutoPlaySteps = 512`）直接同步推進至需玩家決策或本局結束；當 `autoPlayDelay > 0` 時，每次事件處理後排程單步計時器，觸發後推進一步並再次 `reconcileAutoPlay`。
- **事件抑制與競態防護**：
  - 新增哨兵錯誤 `ErrRiichiAutoPlay`：若已宣告聽牌座位手動送出 `ActionDraw` 或 `ActionDiscard`，`handleSubmitAction` 直接拒絕回傳 `ErrRiichiAutoPlay`（`ActionSelfDeclare`、`ActionClaim`、`ActionReadyNextHand` 正常放行）。
  - `routeSingleRulesEvent` 若遇 `rules.DrawPromptEvent` 且該目標座位已宣告聽牌，則抑制投遞，避免人類介面閃出「摸牌」或 Bot 嘗試送出手動摸牌。

### D3. TUI 六項動作列、四家立直棒與三模式雙欄自適應

1. **動作列左移一欄（`renderActionBar` & `renderRightSubBox`）**：
   - 列 13–14 繪製 6 項：`col = 59 + 3*i`（欄 59, 62, 65, 68, 71, 74），對應 `0..5` 與 `無 吃 碰 杠 胡 聽`。
   - 項目 `5`（「聽」）三態：常態（無反白）、可用反白（`OverlayNone && Active && CanRiichi`）、已宣告常駐反白（`OverlayNone && Snapshot.Riichi[ViewerSeat]`）。
   - 列 15–17 右下子框優先序 2 改為僅於 `CanNineTerminals` 顯示 `6九`（位於 `(16, 61)`）；多張立直棄牌選擇仍複用 `SubChoiceRiichi` 於列 15–17 子框呈現。
   - `ActionBarState.Selected` 為 `0..5` 時游標位於 `(59 + 3*sel, 13)`；為 `6` 時游標位於 `(61, 16)`。

2. **四家立直棒字形與配色（`glyphs.go` + `render_seats.go`）**：
   - `GlyphSet` 新增四個 2 欄字串：`RiichiSelf`、`RiichiRight`、`RiichiTop`、`RiichiLeft`：

| 座位 | 座標（暗手 `n` 張，`i = 0..n-1`） | Narrow UTF-8（2 欄） | Wide CJK（2 欄） | Pure ASCII（2 欄） | 色彩樣式（有色 / 無色） |
| :--- | :--- | :---: | :---: | :---: | :--- |
| 自家（下） | `(15, 12+2*(16-n+i))` | `▂▂` | `▂` | `==` | 黑字紅底 / 反白粗體 |
| 下家（右） | `(17-(16-n+i), 50)` | `▊ ` | `▊` | `||` | 紅字預設底 / 粗體 |
| 對家（上） | `(2, 44-2*(16-n+i))` | `▄▄` | `▄` | `==` | 紅字預設底 / 粗體 |
| 上家（左） | `(16-n+i, 6)` | ` ▎` | `▎` | `||` | 黑字紅底 / 反白粗體 |

   - `isAmbiguousBoxRune` 補入 `'▂'`, `'▊'`, `'▄'`, `'▎'`，確保 Wide CJK 模式下單字元寬度恆為 2 欄；Narrow UTF-8 模式下左右立直棒（` ▎` 貼欄 7 對 `▊ ` 貼欄 50）與副露括號呈精確鏡像對稱，且四家座標與所有副露括號零重疊。
   - 自家已宣告聽牌時，`renderSelfSeat` 跳過 `A..P` 字母改繪立直棒並在 `(15, 45)` 寫入固定 `'A'`，`renderSelfExtraSlot` 跳過 `PlaySubWaitDraw` 之「摸牌」徽章；`handlePlayKey` 與 `TileDrawnEvent` 在 `isSelfRiichi()` 時維持 `PlaySubWait` 並忽略手動摸切鍵。

3. **宣告與相公／過水訊息提示（`model.go`）**：
   - `applyRulesTurnEvent` 處理 `rules.RiichiDeclaredEvent`（公開中文提示「宣告聽牌」／「宣告天聽」）與 `rules.PassedWinChangedEvent`（本人私有提示，依 `isSelfRiichi()` 區分「成為相公，本局無法再胡牌」與一般「進入／解除過水」）。

### D4. AI Bot 協調（`internal/bot`）

- `StateTracker.Apply` 於 `s.view.SelfRiichi == true` 時不設 `awaitDraw`／`awaitDisc`；`Bot.processPendingAction` 在送出 `SelfDeclarePass` 後僅於 `!tracker.Snapshot().SelfRiichi` 時設 `awaitDisc = true`，完全避免與 Table Actor 自動摸打競態。
- `HeuristicPolicy.bestRiichiOption` 檢查 `req.State.SelfMelds` 是否含任何 `BreaksConcealed()` 明副露，若已副露則不主動宣告聽牌（避免 0 台鎖定手牌降低勝率）。

## Risks / Trade-offs

- **[現有測試預期 5 項動作列座標（`col=60+3i`）、門清限定 `FindRiichiDiscardTiles` 與舊版過水解除]** → 於 TDD 實施階段同步更新受影響單元測試與快照斷言，並新增涵蓋新行為的邊界測試。
- **[四家同時立直時若 `autoPlayDelay == 0` 連續推送大量事件，可能觸發慢消費者 `DefaultEventBuffer=64` 溢位]** → 實戰預設 `DefaultAutoPlayDelay = 250ms` 給予終端與 Bot 充裕消費間隔；測試若以 `WithAutoPlayDelay(0)` 測四家立直全自動流局，可同時搭配足夠 `WithEventBuffer` 或持續消費 session channel 驗證無慢消費者誤踢。
- **[Narrow UTF-8 終端字體對 `▂`/`▊`/`▄`/`▎` 的視覺渲染差異]** → 透過 `GlyphSet` 嚴格保證每段顯示寬度恆為 2 欄，且支援玩家切換 Wide CJK 與 Pure ASCII（`==`/`||`）後備模式。
