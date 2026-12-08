package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestTileFace_All42TilesUniqueTwoFullWidthRunes(t *testing.T) {
	t.Parallel()

	seen := make(map[string]rules.Tile, int(rules.TileMax))
	for tile := rules.Wan1; tile <= rules.TileMax; tile++ {
		top, bottom, ok := TileFace(tile)
		if !ok {
			t.Fatalf("TileFace(%v) returned ok=false", tile)
		}
		if !utf8.ValidRune(top) || !utf8.ValidRune(bottom) {
			t.Fatalf("TileFace(%v) returned invalid rune (%q, %q)", tile, top, bottom)
		}
		if w := lipgloss.Width(string(top)); w != 2 {
			t.Fatalf("TileFace(%v) top rune %q width = %d, want 2", tile, top, w)
		}
		if w := lipgloss.Width(string(bottom)); w != 2 {
			t.Fatalf("TileFace(%v) bottom rune %q width = %d, want 2", tile, bottom, w)
		}
		// Never default to U+1F000+ Mahjong emoji range.
		if top >= 0x1F000 || bottom >= 0x1F000 {
			t.Fatalf("TileFace(%v) used forbidden emoji codepoint", tile)
		}
		face := string([]rune{top, bottom})
		if prev, dup := seen[face]; dup {
			t.Fatalf("duplicate tile face %q for %v and %v", face, prev, tile)
		}
		seen[face] = tile
	}
	if len(seen) != 42 {
		t.Fatalf("expected 42 unique tile faces (34 + 8 flowers), got %d", len(seen))
	}

	if _, _, ok := TileFace(rules.TileInvalid); ok {
		t.Fatal("expected TileFace(TileInvalid) to return ok=false")
	}

	// Verify exact classic examples.
	top, bot, _ := TileFace(rules.Wan1)
	if top != '一' || bot != '萬' {
		t.Fatalf("Wan1 = (%q,%q), want (一,萬)", top, bot)
	}
	top, bot, _ = TileFace(rules.GreenDragon)
	if top != '青' || bot != '發' {
		t.Fatalf("GreenDragon = (%q,%q), want (青,發)", top, bot)
	}
}

func TestFlowerChar_OrderAndIndices(t *testing.T) {
	t.Parallel()

	want := []struct {
		tile rules.Tile
		ch   rune
		idx  int
	}{
		{rules.FlowerSpring, '春', 0},
		{rules.FlowerSummer, '夏', 1},
		{rules.FlowerAutumn, '秋', 2},
		{rules.FlowerWinter, '冬', 3},
		{rules.FlowerPlum, '梅', 4},
		{rules.FlowerOrchid, '蘭', 5},
		{rules.FlowerChrysanthemum, '菊', 6},
		{rules.FlowerBamboo, '竹', 7},
	}
	for _, tc := range want {
		ch, idx, ok := FlowerChar(tc.tile)
		if !ok || ch != tc.ch || idx != tc.idx {
			t.Fatalf("FlowerChar(%v) = (%q, %d, %v), want (%q, %d, true)", tc.tile, ch, idx, ok, tc.ch, tc.idx)
		}
	}
	if _, _, ok := FlowerChar(rules.Wan1); ok {
		t.Fatal("expected FlowerChar(Wan1) ok=false")
	}
}

