package tui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

		// Verify opposite (Seat4) flower Plum at (3, 28) and added kong marker '槓' at (2, 44) NOT overwriting (2, 42).
		if canvas.CellAt(3, 28).Rune != '梅' || !canvas.CellAt(3, 28).Style.Bold {
			t.Fatalf("mode=%s top flower Plum mismatch at (3,28): %+v", mode, canvas.CellAt(3, 28))
		}
		if canvas.CellAt(2, 44).Rune != '槓' || !canvas.CellAt(2, 44).Style.Reverse {
			t.Fatalf("mode=%s top added kong marker mismatch at (2,44): %+v", mode, canvas.CellAt(2, 44))
		}
		if canvas.CellAt(2, 42).Rune == '槓' {
			t.Fatalf("mode=%s top added kong bug: overwrote left corner at (2,42)", mode)
		}

		// Verify 0.95 rounded table box corners across all 3 GlyphModes.
		gs := GlyphSetFor(mode)
		if canvas.CellAt(4, 10).Rune != firstRune(gs.TableTL) ||
			canvas.CellAt(13, 10).Rune != firstRune(gs.TableBL) {
			t.Fatalf("mode=%s left table box corners = (%q, %q), want (%q, %q)",
				mode, canvas.CellAt(4, 10).Rune, canvas.CellAt(13, 10).Rune, firstRune(gs.TableTL), firstRune(gs.TableBL))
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

		// Verify 0.95 6-item action bar uses '槓' at (14, 68).
		if canvas.CellAt(14, 68).Rune != '槓' {
			t.Fatalf("mode=%s action bar slot 3 = %q, want '槓'", mode, canvas.CellAt(14, 68).Rune)
		}

		// Verify recent discard box: 對家打〔七索〕 at row 16 cols 60..73.
		if !strings.Contains(canvas.PlainRow(16, FrameCols), "對家打〔七索〕") {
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

	// 2. Center TableBox uses seamless 0.95 rounded corners (╭─/─╮ and ╰─/─╯) mirroring col 10 and col 47.
	if canvas.CellAt(4, 10).Rune != '╭' || canvas.CellAt(4, 11).Rune != '─' ||
		canvas.CellAt(4, 46).Rune != '─' || canvas.CellAt(4, 47).Rune != '╮' {
		t.Fatalf("table box top corners asymmetric: left=%q%q right=%q%q",
			canvas.CellAt(4, 10).Rune, canvas.CellAt(4, 11).Rune, canvas.CellAt(4, 46).Rune, canvas.CellAt(4, 47).Rune)
	}
	if canvas.CellAt(13, 10).Rune != '╰' || canvas.CellAt(13, 11).Rune != '─' ||
		canvas.CellAt(13, 46).Rune != '─' || canvas.CellAt(13, 47).Rune != '╯' {
		t.Fatalf("table box bottom corners asymmetric: left=%q%q right=%q%q",
			canvas.CellAt(13, 10).Rune, canvas.CellAt(13, 11).Rune, canvas.CellAt(13, 46).Rune, canvas.CellAt(13, 47).Rune)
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

	// 1. 0.95 6-item action bar (col=59+3*i, including 5聽) + 6九 in sub-box + Action mode cursor at (13, 59+3*4=71) for 胡.
	state := sampleTableRenderState()
	state.Palette = NewPalette(ColorLevelNone, lobby.TileColorPrefs{})
	state.InputMode = InputModeAction
	state.ActionOptions = ActionBarState{
		Active:           true,
		CanKong:          true,
		CanWin:           true,
		CanNineTerminals: true,
		Selected:         4,
	}
	canvas, cx, cy := RenderTableCanvas(state)
	if cx != 71 || cy != 13 {
		t.Fatalf("action cursor = (%d,%d), want (71,13)", cx, cy)
	}
	if !canvas.CellAt(14, 59).Style.Reverse || !canvas.CellAt(14, 68).Style.Reverse ||
		!canvas.CellAt(14, 71).Style.Reverse || canvas.CellAt(14, 74).Style.Reverse ||
		canvas.CellAt(14, 62).Style.Reverse {
		t.Fatal("expected 無/槓/胡 reversed on 6-item action bar (and 吃/聽 not reversed when not pending or declared)")
	}
	if row16 := canvas.PlainRow(16, FrameCols); strings.Contains(row16, "5聽") || !strings.Contains(row16, "6九") {
		t.Fatalf("expected only 6九 (not 5聽) in polymorphic sub-box row 16, got %q", row16)
	}
	// Selecting 5 (聽) places cursor at (13, 74); selecting 6 (九) places cursor at (16, 61).
	state.ActionOptions.Selected = 5
	_, cx5, cy5 := RenderTableCanvas(state)
	if cx5 != 74 || cy5 != 13 {
		t.Fatalf("action cursor for 5聽 = (%d,%d), want (74,13)", cx5, cy5)
	}
	state.ActionOptions.Selected = 6
	_, cx6, cy6 := RenderTableCanvas(state)
	if cx6 != 61 || cy6 != 16 {
		t.Fatalf("action cursor for 6九 = (%d,%d), want (61,16)", cx6, cy6)
	}
	// PendingRiichi in ModePlay reverses ONLY (14, 74)「聽」while 0..4 stay normal.
	pendingState := sampleTableRenderState()
	pendingState.InputMode = InputModePlay
	pendingState.PlaySub = PlaySubWaitThrow
	pendingState.PendingRiichi = true
	pendingCanvas, _, _ := RenderTableCanvas(pendingState)
	if !pendingCanvas.CellAt(14, 74).Style.Reverse {
		t.Fatal("expected (14,74) 聽 reversed when PendingRiichi=true")
	}
	for i := range 5 {
		if pendingCanvas.CellAt(14, 59+3*i).Style.Reverse {
			t.Fatalf("expected action %d non-reversed when only PendingRiichi=true", i)
		}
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

	// 3. Multi-Kong sub-box with 4 kongs slides viewport so Selected=2 and Selected=3 stay fully visible inside cols 61..73.
	for _, tc := range []struct {
		sel      int
		wantLbl  string
		wantRune rune
	}{
		{sel: 2, wantLbl: "3三萬", wantRune: '3'},
		{sel: 3, wantLbl: "4四萬", wantRune: '4'},
	} {
		state.SubChoice = &SubChoiceState{
			Kind:     SubChoiceKong,
			Labels:   []string{"1一萬", "2二萬", "3三萬", "4四萬"},
			Selected: tc.sel,
		}
		kc, kcx, kcy := RenderTableCanvas(state)
		if kcy != 16 || kcx < 61 || kcx > 73 {
			t.Fatalf("kong sel=%d cursor=(%d,%d), want row 16 col in [61,73]", tc.sel, kcx, kcy)
		}
		if kc.CellAt(16, kcx).Rune != tc.wantRune || !kc.CellAt(16, kcx).Style.Reverse {
			t.Fatalf("kong sel=%d cell at cursor (%d,16) = %+v, want reversed %q", tc.sel, kcx, kc.CellAt(16, kcx), tc.wantRune)
		}
		row16 := kc.PlainRow(16, FrameCols)
		if !strings.Contains(row16, tc.wantLbl) {
			t.Fatalf("kong sel=%d row 16 = %q, want complete %q", tc.sel, row16, tc.wantLbl)
		}
		if w := kc.RowWidth(16, FrameCols); w != FrameCols {
			t.Fatalf("kong sel=%d row 16 width = %d, want %d", tc.sel, w, FrameCols)
		}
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
	state.Settled.Reason = rules.HandEndExhausted
	drawCanvas, _, _ := RenderTableCanvas(state)
	if !strings.Contains(drawCanvas.PlainRow(8, FrameCols), "海 底 流 局") {
		t.Fatalf("draw overlay row 8 = %q", drawCanvas.PlainRow(8, FrameCols))
	}
}

func TestRenderTableCanvas_DrawOverlayReasons(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		settled *rules.HandSettledEvent
		want    string
	}{
		{name: "exhausted", settled: &rules.HandSettledEvent{Reason: rules.HandEndExhausted}, want: "海 底 流 局"},
		{name: "four winds", settled: &rules.HandSettledEvent{Reason: rules.HandEndFourWinds}, want: "四 風 連 和"},
		{name: "four kongs", settled: &rules.HandSettledEvent{Reason: rules.HandEndFourKongs}, want: "四 槓 流 局"},
		{name: "triple ron", settled: &rules.HandSettledEvent{Reason: rules.HandEndTripleRon}, want: "一 炮 三 響"},
		{name: "nine terminals", settled: &rules.HandSettledEvent{Reason: rules.HandEndNineTerminals}, want: "九 么 九 和"},
		{name: "unknown fallback", settled: &rules.HandSettledEvent{Reason: rules.HandEndUnknown}, want: "和 局 流 局"},
		{name: "nil settled fallback", settled: nil, want: "和 局 流 局"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := sampleTableRenderState()
			state.Overlay = OverlayDraw
			state.Settled = tc.settled

			canvas, _, _ := RenderTableCanvas(state)
			row8 := canvas.PlainRow(8, FrameCols)
			if !strings.Contains(row8, tc.want) {
				t.Fatalf("row 8 = %q, want %q", row8, tc.want)
			}
			for r := range ScreenRows {
				if w := canvas.RowWidth(r, FrameCols); w != FrameCols {
					t.Fatalf("row %d width = %d, want %d", r, w, FrameCols)
				}
			}
		})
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
	for i := range 6 {
		col := 59 + 3*i
		if canvas.CellAt(13, col).Style.Reverse {
			t.Fatalf("inactive action bar digit %d unexpectedly reverse-highlighted", i)
		}
		if canvas.CellAt(14, col).Style.Reverse {
			t.Fatalf("inactive action bar label %d unexpectedly reverse-highlighted", i)
		}
	}

	// Case 2: Settlement overlays suppress action bar (including persistent Riichi 聽), self-hand selection, and WaitDraw badge highlights.
	for _, overlay := range []OverlayKind{OverlayWin, OverlaySettle, OverlayDraw} {
		ovState := sampleTableRenderState()
		ovState.Overlay = overlay
		ovState.InputMode = InputModeAction
		ovState.Snapshot.Riichi = map[rules.Seat]bool{ovState.ViewerSeat: true}
		ovState.PendingRiichi = true
		ovState.ActionOptions = ActionBarState{Active: true, CanPong: true, CanWin: true, Selected: 0}
		ovState.PlaySub = PlaySubWaitThrow
		ovState.SelectedTileIdx = 16
		ovCanvas, _, _ := RenderTableCanvas(ovState)
		for i := range 6 {
			col := 59 + 3*i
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

func TestRenderTableCanvas_PostMeldSelfHandStrictlySortedWithRightmostExtra(t *testing.T) {
	t.Parallel()

	buildWall := func(t *testing.T, hands map[rules.Seat][]rules.Tile, dealerExtra rules.Tile, drawQueue []rules.Tile) *rules.Wall {
		t.Helper()
		var used [rules.TileMax + 1]int
		tiles := make([]rules.Tile, 0, rules.TotalDeckTiles)
		add := func(ts ...rules.Tile) {
			for _, tile := range ts {
				used[tile]++
				tiles = append(tiles, tile)
			}
		}
		for _, seat := range rules.AllSeats {
			add(hands[seat]...)
		}
		add(dealerExtra)
		add(drawQueue...)
		for _, tile := range rules.FullDeck() {
			maxCount := 4
			if tile.IsFlower() {
				maxCount = 1
			}
			if used[tile] < maxCount {
				used[tile]++
				tiles = append(tiles, tile)
			}
		}
		w, err := rules.NewWallFromTiles(tiles)
		if err != nil {
			t.Fatalf("NewWallFromTiles: %v", err)
		}
		return w
	}

	cases := []struct {
		name         string
		discardTile  rules.Tile
		claimer      rules.Seat
		claimAction  rules.PlayerAction
		wantRightEnd rules.Tile
	}{
		{
			name:        "after_chow",
			discardTile: rules.Tong7,
			claimer:     rules.Seat3,
			claimAction: rules.PlayerAction{
				Seat:  rules.Seat3,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimChow,
				Chow:  rules.ChowOption{Tiles: [3]rules.Tile{rules.Tong6, rules.Tong7, rules.Tong8}},
			},
			wantRightEnd: rules.GreenDragon,
		},
		{
			name:        "after_pong",
			discardTile: rules.RedDragon,
			claimer:     rules.Seat4,
			claimAction: rules.PlayerAction{
				Seat:  rules.Seat4,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimPong,
			},
			wantRightEnd: rules.WestWind,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hands := map[rules.Seat][]rules.Tile{
				rules.Seat1: {
					rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
					rules.Wan6, rules.Wan8, rules.Suo1, rules.Suo2,
					rules.Suo4, rules.Suo5, rules.Suo6, rules.Suo8,
					rules.Tong1, rules.Tong2, rules.Tong4, rules.EastWind,
				},
				rules.Seat2: {
					rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
					rules.Wan7, rules.Wan8, rules.Suo1, rules.Suo2,
					rules.Suo4, rules.Suo5, rules.Suo7, rules.Suo8,
					rules.Tong1, rules.Tong2, rules.Tong7, rules.RedDragon,
				},
				rules.Seat3: {
					rules.Wan3, rules.Wan6, rules.Wan7, rules.Wan9,
					rules.Suo3, rules.Suo6, rules.Suo7, rules.Suo9,
					rules.Tong3, rules.Tong4, rules.Tong6, rules.Tong8,
					rules.SouthWind, rules.WestWind, rules.GreenDragon, rules.WhiteDragon,
				},
				rules.Seat4: {
					rules.Wan3, rules.Wan6, rules.Wan7, rules.Wan9,
					rules.Suo3, rules.Suo6, rules.Suo7, rules.Suo9,
					rules.Tong3, rules.Tong5, rules.Tong9, rules.EastWind,
					rules.SouthWind, rules.WestWind, rules.RedDragon, rules.RedDragon,
				},
			}

			m, err := rules.NewMatchEngine(
				nil,
				rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
					return buildWall(t, hands, rules.NorthWind, []rules.Tile{rules.Wan3}), nil
				}),
				rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
			)
			if err != nil {
				t.Fatalf("NewMatchEngine: %v", err)
			}
			balances := map[rules.Seat]int{
				rules.Seat1: 20000, rules.Seat2: 20000, rules.Seat3: 20000, rules.Seat4: 20000,
			}
			if _, err := m.StartMatch(balances); err != nil {
				t.Fatalf("StartMatch: %v", err)
			}
			if _, err := m.Apply(rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.NorthWind}, 0); err != nil {
				t.Fatalf("Seat1 discard: %v", err)
			}
			// Seat2 secretly draws Wan3 (which claimer also holds in mid-hand), then discards tc.discardTile.
			if _, err := m.Apply(rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDraw}, 0); err != nil {
				t.Fatalf("Seat2 draw: %v", err)
			}
			if _, err := m.Apply(rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: tc.discardTile}, 0); err != nil {
				t.Fatalf("Seat2 discard %v: %v", tc.discardTile, err)
			}
			if _, err := m.Apply(tc.claimAction, 0); err != nil {
				t.Fatalf("claim %s: %v", tc.name, err)
			}

			snap, ok := m.HandSnapshotFor(tc.claimer)
			if !ok {
				t.Fatalf("HandSnapshotFor(%v) = false", tc.claimer)
			}
			if snap.Private.LastDrawn != rules.TileInvalid {
				t.Fatalf("post-meld Private.LastDrawn = %v, want TileInvalid", snap.Private.LastDrawn)
			}

			state := sampleTableRenderState()
			state.ViewerSeat = tc.claimer
			state.Snapshot = &snap
			state.InputMode = InputModePlay
			state.PlaySub = PlaySubWaitThrow
			state.SelectedTileIdx = 99

			canvas, cx, cy := RenderTableCanvas(state)
			if cx != 45 || cy != 15 {
				t.Fatalf("cursor = (%d,%d), want (45,15)", cx, cy)
			}
			if canvas.CellAt(15, 45).Rune != 'N' || !canvas.CellAt(15, 45).Style.Reverse {
				t.Fatalf("rightmost slot (15,45) = (%q, rev=%v), want ('N', rev=true)",
					canvas.CellAt(15, 45).Rune, canvas.CellAt(15, 45).Style.Reverse)
			}

			want := slices.Clone(snap.Private.Concealed)
			slices.Sort(want)
			if len(want) != 14 {
				t.Fatalf("concealed len = %d, want 14", len(want))
			}
			if want[13] != tc.wantRightEnd {
				t.Fatalf("sorted rightmost tile = %v, want %v", want[13], tc.wantRightEnd)
			}

			// Verify all 13 main-hand slots are rendered in strict ascending order.
			for i := range 13 {
				col := 12 + 2*(16-13+i)
				wantTop, wantBot, ok := TileFace(want[i])
				if !ok {
					t.Fatalf("TileFace(%v) = false", want[i])
				}
				gotTop, gotBot := canvas.CellAt(16, col).Rune, canvas.CellAt(17, col).Rune
				if gotTop != wantTop || gotBot != wantBot {
					t.Fatalf("main slot %d (col %d) = %c%c, want %c%c (%v)",
						i, col, gotTop, gotBot, wantTop, wantBot, want[i])
				}
			}

			// Verify the pre-selected rightmost slot (col 45) holds the highest sorted tile, NOT opponent's Wan3.
			wantExtraTop, wantExtraBot, ok := TileFace(tc.wantRightEnd)
			if !ok {
				t.Fatalf("TileFace(%v) = false", tc.wantRightEnd)
			}
			gotTop, gotBot := canvas.CellAt(16, 45).Rune, canvas.CellAt(17, 45).Rune
			if gotTop != wantExtraTop || gotBot != wantExtraBot {
				t.Fatalf("rightmost slot (col 45) = %c%c, want %c%c (%v)",
					gotTop, gotBot, wantExtraTop, wantExtraBot, tc.wantRightEnd)
			}
		})
	}
}

