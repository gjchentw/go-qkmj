package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/gjchentw/go-kittyd/pkg/kittyd"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

const (
	defaultOutputQueueSize     = 128
	defaultBackpressureTimeout = 5 * time.Second
	defaultCleanupTimeout      = 5 * time.Second
	minTerminalDim             = 1
	maxTerminalDim             = 500
)

// ErrSlowConsumer indicates a WebSocket client stopped draining terminal output within the
// configured backpressure budget and had its session terminated.
var ErrSlowConsumer = errors.New("web terminal consumer backpressure timeout")

type sessionCloser interface {
	Close(ctx context.Context, reason lobby.DisconnectReason) error
}

var (
	_ kittyd.Terminal = (*TeaTerminal)(nil)
	_ sessionCloser   = (*tui.Model)(nil)
)

type bridgeModelFactory func() (tea.Model, error)

type bridgeConfig struct {
	version             string
	motdProvider        func() []string
	logger              *slog.Logger
	outputQueueSize     int
	backpressureTimeout time.Duration
	telnetMode          bool
	modelFactory        bridgeModelFactory
}

// BridgeOption configures a bounded in-process TeaTerminal bridge.
type BridgeOption func(*bridgeConfig) error

// WithBridgeVersion sets the server version shown on the TUI welcome banner.
func WithBridgeVersion(v string) BridgeOption {
	return func(c *bridgeConfig) error {
		c.version = strings.TrimSpace(v)
		return nil
	}
}

// WithBridgeMOTDProvider injects an optional callback supplying MOTD lines for the session.
func WithBridgeMOTDProvider(fn func() []string) BridgeOption {
	return func(c *bridgeConfig) error {
		c.motdProvider = fn
		return nil
	}
}

