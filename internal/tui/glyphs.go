package tui

import (
	"cmp"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
)

// TileFace splits a valid rules.Tile into its two full-width Traditional Chinese runes
// (top/first character and bottom/second character) without ever slicing UTF-8 bytes.
func TileFace(t rules.Tile) (top, bottom rune, ok bool) {
	if !t.Valid() {
		return 0, 0, false
	}
	name := t.String()
	r1, size1 := utf8.DecodeRuneInString(name)
	r2, size2 := utf8.DecodeRuneInString(name[size1:])
	if r1 == utf8.RuneError || r2 == utf8.RuneError || size1+size2 != len(name) {
		return 0, 0, false
	}
	return r1, r2, true
}

// FlowerChar returns the single Traditional Chinese character and fixed index (0..7)
// for a flower tile (春..竹).
func FlowerChar(t rules.Tile) (ch rune, index int, ok bool) {
	if t < rules.FlowerSpring || t > rules.FlowerBamboo {
		return 0, 0, false
	}
	top, _, valid := TileFace(t)
	if !valid {
		return 0, 0, false
	}
	return top, int(t - rules.FlowerSpring), true
}

// FullWidthDigit converts an integer digit 0..9 into its full-width Unicode rune ('０'..'９').
func FullWidthDigit(d int) rune {
	if d < 0 {
		d = 0
	}
	if d > 9 {
		d %= 10
	}
	return rune('０' + d)
}

// FormatFullWidthNumber formats non-negative n using full-width digits, left-padded with '０' to minDigits.
func FormatFullWidthNumber(n, minDigits int) string {
	if n < 0 {
		n = 0
	}
	raw := strconv.Itoa(n)
	var b strings.Builder
	for range max(0, minDigits-len(raw)) {
		b.WriteRune('０')
	}
	for _, r := range raw {
		b.WriteRune(FullWidthDigit(int(r - '0')))
	}
	return b.String()
}

// GlyphSet holds 2-column logical glyphs (and 4-column horizontal card back)
// adapted for Narrow UTF-8, Wide CJK, or Pure ASCII terminals.
type GlyphSet struct {
	Mode        GlyphMode
	H           string // horizontal bar (2 cols)
	V           string // left/center vertical bar (2 cols; line on col in Narrow)
	VR          string // right closing vertical bar (2 cols; line on col+1 in Narrow)
	TL          string // top-left corner (2 cols)
	TR          string // top-right closing corner (2 cols)
	BL          string // bottom-left corner (2 cols)
	BR          string // bottom-right closing corner (2 cols)
	LT          string // left tee ├ (2 cols)
	RT          string // right closing tee ┤ (2 cols)
	Cross       string // crossing ┼ (2 cols)
	BT          string // bottom tee ┴ (2 cols)
	TableTL     string // top-left rounded river box corner ╭ (2 cols)
	TableTR     string // top-right rounded river box corner ╮ (2 cols)
	TableBL     string // bottom-left rounded river box corner ╰ (2 cols)
	TableBR     string // bottom-right rounded river box corner ╯ (2 cols)
	DoubleH     string // double horizontal line ═ (2 cols)
	DoubleLT    string // double left tee ╞ (2 cols)
	DoubleTT    string // double top tee ╤ (2 cols)
	DoubleRT    string // double right closing tee ╡ (2 cols)
	BackVert    string // one row of vertical card back (2 cols; stacked 2 rows = 2x2)
	BackHoriz   string // horizontal card back (4 cols x 1 row)
	Bullet      string // server notice bullet ◇ (2 cols)
	Star        string // banner star ★ (2 cols)
	RiichiSelf  string // self Riichi stick segment ▂ (2 cols)
	RiichiRight string // right seat Riichi stick segment ▊ (2 cols)
	RiichiTop   string // top seat Riichi stick segment ▄ (2 cols)
	RiichiLeft  string // left seat Riichi stick segment ▎ (2 cols)
}

