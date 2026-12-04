package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func sampleTableRenderState() TableRenderState {
	// Viewer sits at Seat2 (South):
	// Self=Seat2 (South), Right=Seat3 (West), Top=Seat4 (North), Left=Seat1 (East).
	concealed := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3, rules.Wan4,
		rules.Wan5, rules.Wan6, rules.Wan7, rules.Wan8,
		rules.Suo1, rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong1, rules.Tong2, rules.Tong3, rules.RedDragon,
	}
	discards := make([]rules.DiscardRecord, 18)
	for i := range 17 {
		discards[i] = rules.DiscardRecord{Seat: rules.Seat1, Tile: rules.Wan9}
	}
	discards[17] = rules.DiscardRecord{Seat: rules.Seat4, Tile: rules.Suo7}

	snap := &rules.HandSnapshot{
		RoundWind:         rules.WindEast,
		Dealer:            rules.Seat2,
		DealerStreak:      0,
		DoorSeat:          rules.Seat1,
		CurrentTurn:       rules.Seat2,
		DrawableRemaining: 5,
		Discards:          discards,
		Seats: map[rules.Seat]rules.SeatPublicView{
			rules.Seat1: {Seat: rules.Seat1, SeatWind: rules.WindEast, ConcealedCount: 16},
			rules.Seat2: {Seat: rules.Seat2, SeatWind: rules.WindSouth, ConcealedCount: 17},
			rules.Seat3: {Seat: rules.Seat3, SeatWind: rules.WindWest, ConcealedCount: 16},
			rules.Seat4: {
				Seat:           rules.Seat4,
				SeatWind:       rules.WindNorth,
				ConcealedCount: 13,
				Melds: []rules.PublicMeld{{
					Kind:  rules.MeldAddedKong,
					Tiles: []rules.Tile{rules.Tong5, rules.Tong5, rules.Tong5, rules.Tong5},
				}},
				Flowers: []rules.Tile{rules.FlowerPlum}, // index 4 -> top flower at (3, 36-8=28)
			},
		},
		ThinkingTime: map[rules.Seat]time.Duration{
			rules.Seat1: 12 * time.Second,
			rules.Seat2: 42 * time.Second,
			rules.Seat3: 5 * time.Second,
			rules.Seat4: 75 * time.Second,
		},
		Private: rules.PlayerPrivateView{
			Seat:      rules.Seat2,
			Concealed: append(append([]rules.Tile(nil), concealed...), rules.GreenDragon),
			LastDrawn: rules.GreenDragon,
		},
	}

	return TableRenderState{
		GlyphMode:  GlyphModeNarrow,
		Palette:    NewPalette(ColorLevelTrueColor, lobby.TileColorPrefs{}),
		ViewerSeat: rules.Seat2,
		Summary: table.Summary{
			TableID:      "tbl-1",
			HostUsername: "Alice",
			Seats: []table.SeatSummary{
				{Seat: rules.Seat1, Username: "Alice", Balance: 20000, IsHost: true},
				{Seat: rules.Seat2, Username: "Bob", Balance: 21500},
				{Seat: rules.Seat3, Username: "Carol", Balance: 19000},
				{Seat: rules.Seat4, Username: "Dave", Balance: 19500},
			},
		},
		Snapshot:        snap,
		InputMode:       InputModePlay,
		PlaySub:         PlaySubWaitThrow,
		SelectedTileIdx: 16, // Q at col 45
		LastDiscard: &LastDiscardDisplay{
			Seat: rules.Seat4,
			Tile: rules.Suo7,
		},
		Messages: []ChatLine{
			{Text: "<Alice> 大家安安"},
		},
	}
}

