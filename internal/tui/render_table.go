package tui

import (
	"fmt"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// SubChoiceKind identifies what kind of multi-option selector occupies rows 15..17 cols 58..75.
type SubChoiceKind uint8

const (
	SubChoiceNone SubChoiceKind = iota
	SubChoiceChow
	SubChoiceKong
)

// SubChoiceState holds the active multi-option choices shown in the right sub-box.
type SubChoiceState struct {
	Kind     SubChoiceKind
	Labels   []string
	Tiles    []rules.Tile
	Chows    []rules.ChowOption
	IsAdded  []bool // for SubChoiceKong: true if added kong, false if concealed kong
	Selected int
}

// ActionBarState summarizes the classic 0..4 action bar plus 95p3+ self-declare extras (5聽 / 6九).
type ActionBarState struct {
	Active           bool
	CanChow          bool
	CanPong          bool
	CanKong          bool
	CanWin           bool
	CanNineTerminals bool
	Selected         int // 0..4 for classic bar, 5 for Riichi, 6 for NineTerminals
}

// LastDiscardDisplay records the most recent public discard shown in the right sub-box.
type LastDiscardDisplay struct {
	Seat rules.Seat
	Tile rules.Tile
}

// TableRenderState is the immutable snapshot for pure 80x24 Playing screen rendering.
type TableRenderState struct {
	GlyphMode       GlyphMode
	Palette         Palette
	ViewerSeat      rules.Seat
	Summary         table.Summary
	Snapshot        *rules.HandSnapshot
	Settled         *rules.HandSettledEvent
	CycleStats      *rules.RoundCycleCompletedEvent
	CycleConfirmed  bool
	InputMode       InputMode
	PlaySub         PlaySubState
	Overlay         OverlayKind
	SelectedTileIdx int
	PendingRiichi   bool
	ActionOptions   ActionBarState
	SubChoice       *SubChoiceState
	LastDiscard     *LastDiscardDisplay
	LiveThinking    map[rules.Seat]time.Duration
	Messages        []ChatLine
	InputText       string
	InputCursor     int
	PromptText      string
	PromptAnswer    string
	PromptCursor    int
	WaitEnterPrompt string
}

// RenderTableCanvas renders the complete 80x24 Playing screen onto a fresh Canvas
// and returns the canvas along with logical hardware cursor coordinates (cx, cy).
func RenderTableCanvas(state TableRenderState) (canvas *Canvas, cx, cy int) {
	c := NewCanvas(state.GlyphMode)
	gs := GlyphSetFor(state.GlyphMode)

	drawTableFrame(c, gs)
	drawTableBox(c, gs)

	selX, selY := renderAllSeats(c, state, gs)
	renderSharedRiver(c, state)
	renderInfoPanel(c, state)
	renderPlayerList(c, state)
	actionX, actionY := renderActionBar(c, state)
	subX := renderRightSubBox(c, state, gs)
	renderCompassAndTimers(c, state, gs)
	renderHandOverlay(c, state, gs)

	renderWrappedMessages(c, 19, 2, TableMsgH, TableMsgW, state.Messages, state.Palette, state.GlyphMode)
	inputX := renderTableInputLine(c, state)

	cx, cy = resolveTableCursor(state, selX, selY, actionX, actionY, subX, 16, inputX, 23)
	return c, cx, cy
}

func drawTableFrame(c *Canvas, gs GlyphSet) {
	for row := range ScreenRows {
		c.WriteString(row, 0, gs.V, CellStyle{})
		c.WriteString(row, 56, gs.V, CellStyle{})
		c.WriteString(row, 76, gs.VR, CellStyle{})
	}
	// Row 18 main bottom divider.
	c.WriteString(18, 0, gs.LT, CellStyle{})
	for col := 2; col < 56; col += 2 {
		c.WriteString(18, col, gs.H, CellStyle{})
	}
	c.WriteString(18, 56, gs.Cross, CellStyle{})
	for col := 58; col < 76; col += 2 {
		c.WriteString(18, col, gs.H, CellStyle{})
	}
	c.WriteString(18, 76, gs.RT, CellStyle{})

	// Right panel horizontal dividers at rows 1, 3, 12.
	for _, row := range []int{1, 3, 12} {
		c.WriteString(row, 56, gs.LT, CellStyle{})
		for col := 58; col < 76; col += 2 {
			c.WriteString(row, col, gs.H, CellStyle{})
		}
		c.WriteString(row, 76, gs.RT, CellStyle{})
	}

	// Right panel vertical center divider at col 66 (rows 0..3).
	c.WriteString(0, 66, gs.V, CellStyle{})
	c.WriteString(1, 66, gs.Cross, CellStyle{})
	c.WriteString(2, 66, gs.V, CellStyle{})
	c.WriteString(3, 66, gs.BT, CellStyle{})

	c.WriteString(23, 2, "【對話】", CellStyle{})
}

func drawTableBox(c *Canvas, gs GlyphSet) {
	c.WriteString(4, 10, gs.TableTL, CellStyle{})
	c.WriteString(13, 10, gs.TableBL, CellStyle{})
	for col := 12; col < 46; col += 2 {
		c.WriteString(4, col, gs.H, CellStyle{})
		c.WriteString(13, col, gs.H, CellStyle{})
	}
	c.WriteString(4, 46, gs.TableTR, CellStyle{})
	c.WriteString(13, 46, gs.TableBR, CellStyle{})
	for row := 5; row <= 12; row++ {
		c.WriteString(row, 10, gs.V, CellStyle{})
		c.WriteString(row, 46, gs.VR, CellStyle{})
	}
}

func seatWindChar(seat rules.Seat) string {
	switch seat {
	case rules.Seat1:
		return "東"
	case rules.Seat2:
		return "南"
	case rules.Seat3:
		return "西"
	case rules.Seat4:
		return "北"
	case rules.SeatUnknown:
		return "　"
	default:
		return "　"
	}
}

func renderInfoPanel(c *Canvas, state TableRenderState) {
	roundWind := "東"
	dealerChar := "東"
	streak := 0
	selfWind := seatWindChar(state.ViewerSeat)
	remaining := 0

	if snap := state.Snapshot; snap != nil {
		if snap.RoundWind.Valid() {
			roundWind = snap.RoundWind.String()
		}
		if snap.Dealer.Valid() {
			dealerChar = seatWindChar(snap.Dealer)
		}
		streak = snap.DealerStreak
		if pv, ok := snap.Seats[state.ViewerSeat]; ok && pv.SeatWind.Valid() {
			selfWind = pv.SeatWind.String()
		}
		remaining = max(0, snap.DrawableRemaining)
	}

	c.WriteString(0, 58, roundWind+"風"+dealerChar+"局", CellStyle{})
	c.WriteString(0, 68, "連", CellStyle{})
	if streak >= 10 {
		c.WriteString(0, 70, FormatFullWidthNumber(streak, 2), CellStyle{})
	} else {
		c.WriteString(0, 71, FormatFullWidthNumber(streak, 1), CellStyle{})
	}
	c.WriteString(0, 74, "莊", CellStyle{})

	c.WriteString(2, 58, "門風：", CellStyle{})
	c.WriteString(2, 64, selfWind, CellStyle{})
	c.WriteString(2, 68, "剩", CellStyle{})
	c.WriteString(2, 70, FormatFullWidthNumber(remaining, 2), CellStyle{})
	c.WriteString(2, 74, "張", CellStyle{})
}

func isPreSettlementOverlay(overlay OverlayKind) bool {
	return overlay == OverlayWin || overlay == OverlaySettle || overlay == OverlayDraw
}

func renderPlayerList(c *Canvas, state TableRenderState) {
	bySeat := make(map[rules.Seat]table.SeatSummary, 4)
	for _, s := range state.Summary.Seats {
		bySeat[s.Seat] = s
	}
	dealer := rules.SeatUnknown
	if state.Snapshot != nil {
		dealer = state.Snapshot.Dealer
	}
	showPreSettlement := state.Settled != nil && isPreSettlementOverlay(state.Overlay)
	for idx, seat := range rules.AllSeats {
		nameRow := 4 + 2*idx
		balRow := nameRow + 1
		c.WriteString(nameRow, 58, seatWindChar(seat)+"家：", CellStyle{})
		if s, ok := bySeat[seat]; ok {
			c.WriteStringClipped(nameRow, 64, 10, s.Username, CellStyle{})
			bal := s.Balance
			if showPreSettlement {
				if change, has := state.Settled.Balances[seat]; has {
					bal = change.Before
				}
			}
			c.WriteString(balRow, 62, "＄", CellStyle{})
			c.WriteStringClipped(balRow, 64, 9, fmt.Sprintf("%-9d", bal), CellStyle{})
		}
		if seat == dealer {
			c.WriteString(nameRow, 74, "莊", CellStyle{Reverse: true, Bold: true})
		}
	}
}

func actionBarAvailability(state TableRenderState) (avail [6]bool, active bool) {
	act := state.ActionOptions
	noOverlay := state.Overlay == OverlayNone
	active = act.Active && noOverlay
	selfRiichi := state.Snapshot != nil && state.Snapshot.Riichi[state.ViewerSeat]
	avail = [6]bool{
		active,
		active && act.CanChow,
		active && act.CanPong,
		active && act.CanKong,
		active && act.CanWin,
		noOverlay && (state.PendingRiichi || selfRiichi),
	}
	return avail, active
}

func renderActionBar(c *Canvas, state TableRenderState) (cursorX, cursorY int) {
	labels := [6]string{"無", "吃", "碰", "槓", "胡", "聽"}
	act := state.ActionOptions
	avail, active := actionBarAvailability(state)

	for i := range 6 {
		col := 59 + 3*i
		numStyle := CellStyle{}
		if active && state.InputMode == InputModeAction && act.Selected == i {
			numStyle = CellStyle{Reverse: true, Bold: true}
		}
		c.SetRune(13, col, rune('0'+i), numStyle)
		lblStyle := CellStyle{}
		if avail[i] {
			lblStyle = CellStyle{Reverse: true, Bold: true}
		}
		c.WriteString(14, col, labels[i], lblStyle)
	}

	sel := act.Selected
	if sel >= 0 && sel <= 5 {
		return 59 + 3*sel, 13
	}
	return 61, 16
}

func drawRightSubBoxFrame(c *Canvas, gs GlyphSet) {
	c.WriteString(15, 58, gs.TL, CellStyle{})
	c.WriteString(17, 58, gs.BL, CellStyle{})
	for col := 60; col < 74; col += 2 {
		c.WriteString(15, col, gs.H, CellStyle{})
		c.WriteString(17, col, gs.H, CellStyle{})
	}
	c.WriteString(15, 74, gs.TR, CellStyle{})
	c.WriteString(17, 74, gs.BR, CellStyle{})
	c.WriteString(16, 58, gs.V, CellStyle{})
	c.ClearRect(16, 60, 1, 14)
	c.WriteString(16, 74, gs.VR, CellStyle{})
}

func renderRightSubBox(c *Canvas, state TableRenderState, gs GlyphSet) int {
	// Priority 1: Multi-option SubChoice (Chow / Kong).
	if sc := state.SubChoice; sc != nil && sc.Kind != SubChoiceNone && len(sc.Labels) > 0 {
		drawRightSubBoxFrame(c, gs)
		return renderSubChoiceLabels(c, sc, state.GlyphMode)
	}

	// Priority 2: First-round Nine Terminals self-declare badge (6九).
	if state.ActionOptions.Active && state.ActionOptions.CanNineTerminals {
		drawRightSubBoxFrame(c, gs)
		renderExtraSelfDeclareOptions(c, state)
		return 61
	}

	// Priority 3: Recent public discard box.
	if ld := state.LastDiscard; ld != nil && ld.Tile.Valid() {
		drawRightSubBoxFrame(c, gs)
		rel := relativeSeatPrefix(state.ViewerSeat, ld.Seat)
		c.WriteString(16, 60, rel+"家打〔", CellStyle{})
		drawHorizontalTile(c, 16, 68, ld.Tile, state.Palette.TileStyle(ld.Tile))
		c.WriteString(16, 72, "〕", CellStyle{})
	}
	return 61
}

func renderSubChoiceLabels(c *Canvas, sc *SubChoiceState, mode GlyphMode) int {
	if sc.Kind == SubChoiceChow {
		cursorX := 61
		for k, lbl := range sc.Labels {
			col := 61 + 4*k
			st := CellStyle{}
			if k == sc.Selected {
				st = CellStyle{Reverse: true, Bold: true}
				cursorX = col
			}
			c.WriteStringClipped(16, col, 74-col, lbl, st)
		}
		return cursorX
	}

	const maxSubBoxWidth = 13 // cols 61..73
	start := subChoiceViewportStart(sc.Labels, sc.Selected, mode, maxSubBoxWidth)
	cursorX := 61
	col := 61
	for k := start; k < len(sc.Labels); k++ {
		lbl := sc.Labels[k]
		lw := StringDisplayWidth(lbl, mode)
		if k > start && col+lw > 74 {
			break
		}
		st := CellStyle{}
		if k == sc.Selected {
			st = CellStyle{Reverse: true, Bold: true}
			cursorX = col
		}
		w := c.WriteStringClipped(16, col, 74-col, lbl, st)
		col += w + 1
	}
	return cursorX
}

func subChoiceViewportStart(labels []string, selected int, mode GlyphMode, maxWidth int) int {
	if selected <= 0 || selected >= len(labels) {
		return 0
	}
	start := 0
	for start < selected {
		total := 0
		for i := start; i <= selected; i++ {
			if i > start {
				total++
			}
			total += StringDisplayWidth(labels[i], mode)
		}
		if total <= maxWidth {
			break
		}
		start++
	}
	return start
}

func renderExtraSelfDeclareOptions(c *Canvas, state TableRenderState) {
	inAction := state.InputMode == InputModeAction
	if state.ActionOptions.CanNineTerminals {
		drawExtraOptionBadge(c, 61, '6', '九', inAction && state.ActionOptions.Selected == 6)
	}
}

func drawExtraOptionBadge(c *Canvas, col int, digit, label rune, selected bool) {
	numSt := CellStyle{}
	if selected {
		numSt = CellStyle{Reverse: true, Bold: true}
	}
	c.SetRune(16, col, digit, numSt)
	c.SetRune(16, col+1, label, CellStyle{Reverse: true, Bold: true})
}

func relativeSeatPrefix(viewer, actor rules.Seat) string {
	switch actor {
	case viewer:
		return "玩"
	case viewer.Next():
		return "下"
	case viewer.Opposite():
		return "對"
	case viewer.Prev():
		return "上"
	default:
		return "玩"
	}
}

func renderCompassAndTimers(c *Canvas, state TableRenderState, gs GlyphSet) {
	c.WriteString(20, 64, gs.TL, CellStyle{})
	c.WriteString(20, 68, gs.TR, CellStyle{})
	c.WriteString(22, 64, gs.BL, CellStyle{})
	c.WriteString(22, 68, gs.BR, CellStyle{})

	self := state.ViewerSeat
	if !self.Valid() {
		self = rules.Seat1
	}
	right := self.Next()
	top := self.Opposite()
	left := self.Prev()

	currentTurn := rules.SeatUnknown
	if state.Snapshot != nil {
		currentTurn = state.Snapshot.CurrentTurn
	}

	drawCompassSeat := func(row, col int, seat rules.Seat) {
		st := CellStyle{}
		if seat == currentTurn {
			st = CellStyle{Reverse: true, Bold: true}
		}
		c.WriteString(row, col, seatWindChar(seat), st)
	}
	drawCompassSeat(22, 66, self)
	drawCompassSeat(21, 68, right)
	drawCompassSeat(20, 66, top)
	drawCompassSeat(21, 64, left)

	timerFor := func(seat rules.Seat) time.Duration {
		if state.LiveThinking != nil {
			if d, ok := state.LiveThinking[seat]; ok {
				return d
			}
		}
		if state.Snapshot != nil {
			return state.Snapshot.ThinkingTime[seat]
		}
		return 0
	}
	c.WriteString(19, 64, formatTimerRight(timerFor(top)), CellStyle{})
	c.WriteString(23, 64, formatTimerRight(timerFor(self)), CellStyle{})
	c.WriteString(21, 58, formatTimerRight(timerFor(left)), CellStyle{})
	c.WriteString(21, 71, formatTimerLeft(timerFor(right)), CellStyle{})
}

func formatTimerRight(d time.Duration) string {
	sec := max(0, int(d.Seconds()))
	mins := (sec / 60) % 60
	return fmt.Sprintf("%2d:%02d", mins, sec%60)
}

func formatTimerLeft(d time.Duration) string {
	sec := max(0, int(d.Seconds()))
	mins := (sec / 60) % 60
	return fmt.Sprintf("%-5s", fmt.Sprintf("%d:%02d", mins, sec%60))
}

func renderHandOverlay(c *Canvas, state TableRenderState, gs GlyphSet) {
	switch state.Overlay {
	case OverlayWin:
		renderWinOverlay(c, state)
	case OverlaySettle:
		renderSettleOverlay(c, state)
	case OverlayDraw:
		c.ClearRect(5, 12, 8, 34)
		c.WriteString(8, 24, drawOverlayTitle(state.Settled), CellStyle{Bold: true})
	case OverlayCycleStats:
		renderCycleStatsScreen(c, state, gs)
	case OverlayNone, OverlayPager:
	}
}

func drawOverlayTitle(settled *rules.HandSettledEvent) string {
	if settled == nil {
		return "和 局 流 局"
	}
	switch settled.Reason {
	case rules.HandEndExhausted:
		return "海 底 流 局"
	case rules.HandEndFourWinds:
		return "四 風 連 和"
	case rules.HandEndFourKongs:
		return "四 槓 流 局"
	case rules.HandEndTripleRon:
		return "一 炮 三 響"
	case rules.HandEndNineTerminals:
		return "九 么 九 和"
	case rules.HandEndUnknown, rules.HandEndWin, rules.HandEndAborted:
		return "和 局 流 局"
	default:
		return "和 局 流 局"
	}
}

func renderWinOverlay(c *Canvas, state TableRenderState) {
	c.ClearRect(5, 12, 8, 34)
	if state.Settled == nil || state.Settled.Score == nil {
		return
	}
	sc := state.Settled.Score
	winStyle := CellStyle{FG: state.Palette.Win, Bold: true}
	fanStyle := CellStyle{FG: state.Palette.Fan, Bold: true}
	totStyle := CellStyle{FG: state.Palette.Total, Bold: true}

	winnerName := seatUsername(state.Summary, sc.Winner)
	winLabel := "胡牌"
	if sc.WinKind == rules.WinSelfDraw || sc.WinKind == rules.WinEightImmortals {
		winLabel = "自摸"
	}
	w := c.WriteStringClipped(5, 12, 12, winnerName, CellStyle{Bold: true})
	c.WriteString(5, 12+w+1, winLabel, winStyle)

	if sc.Payer.Valid() && sc.Payer != sc.Winner {
		payerName := seatUsername(state.Summary, sc.Payer)
		pw := c.WriteStringClipped(5, 31, 10, payerName, CellStyle{})
		c.WriteString(5, 31+pw+1, "放槍", CellStyle{})
	}

	for i, fan := range sc.Fans {
		entry := PadRightWidth(fan.Name, 10, state.GlyphMode) + fmt.Sprintf("%2d 台", fan.Points)
		if i < 6 {
			c.WriteStringClipped(6+i, 12, 17, entry, fanStyle)
		} else if i < 11 {
			c.WriteStringClipped(7+(i-6), 30, 16, entry, fanStyle)
		}
	}

	c.WriteString(11, 38, fmt.Sprintf("共 %2d 台", sc.TotalFan), totStyle)
	if sc.DealerExtraFan > 0 {
		if sc.DealerStreak > 0 {
			n := FormatFullWidthNumber(sc.DealerStreak, 1)
			c.WriteStringClipped(12, 27, 19, fmt.Sprintf("莊家 連%s拉%s %2d 台", n, n, sc.DealerExtraFan), totStyle)
		} else {
			c.WriteStringClipped(12, 36, 10, fmt.Sprintf("莊家 %2d 台", sc.DealerExtraFan), totStyle)
		}
	}
}

func renderSettleOverlay(c *Canvas, state TableRenderState) {
	c.ClearRect(5, 12, 8, 34)
	c.WriteString(6, 24, "金 額 統 計", CellStyle{Bold: true})
	if state.Settled == nil {
		return
	}
	for idx, seat := range rules.AllSeats {
		ch := state.Settled.Balances[seat]
		sign := "+"
		absDelta := ch.Delta
		if absDelta < 0 {
			sign = "-"
			absDelta = -absDelta
		}
		line := fmt.Sprintf("%s家：%7d %s %7d = %7d", seatWindChar(seat), ch.Before, sign, absDelta, ch.After)
		c.WriteStringClipped(8+idx, 12, 34, line, CellStyle{})
	}
}

func seatUsername(sum table.Summary, seat rules.Seat) string {
	for _, s := range sum.Seats {
		if s.Seat == seat {
			return s.Username
		}
	}
	return seatWindChar(seat) + "家"
}

func renderTableInputLine(c *Canvas, state TableRenderState) int {
	if state.WaitEnterPrompt != "" {
		pw := c.WriteStringClipped(23, 11, TableInputW, state.WaitEnterPrompt, CellStyle{FG: state.Palette.HintFG, Bold: true})
		return min(11+TableInputW, 11+pw)
	}
	if state.PromptText != "" {
		pw := c.WriteStringClipped(23, 11, TableInputW, state.PromptText, CellStyle{FG: state.Palette.HintFG, Bold: true})
		rem := max(0, TableInputW-pw)
		c.WriteStringClipped(23, 11+pw, rem, state.PromptAnswer, CellStyle{})
		return min(11+TableInputW, 11+pw+state.PromptCursor)
	}
	c.WriteStringClipped(23, 11, TableInputW, state.InputText, CellStyle{})
	return min(11+TableInputW, 11+state.InputCursor)
}

func resolveTableCursor(
	state TableRenderState,
	selX, selY, actionX, actionY, subX, subY, inputX, inputY int,
) (cx, cy int) {
	if state.WaitEnterPrompt != "" || state.PromptText != "" || state.InputMode == InputModePrompt {
		return inputX, inputY
	}
	switch state.InputMode {
	case InputModeTalk:
		return inputX, inputY
	case InputModePlay:
		return selX, selY
	case InputModeAction:
		return actionX, actionY
	case InputModeChow:
		return subX, subY
	case InputModeContinue:
		return 21, 16
	case InputModePrompt, InputModeUnknown:
		return inputX, inputY
	default:
		return inputX, inputY
	}
}
