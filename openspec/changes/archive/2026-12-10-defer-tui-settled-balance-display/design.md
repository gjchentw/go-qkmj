# Design

## Context

詳見 [proposal.md](proposal.md) 之動機與需求。檢視現行結算管線可知：

1. **後端結算層（`internal/table/settlement.go`）**：當 `rules.MatchEngine` 產生 `HandSettledEvent` 時，單一擁有者 Table Actor 會同步呼叫 `persistSettlement`（`HandSettler.SettleHand` 原子資料庫交易），成功落盤後才呼叫 `applySettledBalances`、廣播 `HandSettledEvent`，並於北四 `RoundCycleCompletedEvent` 後執行 `grantPostCycleBotRelief` 廣播 `BotReliefEvent`。
2. **TUI 呈現層（`internal/tui/render_table.go`、`model.go`、`input.go`）**：
   - `handleTableEventMsg` 收到任何 `RulesEvent`（含 `HandSettledEvent`）後皆會觸發非同步 `requestSnapshotCmd()`，使 `m.tableSummary` 迅速被更新為伺服器端的最新餘額（結算後或破產救濟後）。
   - `renderPlayerList` 目前只要 `state.Settled != nil`，便一律以 `state.Settled.Balances[seat].After` 覆寫右側玩家金額，導致：(a) `OverlayWin` 與 `OverlaySettle` 期間右側提前顯示結算後金額；(b) 北四結束後若 AI 觸發破產救濟，在 `OverlayCycleStats` 期間反而會被舊的 `change.After`（負額）蓋掉已回補之 `20000`。
   - `applyBotRelief` 目前於收到 `BotReliefEvent` 當下立即呼叫 `m.appendMessage(...)`，在北四胡牌進入 `OverlayWin` 時即提前於左下對話區印出 AI 破產救濟公告。

## Goals / Non-Goals

**Goals:**
- 維持後端伺服器與資料庫的即時同步原子結算契約，確保零交易競態（race condition）且零斷線逃單視窗。
- 在 `OverlayWin`、`OverlaySettle`、`OverlayDraw` 三種局末結算疊加畫面期間，右側玩家金額區精準顯示 `HandSettledEvent.Balances[seat].Before`。
- 玩家按下 `<ENTER>` 離開 `OverlaySettle`（或 `OverlayDraw`）當下，右側玩家金額區立即切換為最新真實餘額（一般局為 `After`，北四受救濟 AI 為 `NewBalance` 如 `20000`），不依賴非同步快照回傳順序。
- 北四結算疊加期間收到 `BotReliefEvent` 時延後系統通知至離開 `OverlaySettle` 一併沖洗顯示，並於所有異常離場／中止路徑安全清空暫存。

**Non-Goals:**
- 不修改 `internal/rules`、`internal/table`、`internal/store`、`internal/lobby`、`internal/bot` 或 `internal/adapter/*`。
- 不延後資料庫交易提交或引入兩階段（two-phase）確認協議。
- 不變更 `/stat` 行為（結算疊加期間執行 `/stat` 維持查詢並顯示資料庫最新已入帳餘額）。
- 不新增金額滾動動畫或額外按鍵步驟（維持既有兩段 `<ENTER>` 節奏）。

## Decisions

### Decision 1: 帳務交易與畫面揭曉嚴格解耦（純 TUI 呈現層延遲）
- **決策**：完全不動 `Table` Actor 與 `Store` 的同步原子入帳流程，所有「結算前顯示 → 確認後切換結算後」邏輯皆封裝於 `internal/tui` 呈現與狀態機層。
- **理由**：`HandSettledEvent.Balances[seat]` 本身已同時攜帶不可變的 `{Before, Delta, After}` 快照。將延遲限制於 TUI 呈現層，可天然維持以下安全不變量：
  - 任何玩家於結算畫面斷線、強退或重登，資料庫帳務已 100% 落盤一致，絕無逃單漏洞。
  - `/stat`、跨將 AI 破產救濟判斷（`grantPostCycleBotRelief`）與多節點讀取永遠看到已提交之原子狀態，零 race condition。
  - `Table` Actor 仍為單一權威事實來源，不引入跨玩家等待超時或部分確認卡死風險。
- **考慮過之替代方案**：
  - *延後 DB `SettleHand` 至全員按下 `ActionReady`*：被否決；會製造斷線逃單風險、讓 `BotRelief` 與 `RoundCycleCompletedEvent` 依賴未落盤餘額，並破壞 `table/table-actor` 現有同步落盤不變量。

### Decision 2: `isPreSettlementOverlay` 判定與 `tableSummary` 同步策略
- **決策**：
  1. 於 `internal/tui/render_table.go` 定義無狀態輔助函式：
     ```go
     func isPreSettlementOverlay(overlay OverlayKind) bool {
         return overlay == OverlayWin || overlay == OverlaySettle || overlay == OverlayDraw
     }
     ```
  2. 修改 `renderPlayerList`：
     - 僅當 `state.Settled != nil && isPreSettlementOverlay(state.Overlay)` 時，使用 `state.Settled.Balances[seat].Before`。
     - 其餘狀態（包含離開 `OverlaySettle` 後的 `OverlayNone` 與 `OverlayCycleStats`）一律顯示 `s.Balance`（來自 `state.Summary.Seats`）。
  3. 修改 `Model.handleHandSettled`（`internal/tui/model.go`）：
     - 收到 `HandSettledEvent` 時，立即將 `e.Balances[seat].After` 寫入 `m.tableSummary.Seats[i].Balance`。
