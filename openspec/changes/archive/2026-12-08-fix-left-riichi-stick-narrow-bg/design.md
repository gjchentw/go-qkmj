# Design

## Context

上游 `qkmj` 基線規格（`qkmj-ux/ready-declaration`）定義四家立直棒皆為「一條紅色的粗線，緊鄰手牌的一側留一道細縫」：
- 自己：`▂`（黑字紅底）→ 上 3/4 紅、下 1/4 縫
- 對家：`▄`（紅字預設底）→ 上 1/2 縫、下 1/2 紅
- 下家：`▊`（紅字預設底）→ 左 3/4 紅、右 1/4 縫
- 上家：`▎`（黑字紅底）→ 左 1/4 縫、右 3/4 紅

在 Narrow UTF-8 模式下，每個邏輯 2 欄位置由兩個 1 欄字元格組成：
- 自家 `"▂▂"` 與對家 `"▄▄"` 兩格皆為方塊字元，無留白格。
- 下家 `"▊ "` 以 `RiichiBarStyle()`（`BG == ""`、`Reverse == false`）繪製，故欄 51 空白格天然維持終端預設背景，僅欄 50 左 3/4 呈現單一 0.75 欄紅條。
- 上家 `" ▎"` 以 `RiichiInvStyle()`（有 `BG` 或 `Reverse`）繪製時，若直接以 `WriteString` 整串套用同一個樣式，欄 6 的 `' '` 會被填滿紅底（或反白塊），造成「欄 6 實心紅條 + 欄 7 左 0.25 黑縫 + 欄 7 右 0.75 紅條」的雙紅條錯繪。

## Decisions

### Decision 1: Narrow UTF-8 僅對欄 7 `▎` 套用 `RiichiInvStyle()`，欄 6 固定使用 `CellStyle{}`

- 在 `internal/tui/render_seats.go` 新增 `drawLeftRiichiStick(c *Canvas, row int, gs GlyphSet, pal Palette)`：
  - `gs.Mode == GlyphModeNarrow`：`(row, 6)` 寫入 `' '`（`CellStyle{}`），`(row, 7)` 寫入 `'▎'`（`pal.RiichiInvStyle()`）。
  - 其他模式（`GlyphModeWide` / `GlyphModeASCII`）：維持 `c.WriteString(row, 6, gs.RiichiLeft, pal.RiichiInvStyle())`。
- **優點**：
  - 保持與下家 `"▊ "` 精確一致之 **0.75 欄**紅條寬度與 **1.25 欄**手牌留縫。
  - 完整沿用 QKMJ 0.95 原版方塊字元 `▎` 與 `PlainRow` 文字輸出 `" ▎"`。
  - 同步修復 `ColorLevelNone` 無色模式下欄 6 遭反白造成雙白條的問題。
- **放棄替代方案**：
  - 改用 `" ▐"` + `RiichiBarStyle()`：紅條寬度為 0.50 欄（與下家 `▊` 0.75 欄不對稱）且偏離規格明定之 `▎`。
  - 改用 `"▎ "` + `RiichiInvStyle()` 並將下家改為 `"█▊"`：紅條過粗（1.75 欄，幾近半張牌寬），視覺壓迫牌桌。

## Verification Plan

- 更新並擴充 `internal/tui/render_table_test.go` 的 `TestRenderTableCanvas_FourSeatRiichiSticksAndPersistentTing`（含 Narrow/Wide/ASCII 與 `ColorLevelNone` 檢查欄 6 無 `BG`/`Reverse`、欄 7 為 `▎`＋`RiichiInvStyle()`）。
- 執行 `make check`、`GOWORK=off make check` 與 `openspec validate fix-left-riichi-stick-narrow-bg --strict`。