func TestGlyphSet_ThreeModesExactLogicalWidth(t *testing.T) {
	t.Parallel()

	for _, mode := range []GlyphMode{GlyphModeNarrow, GlyphModeWide, GlyphModeASCII} {
		gs := GlyphSetFor(mode)
		twoColTokens := map[string]string{
			"H":           gs.H,
			"V":           gs.V,
			"VR":          gs.VR,
			"TL":          gs.TL,
			"TR":          gs.TR,
			"BL":          gs.BL,
			"BR":          gs.BR,
			"LT":          gs.LT,
			"RT":          gs.RT,
			"Cross":       gs.Cross,
			"BT":          gs.BT,
			"TableTL":     gs.TableTL,
			"TableTR":     gs.TableTR,
			"TableBL":     gs.TableBL,
			"TableBR":     gs.TableBR,
			"DoubleH":     gs.DoubleH,
			"DoubleLT":    gs.DoubleLT,
			"DoubleTT":    gs.DoubleTT,
			"DoubleRT":    gs.DoubleRT,
			"BackVert":    gs.BackVert,
			"Bullet":      gs.Bullet,
			"Star":        gs.Star,
			"RiichiSelf":  gs.RiichiSelf,
			"RiichiRight": gs.RiichiRight,
			"RiichiTop":   gs.RiichiTop,
			"RiichiLeft":  gs.RiichiLeft,
		}
		for name, tok := range twoColTokens {
			if w := StringDisplayWidth(tok, mode); w != 2 {
				t.Errorf("mode=%s token %s=%q display width = %d, want 2", mode, name, tok, w)
			}
		}
		if w := StringDisplayWidth(gs.BackHoriz, mode); w != 4 {
			t.Errorf("mode=%s BackHoriz=%q display width = %d, want 4", mode, gs.BackHoriz, w)
		}
		if mode == GlyphModeASCII {
			for name, tok := range twoColTokens {
				for _, r := range tok {
					if r >= 0x80 {
						t.Errorf("ASCII mode token %s=%q contains non-ASCII rune %U", name, tok, r)
					}
				}
			}
			for _, r := range gs.BackHoriz {
				if r >= 0x80 {
					t.Errorf("ASCII mode BackHoriz=%q contains non-ASCII rune %U", gs.BackHoriz, r)
				}
			}
		}
	}

	narrow := GlyphSetFor(GlyphModeNarrow)
	if narrow.V != "│ " || narrow.VR != " │" || narrow.TR != "─┐" || narrow.BR != "─┘" || narrow.RT != "─┤" ||
		narrow.TableTL != "╭─" || narrow.TableTR != "─╮" || narrow.TableBL != "╰─" || narrow.TableBR != "─╯" {
		t.Fatalf("narrow right-aligned / rounded table corner glyphs mismatch: %+v", narrow)
	}
	if narrow.DoubleH != "══" || narrow.DoubleLT != "╞═" || narrow.DoubleTT != "╤═" || narrow.DoubleRT != "═╡" {
		t.Fatalf("narrow double-line table glyphs mismatch: %+v", narrow)
	}
	if narrow.RiichiSelf != "▂▂" || narrow.RiichiRight != "▊ " || narrow.RiichiTop != "▄▄" || narrow.RiichiLeft != " ▎" {
		t.Fatalf("narrow riichi stick glyphs mismatch: %+v", narrow)
	}
	wide := GlyphSetFor(GlyphModeWide)
	if wide.VR != wide.V || wide.TableTL != "╭" || wide.TableTR != "╮" || wide.TableBL != "╰" || wide.TableBR != "╯" {
		t.Fatalf("wide mode VR/rounded table corners mismatch: %+v", wide)
	}
	if wide.DoubleH != "═" || wide.DoubleLT != "╞" || wide.DoubleTT != "╤" || wide.DoubleRT != "╡" {
		t.Fatalf("wide double-line table glyphs mismatch: %+v", wide)
	}
	if wide.RiichiSelf != "▂" || wide.RiichiRight != "▊" || wide.RiichiTop != "▄" || wide.RiichiLeft != "▎" {
		t.Fatalf("wide riichi stick glyphs mismatch: %+v", wide)
	}
	ascii := GlyphSetFor(GlyphModeASCII)
	if ascii.VR != ascii.V || ascii.TableTL != "++" || ascii.TableTR != "++" || ascii.TableBL != "++" || ascii.TableBR != "++" {
		t.Fatalf("ascii mode VR/table corners mismatch: %+v", ascii)
	}
	if ascii.DoubleH != "==" || ascii.DoubleLT != "++" || ascii.DoubleTT != "++" || ascii.DoubleRT != "++" {
		t.Fatalf("ascii double-line table glyphs mismatch: %+v", ascii)
	}
	if ascii.RiichiSelf != "==" || ascii.RiichiRight != "||" || ascii.RiichiTop != "==" || ascii.RiichiLeft != "||" {
		t.Fatalf("ascii riichi stick glyphs mismatch: %+v", ascii)
	}
}