// GlyphSetFor returns the exact GlyphSet for mode (defaults to Narrow UTF-8).
func GlyphSetFor(mode GlyphMode) GlyphSet {
	switch mode {
	case GlyphModeWide:
		return GlyphSet{
			Mode:        GlyphModeWide,
			H:           "─",
			V:           "│",
			VR:          "│",
			TL:          "┌",
			TR:          "┐",
			BL:          "└",
			BR:          "┘",
			LT:          "├",
			RT:          "┤",
			Cross:       "┼",
			BT:          "┴",
			TableTL:     "╭",
			TableTR:     "╮",
			TableBL:     "╰",
			TableBR:     "╯",
			DoubleH:     "═",
			DoubleLT:    "╞",
			DoubleTT:    "╤",
			DoubleRT:    "╡",
			BackVert:    "▉",
			BackHoriz:   "▇▇",
			Bullet:      "◇",
			Star:        "★",
			RiichiSelf:  "▂",
			RiichiRight: "▊",
			RiichiTop:   "▄",
			RiichiLeft:  "▎",
		}
	case GlyphModeASCII:
		return GlyphSet{
			Mode:        GlyphModeASCII,
			H:           "--",
			V:           "||",
			VR:          "||",
			TL:          "++",
			TR:          "++",
			BL:          "++",
			BR:          "++",
			LT:          "++",
			RT:          "++",
			Cross:       "++",
			BT:          "++",
			TableTL:     "++",
			TableTR:     "++",
			TableBL:     "++",
			TableBR:     "++",
			DoubleH:     "==",
			DoubleLT:    "++",
			DoubleTT:    "++",
			DoubleRT:    "++",
			BackVert:    "##",
			BackHoriz:   "####",
			Bullet:      "<>",
			Star:        "**",
			RiichiSelf:  "==",
			RiichiRight: "||",
			RiichiTop:   "==",
			RiichiLeft:  "||",
		}
	case GlyphModeNarrow, GlyphModeUnknown:
		return narrowGlyphSet()
	default:
		return narrowGlyphSet()
	}
}

func narrowGlyphSet() GlyphSet {
	return GlyphSet{
		Mode:        GlyphModeNarrow,
		H:           "──",
		V:           "│ ",
		VR:          " │",
		TL:          "┌─",
		TR:          "─┐",
		BL:          "└─",
		BR:          "─┘",
		LT:          "├─",
		RT:          "─┤",
		Cross:       "┼─",
		BT:          "┴─",
		TableTL:     "╭─",
		TableTR:     "─╮",
		TableBL:     "╰─",
		TableBR:     "─╯",
		DoubleH:     "══",
		DoubleLT:    "╞═",
		DoubleTT:    "╤═",
		DoubleRT:    "═╡",
		BackVert:    "██",
		BackHoriz:   "████",
		Bullet:      "◇ ",
		Star:        "★ ",
		RiichiSelf:  "▂▂",
		RiichiRight: "▊ ",
		RiichiTop:   "▄▄",
		RiichiLeft:  " ▎",
	}
}

// isAmbiguousBoxRune reports whether r is one of QKMJ's East Asian Ambiguous box/block/symbol runes.
func isAmbiguousBoxRune(r rune) bool {
	switch r {
	case '─', '│', '┌', '┐', '└', '┘', '╭', '╮', '╰', '╯', '├', '┤', '┼', '┴', '═', '╞', '╤', '╡', '□', '▉', '▇', '█', '◇', '★', '▂', '▊', '▄', '▎':
		return true
	default:
		return false
	}
}

// RuneDisplayWidth returns the display cell width (1 or 2) of r under mode.
func RuneDisplayWidth(r rune, mode GlyphMode) int {
	if r == 0 {
		return 0
	}
	if mode == GlyphModeWide && isAmbiguousBoxRune(r) {
		return 2
	}
	w := lipgloss.Width(string(r))
	if w <= 0 {
		return 1
	}
	return w
}

// StringDisplayWidth computes total cell display width of s under mode.
func StringDisplayWidth(s string, mode GlyphMode) int {
	if mode != GlyphModeWide {
		return lipgloss.Width(s)
	}
	total := 0
	for _, r := range s {
		total += RuneDisplayWidth(r, mode)
	}
	return total
}

