# Design

## Context

`GlyphSet`（`internal/tui/glyphs.go`）已明確區分左側直線 `V`（Narrow 為 `"│ "`）與右封閉直線 `VR`（Narrow 為 `" │"`），用於分別配對 `TL`/`BL`（`"┌─"`/`"└─"`）與 `TR`/`BR`（`"─┐"`/`"─┘"`）。全套件盤點顯示僅 [`renderLeftMeld`](file:///home/antigravity/gjchentw/go-qkmj/internal/tui/render_seats.go#L385-L397) 第 394 行誤將 `TR`/`BR` 配上 `gs.V`（動機詳見 `proposal.md`）。

## Goals / Non-Goals

**Goals:**
- 修正 `renderLeftMeld` 使用 `gs.VR` 繪製非槓副露中段直線，使 Narrow UTF-8 下上家副露右括號於第 7 欄連續銜接。
- 補齊 `TestRenderTableCanvas_NarrowSymmetryAcrossBoxes` 對上家／下家副露括號的單元測試，防止日後迴歸。

**Non-Goals:**
- 不更動 `GlyphSet` 定義（`gs.VR` 已完整實作並覆蓋 Narrow / Wide / ASCII 三模式）。
- 不調整上家／下家副露座標、槓牌全形 `'杠'` 樣式或其他已對齊之框線元件。

## Decisions

### Decision 1：`renderLeftMeld` 非槓中段改用既有 `gs.VR`
- **做法**：將 `internal/tui/render_seats.go:394` 的 `c.WriteString(topRow+1, 6, gs.V, CellStyle{})` 改為 `c.WriteString(topRow+1, 6, gs.VR, CellStyle{})`。
- **原因**：
  - 遵循 `golang-design-patterns` 最小變動原則，直接複用既有 `GlyphSet.VR` 契約，零新增欄位或抽象。
  - 在 `GlyphModeWide` 與 `GlyphModeASCII` 中 `VR == V`，完全零副作用；在 `GlyphModeNarrow` 中 `VR == " │"`，與 `TR == "─┐"`、`BR == "─┘"` 同落於欄 7，與下家 `renderRightMeld`（欄 50–51：`┌─` / `│ ` / `└─`）精準鏡像對稱。

## Risks / Trade-offs

- **[Risk] 既有測試若曾以舊錯位輸出做快照比對可能受影響**
  → **Mitigation**：已確認 `render_table_test.go` 現有測試皆未斷言上家副露中段為 `"│ "`；此次將直接新增明確的 Narrow 鏡像對稱斷言並驗證全套 `make check`。