func TestColorLevel_PaletteAndPreferencesOverride(t *testing.T) {
	t.Parallel()

	if got := ResolveColorLevel("truecolor", true); got != ColorLevelNone {
		t.Fatalf("NO_COLOR must force ColorLevelNone, got %v", got)
	}
	if got := ResolveColorLevel("none", false); got != ColorLevelNone {
		t.Fatalf("none -> %v, want ColorLevelNone", got)
	}
	if got := ResolveColorLevel("16", false); got != ColorLevel16 {
		t.Fatalf("16 -> %v, want ColorLevel16", got)
	}
	if got := ResolveColorLevel("256", false); got != ColorLevel256 {
		t.Fatalf("256 -> %v, want ColorLevel256", got)
	}
	if got := ResolveColorLevel("", false); got != ColorLevelTrueColor {
		t.Fatalf("empty -> %v, want ColorLevelTrueColor", got)
	}

	if got := ResolveGlyphMode(lobby.DisplayPrefs{ASCIIBorders: true}); got != GlyphModeASCII {
		t.Fatalf("ASCIIBorders=true -> %v, want GlyphModeASCII", got)
	}
	if got := ResolveGlyphMode(lobby.DisplayPrefs{AmbiguousWidth: "wide"}); got != GlyphModeWide {
		t.Fatalf("wide -> %v, want GlyphModeWide", got)
	}
	if got := ResolveGlyphMode(lobby.DisplayPrefs{AmbiguousWidth: "auto"}); got != GlyphModeNarrow {
		t.Fatalf("auto -> %v, want GlyphModeNarrow", got)
	}

	nonePal := NewPalette(ColorLevelNone, lobby.TileColorPrefs{Wan: "#ff0000"})
	if style := nonePal.TileStyle(rules.Wan1); style.FG != "" || style.BG != "" {
		t.Fatalf("ColorLevelNone must suppress all FG/BG colors, got %+v", style)
	}
	if st := nonePal.RiichiInvStyle(); st.FG != "" || st.BG != "" || !st.Reverse || !st.Bold {
		t.Fatalf("ColorLevelNone RiichiInvStyle = %+v, want Reverse+Bold with empty FG/BG", st)
	}
	if st := nonePal.RiichiBarStyle(); st.FG != "" || st.BG != "" || !st.Bold {
		t.Fatalf("ColorLevelNone RiichiBarStyle = %+v, want Bold with empty FG/BG", st)
	}
	for name, st := range map[string]CellStyle{
		"CycleTitle":  nonePal.CycleTitleStyle(),
		"CycleTime":   nonePal.CycleTimeStyle(),
		"CycleHeader": nonePal.CycleHeaderStyle(),
		"CycleSeat":   nonePal.CycleSeatStyle(),
		"CycleName":   nonePal.CycleNameStyle(),
		"CycleNum":    nonePal.CycleNumStyle(),
	} {
		if st.FG != "" || st.BG != "" || !st.Bold {
			t.Fatalf("ColorLevelNone %s = %+v, want Bold with empty FG/BG", name, st)
		}
	}

	tcPal := NewPalette(ColorLevelTrueColor, lobby.TileColorPrefs{Wan: "#ff1122", Back: "#00aa44"})
	if style := tcPal.TileStyle(rules.Wan1); style.FG != "#ff1122" || !style.Bold {
		t.Fatalf("custom Wan color not applied: %+v", style)
	}
	if style := tcPal.BackStyle(); style.FG != "#00aa44" {
		t.Fatalf("custom Back color not applied: %+v", style)
	}
	if st := tcPal.RiichiInvStyle(); st.FG == "" || st.BG == "" {
		t.Fatalf("TrueColor RiichiInvStyle = %+v, want non-empty black FG and red BG", st)
	}
	if st := tcPal.RiichiBarStyle(); st.FG == "" || st.BG != "" {
		t.Fatalf("TrueColor RiichiBarStyle = %+v, want non-empty red FG and empty BG", st)
	}
	if tcPal.CycleNumStyle().FG == "#ff1122" || tcPal.CycleNumStyle().FG == "" || !tcPal.CycleNumStyle().Bold {
		t.Fatalf("CycleNumStyle must be bold red and independent of TileColorPrefs.Wan override, got %+v", tcPal.CycleNumStyle())
	}
	for name, st := range map[string]CellStyle{
		"CycleTitle":  tcPal.CycleTitleStyle(),
		"CycleTime":   tcPal.CycleTimeStyle(),
		"CycleHeader": tcPal.CycleHeaderStyle(),
		"CycleSeat":   tcPal.CycleSeatStyle(),
		"CycleName":   tcPal.CycleNameStyle(),
		"CycleNum":    tcPal.CycleNumStyle(),
	} {
		if st.FG == "" || !st.Bold {
			t.Fatalf("TrueColor %s = %+v, want non-empty FG and Bold", name, st)
		}
	}
	// Ensure each suit has a distinct default color in color mode.
	defPal := NewPalette(ColorLevel16, lobby.TileColorPrefs{})
	suits := []rules.Tile{rules.Wan1, rules.Suo1, rules.Tong1, rules.EastWind, rules.RedDragon}
	colors := make(map[string]bool)
	for _, tile := range suits {
		fg := defPal.TileStyle(tile).FG
		if fg == "" {
			t.Fatalf("expected non-empty color for %v", tile)
		}
		colors[fg] = true
	}
	if len(colors) != 5 {
		t.Fatalf("expected 5 distinct suit colors, got %d (%v)", len(colors), colors)
	}
	if st := defPal.RiichiInvStyle(); st.FG == "" || st.BG == "" {
		t.Fatalf("ANSI16 RiichiInvStyle = %+v, want non-empty FG and BG", st)
	}
	if st := defPal.RiichiBarStyle(); st.FG == "" {
		t.Fatalf("ANSI16 RiichiBarStyle = %+v, want non-empty FG", st)
	}
	if defPal.CycleSeatStyle().FG == "" || defPal.CycleTimeStyle().FG == "" {
		t.Fatalf("ANSI16 CycleSeat/CycleTime styles must have non-empty FG: seat=%+v time=%+v", defPal.CycleSeatStyle(), defPal.CycleTimeStyle())
	}
}

