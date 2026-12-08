# Tasks: 對齊 QKMJ 0.95 牌桌視覺字形與用字

## 1. 字形集：0.95 圓角牌河框（`internal/tui/glyphs.go`）

- [x] 1.1 以 TDD 將 `GlyphSet` 之 `Corner`／`CornerR` 替換為 `TableTL`、`TableTR`、`TableBL`、`TableBR`（Narrow UTF-8：`╭─`/`─╮`/`╰─`/`─╯`、Wide CJK：`╭`/`╮`/`╰`/`╯` 並納入 `isAmbiguousBoxRune`、Pure ASCII：`++`），同步更新 `internal/tui/glyphs_test.go` 驗證三模式 2 欄寬度與無縫字形後執行 `make test-race` 通過

## 2. 牌桌畫布與四家副露：圓角框、龜甲括號與「槓」字（`internal/tui/render_table.go`、`render_seats.go`）

- [x] 2.1 以 TDD 更新 `drawTableBox` 繪製 `TableTL`/`TableTR`/`TableBL`/`TableBR`、更新 `renderRightSubBox` 最近出牌框為 `家打〔<牌>〕`、更新 `renderActionBar` 第 3 項為「槓」，並於 `internal/tui/render_seats.go` 以共用常數將四家副露括號反白標記統一改為「槓」；同步更新並擴充 `internal/tui/render_table_test.go` 驗證三模式圓角無縫接角、78 欄寬度不變量、`〔〕` 括號與四家「槓」標記後執行 `make test-race` 通過

## 3. 全專案品質閘門與規格驗證

- [x] 3.1 執行完整品質閘門：`make check`、`make coverage-check`（覆蓋率 ≥ 90%）、`GOWORK=off make check` 與 `openspec validate align-table-ui-95-glyphs --strict` 全部通過

## Workflow follow-up

- 完成所有任務並執行五軸 `code-review-and-quality` 審查（清零 Critical / High 項目）後，執行 `openspec-archive-change` 同步主規格並封存本變更。
