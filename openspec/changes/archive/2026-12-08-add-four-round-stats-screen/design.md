# Design: 實作 QKMJ 0.95 四圈（一將）統計畫面與「繼續模式」

## Context

上游 `qkmj` repo（`2026-12-08-add-qkmj-four-round-stats-baseline-specs`）完整還原了 0.95p4 / 0.95p5 打完一將（東南西北四圈）後的四圈統計畫面與第六種輸入模式「繼續模式」。`go-qkmj` 已在 `internal/rules/match.go` 實作 `roundCycleTracker` 與 `RoundCycleCompletedEvent`，但目前有三處缺口：
1. `RoundCycleCompletedEvent` 在全員送出 `ActionReady` 之後才隨 `MatchProgressedEvent` 與 `HandStartedEvent` 發出，使 TUI 無法在局間停駐展示四圈統計。
2. `roundCycleTracker.elapsed` 僅累計 `thinkElapsed`（會漏掉立直自動摸打等待時間並受限於規則層不能讀取系統時鐘）。
3. `internal/tui` 尚未支援雙線表格字形（`═ ╞ ╤ ╡`）、覆蓋整個牌桌區（列 0–17、欄 2–55）的四圈統計畫面，以及 `InputModeContinue` 繼續模式。

本設計嚴守 `AGENTS.md` 分層不變量：`internal/rules` 維持純函式、零 wall-clock；`internal/table` 以注入式 `t.clock()` 補齊每將真實耗時；`internal/tui` 透過強型別事件渲染 80×24 畫布與硬體游標。

## Goals / Non-Goals

**Goals:**
- 將 `RoundCycleCompletedEvent` 的發送時機移至北風北局閒家胡牌之 `HandSettledEvent` 之後、`WaitReadyEvent` 之前，全員確認進入新一將時才歸零統計。
- 由 Table Actor 使用既有注入式 `t.clock()` 記錄每將開始時間，並於結算落盤成功後寫入真實經過秒數（整秒計，不小於 0）。
- 於 `internal/tui` 實作雙線表格字形（Narrow / Wide / ASCII 三模式 2 欄精準對齊）、0.95p5 四圈統計覆蓋層與第六種輸入模式 `InputModeContinue`。

**Non-Goals:**
- 不實作終局（打完一將結束牌局、換位或排名）；依 0.95p5 規格牌局無終點、確認後從東風圈 1 號位續打。
- 不另行持久化每一將統計至資料庫。
- 不實作 0.95「有人離開後留在打牌畫面」或開局中央圈風標題（皆屬上游獨立未納入項目）。

## Decisions

### D1. `MatchEngine` 事件發送與歸零生命週期
- **設計**：在 `roundCycleTracker` 新增 `pendingReset bool` 旗標：
  - `MatchEngine.Apply` 於 `!wasSettled && m.hand.Settled()` 時：
    1. 若 `!wasSettled`，先將該致勝動作的 `thinkElapsed` 計入 `m.cycle.addThinkTime(thinkElapsed)`（而在 `wasSettled == true` 的 `WaitReady` 期間不再累計 `ActionReady` 之 `thinkElapsed`）。
    2. 呼叫 `m.cycle.recordSettlement(reason, score)` 更新輸贏與放槍／胡牌／自摸／和局次數。
    3. 呼叫 `nextWind, _, _ := advanceMatchProgress(...)` 預判是否達成北風圈繞回東風圈（`m.roundWind == WindNorth && nextWind == WindEast`）。
    4. 若成立，產生 `cycleEv := m.cycle.snapshotCompletedEvent()` 並設 `m.cycle.pendingReset = true`，透過 helper `insertBeforeWaitReady(events, cycleEv)` 將 `RoundCycleCompletedEvent` 插入於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前。
  - 當四家皆送出 `ActionReady`（`m.hand.Phase() == HandPhaseFinished`）啟動下一局成功後，若 `m.cycle.pendingReset` 為真，呼叫 `m.cycle.finishPendingReset()` 遞增 `cycleNumber` 並將 `elapsed`、`stats` 與 `pendingReset` 歸零。
  - 當 `PlayerLeft` 中止牌局時，`m.cycle.resetAll()` 一併清空 `pendingReset` 與全部統計。
- **理由**：
  - 確保 TUI 與 Bot 皆先收到 `HandSettledEvent` → `RoundCycleCompletedEvent` → `WaitReadyEvent`，與 0.95p5 局間流程完全一致。
  - 若 `buildAndStartHand` 失敗回滾或期間有人離開中止，皆不會殘留錯誤狀態。