func TestRenderTableCanvas_ExactMatrixCoordinatesAndAllGlyphModes(t *testing.T) {
	t.Parallel()

	for _, mode := range []GlyphMode{GlyphModeNarrow, GlyphModeWide, GlyphModeASCII} {
		state := sampleTableRenderState()
		state.GlyphMode = mode
		canvas, cx, cy := RenderTableCanvas(state)

		// Every single row MUST have exact 78-column display width across all 3 glyph modes.
		for r := range ScreenRows {
			if w := canvas.RowWidth(r, FrameCols); w != FrameCols {
				t.Fatalf("mode=%s row %d width = %d, want %d (row=%q)", mode, r, w, FrameCols, canvas.PlainRow(r, FrameCols))
			}
		}

		// Verify self hand letters A at (15,12), P at (15,42), Q at (15,45) and cursor at (15,45).
		if canvas.CellAt(15, 12).Rune != 'A' || canvas.CellAt(15, 42).Rune != 'P' || canvas.CellAt(15, 45).Rune != 'Q' {
			t.Fatalf("mode=%s hand letters mismatch: %q", mode, canvas.PlainRow(15, FrameCols))
		}
		if !canvas.CellAt(15, 45).Style.Reverse {
			t.Fatalf("mode=%s expected selected letter Q highlighted with Reverse", mode)
		}
		if cx != 45 || cy != 15 {
			t.Fatalf("mode=%s cursor = (%d,%d), want (45,15)", mode, cx, cy)
		}

		// Verify self first tile Wan1 at (16,12)='一', (17,12)='萬' and drawn tile GreenDragon at (16,45)='青', (17,45)='發'.
		if canvas.CellAt(16, 12).Rune != '一' || canvas.CellAt(17, 12).Rune != '萬' {
			t.Fatalf("mode=%s Wan1 mismatch at (16..17,12)", mode)
		}
		if canvas.CellAt(16, 45).Rune != '青' || canvas.CellAt(17, 45).Rune != '發' {
			t.Fatalf("mode=%s drawn tile mismatch at (16..17,45)", mode)
		}

		// Verify 18th discard (Suo7) is at row 7..8 col 12..13.
		if canvas.CellAt(7, 12).Rune != '七' || canvas.CellAt(8, 12).Rune != '索' {
			t.Fatalf("mode=%s 18th discard mismatch: (7,12)=%q (8,12)=%q", mode, canvas.CellAt(7, 12).Rune, canvas.CellAt(8, 12).Rune)
		}

		// Verify opposite (Seat4) flower Plum at (3, 28) and added kong marker '杠' at (2, 44) NOT overwriting (2, 42).
		if canvas.CellAt(3, 28).Rune != '梅' || !canvas.CellAt(3, 28).Style.Bold {
			t.Fatalf("mode=%s top flower Plum mismatch at (3,28): %+v", mode, canvas.CellAt(3, 28))
		}
		if canvas.CellAt(2, 44).Rune != '杠' || !canvas.CellAt(2, 44).Style.Reverse {
			t.Fatalf("mode=%s top added kong marker mismatch at (2,44): %+v", mode, canvas.CellAt(2, 44))
		}
		if canvas.CellAt(2, 42).Rune == '杠' {
			t.Fatalf("mode=%s top added kong bug: overwrote left corner at (2,42)", mode)
		}

		// Verify Info panel: 東風南局, 連 ０ 莊, 門風：南, 剩０５張.
		if !strings.Contains(canvas.PlainRow(0, FrameCols), "東風南局") || canvas.CellAt(0, 71).Rune != '０' {
			t.Fatalf("mode=%s info row 0 mismatch: %q", mode, canvas.PlainRow(0, FrameCols))
		}
		if !strings.Contains(canvas.PlainRow(2, FrameCols), "門風：南") || !strings.Contains(canvas.PlainRow(2, FrameCols), "剩０５張") {
			t.Fatalf("mode=%s info row 2 mismatch: %q", mode, canvas.PlainRow(2, FrameCols))
		}

		// Verify dealer badge '莊' ONLY on Seat2 (row 6, col 74).
		if canvas.CellAt(6, 74).Rune != '莊' || !canvas.CellAt(6, 74).Style.Reverse {
			t.Fatalf("mode=%s Seat2 dealer badge mismatch at (6,74): %+v", mode, canvas.CellAt(6, 74))
		}
		if canvas.CellAt(4, 74).Rune == '莊' {
			t.Fatalf("mode=%s unexpected dealer badge on Seat1", mode)
		}

		// Verify recent discard box: 對家打（七索） at row 16 cols 60..73.
		if !strings.Contains(canvas.PlainRow(16, FrameCols), "對家打（七索）") {
			t.Fatalf("mode=%s recent discard box mismatch: %q", mode, canvas.PlainRow(16, FrameCols))
		}

		// Verify Compass (Viewer=South at (22,66), West right (21,68), North top (20,66), East left (21,64)) & self timer 0:42 at (23,64..68).
		if canvas.CellAt(22, 66).Rune != '南' || !canvas.CellAt(22, 66).Style.Reverse {
			t.Fatalf("mode=%s compass self mismatch at (22,66): %+v", mode, canvas.CellAt(22, 66))
		}
		if canvas.CellAt(21, 68).Rune != '西' || canvas.CellAt(20, 66).Rune != '北' || canvas.CellAt(21, 64).Rune != '東' {
			t.Fatalf("mode=%s compass rotation mismatch", mode)
		}
		if !strings.Contains(canvas.PlainRow(23, FrameCols), "0:42") {
			t.Fatalf("mode=%s self thinking timer missing 0:42: %q", mode, canvas.PlainRow(23, FrameCols))
		}
	}
}

