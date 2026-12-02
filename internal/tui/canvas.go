package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// Cell represents a single logical column cell in the deterministic 80x24 Canvas.
type Cell struct {
	Rune         rune
	Width        uint8
	Continuation bool
	Style        CellStyle
}

// Canvas is a deterministic 80x24 cell buffer used to render both the Lobby and Playing
// screens at exact (row, col) coordinates without flow-layout drift or stale artifacts.
type Canvas struct {
	mode  GlyphMode
	cells [ScreenRows][ScreenCols]Cell
}

// NewCanvas allocates a blank 80x24 Canvas filled with spaces under glyph mode.
func NewCanvas(mode GlyphMode) *Canvas {
	if !mode.Valid() {
		mode = GlyphModeNarrow
	}
	c := &Canvas{mode: mode}
	c.Clear()
	return c
}

// Mode returns the GlyphMode configured for this Canvas.
func (c *Canvas) Mode() GlyphMode { return c.mode }

// Clear resets every cell in the 80x24 buffer to a plain space.
func (c *Canvas) Clear() {
	blank := Cell{Rune: ' ', Width: 1}
	for r := range ScreenRows {
		for col := range ScreenCols {
			c.cells[r][col] = blank
		}
	}
}

// CellAt returns the cell at (row, col), or a blank space cell if out of bounds.
func (c *Canvas) CellAt(row, col int) Cell {
	if row < 0 || row >= ScreenRows || col < 0 || col >= ScreenCols {
		return Cell{Rune: ' ', Width: 1}
	}
	return c.cells[row][col]
}

// SetRune writes r at (row, col) with style and returns the display width written (0, 1, or 2).
// Overwriting either half of an existing 2-column rune cleanly replaces the orphaned half with a space.
func (c *Canvas) SetRune(row, col int, r rune, style CellStyle) int {
	if row < 0 || row >= ScreenRows || col < 0 || col >= ScreenCols {
		return 0
	}
	w := RuneDisplayWidth(r, c.mode)
	if w <= 0 {
		return 0
	}
	if w == 2 && col+1 >= ScreenCols {
		c.clearCell(row, col)
		return 0
	}

	c.clearOverlap(row, col)
	if w == 2 {
		c.clearOverlap(row, col+1)
	}

	width := uint8(1)
	if w >= 2 {
		width = 2
	}
	c.cells[row][col] = Cell{
		Rune:  r,
		Width: width,
		Style: style,
	}
	if w == 2 {
		c.cells[row][col+1] = Cell{
			Rune:         0,
			Width:        0,
			Continuation: true,
			Style:        style,
		}
	}
	return w
}

func (c *Canvas) clearOverlap(row, col int) {
	cell := c.cells[row][col]
	if cell.Continuation && col > 0 {
		c.cells[row][col-1] = Cell{Rune: ' ', Width: 1}
		c.cells[row][col] = Cell{Rune: ' ', Width: 1}
		return
	}
	if cell.Width == 2 && col+1 < ScreenCols {
		c.cells[row][col] = Cell{Rune: ' ', Width: 1}
		c.cells[row][col+1] = Cell{Rune: ' ', Width: 1}
	}
}

func (c *Canvas) clearCell(row, col int) {
	c.clearOverlap(row, col)
	c.cells[row][col] = Cell{Rune: ' ', Width: 1}
}

// WriteString writes s starting at (row, col) with style, clipping at ScreenCols.
func (c *Canvas) WriteString(row, col int, s string, style CellStyle) int {
	if row < 0 || row >= ScreenRows || col >= ScreenCols {
		return 0
	}
	cur := col
	written := 0
	for _, r := range s {
		if cur >= ScreenCols {
			break
		}
		if cur < 0 {
			w := RuneDisplayWidth(r, c.mode)
			cur += w
			continue
		}
		w := c.SetRune(row, cur, r, style)
		if w == 0 {
			break
		}
		cur += w
		written += w
	}
	return written
}

// WriteStringClipped writes s starting at (row, col) without exceeding maxCols display width
// and without splitting a 2-column rune across the boundary.
func (c *Canvas) WriteStringClipped(row, col, maxCols int, s string, style CellStyle) int {
	if maxCols <= 0 || row < 0 || row >= ScreenRows || col >= ScreenCols {
		return 0
	}
	cur := col
	written := 0
	for _, r := range s {
		w := RuneDisplayWidth(r, c.mode)
		if w <= 0 || written+w > maxCols || cur+w > ScreenCols {
			break
		}
		actual := c.SetRune(row, cur, r, style)
		if actual == 0 {
			break
		}
		cur += actual
		written += actual
	}
	return written
}

