package ssh

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	charmssh "charm.land/ssh"
	"charm.land/wish/v2"
	"charm.land/wish/v2/activeterm"
	wishbubbletea "charm.land/wish/v2/bubbletea"
	gossh "golang.org/x/crypto/ssh"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

const (
	defaultSSHAddr           = ":2222"
	defaultMaxSessions       = 256
	defaultIdleTimeout       = 30 * time.Minute
	defaultKeepAliveInterval = 30 * time.Second
	defaultKeepAliveTimeout  = 15 * time.Second
	defaultCleanupTimeout    = 5 * time.Second
)

type sessionCloser interface {
	Close(ctx context.Context, reason lobby.DisconnectReason) error
}

var _ sessionCloser = (*tui.Model)(nil)

type modelFactoryFunc func(sess charmssh.Session, width, height int) (tea.Model, error)

type config struct {
	addr              string
	version           string
	motdProvider      func() []string
	hostKeyPEM        []byte
	maxSessions       int
	idleTimeout       time.Duration
	keepAliveInterval time.Duration
	keepAliveTimeout  time.Duration
	metrics           *metrics.Registry
	logger            *slog.Logger
	modelFactory      modelFactoryFunc
}

// Option configures an SSH Gateway with construction-time validation.
type Option func(*config) error

// WithAddr sets the TCP listen address (default ":2222").
func WithAddr(addr string) Option {
	return func(c *config) error {
		c.addr = strings.TrimSpace(addr)
		return nil
	}
}

// WithVersion sets the server version string shown in the TUI welcome banner.
func WithVersion(v string) Option {
	return func(c *config) error {
		c.version = strings.TrimSpace(v)
		return nil
	}
}

// WithMOTDProvider injects an optional callback supplying MOTD lines for each new SSH session.
func WithMOTDProvider(fn func() []string) Option {
	return func(c *config) error {
		c.motdProvider = fn
		return nil
	}
}

// WithHostKeyPEM injects a persisted OpenSSH private key PEM used as the SSH server host key.
func WithHostKeyPEM(pemBytes []byte) Option {
	return func(c *config) error {
		if _, err := HostKeyFingerprint(pemBytes); err != nil {
			return err
		}
		c.hostKeyPEM = append([]byte(nil), pemBytes...)
		return nil
	}
}