func TestRenderTableCanvas_NarrowSymmetryAcrossBoxes(t *testing.T) {
	t.Parallel()

	state := sampleTableRenderState()
	state.GlyphMode = GlyphModeNarrow
	leftSeat := state.Snapshot.Seats[rules.Seat1]
	leftSeat.ConcealedCount = 13
	leftSeat.Melds = []rules.PublicMeld{{
		Kind:  rules.MeldPong,
		Tiles: []rules.Tile{rules.GreenDragon, rules.GreenDragon, rules.GreenDragon},
	}}
	state.Snapshot.Seats[rules.Seat1] = leftSeat
	rightSeat := state.Snapshot.Seats[rules.Seat3]
	rightSeat.ConcealedCount = 13
	rightSeat.Melds = []rules.PublicMeld{{
		Kind:  rules.MeldPong,
		Tiles: []rules.Tile{rules.EastWind, rules.EastWind, rules.EastWind},
	}}
	state.Snapshot.Seats[rules.Seat3] = rightSeat
	state.LiveThinking = map[rules.Seat]time.Duration{
		rules.Seat1: 12*time.Minute + 34*time.Second, // left (East)
		rules.Seat2: 42 * time.Second,                // self (South)
		rules.Seat3: 12*time.Minute + 34*time.Second, // right (West)
		rules.Seat4: 5 * time.Second,                 // top (North)
	}

	canvas, _, _ := RenderTableCanvas(state)

	// 1. Outer frame right wall sits at col 77 (gutter at col 76), tees close with ─┤.
	for _, r := range []int{0, 2, 4, 13, 19, 21, 23} {
		if canvas.CellAt(r, 76).Rune != ' ' || canvas.CellAt(r, 77).Rune != '│' {
			t.Fatalf("row %d outer right wall = %q%q, want ' │'", r, canvas.CellAt(r, 76).Rune, canvas.CellAt(r, 77).Rune)
		}
	}
	for _, r := range []int{1, 3, 12, 18} {
		if canvas.CellAt(r, 76).Rune != '─' || canvas.CellAt(r, 77).Rune != '┤' {
			t.Fatalf("row %d outer right tee = %q%q, want '─┤'", r, canvas.CellAt(r, 76).Rune, canvas.CellAt(r, 77).Rune)
		}
	}

	// 2. Center TableBox right corners & vertical wall sit at col 47 (mirroring col 10).
	for _, r := range []int{4, 13} {
		if canvas.CellAt(r, 10).Rune != '□' || canvas.CellAt(r, 11).Rune != ' ' ||
			canvas.CellAt(r, 46).Rune != ' ' || canvas.CellAt(r, 47).Rune != '□' {
			t.Fatalf("table box row %d corners asymmetric: left=%q%q right=%q%q",
				r, canvas.CellAt(r, 10).Rune, canvas.CellAt(r, 11).Rune, canvas.CellAt(r, 46).Rune, canvas.CellAt(r, 47).Rune)
		}
	}
	for r := 5; r <= 12; r++ {
		if canvas.CellAt(r, 10).Rune != '│' || canvas.CellAt(r, 11).Rune != ' ' ||
			canvas.CellAt(r, 46).Rune != ' ' || canvas.CellAt(r, 47).Rune != '│' {
			t.Fatalf("table box row %d walls asymmetric: left=%q%q right=%q%q",
				r, canvas.CellAt(r, 10).Rune, canvas.CellAt(r, 11).Rune, canvas.CellAt(r, 46).Rune, canvas.CellAt(r, 47).Rune)
		}
	}

	// 3. Right sub-box (cols 58..75) has symmetric 1-col inner & outer gutters.
	if canvas.CellAt(15, 58).Rune != '┌' || canvas.CellAt(15, 59).Rune != '─' ||
		canvas.CellAt(15, 74).Rune != '─' || canvas.CellAt(15, 75).Rune != '┐' ||
		canvas.CellAt(16, 58).Rune != '│' || canvas.CellAt(16, 59).Rune != ' ' ||
		canvas.CellAt(16, 74).Rune != ' ' || canvas.CellAt(16, 75).Rune != '│' ||
		canvas.CellAt(17, 58).Rune != '└' || canvas.CellAt(17, 59).Rune != '─' ||
		canvas.CellAt(17, 74).Rune != '─' || canvas.CellAt(17, 75).Rune != '┘' {
		t.Fatalf("right sub-box asymmetric:\nr15=%q\nr16=%q\nr17=%q",
			canvas.PlainRow(15, FrameCols), canvas.PlainRow(16, FrameCols), canvas.PlainRow(17, FrameCols))
	}

	// 4. Compass corners (┌─北─┐ / └─南─┘) and 20-col row 21 timer spacing (1+5+1+6+1+5+1).
	if canvas.CellAt(20, 64).Rune != '┌' || canvas.CellAt(20, 65).Rune != '─' ||
		canvas.CellAt(20, 66).Rune != '北' ||
		canvas.CellAt(20, 68).Rune != '─' || canvas.CellAt(20, 69).Rune != '┐' {
		t.Fatalf("compass row 20 asymmetric: %q", canvas.PlainRow(20, FrameCols))
	}
	if canvas.CellAt(22, 64).Rune != '└' || canvas.CellAt(22, 65).Rune != '─' ||
		canvas.CellAt(22, 66).Rune != '南' ||
		canvas.CellAt(22, 68).Rune != '─' || canvas.CellAt(22, 69).Rune != '┘' {
		t.Fatalf("compass row 22 asymmetric: %q", canvas.PlainRow(22, FrameCols))
	}
	if canvas.CellAt(21, 56).Rune != '│' || canvas.CellAt(21, 57).Rune != ' ' ||
		canvas.CellAt(21, 63).Rune != ' ' || canvas.CellAt(21, 70).Rune != ' ' ||
		canvas.CellAt(21, 76).Rune != ' ' || canvas.CellAt(21, 77).Rune != '│' {
		t.Fatalf("compass row 21 20-col spacing asymmetric: %q", canvas.PlainRow(21, FrameCols))
	}
	if !strings.Contains(canvas.PlainRow(21, FrameCols), "│ 12:34 東  西 12:34 │") {
		t.Fatalf("compass row 21 exact mirror mismatch: %q", canvas.PlainRow(21, FrameCols))
	}

	// 5. Left meld right-closing bracket (cols 6..7: ─┐ /  │ / ─┘) mirrors right meld left-opening bracket (cols 50..51: ┌─ / │  / └─).
	if canvas.CellAt(0, 6).Rune != '─' || canvas.CellAt(0, 7).Rune != '┐' ||
		canvas.CellAt(1, 6).Rune != ' ' || canvas.CellAt(1, 7).Rune != '│' ||
		canvas.CellAt(2, 6).Rune != '─' || canvas.CellAt(2, 7).Rune != '┘' {
		t.Fatalf("left meld bracket misaligned:\nr0=%q%q\nr1=%q%q\nr2=%q%q",
			canvas.CellAt(0, 6).Rune, canvas.CellAt(0, 7).Rune,
			canvas.CellAt(1, 6).Rune, canvas.CellAt(1, 7).Rune,
			canvas.CellAt(2, 6).Rune, canvas.CellAt(2, 7).Rune)
	}
	if canvas.CellAt(15, 50).Rune != '┌' || canvas.CellAt(15, 51).Rune != '─' ||
		canvas.CellAt(16, 50).Rune != '│' || canvas.CellAt(16, 51).Rune != ' ' ||
		canvas.CellAt(17, 50).Rune != '└' || canvas.CellAt(17, 51).Rune != '─' {
		t.Fatalf("right meld bracket misaligned:\nr15=%q%q\nr16=%q%q\nr17=%q%q",
			canvas.CellAt(15, 50).Rune, canvas.CellAt(15, 51).Rune,
			canvas.CellAt(16, 50).Rune, canvas.CellAt(16, 51).Rune,
			canvas.CellAt(17, 50).Rune, canvas.CellAt(17, 51).Rune)
	}
}

