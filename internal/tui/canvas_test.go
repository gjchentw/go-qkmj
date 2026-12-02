package tui

import (
	"strings"
	"testing"
)

func TestCanvas_WideCharOverwriteAndWidthInvariant(t *testing.T) {
	t.Parallel()

	c := NewCanvas(GlyphModeNarrow)
	if w := c.WriteString(5, 12, "一萬", CellStyle{FG: "#ff5f5f", Bold: true}); w != 4 {
		t.Fatalf("WriteString('一萬') width = %d, want 4", w)
	}
	if cell := c.CellAt(5, 12); cell.Rune != '一' || cell.Width != 2 || cell.Continuation {
		t.Fatalf("cell(5,12) = %+v", cell)
	}
	if cell := c.CellAt(5, 13); !cell.Continuation || cell.Width != 0 {
		t.Fatalf("cell(5,13) = %+v, want continuation", cell)
	}
	if cell := c.CellAt(5, 14); cell.Rune != '萬' || cell.Width != 2 {
		t.Fatalf("cell(5,14) = %+v", cell)
	}

	// Overwrite right half of '一' (col 13) with 'X' -> col 12 MUST become space (no dangling wide rune!).
	c.SetRune(5, 13, 'X', CellStyle{})
	if cell := c.CellAt(5, 12); cell.Rune != ' ' || cell.Width != 1 {
		t.Fatalf("left half after right-half overwrite = %+v, want space", cell)
	}
	if cell := c.CellAt(5, 13); cell.Rune != 'X' || cell.Width != 1 {
		t.Fatalf("overwritten cell = %+v, want 'X'", cell)
	}
	// Overwrite left half of '萬' (col 14) with 'Y' -> col 15 MUST become space.
	c.SetRune(5, 14, 'Y', CellStyle{})
	if cell := c.CellAt(5, 15); cell.Rune != ' ' || cell.Width != 1 || cell.Continuation {
		t.Fatalf("right half after left-half overwrite = %+v, want clean space", cell)
	}

	// Overwrite spanning into the left half of another wide rune.
	c.WriteString(6, 10, "東風", CellStyle{})
	c.SetRune(6, 11, '紅', CellStyle{})
	if cell := c.CellAt(6, 10); cell.Rune != ' ' || cell.Width != 1 {
		t.Fatalf("cell(6,10) = %+v, want space", cell)
	}
	if cell := c.CellAt(6, 11); cell.Rune != '紅' || cell.Width != 2 {
		t.Fatalf("cell(6,11) = %+v, want 紅", cell)
	}
	if cell := c.CellAt(6, 13); cell.Rune != ' ' || cell.Width != 1 {
		t.Fatalf("cell(6,13) = %+v, want clean space", cell)
	}

	// Every row must maintain exact logical display width = FrameCols (78) and ScreenCols (80).
	for r := range ScreenRows {
		if w := c.RowWidth(r, FrameCols); w != FrameCols {
			t.Fatalf("row %d FrameCols width = %d, want %d", r, w, FrameCols)
		}
		if w := c.RowWidth(r, ScreenCols); w != ScreenCols {
			t.Fatalf("row %d ScreenCols width = %d, want %d", r, w, ScreenCols)
		}
	}
}

func TestCanvas_WriteStringClippedAndWideMode(t *testing.T) {
	t.Parallel()

	c := NewCanvas(GlyphModeNarrow)
	// Max 3 cols cannot fit two 2-col runes ("一萬" needs 4 cols), so only "一" (2 cols) fits cleanly.
	if w := c.WriteStringClipped(0, 2, 3, "一萬", CellStyle{}); w != 2 {
		t.Fatalf("WriteStringClipped(max=3, '一萬') = %d, want 2", w)
	}
	if c.CellAt(0, 2).Rune != '一' || c.CellAt(0, 4).Rune != ' ' {
		t.Fatalf("unexpected cells after clip: (0,2)=%+v (0,4)=%+v", c.CellAt(0, 2), c.CellAt(0, 4))
	}

	// Wide CJK mode treats box characters as 2 columns.
	cw := NewCanvas(GlyphModeWide)
	gs := GlyphSetFor(GlyphModeWide)
	cw.WriteString(18, 0, gs.LT, CellStyle{})
	if cell := cw.CellAt(18, 0); cell.Rune != '├' || cell.Width != 2 {
		t.Fatalf("wide mode LT cell = %+v, want width 2", cell)
	}
	if !cw.CellAt(18, 1).Continuation {
		t.Fatal("expected col 1 continuation in wide mode")
	}
	if w := cw.RowWidth(18, FrameCols); w != FrameCols {
		t.Fatalf("wide mode row width = %d, want %d", w, FrameCols)
	}
}

func TestCanvas_RenderOffsetsTooSmallAndNoColor(t *testing.T) {
	t.Parallel()

	c := NewCanvas(GlyphModeNarrow)
	c.WriteString(0, 0, "一萬", CellStyle{FG: "#ff5f5f", Bold: true})
	c.WriteString(1, 0, "莊", CellStyle{Reverse: true})

	// Too small terminal -> safe Traditional Chinese prompt.
	small, ox, oy := c.Render(ColorLevelTrueColor, 60, 20)
	if ox != 0 || oy != 0 {
		t.Fatalf("too small offsets = (%d,%d), want (0,0)", ox, oy)
	}
	if !strings.Contains(small, "80×24") || !strings.Contains(small, "60×20") {
		t.Fatalf("too small prompt missing dimensions: %q", small)
	}

	// Larger terminal (100x30) -> uniform centered offset (10, 3).
	large, ox, oy := c.Render(ColorLevelTrueColor, 100, 30)
	if ox != 10 || oy != 3 {
		t.Fatalf("100x30 offsets = (%d,%d), want (10,3)", ox, oy)
	}
	lines := strings.Split(large, "\n")
	if len(lines) != ScreenRows+oy {
		t.Fatalf("rendered line count = %d, want %d", len(lines), ScreenRows+oy)
	}
	if !strings.HasPrefix(lines[oy], strings.Repeat(" ", ox)) {
		t.Fatalf("row %d missing %d-space horizontal offset", oy, ox)
	}

	// ColorLevelNone -> zero foreground/background ANSI color codes (38;/48;/30-37/90-97),
	// while still allowing reverse/bold SGR attributes (1m / 7m).
	mono, _, _ := c.Render(ColorLevelNone, 80, 24)
	if strings.Contains(mono, "\x1b[38;") || strings.Contains(mono, "\x1b[48;") || strings.Contains(mono, "ff5f5f") {
		t.Fatalf("ColorLevelNone emitted color escape codes: %q", mono)
	}
	if !strings.Contains(mono, "一萬") || !strings.Contains(mono, "莊") {
		t.Fatalf("ColorLevelNone output missing text: %q", mono)
	}
}