### D2. Table Actor 注入式時鐘計算「所花時間」
- **設計**：在 `Table` struct 新增 `cycleStartedAt time.Time`（僅由單一 Actor goroutine 讀寫，無鎖）：
  - 於 `startMatchLocked` 成功開賽時設 `t.cycleStartedAt = t.clock()`。
  - 於 `processMatchEvents` 處理事件：
    - `case rules.HandSettledEvent`: 先同步呼叫 `persistSettlement`；若失敗立即回傳並中止本場（後續 `RoundCycleCompletedEvent` 與 `WaitReadyEvent` 皆不會被路由）。
    - `case rules.RoundCycleCompletedEvent`: 若 `!t.cycleStartedAt.IsZero()`，以 `max(time.Duration(0), t.clock().Sub(t.cycleStartedAt)).Truncate(time.Second)` 覆寫 `typed.Elapsed`（以整秒計，與原版 `game_over - game_start` 秒差一致），再以 `t.routeSingleRulesEvent(typed)` 廣播給四家完全一致的統計事件。
    - `case rules.MatchProgressedEvent`: 若 `typed.RoundWind == rules.WindEast && typed.Dealer == rules.Seat1 && typed.DealerStreak == 0`，重設 `t.cycleStartedAt = t.clock()` 作為新一將起始時間。
  - 於 `dissolveInternal` 與 `handleRemoveSeat`（回退 `StateOpen` 時）重設 `t.cycleStartedAt = time.Time{}`。
- **理由**：嚴格維持 `internal/rules` 零 wall-clock 純度，同時讓真實對局（含立直自動摸打、局間等待）顯示 0.95 精準真實秒數，且在純 `rules` 單元測試中仍保留累計 `thinkElapsed` 行為。

### D3. `GlyphSet` 雙線表格字形與三模式垂直對齊
- **設計**：於 `GlyphSet` 新增四個 2 欄字形欄位：
  - `DoubleH`、`DoubleLT`、`DoubleTT`、`DoubleRT`：
    - **Narrow UTF-8（預設）**：`DoubleH: "══"`、`DoubleLT: "╞═"`、`DoubleTT: "╤═"`、`DoubleRT: "═╡"`。
      - 欄 5 為 `╞═`（豎線落欄 5，正對列 4 `┌─`、列 5 `│ `、列 8 `├─`、列 14 `└─`）；
      - 分隔欄 11、23、33、39、45 為 `╤═`（豎線落左格欄 11/23/33/39/45，正對資料列 `│ `、單線列 `┼─`、底列 `┴─`）；
      - 右牆欄 51 為 `═╡`（豎線落欄 52，正對列 4 `─┐`、列 5 ` │`、列 8 `─┤`、列 14 `─┘`）。
    - **Wide CJK**：`DoubleH: "═"`、`DoubleLT: "╞"`、`DoubleTT: "╤"`、`DoubleRT: "╡"`；將 `'═', '╞', '╤', '╡'` 加入 `isAmbiguousBoxRune` 計為 2 欄。
    - **Pure ASCII**：`DoubleH: "=="`、`DoubleLT: "++"`、`DoubleTT: "++"`、`DoubleRT: "++"`，第 6 列精準產生 `++====++==========++========++====++====++====++`。
- **配色設計**：於 `Palette` 新增無個人覆寫污染之語意樣式方法 `CycleTitleStyle()`（黃粗體）、`CycleTimeStyle()`（白粗體）、`CycleHeaderStyle()`（青粗體）、`CycleSeatStyle()`（洋紅粗體）、`CycleNameStyle()`（綠粗體）、`CycleNumStyle()`（紅粗體），於 `ColorLevelNone` 下皆降級為 `CellStyle{Bold: true}`（零 ANSI 色碼）。