func TestRenderTableCanvas_PolymorphicRightSubBoxAndMonochromeRiver(t *testing.T) {
	t.Parallel()

	// 1. Self-declare extras (5聽 6九) + Action mode cursor at (13, 60+3*4=72) for 胡.
	state := sampleTableRenderState()
	state.Palette = NewPalette(ColorLevelNone, lobby.TileColorPrefs{})
	state.InputMode = InputModeAction
	state.ActionOptions = ActionBarState{
		Active:           true,
		CanKong:          true,
		CanWin:           true,
		CanRiichi:        true,
		CanNineTerminals: true,
		Selected:         4,
	}
	canvas, cx, cy := RenderTableCanvas(state)
	if cx != 72 || cy != 13 {
		t.Fatalf("action cursor = (%d,%d), want (72,13)", cx, cy)
	}
	if !canvas.CellAt(14, 60).Style.Reverse || !canvas.CellAt(14, 72).Style.Reverse || canvas.CellAt(14, 63).Style.Reverse {
		t.Fatal("expected only 無/杠/胡 reversed on action bar")
	}
	if row16 := canvas.PlainRow(16, FrameCols); !strings.Contains(row16, "5聽") || !strings.Contains(row16, "6九") {
		t.Fatalf("expected 5聽 6九 in polymorphic sub-box row 16, got %q", row16)
	}
	// In monochrome mode, 2nd river row (row 7) MUST be Bold while 1st river row (row 5) is non-Bold.
	if canvas.CellAt(5, 12).Style.Bold || !canvas.CellAt(7, 12).Style.Bold {
		t.Fatalf("monochrome river alternating bold mismatch: row5=%+v row7=%+v", canvas.CellAt(5, 12).Style, canvas.CellAt(7, 12).Style)
	}

	// 2. Chow choice sub-box: 234 at col 61, 345 at col 65, cursor at (16, 65) for index 1.
	state.InputMode = InputModeChow
	state.SubChoice = &SubChoiceState{
		Kind:     SubChoiceChow,
		Labels:   []string{"234", "345"},
		Selected: 1,
	}
	canvas, cx, cy = RenderTableCanvas(state)
	if cx != 65 || cy != 16 {
		t.Fatalf("chow choice cursor = (%d,%d), want (65,16)", cx, cy)
	}
	if canvas.CellAt(16, 61).Rune != '2' || canvas.CellAt(16, 65).Rune != '3' || !canvas.CellAt(16, 65).Style.Reverse {
		t.Fatalf("chow sub-box row 16 = %q", canvas.PlainRow(16, FrameCols))
	}
}

