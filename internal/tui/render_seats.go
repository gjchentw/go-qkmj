package tui

import (
	"slices"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func drawVerticalTile(c *Canvas, row, col int, t rules.Tile, style CellStyle) {
	top, bot, ok := TileFace(t)
	if !ok {
		return
	}
	c.SetRune(row, col, top, style)
	c.SetRune(row+1, col, bot, style)
}

func drawHorizontalTile(c *Canvas, row, col int, t rules.Tile, style CellStyle) {
	top, bot, ok := TileFace(t)
	if !ok {
		return
	}
	c.SetRune(row, col, top, style)
	c.SetRune(row, col+2, bot, style)
}

func drawVerticalBack(c *Canvas, row, col int, gs GlyphSet, pal Palette) {
	st := pal.BackStyle()
	c.WriteString(row, col, gs.BackVert, st)
	c.WriteString(row+1, col, gs.BackVert, st)
}

func drawHorizontalBack(c *Canvas, row, col int, gs GlyphSet, pal Palette) {
	c.WriteString(row, col, gs.BackHoriz, pal.BackStyle())
}

// splitSelfHand splits the viewer's concealed tiles into the sorted main hand and optional
// rightmost drawn/extra tile (positioned at cols 45..46).
func splitSelfHand(concealed []rules.Tile, lastDrawn rules.Tile) (mainHand []rules.Tile, extra rules.Tile, hasExtra bool) {
	cp := slices.Clone(concealed)
	if len(cp) == 0 {
		return nil, rules.TileInvalid, false
	}
	if len(cp)%3 == 2 {
		if lastDrawn.Valid() {
			if idx := slices.Index(cp, lastDrawn); idx >= 0 {
				cp = slices.Delete(cp, idx, idx+1)
				slices.Sort(cp)
				return cp, lastDrawn, true
			}
		}
		slices.Sort(cp)
		return cp[:len(cp)-1], cp[len(cp)-1], true
	}
	slices.Sort(cp)
	return cp, rules.TileInvalid, false
}

func renderSharedRiver(c *Canvas, state TableRenderState) {
	if state.Snapshot == nil {
		return
	}
	discards := state.Snapshot.Discards
	limit := min(len(discards), 68)
	for i := range limit {
		rowBand := i / 17
		colIdx := i % 17
		row := 5 + 2*rowBand
		col := 12 + 2*colIdx
		st := state.Palette.TileStyle(discards[i].Tile)
		if state.Palette.Level == ColorLevelNone {
			st = CellStyle{Bold: rowBand%2 == 1}
		}
		drawVerticalTile(c, row, col, discards[i].Tile, st)
	}
}

func renderAllSeats(c *Canvas, state TableRenderState, gs GlyphSet) (selCursorX, selCursorY int) {
	if state.Snapshot == nil || !state.ViewerSeat.Valid() {
		return 45, 15
	}
	self := state.ViewerSeat
	right := self.Next()
	top := self.Opposite()
	left := self.Prev()

	selCursorX, selCursorY = renderSelfSeat(c, state, self, gs)
	renderTopSeat(c, state, top, gs)
	renderRightSeat(c, state, right, gs)
	renderLeftSeat(c, state, left, gs)

	renderSeatFlowers(c, state.Snapshot.Seats[self].Flowers, 14, 20, 0, 2)
	renderSeatFlowers(c, state.Snapshot.Seats[top].Flowers, 3, 36, 0, -2)
	renderSeatFlowers(c, state.Snapshot.Seats[right].Flowers, 12, 48, -1, 0)
	renderSeatFlowers(c, state.Snapshot.Seats[left].Flowers, 5, 8, 1, 0)
	return selCursorX, selCursorY
}

func renderSeatFlowers(c *Canvas, flowers []rules.Tile, baseRow, baseCol, dRow, dCol int) {
	for _, fl := range flowers {
		ch, idx, ok := FlowerChar(fl)
		if !ok {
			continue
		}
		c.SetRune(baseRow+idx*dRow, baseCol+idx*dCol, ch, CellStyle{Bold: true})
	}
}

func winnerRevealTile(state TableRenderState, seat rules.Seat) rules.Tile {
	if state.Settled == nil || state.Settled.Reason != rules.HandEndWin || state.Settled.Score == nil {
		return rules.TileInvalid
	}
	if state.Settled.Score.Winner != seat {
		return rules.TileInvalid
	}
	t := state.Settled.Score.WinTile
	if !t.Valid() || t.IsFlower() {
		return rules.TileInvalid
	}
	return t
}

func renderSelfSeat(c *Canvas, state TableRenderState, seat rules.Seat, gs GlyphSet) (cursorX, cursorY int) {
	snap := state.Snapshot
	pub := snap.Seats[seat]
	melds := pub.Melds
	if rev, ok := snap.Revealed[seat]; ok {
		melds = rev.Melds
	}
	for k, m := range melds {
		renderSelfMeld(c, k, m, gs, state.Palette)
	}

	winTile := winnerRevealTile(state, seat)
	lastDrawn := snap.Private.LastDrawn
	if winTile.Valid() {
		lastDrawn = winTile
	}
	hand, extra, hasExtra := splitSelfHand(snap.Private.Concealed, lastDrawn)
	if winTile.Valid() && !hasExtra {
		extra = winTile
		hasExtra = true
	}
	if len(hand) > 16 {
		hand = hand[:16]
	}
	isRiichi := snap.Riichi[seat]
	showHighlight := !isRiichi && state.Overlay == OverlayNone && state.InputMode == InputModePlay && state.PlaySub == PlaySubWaitThrow
	selIdx := clampSelfSelection(state.SelectedTileIdx, len(hand), hasExtra)
	cursorX, cursorY = renderSelfHandTiles(c, state, hand, gs, isRiichi, showHighlight, selIdx)

	if isRiichi {
		c.SetRune(15, 45, 'A', CellStyle{})
		if hasExtra {
			drawVerticalTile(c, 16, 45, extra, state.Palette.TileStyle(extra))
		}
		return 45, 15
	}

	if extraCursorX, ok := renderSelfExtraSlot(c, state, len(hand), selIdx, extra, hasExtra, showHighlight); ok {
		cursorX = extraCursorX
	}
	return cursorX, cursorY
}

func clampSelfSelection(selIdx, handLen int, hasExtra bool) int {
	total := handLen
	if hasExtra {
		total++
	}
	if selIdx < 0 || selIdx >= total {
		return max(0, total-1)
	}
	return selIdx
}

func renderSelfHandTiles(
	c *Canvas,
	state TableRenderState,
	hand []rules.Tile,
	gs GlyphSet,
	isRiichi, showHighlight bool,
	selIdx int,
) (cursorX, cursorY int) {
	cursorX, cursorY = 45, 15
	n := len(hand)
	for i, tile := range hand {
		col := 12 + 2*(16-n+i)
		if isRiichi {
			c.WriteString(15, col, gs.RiichiSelf, state.Palette.RiichiInvStyle())
		} else {
			lblStyle := CellStyle{}
			if showHighlight && i == selIdx {
				lblStyle = CellStyle{Reverse: true, Bold: true}
				cursorX = col
			}
			c.SetRune(15, col, rune('A'+i), lblStyle)
		}
		drawVerticalTile(c, 16, col, tile, state.Palette.TileStyle(tile))
	}
	return cursorX, cursorY
}

func renderSelfExtraSlot(
	c *Canvas,
	state TableRenderState,
	handLen, selIdx int,
	extra rules.Tile,
	hasExtra, showHighlight bool,
) (int, bool) {
	if state.Overlay == OverlayNone && state.PlaySub == PlaySubWaitDraw {
		c.SetRune(16, 45, '摸', CellStyle{Reverse: true, Bold: true})
		c.SetRune(17, 45, '牌', CellStyle{Reverse: true, Bold: true})
		return 45, true
	}
	if !hasExtra {
		return 0, false
	}
	lblStyle := CellStyle{}
	moved := false
	if showHighlight && selIdx == handLen {
		lblStyle = CellStyle{Reverse: true, Bold: true}
		moved = true
	}
	const handLetters = "ABCDEFGHIJKLMNOPQ"
	letter := rune('Q')
	if handLen >= 0 && handLen < len(handLetters) {
		letter = rune(handLetters[handLen])
	}
	c.SetRune(15, 45, letter, lblStyle)
	drawVerticalTile(c, 16, 45, extra, state.Palette.TileStyle(extra))
	return 45, moved
}

const kongMarkRune = '槓'

func renderSelfMeld(c *Canvas, k int, m rules.PublicMeld, gs GlyphSet, pal Palette) {
	baseCol := 10 + 6*k
	if baseCol+5 >= 56 {
		return
	}
	c.WriteString(15, baseCol, gs.TL, CellStyle{})
	if m.Kind.IsKong() {
		c.SetRune(15, baseCol+2, kongMarkRune, CellStyle{Reverse: true, Bold: true})
	} else {
		c.WriteString(15, baseCol+2, gs.H, CellStyle{})
	}
	c.WriteString(15, baseCol+4, gs.TR, CellStyle{})

	if m.Kind == rules.MeldConcealedKong {
		drawVerticalBack(c, 16, baseCol, gs, pal)
		if len(m.Tiles) > 0 {
			drawVerticalTile(c, 16, baseCol+2, m.Tiles[0], pal.TileStyle(m.Tiles[0]))
		} else {
			drawVerticalBack(c, 16, baseCol+2, gs, pal)
		}
		drawVerticalBack(c, 16, baseCol+4, gs, pal)
		return
	}
	for i := range min(3, len(m.Tiles)) {
		drawVerticalTile(c, 16, baseCol+2*i, m.Tiles[i], pal.TileStyle(m.Tiles[i]))
	}
}

func opponentHandCounts(snap *rules.HandSnapshot, seat rules.Seat, winTile rules.Tile) (revealed []rules.Tile, mainCount int, hasNew bool) {
	if rev, ok := snap.Revealed[seat]; ok {
		tiles := slices.Clone(rev.Concealed)
		if winTile.Valid() {
			if len(tiles)%3 == 2 {
				if idx := slices.Index(tiles, winTile); idx >= 0 {
					tiles = slices.Delete(tiles, idx, idx+1)
				}
			}
			slices.Sort(tiles)
			tiles = append(tiles, winTile)
			return tiles, len(tiles) - 1, true
		}
		slices.Sort(tiles)
		if len(tiles)%3 == 2 {
			return tiles, len(tiles) - 1, true
		}
		return tiles, len(tiles), false
	}
	cnt := snap.Seats[seat].ConcealedCount
	if cnt%3 == 2 {
		return nil, cnt - 1, true
	}
	return nil, cnt, false
}

func renderTopSeat(c *Canvas, state TableRenderState, seat rules.Seat, gs GlyphSet) {
	snap := state.Snapshot
	melds := snap.Seats[seat].Melds
	revealed := false
	if rev, ok := snap.Revealed[seat]; ok {
		melds = rev.Melds
		revealed = true
	}
	for k, m := range melds {
		renderTopMeld(c, k, m, revealed, gs, state.Palette)
	}

	tiles, n, hasNew := opponentHandCounts(snap, seat, winnerRevealTile(state, seat))
	if n > 16 {
		n = 16
	}
	isRiichi := snap.Riichi[seat]
	for i := range n {
		col := 44 - 2*(16-n+i)
		if len(tiles) > i {
			drawVerticalTile(c, 0, col, tiles[i], state.Palette.TileStyle(tiles[i]))
		} else {
			drawVerticalBack(c, 0, col, gs, state.Palette)
		}
		if isRiichi {
			c.WriteString(2, col, gs.RiichiTop, state.Palette.RiichiBarStyle())
		}
	}
	if hasNew {
		if len(tiles) > n {
			drawVerticalTile(c, 0, 11, tiles[n], state.Palette.TileStyle(tiles[n]))
		} else {
			drawVerticalBack(c, 0, 11, gs, state.Palette)
		}
	}
}

func renderTopMeld(c *Canvas, k int, m rules.PublicMeld, revealed bool, gs GlyphSet, pal Palette) {
	baseCol := 42 - 6*k
	if baseCol < 2 {
		return
	}
	c.WriteString(2, baseCol, gs.BL, CellStyle{})
	if m.Kind.IsKong() {
		// Fixed classic QKMJ bug: place kong marker on middle col (baseCol+2), never overwriting BL.
		c.SetRune(2, baseCol+2, kongMarkRune, CellStyle{Reverse: true, Bold: true})
	} else {
		c.WriteString(2, baseCol+2, gs.H, CellStyle{})
	}
	c.WriteString(2, baseCol+4, gs.BR, CellStyle{})

	if m.Kind == rules.MeldConcealedKong {
		drawVerticalBack(c, 0, baseCol, gs, pal)
		if revealed && len(m.Tiles) > 0 {
			drawVerticalTile(c, 0, baseCol+2, m.Tiles[0], pal.TileStyle(m.Tiles[0]))
		} else {
			drawVerticalBack(c, 0, baseCol+2, gs, pal)
		}
		drawVerticalBack(c, 0, baseCol+4, gs, pal)
		return
	}
	for i := range min(3, len(m.Tiles)) {
		drawVerticalTile(c, 0, baseCol+4-2*i, m.Tiles[i], pal.TileStyle(m.Tiles[i]))
	}
}

func renderRightSeat(c *Canvas, state TableRenderState, seat rules.Seat, gs GlyphSet) {
	snap := state.Snapshot
	melds := snap.Seats[seat].Melds
	revealed := false
	if rev, ok := snap.Revealed[seat]; ok {
		melds = rev.Melds
		revealed = true
	}
	for k, m := range melds {
		renderRightMeld(c, k, m, revealed, gs, state.Palette)
	}

	tiles, n, hasNew := opponentHandCounts(snap, seat, winnerRevealTile(state, seat))
	if n > 16 {
		n = 16
	}
	isRiichi := snap.Riichi[seat]
	for i := range n {
		row := 17 - (16 - n + i)
		if len(tiles) > i {
			drawHorizontalTile(c, row, 52, tiles[i], state.Palette.TileStyle(tiles[i]))
		} else {
			drawHorizontalBack(c, row, 52, gs, state.Palette)
		}
		if isRiichi {
			c.WriteString(row, 50, gs.RiichiRight, state.Palette.RiichiBarStyle())
		}
	}
	if hasNew {
		if len(tiles) > n {
			drawHorizontalTile(c, 0, 52, tiles[n], state.Palette.TileStyle(tiles[n]))
		} else {
			drawHorizontalBack(c, 0, 52, gs, state.Palette)
		}
	}
}

func renderRightMeld(c *Canvas, k int, m rules.PublicMeld, revealed bool, gs GlyphSet, pal Palette) {
	topRow := 15 - 3*k
	if topRow < 0 {
		return
	}
	c.WriteString(topRow, 50, gs.TL, CellStyle{})
	if m.Kind.IsKong() {
		c.SetRune(topRow+1, 50, kongMarkRune, CellStyle{Reverse: true, Bold: true})
	} else {
		c.WriteString(topRow+1, 50, gs.V, CellStyle{})
	}
	c.WriteString(topRow+2, 50, gs.BL, CellStyle{})

	if m.Kind == rules.MeldConcealedKong {
		drawHorizontalBack(c, topRow+2, 52, gs, pal)
		if revealed && len(m.Tiles) > 0 {
			drawHorizontalTile(c, topRow+1, 52, m.Tiles[0], pal.TileStyle(m.Tiles[0]))
		} else {
			drawHorizontalBack(c, topRow+1, 52, gs, pal)
		}
		drawHorizontalBack(c, topRow, 52, gs, pal)
		return
	}
	for i := range min(3, len(m.Tiles)) {
		drawHorizontalTile(c, topRow+2-i, 52, m.Tiles[i], pal.TileStyle(m.Tiles[i]))
	}
}

func renderLeftSeat(c *Canvas, state TableRenderState, seat rules.Seat, gs GlyphSet) {
	snap := state.Snapshot
	melds := snap.Seats[seat].Melds
	revealed := false
	if rev, ok := snap.Revealed[seat]; ok {
		melds = rev.Melds
		revealed = true
	}
	for k, m := range melds {
		renderLeftMeld(c, k, m, revealed, gs, state.Palette)
	}

	tiles, n, hasNew := opponentHandCounts(snap, seat, winnerRevealTile(state, seat))
	if n > 16 {
		n = 16
	}
	isRiichi := snap.Riichi[seat]
	for i := range n {
		row := 16 - n + i
		if len(tiles) > i {
			drawHorizontalTile(c, row, 2, tiles[i], state.Palette.TileStyle(tiles[i]))
		} else {
			drawHorizontalBack(c, row, 2, gs, state.Palette)
		}
		if isRiichi {
			drawLeftRiichiStick(c, row, gs, state.Palette)
		}
	}
	if hasNew {
		if len(tiles) > n {
			drawHorizontalTile(c, 17, 2, tiles[n], state.Palette.TileStyle(tiles[n]))
		} else {
			drawHorizontalBack(c, 17, 2, gs, state.Palette)
		}
	}
}

func drawLeftRiichiStick(c *Canvas, row int, gs GlyphSet, pal Palette) {
	if gs.Mode == GlyphModeNarrow {
		// Keep col 6 transparent so the red/reverse background applies only to col 7 ('▎'),
		// mirroring Right's "▊ " as a single 0.75-col vertical bar.
		c.SetRune(row, 6, ' ', CellStyle{})
		c.SetRune(row, 7, '▎', pal.RiichiInvStyle())
		return
	}
	c.WriteString(row, 6, gs.RiichiLeft, pal.RiichiInvStyle())
}

func renderLeftMeld(c *Canvas, k int, m rules.PublicMeld, revealed bool, gs GlyphSet, pal Palette) {
	topRow := 3 * k
	if topRow+2 > 17 {
		return
	}
	c.WriteString(topRow, 6, gs.TR, CellStyle{})
	if m.Kind.IsKong() {
		c.SetRune(topRow+1, 6, kongMarkRune, CellStyle{Reverse: true, Bold: true})
	} else {
		c.WriteString(topRow+1, 6, gs.VR, CellStyle{})
	}
	c.WriteString(topRow+2, 6, gs.BR, CellStyle{})

	if m.Kind == rules.MeldConcealedKong {
		drawHorizontalBack(c, topRow, 2, gs, pal)
		if revealed && len(m.Tiles) > 0 {
			drawHorizontalTile(c, topRow+1, 2, m.Tiles[0], pal.TileStyle(m.Tiles[0]))
		} else {
			drawHorizontalBack(c, topRow+1, 2, gs, pal)
		}
		drawHorizontalBack(c, topRow+2, 2, gs, pal)
		return
	}
	for i := range min(3, len(m.Tiles)) {
		drawHorizontalTile(c, topRow+i, 2, m.Tiles[i], pal.TileStyle(m.Tiles[i]))
	}
}
