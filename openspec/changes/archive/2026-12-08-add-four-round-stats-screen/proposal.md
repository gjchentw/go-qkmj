# Proposal: 實作 QKMJ 0.95 四圈（一將）統計畫面與「繼續模式」

## Why

上游 `qkmj` repo 最新歸檔之 `2026-12-08-add-qkmj-four-round-stats-baseline-specs` 已依 0.95p4 反組譯與 0.95p5 實機快照完整補齊「打完四圈（東、南、西、北一將）後顯示統計結果」的規則、畫面矩陣與操作契約。目前 `go-qkmj` 雖在 `internal/rules` 已有 `RoundCycleCompletedEvent` 累計機制，但事件過晚於全員 `ActionReady` 後才發出、尚未於牌桌層計算該將真實耗時，且 `internal/tui` 尚無雙線表格字形、四圈統計全牌桌區畫面與第六種輸入模式「繼續模式」。本變更將這套經典 0.95 四圈回顧體驗完整對齊落地。

## What Changes

- **規則引擎四圈統計公布時機（`internal/rules`）**：
  - 當北風圈 4 號位做莊且由閒家胡牌（圈風由北繞回東）時，於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前立即公開 `RoundCycleCompletedEvent`（四家看到同一份統計）；該將統計待全員送出 `ActionReady` 開啟新一將（東風東局 1 號位連莊 0）時歸零。
  - 若於 `WaitReady` 或進行中有人離桌中止，捨棄未完成／等待中之統計且不保留。
- **牌桌 Actor 真實一將耗時（`internal/table`）**：
  - 由 Table Actor 透過既有的注入式 `t.clock()` 記錄每一將第 1 局開局時間（開賽與新一將東風東局開始時重設），並在轉發 `RoundCycleCompletedEvent` 時寫入「首局開局 → 末局胡牌成立」之精準經過秒數（同時維持 `internal/rules` 零 wall-clock 純函式不變量；若結算落盤失敗則於轉發前中止不外洩統計）。
- **雙線框線字形與四圈統計配色（`internal/tui`）**：
  - `GlyphSet` 新增四個雙線框線欄位 `DoubleH`、`DoubleLT`、`DoubleTT`、`DoubleRT`：
    - Narrow UTF-8（預設）：`══`、`╞═`、`╤═`、`═╡`（確保列 4–14 欄 5、11、23、33、39、45、52 全表 11 列垂直無縫對齊）。
    - Wide CJK：`═`、`╞`、`╤`、`╡`（納入 `isAmbiguousBoxRune` 計為 2 欄）。
    - Pure ASCII：`==`、`++`、`++`、`++`。
  - `Palette` 新增四圈統計語意配色方法（標題黃粗體、時間白粗體、欄位名青粗體、座位名洋紅粗體、玩家名綠粗體、金額與次數紅粗體），獨立於個人牌面覆寫且於 `ColorLevelNone` 下零 ANSI 色碼並保留粗體。
- **四圈統計畫面與第六種輸入模式「繼續模式」（`internal/tui`）**：
  - 新增 `OverlayCycleStats`（覆蓋列 0–17、欄 2–55 整個牌桌區，保留右欄資訊／玩家名單／動作列／羅盤計時與下方對話區），逐欄對齊 0.95p5 座標：`(2,9)` 標題 + `(2,43)` `H:MM:SS`、列 4–14 欄 5–52 表格（座位 1–4 依東／南／西／北固定不旋轉、名稱最多 10 欄、金額 `%+6d` 含 `+0`、放槍／胡牌／自摸各 `%2d`），以及 `(16,20)` `[ ] <- 在此按鍵繼續` → 確認後清空列 16–17 欄 18–47 並顯示 `(16,22)` `開始新的牌局...`。
  - 新增第六種輸入模式 `InputModeContinue`：
    - 打完一將時，胡牌畫面（`Enter`）→ 金額統計（`Enter`）→ 進入 `OverlayCycleStats`（此時先不送 `ActionReady`、不另發提醒），將焦點設為 `InputModeTalk` 並把 `savedGameMode = InputModeContinue`（保留輸入列文字不搶焦點）。
    - `TAB` 於 `InputModeTalk` ↔ `InputModeContinue` 切換；進入 `InputModeContinue` 時硬體游標停於 `(16, 21)`（`[ ]` 中間）。
    - 於 `InputModeContinue` 按 `Enter` 或 `Space` 送出 `ActionReady`、切換提示為 `開始新的牌局...`、切回 `InputModeTalk` 並把 `savedGameMode = InputModePlay`；`Ctrl-L` 照常完整重繪且停留於 `InputModeContinue`；其他鍵無作用。
    - 牌局中止或下一局開始（`HandStartedEvent`）自動清除 `OverlayCycleStats` 與統計暫存狀態。

## Capabilities

### New Capabilities

（無新增能力；皆延伸既有 `rules`、`table` 與 `tui` 規格。）

### Modified Capabilities

- `rules/match-progression`: 更新「打完四圈統計資料（0.95p）」之公布時機為北風北局結算後、`WaitReadyEvent` 之前，全員確認後歸零，並明訂中止不公布／不保留。
- `table/table-actor`: 新增以注入式時鐘記錄每一將實際經過秒數並於結算落盤後派發全桌一致 `RoundCycleCompletedEvent` 之需求。
- `tui/tile-rendering`: 擴充三模式 `GlyphSet` 雙線表格字形（`═ ╞ ╤ ╡`）與四圈統計語意配色（含無色降級）。
- `tui/table-canvas`: 新增四圈統計全牌桌區畫面（標題、時間、雙線表格、不旋轉四家資料列、顏色與繼續／開始新牌局提示）。
- `tui/shell-and-inputs`: 擴充為六種單一焦點輸入模式（新增 `InputModeContinue` 繼續模式）、`TAB` 切換與局間確認流程（胡牌 → 金額統計 → 四圈統計 → `ActionReady`）。

## Impact

- **受影響套件**：
  - `internal/rules`（`match.go`、`match_test.go`）
  - `internal/table`（`actor.go`、`settlement.go`、`settlement_test.go`）
  - `internal/tui`（`types.go`、`glyphs.go`、`render_table.go`、`model.go`、`input.go` 及對應測試）
  - `internal/bot`：無須更動（既有 `WaitReadyEvent` 自動確認流程天然相容，確認與真實 `Table` 整合無競態即可）。
- **架構與相容性**：嚴守 `AGENTS.md` 分層不變量（`internal/rules` 零 wall-clock）、`80×24` / 78 欄對齊不變量與無色可辨識要求。