func TestRenderTableCanvas_WinSettleDrawOverlays(t *testing.T) {
	t.Parallel()

	// 1. Win overlay with 7 fans (6 in col 12, 7th in col 30 row 7) + payer.
	state := sampleTableRenderState()
	state.Overlay = OverlayWin
	state.WaitEnterPrompt = "請按 <ENTER> 繼續......"
	state.Settled = &rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:       rules.Seat2,
			WinKind:      rules.WinDiscard,
			Payer:        rules.Seat4,
			TotalFan:     10,
			DealerStreak: 1,
			Fans: []rules.Fan{
				{Name: "莊家", Points: 1},
				{Name: "門清", Points: 1},
				{Name: "紅中", Points: 1},
				{Name: "白板", Points: 1},
				{Name: "花牌", Points: 1},
				{Name: "三暗刻", Points: 2},
				{Name: "對對胡", Points: 3},
			},
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 20000, Delta: 0, After: 20000},
			rules.Seat2: {Before: 21500, Delta: 2300, After: 23800},
			rules.Seat3: {Before: 19000, Delta: 0, After: 19000},
			rules.Seat4: {Before: 19500, Delta: -2300, After: 17200},
		},
	}

	winCanvas, cx, cy := RenderTableCanvas(state)
	if cy != 23 || cx <= 11 {
		t.Fatalf("wait enter cursor = (%d,%d)", cx, cy)
	}
	if row5 := winCanvas.PlainRow(5, FrameCols); !strings.Contains(row5, "Bob 胡牌") || !strings.Contains(row5, "Dave 放槍") {
		t.Fatalf("win overlay row 5 = %q", row5)
	}
	if !strings.Contains(winCanvas.PlainRow(7, FrameCols), "對對胡") {
		t.Fatalf("expected 7th fan in col 30 row 7: %q", winCanvas.PlainRow(7, FrameCols))
	}
	if !strings.Contains(winCanvas.PlainRow(11, FrameCols), "共 10 台") {
		t.Fatalf("expected total fan on row 11: %q", winCanvas.PlainRow(11, FrameCols))
	}

	// 2. Settlement overlay.
	state.Overlay = OverlaySettle
	settleCanvas, _, _ := RenderTableCanvas(state)
	if !strings.Contains(settleCanvas.PlainRow(6, FrameCols), "金 額 統 計") {
		t.Fatalf("settle header row 6 = %q", settleCanvas.PlainRow(6, FrameCols))
	}
	if !strings.Contains(settleCanvas.PlainRow(9, FrameCols), "南家：") || !strings.Contains(settleCanvas.PlainRow(9, FrameCols), "23800") {
		t.Fatalf("settle Seat2 row 9 = %q", settleCanvas.PlainRow(9, FrameCols))
	}

	// 3. Draw overlay.
	state.Overlay = OverlayDraw
	drawCanvas, _, _ := RenderTableCanvas(state)
	if !strings.Contains(drawCanvas.PlainRow(8, FrameCols), "海 底 流 局") {
		t.Fatalf("draw overlay row 8 = %q", drawCanvas.PlainRow(8, FrameCols))
	}
}