- **理由**：
  - **消除非同步快照競態**：若玩家在 `requestSnapshotCmd()` 尚未回傳前就連按兩次 `<ENTER>` 離開 `OverlaySettle`，因 `m.tableSummary` 已於 `handleHandSettled` 寫入 `After`，右側金額仍保證立即正確顯示 `After`，不會閃回舊值。
  - **修正北四 AI 救濟顯示覆寫問題**：因離開 `OverlaySettle` 後 `renderPlayerList` 不再以 `state.Settled.Balances[seat].After` 覆寫 `s.Balance`，當 `BotReliefEvent`（或後續 `tableSnapshotMsg`）將 `m.tableSummary.Seats[i].Balance` 更新為 `20000` 時，進入 `OverlayCycleStats` 當下即可直接顯示 `$20000`，不再被負數 `After` 遮蓋。
  - **純函式渲染維持確定性**：`RenderTableCanvas(state)` 仍為無副作用純函式，僅依賴 `state.Overlay`、`state.Settled` 與 `state.Summary`。
- **考慮過之替代方案**：
  - *保留 `state.Settled.Balances[seat].After` 覆寫並另加 `relievedSeats` map 判斷*：被否決；多維護一份平行狀態且與 `m.tableSummary` 來源重複，反增不一致風險。

### Decision 3: `BotReliefEvent` 系統通知暫存與沖洗生命週期
- **決策**：
  - 在 `Model` 新增 `pendingBotReliefs []table.BotReliefEvent`。
  - `applyBotRelief(e table.BotReliefEvent)`：
    1. 永遠立即更新 `m.tableSummary.Seats[i].Balance = e.NewBalance`（資料層保持最新；若正處於結算疊加畫面，`renderPlayerList` 會遮蔽並維持顯示 `Before`）。
    2. 若 `isPreSettlementOverlay(m.overlay)` 為真，將 `e` 附加至 `m.pendingBotReliefs` 而不立即寫入訊息區；否則立即呼叫 `m.appendMessage(FormatBotReliefNotice(e), false, true)`。
  - 定義 `flushPendingBotReliefNotices()`：依序輸出所有 `m.pendingBotReliefs` 並清空切片。
  - 呼叫與清理點：
    - **沖洗（Flush）**：
      - `handleWaitEnterKey` 離開 `OverlaySettle` 進入 `OverlayCycleStats` 時。
      - `handleWaitEnterKey` 離開 `OverlaySettle` 或 `OverlayDraw` 進入 `OverlayNone` 時（於輸出 `已確認下一局，等待其他玩家...` 之前，使時間線語意清晰）。
      - `applyRulesLifecycleEvent` 處理 `HandStartedEvent` 時（防禦性保護：若極端測試或事件順序直接進入新局，不遺失救濟通知）。
    - **清空（Clear without flush）**：
      - `applySeatLeft` 退回 `PhaseAtTable`（該路徑已執行 `m.clearMessages()`）同時清 `m.settled = nil` 與 `m.pendingBotReliefs = nil`。
      - `MatchAbortedEvent`、`SettlementFailedEvent`、`detachTable` 同時清 `m.settled = nil` 與 `m.pendingBotReliefs = nil`。
- **理由**：完整覆蓋 `Model` 全部生命週期轉移點，保證通知在單一 Bubble Tea 主迴圈內嚴格有序、不重複、不遺失、不跨局洩漏，且零併發鎖需求。

## Risks / Trade-offs

- **[Risk] 玩家在 `OverlayWin`／`OverlaySettle` 期間切對話欄執行 `/stat` 時，會看到與右側金額欄不同之餘額（`/stat` 顯示真實已入帳餘額，右側顯示結算前餘額）**
  → **Mitigation**：此為刻意設計之交易安全不變量，已在規格與提案中明確定義；`/stat` 永遠查詢權威資料庫真實帳目，避免對外回報過期或偽造餘額，而右側金額於按下 `<ENTER>` 後立即與資料庫完全對齊。
- **[Risk] 既有獨立呼叫 `RenderTableCanvas` 的測試若同時傳入 `Settled != nil` 與 `Overlay: OverlayWin`/`OverlaySettle` 並檢查右側金額，行為將改變為顯示 `Before`**
  → **Mitigation**：已盤點 `internal/tui/render_table_test.go`（第 405–467 行與第 1127–1240 行），既有測試僅驗證中央明帳與亮牌位置，未斷言右側提前顯示 `After`；實作階段將補齊完整 TDD 單元測試，明確覆蓋 `OverlayWin`、`OverlaySettle`、`OverlayDraw`、`OverlayNone`、`OverlayCycleStats` 五種疊加狀態。
- **[Risk] 若未來新增其他結算後疊加層或改動 `handleWaitEnterKey` 轉移分支，可能漏呼叫 `flushPendingBotReliefNotices()`**
  → **Mitigation**：將「離開結算疊加畫面」的狀態切換與沖洗收斂至 `handleWaitEnterKey` 明確分支並加上 `HandStartedEvent` 防禦性沖洗，搭配 `model_edge_cases_test.go` 全路徑測試鎖定契約。
