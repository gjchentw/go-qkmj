package web

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
)

var (
	vt100ForbiddenCSIRe = regexp.MustCompile(`\x1b\[(?:\d+[GdX]|\?(?:2026|2027|1049)[hl])`)
	trueColorSGRRe      = regexp.MustCompile(`\x1b\[[0-9;]*(?:38|48);2;`)
)

type stubVT100InnerModel struct {
	lines     []string
	cursor    *tea.Cursor
	closed    bool
	closeErr  error
	gotReason lobby.DisconnectReason
	lastMsg   tea.Msg
}

func (m *stubVT100InnerModel) Init() tea.Cmd { return nil }

func (m *stubVT100InnerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.lastMsg = msg
	return m, nil
}

func (m *stubVT100InnerModel) View() tea.View {
	v := tea.NewView(strings.Join(m.lines, "\n"))
	v.Cursor = m.cursor
	return v
}

func (m *stubVT100InnerModel) Close(_ context.Context, reason lobby.DisconnectReason) error {
	m.closed = true
	m.gotReason = reason
	return m.closeErr
}

func assertNoAdvancedCSI(t *testing.T, out string) {
	t.Helper()
	if m := vt100ForbiddenCSIRe.FindString(out); m != "" {
		t.Fatalf("unexpected advanced CSI sequence %q in VT100 output: %q", m, out)
	}
}

func TestTelnetVT100Model_FullAndDiffRender(t *testing.T) {
	t.Parallel()

	inner := &stubVT100InnerModel{
		lines: []string{
			"┌────────┐",
			"│ 帳號： │",
			"└────────┘",
		},
		cursor: tea.NewCursor(8, 1),
	}
	var out bytes.Buffer
	m := newTelnetVT100Model(inner, &out, nil)

	// 1. First frame: clear screen + home + all 3 rows + show cursor + CUP(2, 9).
	_ = m.View()
	frame1 := out.String()
	assertNoAdvancedCSI(t, frame1)
	if !strings.HasPrefix(frame1, "\x1b[2J\x1b[H") {
		t.Fatalf("first frame must start with clear+home, got %q", frame1)
	}
	for i, line := range inner.lines {
		wantRow := "\x1b[" + string(rune('1'+i)) + ";1H" + line + "\x1b[0m\x1b[K"
		if !strings.Contains(frame1, wantRow) {
			t.Fatalf("first frame missing row %d (%q): %q", i+1, wantRow, frame1)
		}
	}
	if !strings.Contains(frame1, "\x1b[?25h") {
		t.Fatalf("first frame missing show-cursor sequence: %q", frame1)
	}
	if !strings.HasSuffix(frame1, "\x1b[2;9H") {
		t.Fatalf("first frame must end with cursor CUP(2,9), got %q", frame1)
	}

	// 2. Identical frame emits nothing.
	out.Reset()
	_ = m.View()
	if out.Len() != 0 {
		t.Fatalf("identical frame should emit 0 bytes, got %q", out.String())
	}

	// 3. Single-row update + cursor move: emits only changed row 2 and new cursor, no clear screen.
	out.Reset()
	inner.lines[1] = "│ 帳號：a│"
	inner.cursor = tea.NewCursor(9, 1)
	_ = m.View()
	frame2 := out.String()
	assertNoAdvancedCSI(t, frame2)
	if strings.Contains(frame2, "\x1b[2J") {
		t.Fatalf("incremental diff frame must not clear screen: %q", frame2)
	}
	if strings.Contains(frame2, "\x1b[1;1H") || strings.Contains(frame2, "\x1b[3;1H") {
		t.Fatalf("incremental diff frame must not redraw unchanged rows: %q", frame2)
	}
	wantChangedRow := "\x1b[2;1H│ 帳號：a│\x1b[0m\x1b[K"
	if !strings.Contains(frame2, wantChangedRow) {
		t.Fatalf("diff frame missing changed row %q: %q", wantChangedRow, frame2)
	}
	if !strings.HasSuffix(frame2, "\x1b[2;10H") {
		t.Fatalf("diff frame must end with cursor CUP(2,10), got %q", frame2)
	}

	// 4. Cursor hidden transition emits \x1b[?25l without redrawing unchanged rows.
	out.Reset()
	inner.cursor = nil
	_ = m.View()
	frame3 := out.String()
	assertNoAdvancedCSI(t, frame3)
	if frame3 != "\x1b[?25l" {
		t.Fatalf("hide-cursor frame = %q, want %q", frame3, "\x1b[?25l")
	}

	// 5. WindowSizeMsg forces full redraw on next View().
	out.Reset()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	var ok bool
	m, ok = updated.(*telnetVT100Model)
	if !ok {
		t.Fatalf("Update returned %T, want *telnetVT100Model", updated)
	}
	_ = m.View()
	frame4 := out.String()
	assertNoAdvancedCSI(t, frame4)
	if !strings.HasPrefix(frame4, "\x1b[2J\x1b[H") {
		t.Fatalf("resize frame must force full clear+redraw, got %q", frame4)
	}

	// 6. Line count change forces full redraw.
	out.Reset()
	inner.lines = append(inner.lines, "extra row")
	_ = m.View()
	frame5 := out.String()
	assertNoAdvancedCSI(t, frame5)
	if !strings.HasPrefix(frame5, "\x1b[2J\x1b[H") {
		t.Fatalf("line-count change must force full clear+redraw, got %q", frame5)
	}
}

func TestTelnetVT100Model_CloseForwardingAndWriteError(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("close failed")
	inner := &stubVT100InnerModel{
		lines:    []string{"row1"},
		closeErr: wantErr,
	}
	m := newTelnetVT100Model(inner, failingWriter{err: errors.New("broken pipe")}, nil)

	// View must not panic when underlying writer returns an error.
	_ = m.View()

	if err := m.Close(t.Context(), lobby.DisconnectSlowConsumer); !errors.Is(err, wantErr) {
		t.Fatalf("Close err = %v, want %v", err, wantErr)
	}
	if !inner.closed || inner.gotReason != lobby.DisconnectSlowConsumer {
		t.Fatalf("inner closed=%v reason=%v, want true/DisconnectSlowConsumer", inner.closed, inner.gotReason)
	}
}