func TestRenderTableCanvas_FourSeatRiichiSticksAndPersistentTing(t *testing.T) {
	t.Parallel()

	for _, mode := range []GlyphMode{GlyphModeNarrow, GlyphModeWide, GlyphModeASCII} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()
			state := sampleTableRenderState()
			state.GlyphMode = mode
			state.Palette = NewPalette(ColorLevelTrueColor, lobby.TileColorPrefs{})
			state.InputMode = InputModePlay
			state.PlaySub = PlaySubWaitDraw // Must be suppressed for Riichi self!
			state.ActionOptions = ActionBarState{Active: false}

			self := state.ViewerSeat
			right := self.Next()
			top := self.Opposite()
			left := self.Prev()

			state.Snapshot.Private.Concealed = state.Snapshot.Private.Concealed[:16]
			state.Snapshot.Private.LastDrawn = rules.TileInvalid
			state.Snapshot.Seats[right] = rules.SeatPublicView{
				Seat:           right,
				SeatWind:       rules.WindWest,
				ConcealedCount: 13,
				Melds: []rules.PublicMeld{{
					Kind:  rules.MeldPong,
					Tiles: []rules.Tile{rules.Wan1, rules.Wan1, rules.Wan1},
				}},
			}
			state.Snapshot.Seats[top] = rules.SeatPublicView{
				Seat:           top,
				SeatWind:       rules.WindNorth,
				ConcealedCount: 16,
			}
			state.Snapshot.Seats[left] = rules.SeatPublicView{
				Seat:           left,
				SeatWind:       rules.WindEast,
				ConcealedCount: 13,
				Melds: []rules.PublicMeld{{
					Kind:  rules.MeldPong,
					Tiles: []rules.Tile{rules.Tong1, rules.Tong1, rules.Tong1},
				}},
			}
			state.Snapshot.Riichi = map[rules.Seat]bool{
				rules.Seat1: true,
				rules.Seat2: true,
				rules.Seat3: true,
				rules.Seat4: true,
			}

			canvas, cx, cy := RenderTableCanvas(state)
			gs := GlyphSetFor(mode)

			for row := range ScreenRows {
				if w := canvas.RowWidth(row, FrameCols); w != FrameCols {
					t.Fatalf("mode=%s row %d width = %d, want %d", mode, row, w, FrameCols)
				}
			}

			if cx != 45 || cy != 15 {
				t.Fatalf("mode=%s self Riichi cursor = (%d,%d), want (45,15)", mode, cx, cy)
			}
			wantSelfRune := firstRune(gs.RiichiSelf)
			for i := range 16 {
				col := 12 + 2*i
				cell := canvas.CellAt(15, col)
				if cell.Rune != wantSelfRune || cell.Style != state.Palette.RiichiInvStyle() {
					t.Fatalf("mode=%s self stick col %d = (%q, %+v), want (%q, %+v)",
						mode, col, cell.Rune, cell.Style, wantSelfRune, state.Palette.RiichiInvStyle())
				}
			}
			if cellA := canvas.CellAt(15, 45); cellA.Rune != 'A' || cellA.Style.Reverse {
				t.Fatalf("mode=%s self slot (15,45) = (%q, %+v), want unreversed 'A'", mode, cellA.Rune, cellA.Style)
			}
			if canvas.CellAt(16, 45).Rune == '摸' {
				t.Fatalf("mode=%s Riichi self must NOT show 摸牌 badge", mode)
			}

			wantRightRune := firstRune(gs.RiichiRight)
			for i := range 13 {
				row := 17 - (16 - 13 + i)
				cell := canvas.CellAt(row, 50)
				if cell.Rune != wantRightRune || cell.Style != state.Palette.RiichiBarStyle() {
					t.Fatalf("mode=%s right stick row %d = (%q, %+v), want (%q, %+v)",
						mode, row, cell.Rune, cell.Style, wantRightRune, state.Palette.RiichiBarStyle())
				}
				if mode == GlyphModeNarrow {
					pad := canvas.CellAt(row, 51)
					if pad.Rune != ' ' || pad.Style.BG != "" || pad.Style.Reverse {
						t.Fatalf("mode=%s right stick padding (row %d, col 51) = (%q, %+v), want unstyled transparent space",
							mode, row, pad.Rune, pad.Style)
					}
				}
			}
			if canvas.CellAt(15, 50).Rune != firstRune(gs.TL) {
				t.Fatalf("mode=%s right meld bracket at (15,50) overwritten: got %q", mode, canvas.CellAt(15, 50).Rune)
			}

			wantTopRune := firstRune(gs.RiichiTop)
			for i := range 16 {
				col := 44 - 2*i
				cell := canvas.CellAt(2, col)
				if cell.Rune != wantTopRune || cell.Style != state.Palette.RiichiBarStyle() {
					t.Fatalf("mode=%s top stick col %d = (%q, %+v), want (%q, %+v)",
						mode, col, cell.Rune, cell.Style, wantTopRune, state.Palette.RiichiBarStyle())
				}
			}

			wantLeftRune := firstRune(gs.RiichiLeft)
			for i := range 13 {
				row := 16 - 13 + i
				if mode == GlyphModeNarrow {
					pad := canvas.CellAt(row, 6)
					if pad.Rune != ' ' || pad.Style != (CellStyle{}) {
						t.Fatalf("mode=%s left stick padding (row %d, col 6) = (%q, %+v), want plain space with empty CellStyle",
							mode, row, pad.Rune, pad.Style)
					}
					bar := canvas.CellAt(row, 7)
					if bar.Rune != '▎' || bar.Style != state.Palette.RiichiInvStyle() {
						t.Fatalf("mode=%s left stick bar (row %d, col 7) = (%q, %+v), want ('▎', %+v)",
							mode, row, bar.Rune, bar.Style, state.Palette.RiichiInvStyle())
					}
					continue
				}
				cell := canvas.CellAt(row, 6)
				if cell.Rune != wantLeftRune || cell.Style != state.Palette.RiichiInvStyle() {
					t.Fatalf("mode=%s left stick row %d = (%q, %+v), want (%q, %+v)",
						mode, row, cell.Rune, cell.Style, wantLeftRune, state.Palette.RiichiInvStyle())
				}
			}
			if canvas.CellAt(0, 6).Rune != firstRune(gs.TR) {
				t.Fatalf("mode=%s left meld bracket at (0,6) overwritten: got %q", mode, canvas.CellAt(0, 6).Rune)
			}

			if !canvas.CellAt(14, 74).Style.Reverse {
				t.Fatalf("mode=%s expected persistent reverse on 聽 (14,74) when self Riichi", mode)
			}
			for i := range 5 {
				if canvas.CellAt(14, 59+3*i).Style.Reverse {
					t.Fatalf("mode=%s expected inactive action %d non-reversed while waiting", mode, i)
				}
			}

			if mode == GlyphModeNarrow {
				state.Palette = NewPalette(ColorLevelNone, lobby.TileColorPrefs{})
				monoCanvas, _, _ := RenderTableCanvas(state)
				pad := monoCanvas.CellAt(3, 6)
				bar := monoCanvas.CellAt(3, 7)
				if pad.Rune != ' ' || pad.Style != (CellStyle{}) {
					t.Fatalf("ColorLevelNone left stick padding (3,6) = (%q, %+v), want plain space with empty CellStyle", pad.Rune, pad.Style)
				}
				if bar.Rune != '▎' || bar.Style != (CellStyle{Reverse: true, Bold: true}) {
					t.Fatalf("ColorLevelNone left stick bar (3,7) = (%q, %+v), want ('▎', Reverse+Bold)", bar.Rune, bar.Style)
				}
			}
		})
	}
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func TestRenderTableCanvas_FourSeatKongMarkersUse095Glyph(t *testing.T) {
	t.Parallel()

	state := sampleTableRenderState()
	kong := rules.PublicMeld{
		Kind:  rules.MeldExposedKong,
		Tiles: []rules.Tile{rules.EastWind, rules.EastWind, rules.EastWind, rules.EastWind},
	}
	for _, seat := range []rules.Seat{rules.Seat1, rules.Seat2, rules.Seat3, rules.Seat4} {
		pub := state.Snapshot.Seats[seat]
		pub.ConcealedCount = 13
		pub.Melds = []rules.PublicMeld{kong}
		state.Snapshot.Seats[seat] = pub
	}
	state.Snapshot.Private.Concealed = state.Snapshot.Private.Concealed[:13]
	state.Snapshot.Private.LastDrawn = rules.TileInvalid

	canvas, _, _ := RenderTableCanvas(state)
	// Self=Seat2 (15,12), Top=Seat4 (2,44), Right=Seat3 (16,50), Left=Seat1 (1,6).
	coords := []struct {
		name string
		row  int
		col  int
	}{
		{"self", 15, 12},
		{"top", 2, 44},
		{"right", 16, 50},
		{"left", 1, 6},
	}
	for _, tc := range coords {
		cell := canvas.CellAt(tc.row, tc.col)
		if cell.Rune != '槓' || !cell.Style.Reverse {
			t.Fatalf("%s kong marker at (%d,%d) = (%q, %+v), want reversed '槓'",
				tc.name, tc.row, tc.col, cell.Rune, cell.Style)
		}
	}
}