func TestFormatFullWidthNumberAndEnums(t *testing.T) {
	t.Parallel()

	if got := FormatFullWidthNumber(0, 1); got != "０" {
		t.Fatalf("FormatFullWidthNumber(0,1) = %q, want ０", got)
	}
	if got := FormatFullWidthNumber(5, 2); got != "０５" {
		t.Fatalf("FormatFullWidthNumber(5,2) = %q, want ０５", got)
	}
	if got := FormatFullWidthNumber(56, 2); got != "５６" {
		t.Fatalf("FormatFullWidthNumber(56,2) = %q, want ５６", got)
	}
	if got := FormatFullWidthNumber(-3, 2); got != "００" {
		t.Fatalf("negative clamped to ００, got %q", got)
	}

	for _, c := range []ColorLevel{ColorLevelNone, ColorLevel16, ColorLevel256, ColorLevelTrueColor} {
		if !c.Valid() || strings.TrimSpace(c.String()) == "" || c.String() == "unknown" {
			t.Fatalf("invalid ColorLevel %v -> %q", c, c.String())
		}
	}
	if ColorLevelUnknown.Valid() || ColorLevelUnknown.String() != "unknown" {
		t.Fatal("ColorLevelUnknown should be invalid")
	}

	for _, g := range []GlyphMode{GlyphModeNarrow, GlyphModeWide, GlyphModeASCII} {
		if !g.Valid() || g.String() == "unknown" {
			t.Fatalf("invalid GlyphMode %v -> %q", g, g.String())
		}
	}
	if GlyphModeUnknown.Valid() || GlyphModeUnknown.String() != "unknown" {
		t.Fatal("GlyphModeUnknown should be invalid")
	}
}