// ResolveColorLevel parses DisplayPrefs.ColorLevel while honoring NO_COLOR override.
func ResolveColorLevel(raw string, noColor bool) ColorLevel {
	if noColor {
		return ColorLevelNone
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "none", "off", "mono":
		return ColorLevelNone
	case "16", "ansi", "ansi16":
		return ColorLevel16
	case "256", "ansi256":
		return ColorLevel256
	case "truecolor", "24bit", "":
		return ColorLevelTrueColor
	default:
		return ColorLevelTrueColor
	}
}

// ResolveGlyphMode resolves GlyphMode from persisted DisplayPrefs (defaults to Narrow UTF-8).
func ResolveGlyphMode(prefs lobby.DisplayPrefs) GlyphMode {
	if prefs.ASCIIBorders {
		return GlyphModeASCII
	}
	switch strings.ToLower(strings.TrimSpace(prefs.AmbiguousWidth)) {
	case "wide", "2":
		return GlyphModeWide
	case "ascii":
		return GlyphModeASCII
	default:
		return GlyphModeNarrow
	}
}

// Palette defines semantic colors for tiles, backs, and overlays respecting ColorLevel.
type Palette struct {
	Level       ColorLevel
	Wan         string
	Suo         string
	Tong        string
	Wind        string
	Dragon      string
	Back        string
	Win         string
	Fan         string
	Total       string
	ErrorFG     string
	HintFG      string
	RiichiRed   string
	RiichiBlack string
	CycleSeatFG string
	CycleTimeFG string
}

// NewPalette builds a Palette for level with optional TileColorPrefs overrides.
func NewPalette(level ColorLevel, overrides lobby.TileColorPrefs) Palette {
	if level == ColorLevelNone {
		return Palette{Level: ColorLevelNone}
	}
	p := Palette{
		Level:       level,
		Wan:         "9",  // bright red
		Suo:         "10", // bright green
		Tong:        "14", // bright cyan
		Wind:        "11", // bright yellow
		Dragon:      "13", // bright magenta
		Back:        "2",  // classic green card back
		Win:         "10", // green self-draw / win label
		Fan:         "11", // yellow fan list
		Total:       "9",  // red total tai / dealer bonus
		ErrorFG:     "9",  // red error notice
		HintFG:      "14", // cyan system highlight
		RiichiRed:   "1",  // classic QKMJ red Riichi stick
		RiichiBlack: "0",  // black foreground for inverted Riichi stick
		CycleSeatFG: "13", // magenta seat name in 4-round stats
		CycleTimeFG: "15", // bright white elapsed time in 4-round stats
	}
	if level == ColorLevelTrueColor {
		p.Wan = cmp.Or(strings.TrimSpace(overrides.Wan), "#ff5f5f")
		p.Suo = cmp.Or(strings.TrimSpace(overrides.Suo), "#5fd75f")
		p.Tong = cmp.Or(strings.TrimSpace(overrides.Tong), "#5fd7ff")
		p.Wind = cmp.Or(strings.TrimSpace(overrides.Wind), "#ffd75f")
		p.Dragon = cmp.Or(strings.TrimSpace(overrides.Dragon), "#ff77ff")
		p.Back = cmp.Or(strings.TrimSpace(overrides.Back), "#2ea043")
		p.Win = "#5fd75f"
		p.Fan = "#ffd75f"
		p.Total = "#ff5f5f"
		p.ErrorFG = "#ff6b6b"
		p.HintFG = "#5fd7ff"
		p.RiichiRed = "#e03e3e"
		p.RiichiBlack = "#000000"
		p.CycleSeatFG = "#ff77ff"
		p.CycleTimeFG = "#ffffff"
		return p
	}
	p.Wan = cmp.Or(strings.TrimSpace(overrides.Wan), p.Wan)
	p.Suo = cmp.Or(strings.TrimSpace(overrides.Suo), p.Suo)
	p.Tong = cmp.Or(strings.TrimSpace(overrides.Tong), p.Tong)
	p.Wind = cmp.Or(strings.TrimSpace(overrides.Wind), p.Wind)
	p.Dragon = cmp.Or(strings.TrimSpace(overrides.Dragon), p.Dragon)
	p.Back = cmp.Or(strings.TrimSpace(overrides.Back), p.Back)
	return p
}