func TestRenderTableCanvas_FourRoundCycleStatsScreen(t *testing.T) {
	t.Parallel()

	cycleStats := &rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Elapsed:     5025 * time.Second, // 1:23:45
		Stats: map[rules.Seat]rules.SeatCycleStats{
			rules.Seat1: {NetDelta: 12300, DealIns: 3, DiscardWins: 5, SelfDrawWins: 2},
			rules.Seat2: {NetDelta: -4500, DealIns: 5, DiscardWins: 3, SelfDrawWins: 1},
			rules.Seat3: {NetDelta: 0, DealIns: 2, DiscardWins: 4, SelfDrawWins: 0},
			rules.Seat4: {NetDelta: -7800, DealIns: 4, DiscardWins: 12, SelfDrawWins: 0},
		},
	}

	for _, mode := range []GlyphMode{GlyphModeNarrow, GlyphModeWide, GlyphModeASCII} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()

			state := sampleTableRenderState()
			state.GlyphMode = mode
			state.ViewerSeat = rules.Seat3 // Seated at West -> table must STILL list East/South/West/North in fixed order.
			state.Overlay = OverlayCycleStats
			state.InputMode = InputModeContinue
			state.CycleStats = cycleStats
			state.CycleConfirmed = false

			canvas, cx, cy := RenderTableCanvas(state)
			for row := range ScreenRows {
				if w := canvas.RowWidth(row, FrameCols); w != FrameCols {
					t.Fatalf("mode=%s row %d width = %d, want %d", mode, row, w, FrameCols)
				}
			}
			// Continue mode cursor sits inside "[ ]" at (16, 21).
			if cx != 21 || cy != 16 {
				t.Fatalf("mode=%s InputModeContinue cursor = (%d,%d), want (21,16)", mode, cx, cy)
			}
			// Table area cleared of hand/river tiles (e.g., row 0 col 12 had opponent hand back).
			if canvas.CellAt(0, 12).Rune != ' ' {
				t.Fatalf("mode=%s expected cleared table area at (0,12), got %q", mode, canvas.CellAt(0, 12).Rune)
			}
			// Right panel preserved.
			if !strings.Contains(canvas.PlainRow(0, FrameCols), "東風南局") {
				t.Fatalf("mode=%s right info panel lost: %q", mode, canvas.PlainRow(0, FrameCols))
			}

			// Title at (2,9) yellow bold and elapsed "1:23:45" at (2,43) white bold.
			if row2 := canvas.PlainRow(2, FrameCols); !strings.Contains(row2, "以下是這四圈的統計資料,所花時間為 1:23:45") {
				t.Fatalf("mode=%s row 2 title/time mismatch: %q", mode, row2)
			}
			if canvas.CellAt(2, 9).Style != state.Palette.CycleTitleStyle() {
				t.Fatalf("mode=%s title style = %+v, want %+v", mode, canvas.CellAt(2, 9).Style, state.Palette.CycleTitleStyle())
			}
			if canvas.CellAt(2, 43).Rune != '1' || canvas.CellAt(2, 43).Style != state.Palette.CycleTimeStyle() {
				t.Fatalf("mode=%s time cell (2,43) = (%q, %+v), want ('1', %+v)", mode, canvas.CellAt(2, 43).Rune, canvas.CellAt(2, 43).Style, state.Palette.CycleTimeStyle())
			}

			// Row 5 column headers at exact columns, no inner vertical dividers.
			for _, col := range []int{11, 23, 33, 39, 45} {
				if canvas.CellAt(5, col).Rune != ' ' {
					t.Fatalf("mode=%s row 5 col %d should have no vertical divider, got %q", mode, col, canvas.CellAt(5, col).Rune)
				}
			}
			if canvas.CellAt(5, 7).Rune != '座' || canvas.CellAt(5, 7).Style != state.Palette.CycleHeaderStyle() {
				t.Fatalf("mode=%s header (5,7) = (%q, %+v)", mode, canvas.CellAt(5, 7).Rune, canvas.CellAt(5, 7).Style)
			}

			// Row 6 double-line divider exact ASCII/Narrow check.
			if mode == GlyphModeASCII {
				wantRow6 := "++====++==========++========++====++====++====++"
				if !strings.Contains(canvas.PlainRow(6, FrameCols), wantRow6) {
					t.Fatalf("ASCII row 6 = %q, want substring %q", canvas.PlainRow(6, FrameCols), wantRow6)
				}
			}
			if mode == GlyphModeNarrow {
				if canvas.CellAt(6, 5).Rune != '╞' || canvas.CellAt(6, 11).Rune != '╤' || canvas.CellAt(6, 52).Rune != '╡' {
					t.Fatalf("Narrow row 6 seams = (%q, %q, %q), want (╞, ╤, ╡)",
						canvas.CellAt(6, 5).Rune, canvas.CellAt(6, 11).Rune, canvas.CellAt(6, 52).Rune)
				}
			}

			// Fixed seat rows 7, 9, 11, 13 (East, South, West, North).
			if canvas.CellAt(7, 7).Rune != '東' || canvas.CellAt(9, 7).Rune != '南' ||
				canvas.CellAt(11, 7).Rune != '西' || canvas.CellAt(13, 7).Rune != '北' {
				t.Fatalf("mode=%s seat order not fixed East/South/West/North", mode)
			}
			if canvas.CellAt(7, 7).Style != state.Palette.CycleSeatStyle() ||
				canvas.CellAt(7, 13).Style != state.Palette.CycleNameStyle() ||
				canvas.CellAt(7, 26).Style != state.Palette.CycleNumStyle() {
				t.Fatalf("mode=%s data row styles mismatch", mode)
			}
			// Net delta formatting: +12300, " -4500", "    +0", " -7800".
			if canvas.CellAt(7, 26).Rune != '+' || canvas.CellAt(7, 31).Rune != '0' {
				t.Fatalf("mode=%s Seat1 +12300 misaligned: row7=%q", mode, canvas.PlainRow(7, FrameCols))
			}
			if canvas.CellAt(9, 26).Rune != ' ' || canvas.CellAt(9, 27).Rune != '-' {
				t.Fatalf("mode=%s Seat2 -4500 misaligned: row9=%q", mode, canvas.PlainRow(9, FrameCols))
			}
			if canvas.CellAt(11, 30).Rune != '+' || canvas.CellAt(11, 31).Rune != '0' {
				t.Fatalf("mode=%s Seat3 +0 misaligned: row11=%q", mode, canvas.PlainRow(11, FrameCols))
			}
			// Seat4 counts: dealIns=4 (col 37), discardWins=12 (cols 42..43), selfDraw=0 (col 49).
			if canvas.CellAt(13, 37).Rune != '4' || canvas.CellAt(13, 42).Rune != '1' ||
				canvas.CellAt(13, 43).Rune != '2' || canvas.CellAt(13, 49).Rune != '0' {
				t.Fatalf("mode=%s Seat4 counts misaligned: row13=%q", mode, canvas.PlainRow(13, FrameCols))
			}

			// Row 16 unconfirmed prompt at (16, 20).
			if canvas.CellAt(16, 20).Rune != '[' || canvas.CellAt(16, 22).Rune != ']' ||
				!strings.Contains(canvas.PlainRow(16, FrameCols), "[ ] <- 在此按鍵繼續") {
				t.Fatalf("mode=%s row 16 prompt mismatch: %q", mode, canvas.PlainRow(16, FrameCols))
			}

			// Confirmed state replaces prompt with "開始新的牌局..." at (16, 22) and keeps table.
			state.CycleConfirmed = true
			state.InputMode = InputModeTalk
			confCanvas, _, confY := RenderTableCanvas(state)
			if confY != 23 {
				t.Fatalf("mode=%s confirmed Talk cursor row = %d, want 23", mode, confY)
			}
			row16Conf := confCanvas.PlainRow(16, FrameCols)
			if strings.Contains(row16Conf, "在此按鍵繼續") || !strings.Contains(row16Conf, "開始新的牌局...") || confCanvas.CellAt(16, 22).Rune != '開' {
				t.Fatalf("mode=%s confirmed row 16 = %q, want 開始新的牌局... at col 22", mode, row16Conf)
			}
			if !strings.Contains(confCanvas.PlainRow(2, FrameCols), "以下是這四圈的統計資料") {
				t.Fatalf("mode=%s confirmed state must keep stats table", mode)
			}
		})
	}

	// Sub-hour duration (754s -> "0:12:34") and ColorLevelNone zero-ANSI check.
	monoState := sampleTableRenderState()
	monoState.Palette = NewPalette(ColorLevelNone, lobby.TileColorPrefs{})
	monoState.Overlay = OverlayCycleStats
	monoState.CycleStats = &rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Elapsed:     754 * time.Second,
		Stats:       cycleStats.Stats,
	}
	monoCanvas, _, _ := RenderTableCanvas(monoState)
	if !strings.Contains(monoCanvas.PlainRow(2, FrameCols), "0:12:34") {
		t.Fatalf("sub-hour elapsed mismatch: %q", monoCanvas.PlainRow(2, FrameCols))
	}
	rendered, _, _ := monoCanvas.Render(ColorLevelNone, ScreenCols, ScreenRows)
	if strings.Contains(rendered, "\x1b[3") || strings.Contains(rendered, "\x1b[4") || strings.Contains(rendered, "\x1b[9") {
		t.Fatalf("ColorLevelNone rendered ANSI foreground/background color codes")
	}
}