### D4. `OverlayCycleStats` 全牌桌區渲染與 `InputModeContinue` 狀態機
- **渲染順序**（`RenderTableCanvas`）：
  - 若 `state.Overlay == OverlayCycleStats && state.CycleStats != nil`：
    - 呼叫 `renderCycleStatsScreen(c, state, gs)` 先 `c.ClearRect(0, 2, 18, 54)` 清空牌桌區（列 0–17、欄 2–55），再繪製標題、耗時、列 4–14 欄 5–52 表格與列 16 提示；右欄（欄 58–75）與下方訊息／輸入列（列 19–23）照常繪製。
    - 輸贏金額以 `fmt.Sprintf("%+6d", netDelta)`（`0` 輸出 `"+0"` 右對齊於欄 26–31；超過 6 欄自欄 26 起向右延伸，7 欄以內仍在格內）；三次數以 `fmt.Sprintf("%2d", n)` 寫於欄 36、42、48；玩家名稱以 `WriteStringClipped(row, 13, 10, name, pal.CycleNameStyle())` 截斷至最多 10 顯示欄寬不越欄。
    - 時間格式化 `formatCycleDuration(d time.Duration) string`：`totalSec := max(0, int(d/time.Second))`，回傳 `fmt.Sprintf("%d:%02d:%02d", totalSec/3600, (totalSec%3600)/60, totalSec%60)`。
- **輸入與游標狀態機**（`internal/tui/types.go`, `model.go`, `input.go`）：
  - `InputMode` 枚舉新增 `InputModeContinue`（更新 `InputMode.Valid()` 涵蓋 `InputModeContinue`）；`OverlayKind` 新增 `OverlayCycleStats`。
  - `Model` 新增 `cycleStats *rules.RoundCycleCompletedEvent` 與 `cycleConfirmed bool`。
  - `applyRulesLifecycleEvent` 處理 `rules.RoundCycleCompletedEvent`：快取 `m.cycleStats = &cp`、`m.cycleConfirmed = false`（不立即覆蓋 `OverlayWin`）。
  - `handleWaitEnterKey` 於 `m.overlay == OverlaySettle` 按 `Enter` 時：
    - 若 `m.cycleStats != nil`：清除 `m.waitEnterPrompt = ""`、設 `m.overlay = OverlayCycleStats`、`m.cycleConfirmed = false`、`m.inputMode = InputModeTalk`、`m.savedGameMode = InputModeContinue`（保留 `m.talkEditor` 文字不清空、不發提醒、不送 `ActionReady`）。
    - 否則照既有流程清覆蓋層並送 `ActionReady`。
  - `handleKeyPress`：
    - `Ctrl-C` / `Ctrl-L` 優先權最高，故於 `InputModeContinue` 按 `Ctrl-L` 完整重繪並保持於 `InputModeContinue`（修正原版缺陷）。
    - `TAB` 切換 `InputModeTalk` ↔ `m.savedGameMode`（`OverlayCycleStats` 未確認前為 `InputModeContinue`，確認後為 `InputModePlay`）。
    - `case InputModeContinue:` 交由 `handleContinueKey(key)`：僅 `tea.KeyEnter` 或 `tea.KeySpace`（含 `key.Text == " "`）生效 → 設 `m.cycleConfirmed = true`、`m.inputMode = InputModeTalk`、`m.savedGameMode = InputModePlay`，送出 `ActionReady`；其他鍵全部忽略。
  - `handlePaste`：於 `OverlayCycleStats` 且 `InputModeTalk` 時允許貼上聊天文字。
  - `resolveTableCursor`：`case InputModeContinue:` 回傳 `(21, 16)`（螢幕列 16 欄 21，精準落於 `[ ]` 中間）。
  - `HandStartedEvent`、`MatchAbortedEvent`、`SeatLeftEvent`（退回等桌）、`SettlementFailedEvent` 與 `detachTable` 皆清除 `m.cycleStats = nil` 與 `m.cycleConfirmed = false`。

## Risks / Trade-offs

- **既有 `rules/match_test.go` 斷言更新**：既有測試斷言 `RoundCycleCompletedEvent` 在全員確認後（`MatchProgressedEvent` 之前）發出；本變更將其調整為結算當下（`HandSettledEvent` 之後、`WaitReadyEvent` 之前），須同步更新測試並補齊「北風末莊連莊不公布」「中止不保留」「全員確認後第 2 將歸零」測試。
- **AI 機器人相容性**：AI 於收到 `WaitReadyEvent` 時會自動送出 `ActionReady`，在 1 真人 + 3 AI 桌中 3 位 AI 會先確認並等待真人看完四圈統計、按 `TAB` + `Enter`/`Space` 確認後開新一將，行為自然流暢。
- **長名稱與大額輸贏**：以 `WriteStringClipped(..., 10, ...)` 防護超過 10 欄的中英文玩家名避免破壞直線欄 23；輸贏金額依 0.95 規格寫於欄 26 起（`%+6d`），7 欄（如 `+123400`）仍不碰欄 33 直線。
