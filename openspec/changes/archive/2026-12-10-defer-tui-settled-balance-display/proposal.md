# Proposal

## Why

目前一局胡牌結束進入胡牌台型畫面（`OverlayWin`）與金額統計畫面（`OverlaySettle`）時，右側玩家名單區已同步顯示結算後的金額（`After`），導致畫面中「金額統計」還在逐步呈現 `結算前 ± 增減 = 結算後` 的對帳過程，右側卻已提前揭露結果、缺乏「算錢」的儀式感；若為北四結束同時觸發 AI 破產救濟，救濟系統公告也會在胡牌畫面即刻跳出而提前破梗。

同時，若為追求 UX 延遲而改動後端資料庫入帳時機，將引入嚴重的交易安全與併發風險（例如玩家於結算畫面中異常斷線逃單、併發 `/stat` 查詢或跨將 AI 破產救濟讀到未入帳舊餘額而產生 race condition）。因此本變更將**帳務交易落盤與畫面呈現揭曉嚴格解耦**：維持 Server／Store 端於胡牌當下立即同步原子結算，僅於 `internal/tui` 呈現層延遲右側玩家金額切換與跨將 AI 救濟公告顯示，兼顧經典算錢手感與 100% 交易一致性。

## What Changes

- **維持 Server／DB 立即原子結算不變（零 Race Condition）**：`internal/table`、`internal/rules`、`internal/store` 與 `internal/lobby` 維持既有同步原子入帳語意（`SettleHand` 成功落盤後才廣播 `HandSettledEvent` 與跨將 `BotReliefEvent`）；結算疊加期間若玩家切對話欄輸入 `/stat` 或斷線重登，一律查詢資料庫最新真實餘額。
- **TUI 右側玩家金額區延遲揭曉（`internal/tui`）**：
  - 於胡牌台型畫面（`OverlayWin`）、金額統計畫面（`OverlaySettle`）及海底流局畫面（`OverlayDraw`）期間，右側玩家名單（列 4–11）改由 `HandSettledEvent.Balances[seat].Before` 呈現四家結算前金額，不受非同步 `TableSnapshot` 或 `BotReliefEvent` 提前刷新影響。
  - 當玩家在 `OverlaySettle`（或 `OverlayDraw`）按下 `<ENTER>` 離開金額統計畫面（進入等待其他玩家確認之 `OverlayNone`，或北四進入四圈統計 `OverlayCycleStats`）當下，右側玩家名單立即切換顯示最新真實餘額（一般局為 `After`；跨將觸發 AI 破產救濟之席位直接顯示救濟後 `NewBalance`，例如 `20000`）。
  - 收到 `HandSettledEvent` 時即同步將 `After` 寫入本地 `tableSummary.Seats[i].Balance`，確保即使玩家在非同步快照回傳前迅速連按兩次 `<ENTER>`，離開 `OverlaySettle` 後仍必能立即看到正確結算後金額。
- **跨將 AI 破產救濟公告延遲揭曉（`internal/tui`）**：
  - 當 `BotReliefEvent` 於結算疊加畫面（`OverlayWin`／`OverlaySettle`／`OverlayDraw`）期間送達時，仍即時同步本地 `tableSummary` 席位餘額，但暫存救濟系統通知而不立即寫入對話訊息區。
  - 待玩家按下 `<ENTER>` 離開 `OverlaySettle`（進入 `OverlayCycleStats` 或 `OverlayNone`）時，依接收順序一次輸出暫存之救濟通知，並與右側金額切換至救濟後 `$20000` 同步發生；若於疊加期間觸發新局開局則自動沖洗，若發生離桌／牌局中止／結算失敗／解散則安全清空暫存。
  - 於非結算疊加期間（例如等桌 `/ai` 召喚 AI、或已離開結算畫面）收到 `BotReliefEvent` 時，維持既有即時更新與立即顯示通知行為。

## Capabilities

### New Capabilities

（無新增能力；屬既有 TUI 畫面呈現與會話事件處理能力之行為修正。）

### Modified Capabilities

- `tui/table-canvas`: 規範右側玩家名單於 `OverlayWin`、`OverlaySettle`、`OverlayDraw` 期間顯示結算前金額（`Before`），並於離開結算疊加畫面（進入 `OverlayNone` 或 `OverlayCycleStats`）後立即顯示最新結算後餘額（含跨將 AI 破產救濟後金額）。
- `tui/shell-and-inputs`: 規範 `BotReliefEvent` 於結算疊加畫面期間之通知暫存與離開結算畫面時之同步沖洗行為，以及結算事件對本地牌桌摘要餘額之同步與異常離桌清理邊界。

## Impact

- **受影響程式碼**：僅限 `internal/tui/`（`render_table.go`、`model.go`、`input.go` 與對應單元測試 `render_table_test.go`、`model_edge_cases_test.go`）。
- **不受影響層級**：`internal/rules`、`internal/table`、`internal/lobby`、`internal/store`、`internal/bot` 與 `internal/adapter/*` 皆無需任何改動；架構邊界、資料庫交易原子性與事件協定完全維持既有契約。
- **既有測試檢視**：需檢視並補強 `internal/tui/render_table_test.go` 與 `internal/tui/model_edge_cases_test.go` 中針對結算疊加畫面右側金額、快速連按 `<ENTER>` 快照競態及北四跨將 AI 破產救濟之驗證案例。
