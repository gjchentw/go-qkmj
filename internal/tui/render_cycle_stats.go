package tui

import (
	"fmt"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

var cycleStatsDividerCols = [...]int{11, 23, 33, 39, 45}

func isCycleStatsDividerCol(col int) bool {
	for _, c := range cycleStatsDividerCols {
		if col == c {
			return true
		}
	}
	return false
}

func drawCycleStatsRule(c *Canvas, row int, left, fill, junction, right string) {
	c.WriteString(row, 5, left, CellStyle{})
	for col := 7; col < 51; col += 2 {
		if isCycleStatsDividerCol(col) {
			c.WriteString(row, col, junction, CellStyle{})
		} else {
			c.WriteString(row, col, fill, CellStyle{})
		}
	}
	c.WriteString(row, 51, right, CellStyle{})
}

func formatCycleElapsed(d time.Duration) string {
	sec := max(0, int(d/time.Second))
	return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
}

func renderCycleStatsScreen(c *Canvas, state TableRenderState, gs GlyphSet) {
	// Clear the entire left table area (rows 0..17, cols 2..55), preserving the right panel and bottom chat/input.
	c.ClearRect(0, 2, 18, 54)

	var elapsed time.Duration
	if state.CycleStats != nil {
		elapsed = state.CycleStats.Elapsed
	}
	c.WriteString(2, 9, "以下是這四圈的統計資料,所花時間為 ", state.Palette.CycleTitleStyle())
	c.WriteString(2, 43, formatCycleElapsed(elapsed), state.Palette.CycleTimeStyle())

	// Row 4: Top border (no inner vertical junctions).
	drawCycleStatsRule(c, 4, gs.TL, gs.H, gs.H, gs.TR)

	// Row 5: Column headers (outer borders only, no inner vertical dividers).
	c.WriteString(5, 5, gs.V, CellStyle{})
	c.WriteString(5, 51, gs.VR, CellStyle{})
	hdrStyle := state.Palette.CycleHeaderStyle()
	c.WriteString(5, 7, "座位", hdrStyle)
	c.WriteString(5, 13, "使用者代號", hdrStyle)
	c.WriteString(5, 25, "輸贏金額", hdrStyle)
	c.WriteString(5, 35, "放槍", hdrStyle)
	c.WriteString(5, 41, "胡牌", hdrStyle)
	c.WriteString(5, 47, "自摸", hdrStyle)

	// Row 6: Double-line separator beneath the header.
	drawCycleStatsRule(c, 6, gs.DoubleLT, gs.DoubleH, gs.DoubleTT, gs.DoubleRT)

	// Rows 7, 9, 11, 13: Fixed East/South/West/North seat rows with separators on rows 8, 10, 12.
	for idx, seat := range rules.AllSeats {
		row := 7 + 2*idx
		renderCycleStatsRow(c, row, seat, state, gs)
		if idx < len(rules.AllSeats)-1 {
			drawCycleStatsRule(c, row+1, gs.LT, gs.H, gs.Cross, gs.RT)
		}
	}

	// Row 14: Bottom border.
	drawCycleStatsRule(c, 14, gs.BL, gs.H, gs.BT, gs.BR)

	// Row 16: Continue checkbox or post-confirm status.
	if state.CycleConfirmed {
		c.ClearRect(16, 18, 2, 30)
		c.WriteString(16, 22, "開始新的牌局...", CellStyle{})
		return
	}
	c.WriteString(16, 20, "[ ] <- 在此按鍵繼續", CellStyle{})
}

func renderCycleStatsRow(c *Canvas, row int, seat rules.Seat, state TableRenderState, gs GlyphSet) {
	c.WriteString(row, 5, gs.V, CellStyle{})
	for _, col := range cycleStatsDividerCols {
		c.WriteString(row, col, gs.V, CellStyle{})
	}
	c.WriteString(row, 51, gs.VR, CellStyle{})

	var st rules.SeatCycleStats
	if state.CycleStats != nil && state.CycleStats.Stats != nil {
		st = state.CycleStats.Stats[seat]
	}

	c.WriteString(row, 7, seatWindChar(seat)+"家", state.Palette.CycleSeatStyle())
	c.WriteStringClipped(row, 13, 10, seatUsername(state.Summary, seat), state.Palette.CycleNameStyle())

	numStyle := state.Palette.CycleNumStyle()
	c.WriteStringClipped(row, 26, 7, fmt.Sprintf("%+6d", st.NetDelta), numStyle)
	c.WriteStringClipped(row, 36, 3, fmt.Sprintf("%2d", st.DealIns), numStyle)
	c.WriteStringClipped(row, 42, 3, fmt.Sprintf("%2d", st.DiscardWins), numStyle)
	c.WriteStringClipped(row, 48, 3, fmt.Sprintf("%2d", st.SelfDrawWins), numStyle)
}