func TestRenderTableCanvas_NoLingeringHighlightsWhenInactiveOrSettled(t *testing.T) {
	t.Parallel()

	// Case 1: Inactive action bar must never highlight digit '0' even if InputMode is InputModeAction.
	state := sampleTableRenderState()
	state.InputMode = InputModeAction
	state.ActionOptions = ActionBarState{Active: false, Selected: 0}
	state.Overlay = OverlayNone
	canvas, _, _ := RenderTableCanvas(state)
	for i := range 5 {
		col := 60 + 3*i
		if canvas.CellAt(13, col).Style.Reverse {
			t.Fatalf("inactive action bar digit %d unexpectedly reverse-highlighted", i)
		}
		if canvas.CellAt(14, col).Style.Reverse {
			t.Fatalf("inactive action bar label %d unexpectedly reverse-highlighted", i)
		}
	}

	// Case 2: Settlement overlays suppress action bar, self-hand selection, and WaitDraw badge highlights.
	for _, overlay := range []OverlayKind{OverlayWin, OverlaySettle, OverlayDraw} {
		ovState := sampleTableRenderState()
		ovState.Overlay = overlay
		ovState.InputMode = InputModeAction
		ovState.ActionOptions = ActionBarState{Active: true, CanPong: true, CanWin: true, Selected: 0}
		ovState.PlaySub = PlaySubWaitThrow
		ovState.SelectedTileIdx = 16
		ovCanvas, _, _ := RenderTableCanvas(ovState)
		for i := range 5 {
			col := 60 + 3*i
			if ovCanvas.CellAt(13, col).Style.Reverse || ovCanvas.CellAt(14, col).Style.Reverse {
				t.Fatalf("overlay %v unexpectedly reverse-highlighted action bar col %d", overlay, col)
			}
		}

		playState := sampleTableRenderState()
		playState.Overlay = overlay
		playState.InputMode = InputModePlay
		playState.PlaySub = PlaySubWaitThrow
		playState.SelectedTileIdx = 16
		playCanvas, _, _ := RenderTableCanvas(playState)
		if playCanvas.CellAt(15, 45).Style.Reverse {
			t.Fatalf("overlay %v unexpectedly reverse-highlighted self-hand letter Q", overlay)
		}

		drawState := sampleTableRenderState()
		drawState.Overlay = overlay
		drawState.InputMode = InputModePlay
		drawState.PlaySub = PlaySubWaitDraw
		drawCanvas, _, _ := RenderTableCanvas(drawState)
		if drawCanvas.CellAt(16, 45).Rune == '摸' || drawCanvas.CellAt(16, 45).Style.Reverse {
			t.Fatalf("overlay %v unexpectedly rendered 摸牌 badge", overlay)
		}
	}
}
