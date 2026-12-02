package tui

import (
	"slices"
	"strings"
)

// DefaultMaxHistory is the default number of submitted input lines kept for history browsing (>= 50).
const DefaultMaxHistory = 100

// LineEditor is a rune/display-width-aware single-line editor supporting UTF-8 CJK editing,
// password masking, Ctrl-A/E/U/D/H shortcuts, and submitted command history.
type LineEditor struct {
	runes      []rune
	cursor     int
	history    []string
	maxHistory int
	histIdx    int
	savedDraft []rune
}

// NewLineEditor constructs a LineEditor retaining up to maxHistory submitted entries (minimum 50).
func NewLineEditor(maxHistory int) *LineEditor {
	if maxHistory < 50 {
		maxHistory = DefaultMaxHistory
	}
	return &LineEditor{
		maxHistory: maxHistory,
		histIdx:    -1,
	}
}

// Value returns the current line contents as a UTF-8 string.
func (e *LineEditor) Value() string {
	return string(e.runes)
}

// Masked returns one '*' per rune for secure password display.
func (e *LineEditor) Masked() string {
	return strings.Repeat("*", len(e.runes))
}

// Len returns the number of runes in the current buffer.
func (e *LineEditor) Len() int { return len(e.runes) }

// HistoryLen returns the number of retained history entries.
func (e *LineEditor) HistoryLen() int { return len(e.history) }

// SetValue replaces the buffer with s and places the cursor at the end.
func (e *LineEditor) SetValue(s string) {
	e.runes = []rune(s)
	e.cursor = len(e.runes)
	e.histIdx = -1
}

// Clear empties the current buffer without erasing history.
func (e *LineEditor) Clear() {
	e.runes = nil
	e.cursor = 0
	e.histIdx = -1
}

// Insert inserts printable runes from s at the cursor without exceeding maxCols display width.
func (e *LineEditor) Insert(s string, maxCols int, mode GlyphMode) {
	curWidth := StringDisplayWidth(string(e.runes), mode)
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		rw := RuneDisplayWidth(r, mode)
		if maxCols > 0 && curWidth+rw > maxCols {
			break
		}
		e.runes = slices.Insert(e.runes, e.cursor, r)
		e.cursor++
		curWidth += rw
	}
	e.histIdx = -1
}

// InsertRunesMax inserts up to maxRunes total runes (used for bounded prompt answers like password/y-n).
func (e *LineEditor) InsertRunesMax(s string, maxRunes int) {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if maxRunes > 0 && len(e.runes) >= maxRunes {
			break
		}
		e.runes = slices.Insert(e.runes, e.cursor, r)
		e.cursor++
	}
	e.histIdx = -1
}

// Backspace deletes the rune immediately before the cursor.
func (e *LineEditor) Backspace() {
	if e.cursor <= 0 || len(e.runes) == 0 {
		return
	}
	e.runes = slices.Delete(e.runes, e.cursor-1, e.cursor)
	e.cursor--
	e.histIdx = -1
}

// Delete deletes the rune at the cursor (Ctrl-D).
func (e *LineEditor) Delete() {
	if e.cursor < 0 || e.cursor >= len(e.runes) {
		return
	}
	e.runes = slices.Delete(e.runes, e.cursor, e.cursor+1)
	e.histIdx = -1
}

// MoveLeft moves the cursor one rune left.
func (e *LineEditor) MoveLeft() {
	if e.cursor > 0 {
		e.cursor--
	}
}

// MoveRight moves the cursor one rune right.
func (e *LineEditor) MoveRight() {
	if e.cursor < len(e.runes) {
		e.cursor++
	}
}

// Home moves the cursor to column 0 (Ctrl-A).
func (e *LineEditor) Home() { e.cursor = 0 }

// End moves the cursor to the end of the line (Ctrl-E).
func (e *LineEditor) End() { e.cursor = len(e.runes) }

// Submit returns the current buffer, appends non-blank entries to history, and resets the buffer.
func (e *LineEditor) Submit() string {
	text := string(e.runes)
	trimmed := strings.TrimSpace(text)
	if trimmed != "" {
		e.history = append(e.history, trimmed)
		if len(e.history) > e.maxHistory {
			e.history = e.history[len(e.history)-e.maxHistory:]
		}
	}
	e.Clear()
	e.savedDraft = nil
	return text
}

// HistoryPrev browses backward in submitted history (Up / Ctrl-P).
func (e *LineEditor) HistoryPrev() {
	if len(e.history) == 0 {
		return
	}
	if e.histIdx == -1 {
		e.savedDraft = slices.Clone(e.runes)
		e.histIdx = len(e.history) - 1
	} else if e.histIdx > 0 {
		e.histIdx--
	}
	e.runes = []rune(e.history[e.histIdx])
	e.cursor = len(e.runes)
}

// HistoryNext browses forward in submitted history (Down / Ctrl-N), restoring the draft at the end.
func (e *LineEditor) HistoryNext() {
	if e.histIdx == -1 {
		return
	}
	if e.histIdx+1 < len(e.history) {
		e.histIdx++
		e.runes = []rune(e.history[e.histIdx])
		e.cursor = len(e.runes)
		return
	}
	e.histIdx = -1
	e.runes = slices.Clone(e.savedDraft)
	e.cursor = len(e.runes)
}

// CursorDisplayOffset returns the terminal column offset from the start of the input text.
func (e *LineEditor) CursorDisplayOffset(mode GlyphMode, masked bool) int {
	if masked {
		return e.cursor
	}
	if e.cursor <= 0 {
		return 0
	}
	return StringDisplayWidth(string(e.runes[:e.cursor]), mode)
}