// WithBridgeLogger sets the structured logger for terminal bridge diagnostics.
func WithBridgeLogger(logger *slog.Logger) BridgeOption {
	return func(c *bridgeConfig) error {
		if logger == nil {
			return fmt.Errorf("bridge logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// WithOutputQueueSize sets the bounded output chunk channel capacity.
func WithOutputQueueSize(n int) BridgeOption {
	return func(c *bridgeConfig) error {
		if n <= 0 {
			return fmt.Errorf("output queue size %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.outputQueueSize = n
		return nil
	}
}

// WithBackpressureTimeout sets how long a full output queue waits before evicting a slow client.
func WithBackpressureTimeout(d time.Duration) BridgeOption {
	return func(c *bridgeConfig) error {
		if d <= 0 {
			return fmt.Errorf("backpressure timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.backpressureTimeout = d
		return nil
	}
}

// WithTelnetMode enables BBS/Telnet-over-WSS compatibility: server-initiated IAC negotiation,
// output 0xFF escaping, input NVT CR-NUL normalization, locked GlyphModeWide + ColorLevel16,
// and pure VT100 row-diff rendering via tea.WithoutRenderer().
func WithTelnetMode(enabled bool) BridgeOption {
	return func(c *bridgeConfig) error {
		c.telnetMode = enabled
		return nil
	}
}

func withBridgeModelFactory(fn bridgeModelFactory) BridgeOption {
	return func(c *bridgeConfig) error {
		c.modelFactory = fn
		return nil
	}
}

type boundedWriter struct {
	outCh      chan<- []byte
	stopCh     <-chan struct{}
	timeout    time.Duration
	onOverflow func()
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	select {
	case <-w.stopCh:
		return 0, io.ErrClosedPipe
	default:
	}

	chunk := bytes.Clone(p)
	select {
	case w.outCh <- chunk:
		return len(p), nil
	case <-w.stopCh:
		return 0, io.ErrClosedPipe
	default:
	}

	timer := time.NewTimer(w.timeout)
	defer timer.Stop()
	select {
	case w.outCh <- chunk:
		return len(p), nil
	case <-w.stopCh:
		return 0, io.ErrClosedPipe
	case <-timer.C:
		w.onOverflow()
		return 0, ErrSlowConsumer
	}
}

// onlcrWriter normalizes bare LF ('\n') bytes into CRLF ("\r\n") without doubling existing CRLF,
// matching POSIX PTY ONLCR semantics (and charm.land/ssh.NewPtyWriter) required by bubbletea/v2
// when tea.WithInput is an in-process pipe rather than an OS TTY.
type onlcrWriter struct {
	mu     sync.Mutex
	w      io.Writer
	prevCR bool
}

func newONLCRWriter(w io.Writer) *onlcrWriter {
	return &onlcrWriter{w: w}
}

func (w *onlcrWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if !bytes.Contains(p, []byte{'\n'}) {
		w.prevCR = p[len(p)-1] == '\r'
		return w.w.Write(p)
	}

	buf := make([]byte, 0, len(p)+bytes.Count(p, []byte{'\n'}))
	prevCR := w.prevCR
	for _, b := range p {
		if b == '\n' && !prevCR {
			buf = append(buf, '\r')
		}
		buf = append(buf, b)
		prevCR = b == '\r'
	}
	w.prevCR = prevCR

	if _, err := w.w.Write(buf); err != nil {
		return 0, err
	}
	return len(p), nil
}

// TeaTerminal implements kittyd.Terminal by driving an in-process bubbletea/v2 Program over
// bounded channels and an io.Pipe without spawning any OS subprocess.
type TeaTerminal struct {
	logger       *slog.Logger
	prog         *tea.Program
	closer       sessionCloser
	evictedSlow  atomic.Bool
	inR          *io.PipeReader
	inW          *io.PipeWriter
	iacMu        sync.Mutex
	iacFilter    *telnetIACFilter
	outCh        chan []byte
	readMu       sync.Mutex
	pending      []byte
	sizeMu       sync.Mutex
	rows         int
	cols         int
	resizeNotify chan struct{}
	cancel       context.CancelFunc
	stopCh       chan struct{}
	doneCh       chan struct{}
	closeOnce    sync.Once
}

// NewTeaTerminal constructs and starts an in-process bubbletea/v2 session implementing kittyd.Terminal.
func NewTeaTerminal(parentCtx context.Context, client tui.LobbyClient, opts ...BridgeOption) (*TeaTerminal, error) {
	if client == nil {
		return nil, fmt.Errorf("lobby client must not be nil: %w", ErrInvalidConfig)
	}
	cfg := bridgeConfig{
		version:             "dev",
		logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		outputQueueSize:     defaultOutputQueueSize,
		backpressureTimeout: defaultBackpressureTimeout,
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil bridge option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}

	var (
		model tea.Model
		err   error
	)
	if cfg.modelFactory != nil {
		model, err = cfg.modelFactory()
	} else {
		tuiOpts := []tui.Option{
			tui.WithVersion(cfg.version),
			tui.WithMOTDProvider(cfg.motdProvider),
			tui.WithInitialSize(tui.ScreenCols, tui.ScreenRows),
			tui.WithLogger(cfg.logger),
		}
		if cfg.telnetMode {
			tuiOpts = append(tuiOpts,
				tui.WithGlyphMode(tui.GlyphModeWide),
				tui.WithColorLevel(tui.ColorLevel16),
			)
		}
		model, err = tui.NewModel(client, tuiOpts...)
	}
	if err != nil {
		return nil, fmt.Errorf("create tui model for web session: %w", err)
	}

	sessCtx, cancel := context.WithCancel(parentCtx)
	inR, inW := io.Pipe()
	outCh := make(chan []byte, cfg.outputQueueSize)

	var closer sessionCloser
	if c, ok := model.(sessionCloser); ok {
		closer = c
	}
	t := &TeaTerminal{
		logger:       cfg.logger,
		closer:       closer,
		inR:          inR,
		inW:          inW,
		outCh:        outCh,
		rows:         tui.ScreenRows,
		cols:         tui.ScreenCols,
		resizeNotify: make(chan struct{}, 1),
		cancel:       cancel,
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
	t.iacFilter = newTelnetIACFilter(
		withIACLogger(cfg.logger),
		withIACResize(t.Resize),
		withIACReply(t.enqueueIACReply),
		withIACNormalizeCRNUL(cfg.telnetMode),
	)

	outW := &boundedWriter{
		outCh:   outCh,
		stopCh:  t.stopCh,
		timeout: cfg.backpressureTimeout,
		onOverflow: func() {
			t.evictedSlow.Store(true)
			t.logger.Warn("evicting slow web terminal consumer due to output backpressure",
				"timeout", cfg.backpressureTimeout,
			)
			t.triggerClose()
		},
	}

	progOpts := []tea.ProgramOption{
		tea.WithInput(inR),
		tea.WithContext(sessCtx),
		tea.WithWindowSize(tui.ScreenCols, tui.ScreenRows),
		tea.WithoutSignalHandler(),
	}
	if cfg.telnetMode {
		vtModel := newTelnetVT100Model(model, newTelnetEscapeWriter(outW), cfg.logger)
		model = vtModel
		t.closer = vtModel
		progOpts = append(progOpts, tea.WithoutRenderer())
		t.enqueueIACReply(telnetInitNegotiation)
	} else {
		progOpts = append(progOpts,
			tea.WithOutput(newONLCRWriter(outW)),
			tea.WithColorProfile(colorprofile.TrueColor),
		)
	}

	t.prog = tea.NewProgram(model, progOpts...)

	go t.run(sessCtx)
	return t, nil
}

func (t *TeaTerminal) run(sessCtx context.Context) {
	resizeDone := make(chan struct{})
	go func() {
		defer close(resizeDone)
		t.resizeLoop()
	}()

	defer func() {
		if rec := recover(); rec != nil {
			t.logger.Error("recovered panic in web terminal session",
				"panic", rec,
				"stack", string(debug.Stack()),
			)
		}
		t.triggerClose()
		<-resizeDone
		t.closeSessionModel(sessCtx)
		close(t.doneCh)
	}()

	// Watch parent context cancellation so external Shutdown always closes stopCh and pipes.
	stopWatch := context.AfterFunc(sessCtx, t.triggerClose)
	defer stopWatch()

	if _, err := t.prog.Run(); err != nil &&
		!errors.Is(err, tea.ErrProgramKilled) &&
		!errors.Is(err, context.Canceled) {
		t.logger.Debug("web terminal bubbletea program exited with error", "err", err)
	}
}

func (t *TeaTerminal) closeSessionModel(sessCtx context.Context) {
	if t.closer == nil {
		return
	}
	reason := lobby.DisconnectClientClosed
	if t.evictedSlow.Load() {
		reason = lobby.DisconnectSlowConsumer
	}
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(sessCtx), defaultCleanupTimeout)
	defer cancel()
	if err := t.closer.Close(cleanCtx, reason); err != nil {
		t.logger.Warn("web session disconnect cleanup failed",
			"reason", reason,
			"err", err,
		)
	}
}

func (t *TeaTerminal) resizeLoop() {
	for {
		select {
		case <-t.stopCh:
			return
		case <-t.resizeNotify:
			t.sizeMu.Lock()
			rows, cols := t.rows, t.cols
			t.sizeMu.Unlock()

			select {
			case <-t.stopCh:
				return
			default:
				t.prog.Send(tea.WindowSizeMsg{Width: cols, Height: rows})
			}
		}
	}
}

// Read streams terminal ANSI output bytes to go-kittyd's WebSocket writer loop.
func (t *TeaTerminal) Read(p []byte) (int, error) {
	t.readMu.Lock()
	defer t.readMu.Unlock()

	select {
	case <-t.stopCh:
		return 0, io.EOF
	default:
	}

	if len(t.pending) > 0 {
		n := copy(p, t.pending)
		t.pending = t.pending[n:]
		return n, nil
	}

	select {
	case <-t.stopCh:
		return 0, io.EOF
	case <-t.doneCh:
		return 0, io.EOF
	case chunk := <-t.outCh:
		n := copy(p, chunk)
		if n < len(chunk) {
			t.pending = chunk[n:]
		}
		return n, nil
	}
}

// Write filters Telnet IAC commands and forwards clean input bytes into the in-process bubbletea/v2 input pipe.
func (t *TeaTerminal) Write(p []byte) (int, error) {
	select {
	case <-t.stopCh:
		return 0, io.ErrClosedPipe
	default:
	}

	t.iacMu.Lock()
	clean := t.iacFilter.Process(p)
	t.iacMu.Unlock()
	if len(clean) == 0 {
		return len(p), nil
	}
	if _, err := t.inW.Write(clean); err != nil {
		return 0, fmt.Errorf("write terminal input: %w", err)
	}
	return len(p), nil
}

func (t *TeaTerminal) enqueueIACReply(reply []byte) {
	if len(reply) == 0 {
		return
	}
	select {
	case <-t.stopCh:
		return
	default:
	}
	select {
	case t.outCh <- bytes.Clone(reply):
	case <-t.stopCh:
	default:
		t.logger.Debug("dropping telnet IAC reply due to full output queue", "bytes", len(reply))
	}
}

// Resize validates terminal dimensions and coalesces the latest WindowSizeMsg into bubbletea/v2.
func (t *TeaTerminal) Resize(rows, cols int) error {
	if rows < minTerminalDim || rows > maxTerminalDim || cols < minTerminalDim || cols > maxTerminalDim {
		return fmt.Errorf("terminal size %dx%d out of range [%d..%d]: %w",
			cols, rows, minTerminalDim, maxTerminalDim, ErrInvalidConfig)
	}
	select {
	case <-t.stopCh:
		return nil
	default:
	}

	t.sizeMu.Lock()
	t.rows = rows
	t.cols = cols
	t.sizeMu.Unlock()

	select {
	case t.resizeNotify <- struct{}{}:
	default:
	}
	return nil
}

// Close initiates coordinated bidirectional teardown of the session.
func (t *TeaTerminal) Close() error {
	t.triggerClose()
	return nil
}

// Done returns a channel that is closed once all internal session goroutines have exited.
func (t *TeaTerminal) Done() <-chan struct{} {
	return t.doneCh
}

func (t *TeaTerminal) triggerClose() {
	t.closeOnce.Do(func() {
		close(t.stopCh)
		t.cancel()
		_ = t.inW.Close()
		_ = t.inR.Close()
	})
}