// FillRect fills a rectangle of height rows and width columns with r and style.
func (c *Canvas) FillRect(row, col, height, width int, r rune, style CellStyle) {
	step := max(1, RuneDisplayWidth(r, c.mode))
	for dr := range height {
		for dc := 0; dc < width; dc += step {
			c.SetRune(row+dr, col+dc, r, style)
		}
	}
}

// ClearRect fills a rectangle with unstyled spaces.
func (c *Canvas) ClearRect(row, col, height, width int) {
	c.FillRect(row, col, height, width, ' ', CellStyle{})
}

// PlainRow returns the unstyled text of row across columns [0, cols).
func (c *Canvas) PlainRow(row, cols int) string {
	if row < 0 || row >= ScreenRows {
		return ""
	}
	cols = min(cols, ScreenCols)
	var b strings.Builder
	for col := range cols {
		cell := c.cells[row][col]
		if cell.Continuation {
			continue
		}
		b.WriteRune(cell.Rune)
	}
	return b.String()
}

// RowWidth returns the sum of cell display widths in row across columns [0, cols).
func (c *Canvas) RowWidth(row, cols int) int {
	if row < 0 || row >= ScreenRows {
		return 0
	}
	cols = min(cols, ScreenCols)
	total := 0
	for col := range cols {
		total += int(c.cells[row][col].Width)
	}
	return total
}

// Render converts the 80x24 Canvas into a terminal-ready string with ANSI styling,
// returning the rendered string and the uniform (offsetX, offsetY) origin used.
// When termW < 80 or termH < 24, a safe Traditional Chinese resize prompt is returned.
func (c *Canvas) Render(colorLevel ColorLevel, termW, termH int) (content string, offsetX, offsetY int) {
	if termW > 0 && termH > 0 && (termW < ScreenCols || termH < ScreenRows) {
		return RenderTooSmall(termW, termH), 0, 0
	}
	if termW > ScreenCols {
		offsetX = (termW - ScreenCols) / 2
	}
	if termH > ScreenRows {
		offsetY = (termH - ScreenRows) / 2
	}

	leftPad := strings.Repeat(" ", offsetX)
	var out strings.Builder
	for range offsetY {
		out.WriteByte('\n')
	}
	for row := range ScreenRows {
		if row > 0 {
			out.WriteByte('\n')
		}
		if offsetX > 0 {
			out.WriteString(leftPad)
		}
		c.renderRow(&out, row, colorLevel)
	}
	return out.String(), offsetX, offsetY
}

func (c *Canvas) renderRow(out *strings.Builder, row int, colorLevel ColorLevel) {
	var (
		runBuf      strings.Builder
		activeStyle CellStyle
		hasRun      bool
	)
	flush := func() {
		if !hasRun || runBuf.Len() == 0 {
			return
		}
		out.WriteString(renderStyledRun(runBuf.String(), activeStyle, colorLevel))
		runBuf.Reset()
		hasRun = false
	}

	for col := range FrameCols {
		cell := c.cells[row][col]
		if cell.Continuation {
			continue
		}
		if hasRun && cell.Style != activeStyle {
			flush()
		}
		if !hasRun {
			activeStyle = cell.Style
			hasRun = true
		}
		runBuf.WriteRune(cell.Rune)
	}
	flush()
}

func renderStyledRun(text string, style CellStyle, colorLevel ColorLevel) string {
	useColor := colorLevel != ColorLevelNone
	if (!useColor || (style.FG == "" && style.BG == "")) && !style.Bold && !style.Reverse && !style.Underline {
		return text
	}
	st := lipgloss.NewStyle()
	if useColor && style.FG != "" {
		st = st.Foreground(lipgloss.Color(style.FG))
	}
	if useColor && style.BG != "" {
		st = st.Background(lipgloss.Color(style.BG))
	}
	if style.Bold {
		st = st.Bold(true)
	}
	if style.Reverse {
		st = st.Reverse(true)
	}
	if style.Underline {
		st = st.Underline(true)
	}
	return st.Render(text)
}

// RenderTooSmall returns a safe notice when the terminal is smaller than 80x24.
func RenderTooSmall(termW, termH int) string {
	return fmt.Sprintf(
		"終端機視窗過小（目前 %d×%d），請調整至至少 80×24。\n牌局狀態維持不變，放大視窗後將自動重繪。",
		termW,
		termH,
	)
}