func TestRenderTableCanvas_FourSeatChowCenterAndWinRevealSlot(t *testing.T) {
	t.Parallel()

	t.Run("four_seat_chow_claimed_tile_centered", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		chow := rules.PublicMeld{
			Kind:     rules.MeldChow,
			Tiles:    []rules.Tile{rules.Suo5, rules.Suo4, rules.Suo6}, // claimed Suo4 in center
			FromSeat: rules.Seat1,
		}
		self := state.ViewerSeat
		right := self.Next()
		top := self.Opposite()
		left := self.Prev()

		for _, s := range []rules.Seat{self, right, top, left} {
			sv := state.Snapshot.Seats[s]
			sv.Melds = []rules.PublicMeld{chow}
			sv.ConcealedCount = 13
			state.Snapshot.Seats[s] = sv
		}
		state.Snapshot.Private.Concealed = state.Snapshot.Private.Concealed[:13]
		state.Snapshot.Private.LastDrawn = rules.TileInvalid

		canvas, _, _ := RenderTableCanvas(state)

		// Self: cols 10, 12, 14 -> 五 四 六
		if canvas.CellAt(16, 10).Rune != '五' || canvas.CellAt(16, 12).Rune != '四' || canvas.CellAt(16, 14).Rune != '六' {
			t.Fatalf("self chow top runes = (%q,%q,%q), want (五,四,六)",
				canvas.CellAt(16, 10).Rune, canvas.CellAt(16, 12).Rune, canvas.CellAt(16, 14).Rune)
		}
		// Right: rows 17, 16, 15 col 52 -> bottom 五索, mid 四索, top 六索
		if canvas.CellAt(17, 52).Rune != '五' || canvas.CellAt(16, 52).Rune != '四' || canvas.CellAt(15, 52).Rune != '六' {
			t.Fatalf("right chow runes (rows 17,16,15) = (%q,%q,%q), want (五,四,六)",
				canvas.CellAt(17, 52).Rune, canvas.CellAt(16, 52).Rune, canvas.CellAt(15, 52).Rune)
		}
		// Top: cols 46, 44, 42 -> right 五索, mid 四索, left 六索
		if canvas.CellAt(0, 46).Rune != '五' || canvas.CellAt(0, 44).Rune != '四' || canvas.CellAt(0, 42).Rune != '六' {
			t.Fatalf("top chow runes (cols 46,44,42) = (%q,%q,%q), want (五,四,六)",
				canvas.CellAt(0, 46).Rune, canvas.CellAt(0, 44).Rune, canvas.CellAt(0, 42).Rune)
		}
		// Left: rows 0, 1, 2 col 2 -> top 五索, mid 四索, bottom 六索
		if canvas.CellAt(0, 2).Rune != '五' || canvas.CellAt(1, 2).Rune != '四' || canvas.CellAt(2, 2).Rune != '六' {
			t.Fatalf("left chow runes (rows 0,1,2) = (%q,%q,%q), want (五,四,六)",
				canvas.CellAt(0, 2).Rune, canvas.CellAt(1, 2).Rune, canvas.CellAt(2, 2).Rune)
		}
	})

	hand16 := []rules.Tile{
		rules.Wan2, rules.Wan3, rules.Wan4,
		rules.Wan5, rules.Wan6, rules.Wan7,
		rules.Suo1, rules.Suo2, rules.Suo3,
		rules.Suo4, rules.Suo5, rules.Suo6,
		rules.Tong5, rules.Tong6,
		rules.EastWind, rules.EastWind,
	}

	t.Run("top_discard_win_shows_win_tile_at_new_slot", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		top := state.ViewerSeat.Opposite()
		state.Overlay = OverlayWin
		state.Snapshot.Revealed = map[rules.Seat]rules.SeatReveal{
			top: {Concealed: hand16},
		}
		state.Settled = &rules.HandSettledEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:  top,
				Payer:   state.ViewerSeat,
				WinKind: rules.WinDiscard,
				WinTile: rules.Wan7,
			},
		}

		canvas, _, _ := RenderTableCanvas(state)
		if canvas.CellAt(0, 11).Rune != '七' || canvas.CellAt(1, 11).Rune != '萬' {
			t.Fatalf("top discard-win new slot (0..1,11) = (%q,%q), want (七,萬)",
				canvas.CellAt(0, 11).Rune, canvas.CellAt(1, 11).Rune)
		}
	})

	t.Run("right_self_draw_win_shows_exact_win_tile_not_max_tile", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		right := state.ViewerSeat.Next()
		state.Overlay = OverlayWin
		hand17 := append(append([]rules.Tile(nil), hand16...), rules.Wan1) // Wan1 is lowest, EastWind is highest
		state.Snapshot.Revealed = map[rules.Seat]rules.SeatReveal{
			right: {Concealed: hand17},
		}
		state.Settled = &rules.HandSettledEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:  right,
				WinKind: rules.WinSelfDraw,
				WinTile: rules.Wan1,
			},
		}

		canvas, _, _ := RenderTableCanvas(state)
		if canvas.CellAt(0, 52).Rune != '一' || canvas.CellAt(0, 54).Rune != '萬' {
			t.Fatalf("right self-draw new slot (0,52..54) = (%q,%q), want (一,萬)",
				canvas.CellAt(0, 52).Rune, canvas.CellAt(0, 54).Rune)
		}
	})

	t.Run("left_discard_win_shows_win_tile_at_new_slot", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		left := state.ViewerSeat.Prev()
		state.Overlay = OverlayWin
		state.Snapshot.Revealed = map[rules.Seat]rules.SeatReveal{
			left: {Concealed: hand16},
		}
		state.Settled = &rules.HandSettledEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:  left,
				Payer:   state.ViewerSeat,
				WinKind: rules.WinDiscard,
				WinTile: rules.RedDragon,
			},
		}

		canvas, _, _ := RenderTableCanvas(state)
		if canvas.CellAt(17, 2).Rune != '紅' || canvas.CellAt(17, 4).Rune != '中' {
			t.Fatalf("left discard-win new slot (17,2..4) = (%q,%q), want (紅,中)",
				canvas.CellAt(17, 2).Rune, canvas.CellAt(17, 4).Rune)
		}
	})

	t.Run("self_discard_win_shows_win_tile_at_new_slot", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		state.Overlay = OverlayWin
		state.Snapshot.Private.Concealed = hand16
		state.Snapshot.Private.LastDrawn = rules.TileInvalid
		state.Settled = &rules.HandSettledEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:  state.ViewerSeat,
				Payer:   state.ViewerSeat.Next(),
				WinKind: rules.WinDiscard,
				WinTile: rules.Suo3,
			},
		}

		canvas, _, _ := RenderTableCanvas(state)
		if canvas.CellAt(16, 45).Rune != '三' || canvas.CellAt(17, 45).Rune != '索' {
			t.Fatalf("self discard-win new slot (16..17,45) = (%q,%q), want (三,索)",
				canvas.CellAt(16, 45).Rune, canvas.CellAt(17, 45).Rune)
		}
	})

	t.Run("flower_win_does_not_inject_flower_into_new_slot", func(t *testing.T) {
		t.Parallel()
		state := sampleTableRenderState()
		top := state.ViewerSeat.Opposite()
		state.Overlay = OverlayWin
		state.Snapshot.Revealed = map[rules.Seat]rules.SeatReveal{
			top: {Concealed: hand16},
		}
		state.Settled = &rules.HandSettledEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:  top,
				WinKind: rules.WinEightImmortals,
				WinTile: rules.FlowerBamboo,
			},
		}

		canvas, _, _ := RenderTableCanvas(state)
		if canvas.CellAt(0, 11).Rune != ' ' {
			t.Fatalf("flower win must not put flower in new-tile slot (0,11), got %q", canvas.CellAt(0, 11).Rune)
		}
	})
}

