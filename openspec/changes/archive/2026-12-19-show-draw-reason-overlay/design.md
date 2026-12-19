# Design: 依實際流局類型顯示對應流局標題

## 1. 標題映射設計（`internal/tui/render_table.go`）

在 `render_table.go` 實作純函式 `drawOverlayTitle(settled *rules.HandSettledEvent) string`：
- `settled == nil` → `"和 局 流 局"`
- `switch settled.Reason`：
  - `rules.HandEndExhausted` → `"海 底 流 局"`
  - `rules.HandEndFourWinds` → `"四 風 連 和"`
  - `rules.HandEndFourKongs` → `"四 槓 流 局"`
  - `rules.HandEndTripleRon` → `"一 炮 三 響"`
  - `rules.HandEndNineTerminals` → `"九 么 九 和"`
  - `rules.HandEndUnknown`, `rules.HandEndWin`, `rules.HandEndAborted`, `default` → `"和 局 流 局"`

所有標題皆為「4 個全形中文字 + 3 個半形空白」（固定顯示寬度 11 欄），於 `ClearRect(5, 12, 8, 34)` 區域內維持 `c.WriteString(8, 24, title, CellStyle{Bold: true})` 置中對齊（欄 24–34）。

## 2. 測試策略（`internal/tui/render_table_test.go`）

- 修正既有 `OverlayDraw` 測試前置條件（設定 `state.Settled.Reason = rules.HandEndExhausted`）。
- 新增 table-driven 測試 `TestRenderTableCanvas_DrawOverlayReasons`，遍歷 5 種合法流局原因、`HandEndWin`/`HandEndUnknown` 與 `Settled == nil`，驗證第 8 列顯示預期標題且每列總顯示寬度維持 `FrameCols`（80 欄）。
