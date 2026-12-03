package tui

import "strings"

// LobbyRenderState is the immutable input snapshot for pure 80x24 lobby screen rendering.
type LobbyRenderState struct {
	GlyphMode    GlyphMode
	Palette      Palette
	NodeName     string
	Messages     []ChatLine
	InputText    string
	InputCursor  int
	PromptText   string
	PromptAnswer string
	PromptCursor int
	PagerLines   []string
	PagerPage    int
}

// RenderLobbyCanvas renders the 80x24 Lobby / AtTable / Auth screen onto a fresh Canvas
// and returns the canvas along with the logical hardware cursor coordinates (cx, cy).
func RenderLobbyCanvas(state LobbyRenderState) (canvas *Canvas, cx, cy int) {
	c := NewCanvas(state.GlyphMode)
	gs := GlyphSetFor(state.GlyphMode)

	// Vertical outer frame bars at cols 0 and 76..77 across rows 0..23.
	for row := range ScreenRows {
		c.WriteString(row, 0, gs.V, CellStyle{})
		c.WriteString(row, 76, gs.VR, CellStyle{})
	}

	// Row 22 horizontal divider with embedded NodeName badge.
	c.WriteString(22, 0, gs.LT, CellStyle{})
	for col := 2; col < 76; col += 2 {
		c.WriteString(22, col, gs.H, CellStyle{})
	}
	c.WriteString(22, 76, gs.RT, CellStyle{})
	if state.NodeName != "" {
		badge := " Node: " + state.NodeName + " "
		bw := StringDisplayWidth(badge, state.GlyphMode)
		startCol := max(4, 74-bw)
		if startCol%2 == 1 {
			startCol--
		}
		c.WriteStringClipped(22, startCol, 74-startCol, badge, CellStyle{FG: state.Palette.HintFG, Bold: true})
	}

	// Row 23 input header "【對話】" at (23, 2).
	c.WriteString(23, 2, "【對話】", CellStyle{})

	// Render either Pager overlay or scrolling message viewport into rows 0..21 cols 2..75.
	if len(state.PagerLines) > 0 {
		return renderLobbyPager(c, state)
	}
	renderWrappedMessages(c, 0, 2, LobbyMsgH, LobbyMsgW, state.Messages, state.Palette, state.GlyphMode)

	// Row 23: active prompt temporarily replaces regular input bar.
	if state.PromptText != "" {
		pw := c.WriteStringClipped(23, 11, LobbyInputW, state.PromptText, CellStyle{FG: state.Palette.HintFG, Bold: true})
		rem := max(0, LobbyInputW-pw)
		c.WriteStringClipped(23, 11+pw, rem, state.PromptAnswer, CellStyle{})
		cursorX := min(11+LobbyInputW, 11+pw+state.PromptCursor)
		return c, cursorX, 23
	}

	c.WriteStringClipped(23, 11, LobbyInputW, state.InputText, CellStyle{})
	cursorX := min(11+LobbyInputW, 11+state.InputCursor)
	return c, cursorX, 23
}

func renderLobbyPager(c *Canvas, state LobbyRenderState) (canvas *Canvas, cx, cy int) {
	c.ClearRect(0, 2, LobbyMsgH, LobbyMsgW)
	start := max(0, state.PagerPage*LobbyMsgH)
	end := min(len(state.PagerLines), start+LobbyMsgH)
	for i := start; i < end; i++ {
		c.WriteStringClipped(i-start, 2, LobbyMsgW, state.PagerLines[i], CellStyle{})
	}
	prompt := "請按 <ENTER> 繼續......."
	if end < len(state.PagerLines) {
		prompt = "請按 <ENTER> 至下一頁......"
	}
	pw := c.WriteStringClipped(23, 11, LobbyInputW, prompt, CellStyle{FG: state.Palette.HintFG, Bold: true})
	return c, 11 + pw, 23
}

func renderWrappedMessages(
	c *Canvas,
	topRow, leftCol, height, width int,
	messages []ChatLine,
	pal Palette,
	mode GlyphMode,
) {
	type styledLine struct {
		text  string
		style CellStyle
	}
	var wrapped []styledLine
	for _, msg := range messages {
		st := CellStyle{}
		if msg.IsError && pal.Level != ColorLevelNone {
			st.FG = pal.ErrorFG
		} else if msg.IsHint && pal.Level != ColorLevelNone {
			st.FG = pal.HintFG
		}
		for _, part := range WrapByWidth(msg.Text, width, mode) {
			wrapped = append(wrapped, styledLine{text: part, style: st})
		}
	}
	if len(wrapped) == 0 {
		return
	}

	// Classic QKMJ leaves the first row of a freshly cleared message box blank when lines fit in height-1.
	startRow := topRow
	visible := wrapped
	if len(wrapped) <= height-1 {
		startRow = topRow + 1
	} else if len(wrapped) > height {
		visible = wrapped[len(wrapped)-height:]
	}
	for i, ln := range visible {
		if startRow+i >= topRow+height {
			break
		}
		text := strings.TrimRight(ln.text, "\r")
		c.WriteStringClipped(startRow+i, leftCol, width, text, ln.style)
	}
}
