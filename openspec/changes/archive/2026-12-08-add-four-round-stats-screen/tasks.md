# Tasks: 實作 QKMJ 0.95 四圈（一將）統計畫面與「繼續模式」

## 1. 規則引擎：北風北局結算即公布四圈統計與確認後歸零（`internal/rules`）

- [x] 1.1 以 TDD 修改 `internal/rules/match.go`：當北風圈 4 號位由閒家胡牌完成一將時，於 `HandSettledEvent` 之後、`WaitReadyEvent` 之前立即發出 `RoundCycleCompletedEvent`（`WaitReady` 期間不再累計 `ActionReady` 思考時間），全員確認進入下一將時才歸零，中途或等待期間離桌中止時清空；同步更新並擴充 `internal/rules/match_test.go` 覆蓋結算即公布、末莊連莊／他圈換圈不公布、全員確認後第 2 將從零累計及中止不保留後執行 `make test-race` 通過

## 2. 牌桌執行期：注入式時鐘計算每將真實耗時（`internal/table`）

- [x] 2.1 以 TDD 於 `internal/table/actor.go` 與 `internal/table/settlement.go` 維護 `cycleStartedAt`（開賽與進入新一將東風東局 1 號位連莊 0 時以注入式 `t.clock()` 重設），於結算落盤成功後將 `RoundCycleCompletedEvent.Elapsed` 設為真實經過整秒數（`>= 0`）再廣播給四家，結算失敗則中止不廣播；於 `internal/table/settlement_test.go` 新增可控時鐘跨一將計時與結算失敗不派發測試後執行 `make test-race` 通過

## 3. 終端字形、配色與四圈統計全牌桌區渲染（`internal/tui`）

- [x] 3.1 以 TDD 於 `internal/tui/glyphs.go` 擴充 `GlyphSet` 雙線字形（`DoubleH`/`DoubleLT`/`DoubleTT`/`DoubleRT`，涵蓋 Narrow UTF-8 `══`/`╞═`/`╤═`/`═╡`、Wide CJK `═`/`╞`/`╤`/`╡`＋`isAmbiguousBoxRune`、Pure ASCII `==`/`++`）與 `Palette` 六項四圈統計語意粗體配色（含 `ColorLevelNone` 零 ANSI 色碼），於 `internal/tui/glyphs_test.go` 補齊三模式寬度與無色樣式測試後執行 `make test-race` 通過
- [x] 3.2 以 TDD 於 `internal/tui/types.go` 新增 `OverlayCycleStats` 與 `InputModeContinue`，並於 `internal/tui/render_table.go` 實作四圈統計全牌桌區渲染（清空列 0–17 欄 2–55、標題 `(2,9)` 與 `H:MM:SS` `(2,43)`、列 4–14 欄 5–52 表格與固定東／南／西／北四家資料列、`+0` 與 `%+6d`/`%2d` 格式化、`(16,20)` `[ ] <- 在此按鍵繼續` 與確認後 `(16,22)` `開始新的牌局...`，以及 `InputModeContinue` 硬體游標 `(16,21)`）；於 `internal/tui/render_table_test.go` 驗證三模式對齊、78 欄寬度不變量、無色模式與不旋轉固定順序後執行 `make test-race` 通過

## 4. 會話狀態機與「繼續模式」按鍵流程（`internal/tui`）

- [x] 4.1 以 TDD 於 `internal/tui/model.go` 與 `internal/tui/input.go` 實作 `RoundCycleCompletedEvent` 快取、金額統計 `Enter` 銜接 `OverlayCycleStats`（切至 `InputModeTalk` 且 `savedGameMode = InputModeContinue`、保留輸入列文字不搶焦點）、`TAB` 切換 `InputModeTalk` ↔ `InputModeContinue`、`InputModeContinue` 僅接受 `Enter`/`Space`（送 `ActionReady` 並顯示 `開始新的牌局...`）與 `Ctrl-L`/`Ctrl-C`、允許 `OverlayCycleStats` 期間對話貼上，以及開新局／中止／離桌狀態清理；於 `internal/tui/model_edge_cases_test.go` 補齊完整互動與邊界測試後執行 `make test-race` 通過

## 5. 全專案品質閘門與規格驗證

- [x] 5.1 執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check`、`go test -v -run TestArch ./...` 與 `openspec validate add-four-round-stats-screen --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