// TileStyle returns the CellStyle for a face-up tile according to its suit.
func (p Palette) TileStyle(t rules.Tile) CellStyle {
	if p.Level == ColorLevelNone {
		return CellStyle{}
	}
	switch t.Suit() {
	case rules.SuitWan:
		return CellStyle{FG: p.Wan, Bold: true}
	case rules.SuitSuo:
		return CellStyle{FG: p.Suo, Bold: true}
	case rules.SuitTong:
		return CellStyle{FG: p.Tong, Bold: true}
	case rules.SuitWind:
		return CellStyle{FG: p.Wind, Bold: true}
	case rules.SuitDragon:
		return CellStyle{FG: p.Dragon, Bold: true}
	case rules.SuitFlower:
		return CellStyle{FG: p.Wind, Bold: true}
	case rules.SuitUnknown:
		return CellStyle{}
	default:
		return CellStyle{}
	}
}

// BackStyle returns the CellStyle for concealed tile backs.
func (p Palette) BackStyle() CellStyle {
	if p.Level == ColorLevelNone {
		return CellStyle{}
	}
	return CellStyle{FG: p.Back}
}

// RiichiInvStyle returns the QKMJ 0.95 black-on-red CellStyle for Self (▂) and Left (▎) Riichi sticks.
// Under ColorLevelNone it degrades to Reverse+Bold without ANSI color escapes.
func (p Palette) RiichiInvStyle() CellStyle {
	if p.Level == ColorLevelNone {
		return CellStyle{Reverse: true, Bold: true}
	}
	return CellStyle{FG: p.RiichiBlack, BG: p.RiichiRed}
}

// RiichiBarStyle returns the QKMJ 0.95 red-on-default CellStyle for Top (▄) and Right (▊) Riichi sticks.
// Under ColorLevelNone it degrades to Bold without ANSI color escapes.
func (p Palette) RiichiBarStyle() CellStyle {
	if p.Level == ColorLevelNone {
		return CellStyle{Bold: true}
	}
	return CellStyle{FG: p.RiichiRed}
}

func (p Palette) cycleBoldStyle(fg string) CellStyle {
	if p.Level == ColorLevelNone {
		return CellStyle{Bold: true}
	}
	return CellStyle{FG: fg, Bold: true}
}

// CycleTitleStyle returns bold yellow for the 4-round stats title (Bold without color in ColorLevelNone).
func (p Palette) CycleTitleStyle() CellStyle { return p.cycleBoldStyle(p.Fan) }

// CycleTimeStyle returns bold white for the 4-round stats elapsed time (Bold without color in ColorLevelNone).
func (p Palette) CycleTimeStyle() CellStyle { return p.cycleBoldStyle(p.CycleTimeFG) }

// CycleHeaderStyle returns bold cyan for the 4-round stats column headers (Bold without color in ColorLevelNone).
func (p Palette) CycleHeaderStyle() CellStyle { return p.cycleBoldStyle(p.HintFG) }

// CycleSeatStyle returns bold magenta for the 4-round stats seat names (Bold without color in ColorLevelNone).
func (p Palette) CycleSeatStyle() CellStyle { return p.cycleBoldStyle(p.CycleSeatFG) }

// CycleNameStyle returns bold green for the 4-round stats player names (Bold without color in ColorLevelNone).
func (p Palette) CycleNameStyle() CellStyle { return p.cycleBoldStyle(p.Win) }

// CycleNumStyle returns bold red for the 4-round stats net delta and counts (Bold without color in ColorLevelNone).
func (p Palette) CycleNumStyle() CellStyle { return p.cycleBoldStyle(p.Total) }