// WithMaxSessions limits the maximum number of concurrent interactive SSH PTY sessions.
func WithMaxSessions(n int) Option {
	return func(c *config) error {
		if n <= 0 {
			return fmt.Errorf("max sessions %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.maxSessions = n
		return nil
	}
}

// WithIdleTimeout sets the SSH connection idle timeout (0 disables idle timeout).
func WithIdleTimeout(d time.Duration) Option {
	return func(c *config) error {
		if d < 0 {
			return fmt.Errorf("idle timeout %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.idleTimeout = d
		return nil
	}
}

// WithKeepAliveInterval sets the interval between OpenSSH keepalive@openssh.com probes
// (default 30s; 0 disables protocol keepalive).
func WithKeepAliveInterval(d time.Duration) Option {
	return func(c *config) error {
		if d < 0 {
			return fmt.Errorf("keepalive interval %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.keepAliveInterval = d
		return nil
	}
}

// WithKeepAliveTimeout sets how long an SSH keepalive probe waits for a reply before closing
// an unresponsive connection (default 15s; must be positive).
func WithKeepAliveTimeout(d time.Duration) Option {
	return func(c *config) error {
		if d <= 0 {
			return fmt.Errorf("keepalive timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.keepAliveTimeout = d
		return nil
	}
}

// WithMetrics injects an optional Prometheus metrics registry (nil disables recording).
func WithMetrics(reg *metrics.Registry) Option {
	return func(c *config) error {
		c.metrics = reg
		return nil
	}
}

// WithLogger injects a structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(c *config) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

func withModelFactory(fn modelFactoryFunc) Option {
	return func(c *config) error {
		c.modelFactory = fn
		return nil
	}
}

// Gateway is a thin wish/v2 SSH terminal adapter that drives in-process internal/tui sessions.
type Gateway struct {
	client       tui.LobbyClient
	cfg          config
	fingerprint  string
	server       *charmssh.Server
	stopCh       chan struct{}
	stopOnce     sync.Once
	mu           sync.Mutex
	listener     net.Listener
	boundAddr    string
	serveErrCh   chan error
	activeCount  atomic.Int64
	sessionsWG   sync.WaitGroup
	started      bool
	shutdownOnce sync.Once
}

// NewGateway validates options and constructs a ready-to-start wish/v2 SSH Gateway.
func NewGateway(client tui.LobbyClient, opts ...Option) (*Gateway, error) {
	if client == nil {
		return nil, fmt.Errorf("lobby client must not be nil: %w", ErrInvalidConfig)
	}
	cfg := config{
		addr:              defaultSSHAddr,
		version:           "dev",
		maxSessions:       defaultMaxSessions,
		idleTimeout:       defaultIdleTimeout,
		keepAliveInterval: defaultKeepAliveInterval,
		keepAliveTimeout:  defaultKeepAliveTimeout,
		logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil ssh gateway option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	cfg.addr = cmp.Or(cfg.addr, defaultSSHAddr)

	if len(cfg.hostKeyPEM) == 0 {
		generated, err := GenerateEd25519PEM()
		if err != nil {
			return nil, err
		}
		cfg.hostKeyPEM = generated
	}
	fp, err := HostKeyFingerprint(cfg.hostKeyPEM)
	if err != nil {
		return nil, err
	}

	g := &Gateway{
		client:      client,
		cfg:         cfg,
		fingerprint: fp,
		stopCh:      make(chan struct{}),
		serveErrCh:  make(chan error, 1),
	}
	cfg.metrics.SetSSHSessionsCapacity(cfg.maxSessions)

	sshOpts := []charmssh.Option{
		wish.WithAddress(cfg.addr),
		wish.WithHostKeyPEM(cfg.hostKeyPEM),
		wish.WithVersion("SSH-2.0-go-qkmj"),
		wish.WithMiddleware(
			g.bubbleTeaMiddleware,
			activeterm.Middleware(),
			g.sessionLimitMiddleware(),
			g.panicRecoveryMiddleware(),
		),
	}
	if cfg.idleTimeout > 0 {
		sshOpts = append(sshOpts, wish.WithIdleTimeout(cfg.idleTimeout))
	}

	srv, err := wish.NewServer(sshOpts...)
	if err != nil {
		return nil, fmt.Errorf("create wish ssh server: %w", err)
	}
	g.server = srv
	return g, nil
}

// Fingerprint returns the canonical SHA256 fingerprint of the active SSH host key.
func (g *Gateway) Fingerprint() string { return g.fingerprint }

// Addr returns the bound TCP address after Start succeeds (or configured addr beforehand).
func (g *Gateway) Addr() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.boundAddr != "" {
		return g.boundAddr
	}
	return g.cfg.addr
}

// Errs returns a channel reporting unexpected terminal Serve failures.
func (g *Gateway) Errs() <-chan error { return g.serveErrCh }

// Start binds the TCP listener and begins serving SSH connections in the background.
func (g *Gateway) Start(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.started {
		return nil
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", g.cfg.addr)
	if err != nil {
		return fmt.Errorf("listen ssh addr %q: %w", g.cfg.addr, err)
	}
	g.listener = ln
	g.boundAddr = ln.Addr().String()
	g.started = true

	g.cfg.logger.Info("ssh gateway listening",
		"addr", g.boundAddr,
		"fingerprint", g.fingerprint,
		"max_sessions", g.cfg.maxSessions,
	)

	go func() {
		if serveErr := g.server.Serve(ln); serveErr != nil &&
			!errors.Is(serveErr, charmssh.ErrServerClosed) &&
			!errors.Is(serveErr, net.ErrClosed) {
			g.serveErrCh <- fmt.Errorf("ssh gateway serve: %w", serveErr)
		}
	}()
	return nil
}

// Shutdown stops accepting new SSH connections, cancels active TUI sessions, drains handlers,
// and closes any remaining idle SSH transport connections.
func (g *Gateway) Shutdown(ctx context.Context) error {
	var shutErr error
	g.shutdownOnce.Do(func() {
		g.mu.Lock()
		ln := g.listener
		g.mu.Unlock()
		if ln != nil {
			if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				shutErr = fmt.Errorf("close ssh listener: %w", err)
			}
		}

		// Cancel all active Bubble Tea sessions so handlers flush cleanup and return cleanly.
		g.stopOnce.Do(func() { close(g.stopCh) })

		done := make(chan struct{})
		go func() {
			g.sessionsWG.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-ctx.Done():
			if shutErr == nil {
				shutErr = ctx.Err()
			}
		}

		// Close any remaining idle multiplexed SSH transport connections after handlers exit.
		if err := g.server.Close(); err != nil &&
			!errors.Is(err, charmssh.ErrServerClosed) &&
			!errors.Is(err, net.ErrClosed) &&
			shutErr == nil {
			shutErr = fmt.Errorf("close ssh server: %w", err)
		}
	})
	return shutErr
}

func (g *Gateway) bubbleTeaMiddleware(next charmssh.Handler) charmssh.Handler {
	return func(sess charmssh.Session) {
		pty, winCh, active := sess.Pty()
		if !active {
			wish.Errorln(sess, "需要啟用互動式終端機（PTY）。")
			return
		}
		width, height := tui.ScreenCols, tui.ScreenRows
		if pty.Window.Width > 0 && pty.Window.Height > 0 {
			width = pty.Window.Width
			height = pty.Window.Height
		}

		model, err := g.createSessionModel(sess, width, height)
		if err != nil {
			g.cfg.logger.Error("create tui model for ssh session failed", "remote", sess.RemoteAddr(), "err", err)
			wish.Errorln(sess, "無法初始化遊戲終端機，請稍後再試。")
			return
		}
		defer g.closeSessionModel(sess.Context(), sess.RemoteAddr(), model)

		// Cancel the Bubble Tea program if either the SSH client disconnects or Gateway.Shutdown runs.
		progCtx, cancelProg := context.WithCancel(sess.Context())
		defer cancelProg()

		opts := append([]tea.ProgramOption{tea.WithContext(progCtx)}, wishbubbletea.MakeOptions(sess)...)
		program := tea.NewProgram(model, opts...)

		bgDone := make(chan struct{})
		var bgWG sync.WaitGroup
		bgWG.Go(func() {
			select {
			case <-g.stopCh:
				cancelProg()
			case <-progCtx.Done():
			}
		})
		bgWG.Go(func() {
			g.forwardWindowChanges(progCtx, program, winCh)
		})
		if g.cfg.keepAliveInterval > 0 {
			if conn, ok := sess.Context().Value(charmssh.ContextKeyConn).(gossh.Conn); ok && conn != nil {
				bgWG.Go(func() {
					g.runSSHKeepAlive(sess, conn, bgDone)
				})
			}
		}

		if _, err := program.Run(); err != nil &&
			!errors.Is(err, tea.ErrProgramKilled) &&
			!errors.Is(err, context.Canceled) {
			g.cfg.logger.Warn("ssh bubbletea program exited with error",
				"remote", sess.RemoteAddr(),
				"err", err,
			)
		}
		program.Kill()
		close(bgDone)
		cancelProg()
		bgWG.Wait()
		next(sess)
	}
}

func (g *Gateway) createSessionModel(sess charmssh.Session, width, height int) (tea.Model, error) {
	if g.cfg.modelFactory != nil {
		return g.cfg.modelFactory(sess, width, height)
	}
	return tui.NewModel(
		g.client,
		tui.WithVersion(g.cfg.version),
		tui.WithMOTDProvider(g.cfg.motdProvider),
		tui.WithInitialSize(width, height),
		tui.WithLogger(g.cfg.logger),
	)
}

func (g *Gateway) closeSessionModel(sessCtx context.Context, remote net.Addr, model tea.Model) {
	closer, ok := model.(sessionCloser)
	if !ok || closer == nil {
		return
	}
	cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(sessCtx), defaultCleanupTimeout)
	defer cancel()
	if err := closer.Close(cleanCtx, lobby.DisconnectClientClosed); err != nil {
		g.cfg.logger.Warn("ssh session disconnect cleanup failed",
			"remote", remote,
			"err", err,
		)
	}
}

func (g *Gateway) forwardWindowChanges(ctx context.Context, program *tea.Program, winCh <-chan charmssh.Window) {
	defer func() {
		if rec := recover(); rec != nil {
			g.cfg.logger.Error("recovered panic in ssh window change handler",
				"panic", rec,
				"stack", string(debug.Stack()),
			)
			program.Quit()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case w, ok := <-winCh:
			if !ok {
				return
			}
			program.Send(tea.WindowSizeMsg{Width: w.Width, Height: w.Height})
		}
	}
}

func (g *Gateway) runSSHKeepAlive(sess charmssh.Session, conn gossh.Conn, stop <-chan struct{}) {
	ticker := time.NewTicker(g.cfg.keepAliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-sess.Context().Done():
			return
		case <-ticker.C:
			if !g.probeSSHKeepAlive(sess, conn, stop) {
				return
			}
		}
	}
}

func (g *Gateway) probeSSHKeepAlive(sess charmssh.Session, conn gossh.Conn, stop <-chan struct{}) bool {
	errCh := make(chan error, 1)
	go func() {
		_, _, err := conn.SendRequest("keepalive@openssh.com", true, nil)
		errCh <- err
	}()
	timer := time.NewTimer(g.cfg.keepAliveTimeout)
	defer timer.Stop()
	select {
	case <-stop:
		return false
	case <-sess.Context().Done():
		return false
	case err := <-errCh:
		if err != nil {
			g.cfg.logger.Warn("ssh keepalive probe failed, closing dead connection",
				"remote", sess.RemoteAddr(),
				"err", err,
			)
			_ = conn.Close()
			return false
		}
		return true
	case <-timer.C:
		g.cfg.logger.Warn("ssh keepalive probe timed out, closing unresponsive connection",
			"remote", sess.RemoteAddr(),
			"timeout", g.cfg.keepAliveTimeout,
		)
		_ = conn.Close()
		return false
	}
}

func (g *Gateway) sessionLimitMiddleware() wish.Middleware {
	return func(next charmssh.Handler) charmssh.Handler {
		return func(sess charmssh.Session) {
			cur := g.activeCount.Add(1)
			if cur > int64(g.cfg.maxSessions) {
				g.activeCount.Add(-1)
				wish.Errorln(sess, "目前 SSH 連線人數已滿，請稍後再試。")
				if err := sess.Exit(1); err != nil {
					g.cfg.logger.Debug("ssh max-sessions exit failed", "remote", sess.RemoteAddr(), "err", err)
				}
				return
			}
			g.cfg.metrics.AddSSHSessionsActive(1)
			g.sessionsWG.Add(1)
			defer func() {
				g.activeCount.Add(-1)
				g.cfg.metrics.AddSSHSessionsActive(-1)
				g.sessionsWG.Done()
			}()
			next(sess)
		}
	}
}

func (g *Gateway) panicRecoveryMiddleware() wish.Middleware {
	return func(next charmssh.Handler) charmssh.Handler {
		return func(sess charmssh.Session) {
			defer func() {
				if rec := recover(); rec != nil {
					g.cfg.logger.Error("recovered panic in ssh session",
						"remote", sess.RemoteAddr(),
						"panic", rec,
						"stack", string(debug.Stack()),
					)
					wish.Errorln(sess, "終端機發生非預期錯誤，連線已安全中斷。")
					if err := sess.Exit(1); err != nil {
						g.cfg.logger.Debug("ssh panic exit failed", "remote", sess.RemoteAddr(), "err", err)
					}
				}
			}()
			next(sess)
		}
	}
}