func canvasColText(c *Canvas, row, startCol, endCol int) string {
	var b strings.Builder
	for col := startCol; col < endCol; col++ {
		cell := c.CellAt(row, col)
		if cell.Continuation {
			continue
		}
		b.WriteRune(cell.Rune)
	}
	return b.String()
}

func TestRenderTableCanvas_PlayerListBalancesAcrossOverlays(t *testing.T) {
	t.Parallel()

	// Seat3 simulates a bot whose post-cycle balance was already relieved to 20000 in Summary,
	// while Seat2 won +2300 from Seat4.
	settled := &rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:  rules.Seat2,
			Payer:   rules.Seat4,
			WinKind: rules.WinDiscard,
			WinTile: rules.Wan5,
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 20000, Delta: 0, After: 20000},
			rules.Seat2: {Before: 21500, Delta: 2300, After: 23800},
			rules.Seat3: {Before: 1000, Delta: -4000, After: -3000},
			rules.Seat4: {Before: 19500, Delta: -2300, After: 17200},
		},
	}
	cycleStats := &rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Stats: map[rules.Seat]rules.SeatCycleStats{
			rules.Seat1: {NetDelta: 0},
			rules.Seat2: {NetDelta: 2300, DiscardWins: 1},
			rules.Seat3: {NetDelta: -4000, DealIns: 1},
			rules.Seat4: {NetDelta: -2300, DealIns: 1},
		},
	}

	cases := []struct {
		name           string
		overlay        OverlayKind
		withCycleStats bool
		wantBalances   [4]string // Seat1..Seat4 right-panel balance strings
		checkLedger    bool
	}{
		{
			name:         "overlay_win_shows_pre_settlement_before",
			overlay:      OverlayWin,
			wantBalances: [4]string{"20000", "21500", "1000", "19500"},
		},
		{
			name:         "overlay_settle_shows_pre_settlement_before_with_center_ledger",
			overlay:      OverlaySettle,
			wantBalances: [4]string{"20000", "21500", "1000", "19500"},
			checkLedger:  true,
		},
		{
			name:         "overlay_draw_shows_pre_settlement_before",
			overlay:      OverlayDraw,
			wantBalances: [4]string{"20000", "21500", "1000", "19500"},
		},
		{
			name:         "overlay_none_shows_latest_summary_balances",
			overlay:      OverlayNone,
			wantBalances: [4]string{"20000", "23800", "20000", "17200"},
		},
		{
			name:           "overlay_cycle_stats_shows_latest_summary_including_bot_relief",
			overlay:        OverlayCycleStats,
			withCycleStats: true,
			wantBalances:   [4]string{"20000", "23800", "20000", "17200"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := sampleTableRenderState()
			// Summary already reflects server-committed post-settlement + post-cycle bot relief balances.
			state.Summary.Seats[0].Balance = 20000
			state.Summary.Seats[1].Balance = 23800
			state.Summary.Seats[2].Balance = 20000
			state.Summary.Seats[3].Balance = 17200
			state.Overlay = tc.overlay
			state.Settled = settled
			if tc.withCycleStats {
				state.CycleStats = cycleStats
			}

			canvas, _, _ := RenderTableCanvas(state)
			for idx, want := range tc.wantBalances {
				balRow := 5 + 2*idx
				gotRight := strings.TrimSpace(canvasColText(canvas, balRow, 64, 73))
				if gotRight != want {
					t.Errorf("seat %d row %d right-panel balance = %q, want %q", idx+1, balRow, gotRight, want)
				}
			}
			if tc.checkLedger {
				seat2Ledger := strings.Join(strings.Fields(canvasColText(canvas, 9, 12, 46)), " ")
				if seat2Ledger != "南家： 21500 + 2300 = 23800" {
					t.Errorf("center settle ledger row 9 = %q, want %q", seat2Ledger, "南家： 21500 + 2300 = 23800")
				}
				seat4Ledger := strings.Join(strings.Fields(canvasColText(canvas, 11, 12, 46)), " ")
				if seat4Ledger != "北家： 19500 - 2300 = 17200" {
					t.Errorf("center settle ledger row 11 = %q, want %q", seat4Ledger, "北家： 19500 - 2300 = 17200")
				}
			}
		})
	}
}
