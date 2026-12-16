package web

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
)

const (
	vt100ClearAndHome = "\x1b[2J\x1b[H"
	vt100ResetClearEL = "\x1b[0m\x1b[K"
	vt100ShowCursor   = "\x1b[?25h"
	vt100HideCursor   = "\x1b[?25l"
)

var (
	_ tea.Model     = (*telnetVT100Model)(nil)
	_ sessionCloser = (*telnetVT100Model)(nil)
)

// telnetVT100Model wraps a bubbletea/v2 Model for use with tea.WithoutRenderer() on
// WSS Telnet / BBS terminals (Waterball, PttChrome, PCMan) that render East Asian Ambiguous
// box-drawing runes at 2 columns wide and only support core VT100 CSI sequences.
// Every changed row is redrawn from column 1 so client-side rendering never suffers from
// intra-line ambiguous-width cursor drift.
type telnetVT100Model struct {
	inner         tea.Model
	out           io.Writer
	logger        *slog.Logger
	prevLines     []string
	forceFull     bool
	cursorKnown   bool
	cursorVisible bool
	cursorX       int
	cursorY       int
	buf           []byte
}

func newTelnetVT100Model(inner tea.Model, out io.Writer, logger *slog.Logger) *telnetVT100Model {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &telnetVT100Model{
		inner:     inner,
		out:       out,
		logger:    logger,
		forceFull: true,
	}
}

func (m *telnetVT100Model) Init() tea.Cmd {
	return m.inner.Init()
}

func (m *telnetVT100Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		m.forceFull = true
	}
	next, cmd := m.inner.Update(msg)
	m.inner = next
	return m, cmd
}

func (m *telnetVT100Model) View() tea.View {
	view := m.inner.View()
	lines := strings.Split(strings.ReplaceAll(view.Content, "\r\n", "\n"), "\n")

	fullRedraw := m.forceFull || len(lines) != len(m.prevLines)
	m.buf = m.buf[:0]

	if fullRedraw {
		m.buf = append(m.buf, vt100ClearAndHome...)
	}

	wroteRows := false
	for i, line := range lines {
		if !fullRedraw && m.prevLines[i] == line {
			continue
		}
		m.buf = fmt.Appendf(m.buf, "\x1b[%d;1H", i+1)
		m.buf = append(m.buf, line...)
		m.buf = append(m.buf, vt100ResetClearEL...)
		wroteRows = true
	}

	m.appendCursor(view.Cursor, fullRedraw || wroteRows)
	m.prevLines = lines
	m.forceFull = false

	if len(m.buf) > 0 && m.out != nil {
		if _, err := m.out.Write(m.buf); err != nil {
			m.logger.Debug("telnet VT100 frame write failed", "err", err)
		}
	}
	return tea.View{}
}

func (m *telnetVT100Model) appendCursor(cursor *tea.Cursor, rowsChanged bool) {
	if cursor == nil {
		if !m.cursorKnown || m.cursorVisible {
			m.buf = append(m.buf, vt100HideCursor...)
		}
		m.cursorKnown = true
		m.cursorVisible = false
		return
	}

	x := max(0, cursor.X)
	y := max(0, cursor.Y)
	wasHidden := !m.cursorKnown || !m.cursorVisible
	if wasHidden {
		m.buf = append(m.buf, vt100ShowCursor...)
	}
	if rowsChanged || wasHidden || m.cursorX != x || m.cursorY != y {
		m.buf = fmt.Appendf(m.buf, "\x1b[%d;%dH", y+1, x+1)
	}
	m.cursorKnown = true
	m.cursorVisible = true
	m.cursorX = x
	m.cursorY = y
}

func (m *telnetVT100Model) Close(ctx context.Context, reason lobby.DisconnectReason) error {
	if c, ok := m.inner.(sessionCloser); ok {
		return c.Close(ctx, reason)
	}
	return nil
}
