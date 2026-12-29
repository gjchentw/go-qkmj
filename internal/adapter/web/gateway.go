package web

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/ginmills/ginmill"
	"github.com/gjchentw/go-kittyd/pkg/kittyd"
	"github.com/gorilla/websocket"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

const (
	defaultWebAddr          = ":8443"
	defaultWebMaxSessions   = 256
	defaultReadHeaderTimout = 5 * time.Second
	defaultHTTPIdleTimeout  = 2 * time.Minute
	defaultWSPingInterval   = 30 * time.Second
	defaultWSPongTimeout    = 60 * time.Second
	defaultWSWriteTimeout   = 10 * time.Second
)

// ErrMaxSessionsReached indicates the Web gateway concurrent session limit has been reached.
var ErrMaxSessionsReached = errors.New("web gateway max concurrent sessions reached")

var ginReleaseModeOnce sync.Once

// HealthStatus is the strongly-typed JSON payload returned by GET /healthz.
type HealthStatus struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Node    string `json:"node"`
	Driver  string `json:"driver,omitempty"`
	AI      string `json:"ai,omitempty"`
}

// HealthProvider returns the current node health status payload.
type HealthProvider func() HealthStatus

type gatewayConfig struct {
	addr                string
	version             string
	motdProvider        func() []string
	tlsCertPath         string
	tlsKeyPath          string
	tlsHosts            []string
	allowedOrigins      []string
	subprotocols        []string
	maxSessions         int
	backpressureTimeout time.Duration
	pingInterval        time.Duration
	pongTimeout         time.Duration
	writeTimeout        time.Duration
	ui                  kittyd.UIConfig
	healthProvider      HealthProvider
	metrics             *metrics.Registry
	logger              *slog.Logger
}

func defaultUIConfig() kittyd.UIConfig {
	return kittyd.UIConfig{
		Title:       "go-qkmj — 台灣十六張麻將",
		Lang:        "zh-Hant",
		Cols:        80,
		Rows:        24,
		ScaleMode:   kittyd.ScaleMaximize,
		ScaleRatio:  0.98,
		MinFontSize: 10,
		MaxFontSize: 48,
		Theme: kittyd.Theme{
			Background: "#000000",
			Foreground: "#e5e5e5",
		},
		Scrollback:   new(0),
		CloseMessage: "\r\n連線已關閉。\r\n",
		Renderer:     kittyd.RendererDOM,
	}
}

func isValidScaleMode(mode kittyd.ScaleMode) bool {
	switch mode {
	case kittyd.ScaleFit, kittyd.ScaleMaximize, kittyd.ScaleFixed:
		return true
	default:
		return false
	}
}

func effectiveUIScaleMode(ui kittyd.UIConfig) kittyd.ScaleMode {
	if ui.ScaleMode != "" {
		return ui.ScaleMode
	}
	if ui.Cols > 0 && ui.Rows > 0 {
		return kittyd.ScaleMaximize
	}
	return kittyd.ScaleFit
}

func validateUIScaleRatio(mode kittyd.ScaleMode, ratio float64) error {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0 {
		return fmt.Errorf("UI scale ratio %v must be finite and non-negative: %w", ratio, ErrInvalidConfig)
	}
	if ratio == 0 {
		return nil
	}
	switch mode {
	case kittyd.ScaleMaximize:
		if ratio < 0.1 || ratio > 1.0 {
			return fmt.Errorf("maximize UI scale ratio %v must be in [0.1, 1.0]: %w", ratio, ErrInvalidConfig)
		}
	case kittyd.ScaleFixed:
		if ratio < 0.25 || ratio > 4.0 {
			return fmt.Errorf("fixed UI scale ratio %v must be in [0.25, 4.0]: %w", ratio, ErrInvalidConfig)
		}
	case kittyd.ScaleFit:
	}
	return nil
}

func validateUIConfig(ui kittyd.UIConfig) error {
	if ui.ScaleMode != "" && !isValidScaleMode(ui.ScaleMode) {
		return fmt.Errorf("invalid UI scale mode %q: %w", ui.ScaleMode, ErrInvalidConfig)
	}
	return validateUIScaleRatio(effectiveUIScaleMode(ui), ui.ScaleRatio)
}

// Option configures a Web Gateway with construction-time validation.
type Option func(*gatewayConfig) error

// WithAddr sets the TCP listen address (default ":8443").
func WithAddr(addr string) Option {
	return func(c *gatewayConfig) error {
		c.addr = strings.TrimSpace(addr)
		return nil
	}
}

// WithVersion sets the server version displayed in the TUI welcome banner and /healthz.
func WithVersion(v string) Option {
	return func(c *gatewayConfig) error {
		c.version = strings.TrimSpace(v)
		return nil
	}
}

// WithMOTDProvider injects an optional callback supplying MOTD lines for each new Web session.
func WithMOTDProvider(fn func() []string) Option {
	return func(c *gatewayConfig) error {
		c.motdProvider = fn
		return nil
	}
}

// WithTLSCertFiles configures explicit PEM certificate and key files instead of auto self-signed TLS.
func WithTLSCertFiles(certPath, keyPath string) Option {
	return func(c *gatewayConfig) error {
		c.tlsCertPath = strings.TrimSpace(certPath)
		c.tlsKeyPath = strings.TrimSpace(keyPath)
		return nil
	}
}

// WithTLSHosts appends additional DNS names or IP addresses to the auto-generated self-signed SANs.
func WithTLSHosts(hosts ...string) Option {
	return func(c *gatewayConfig) error {
		c.tlsHosts = append(c.tlsHosts, hosts...)
		return nil
	}
}

// WithAllowedOrigins configures an optional explicit WebSocket Origin allowlist.
// When empty (default), WebSocket upgrades accept any Origin because go-qkmj
// authenticates interactively in the TUI rather than via browser cookies.
// When non-empty, only listed origins, https://<r.Host>, and empty Origin headers are allowed.
func WithAllowedOrigins(origins ...string) Option {
	return func(c *gatewayConfig) error {
		c.allowedOrigins = append(c.allowedOrigins, origins...)
		return nil
	}
}

// WithSubprotocols configures WebSocket subprotocols negotiated in server preference order.
// Defaults to []string{"telnet"} for compatibility with BBS/Telnet-over-WSS clients.
// Passing no arguments disables Sec-WebSocket-Protocol negotiation headers.
func WithSubprotocols(subprotocols ...string) Option {
	return func(c *gatewayConfig) error {
		if len(subprotocols) == 0 {
			c.subprotocols = nil
			return nil
		}
		validated := make([]string, 0, len(subprotocols))
		for _, proto := range subprotocols {
			if err := validateSubprotocol(proto); err != nil {
				return err
			}
			validated = append(validated, proto)
		}
		c.subprotocols = validated
		return nil
	}
}

func validateSubprotocol(proto string) error {
	if proto == "" {
		return fmt.Errorf("subprotocol must not be empty: %w", ErrInvalidConfig)
	}
	for i := range len(proto) {
		b := proto[i]
		// Reject control characters, whitespace, and comma separators.
		if b < 0x21 || b > 0x7E || b == ',' {
			return fmt.Errorf("invalid subprotocol %q: %w", proto, ErrInvalidConfig)
		}
	}
	return nil
}

// WithMaxSessions limits the number of concurrent interactive WebSocket terminal sessions.
func WithMaxSessions(n int) Option {
	return func(c *gatewayConfig) error {
		if n <= 0 {
			return fmt.Errorf("max sessions %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.maxSessions = n
		return nil
	}
}

// WithSessionBackpressureTimeout sets the per-session bounded output queue eviction timeout.
func WithSessionBackpressureTimeout(d time.Duration) Option {
	return func(c *gatewayConfig) error {
		if d <= 0 {
			return fmt.Errorf("backpressure timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.backpressureTimeout = d
		return nil
	}
}

// WithPingInterval sets the WebSocket RFC 6455 Ping interval (default 30s; 0 disables pings).
func WithPingInterval(d time.Duration) Option {
	return func(c *gatewayConfig) error {
		if d < 0 {
			return fmt.Errorf("ping interval %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.pingInterval = d
		return nil
	}
}

// WithPongTimeout sets the WebSocket Pong/client read deadline when pings are enabled (default 60s).
func WithPongTimeout(d time.Duration) Option {
	return func(c *gatewayConfig) error {
		if d <= 0 {
			return fmt.Errorf("pong timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.pongTimeout = d
		return nil
	}
}

// WithWriteTimeout sets the WebSocket per-frame write deadline (default 10s).
func WithWriteTimeout(d time.Duration) Option {
	return func(c *gatewayConfig) error {
		if d <= 0 {
			return fmt.Errorf("write timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.writeTimeout = d
		return nil
	}
}

// WithUITitle overrides the browser window title injected into the web terminal HTML.
func WithUITitle(title string) Option {
	return func(c *gatewayConfig) error {
		trimmed := strings.TrimSpace(title)
		if trimmed == "" {
			return fmt.Errorf("UI title must not be blank: %w", ErrInvalidConfig)
		}
		c.ui.Title = trimmed
		return nil
	}
}

// WithUIScaleMode overrides the browser terminal scaling mode (fit, maximize, or fixed).
func WithUIScaleMode(mode kittyd.ScaleMode) Option {
	return func(c *gatewayConfig) error {
		if !isValidScaleMode(mode) {
			return fmt.Errorf("invalid UI scale mode %q: %w", mode, ErrInvalidConfig)
		}
		c.ui.ScaleMode = mode
		return nil
	}
}

// WithUIScaleRatio overrides the browser terminal scale ratio (viewport fill fraction or font multiplier).
func WithUIScaleRatio(ratio float64) Option {
	return func(c *gatewayConfig) error {
		if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
			return fmt.Errorf("UI scale ratio %v must be finite and positive: %w", ratio, ErrInvalidConfig)
		}
		c.ui.ScaleRatio = ratio
		return nil
	}
}

// WithUIConfig replaces the full go-kittyd browser terminal UI configuration.
func WithUIConfig(ui kittyd.UIConfig) Option {
	return func(c *gatewayConfig) error {
		c.ui = ui
		return nil
	}
}

// WithHealthProvider overrides the JSON payload served on GET /healthz.
func WithHealthProvider(fn HealthProvider) Option {
	return func(c *gatewayConfig) error {
		if fn == nil {
			return fmt.Errorf("health provider must not be nil: %w", ErrInvalidConfig)
		}
		c.healthProvider = fn
		return nil
	}
}

// WithMetrics injects an optional Prometheus metrics registry (nil disables recording).
func WithMetrics(reg *metrics.Registry) Option {
	return func(c *gatewayConfig) error {
		c.metrics = reg
		return nil
	}
}

// WithLogger injects a structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(c *gatewayConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// Gateway is a mandatory-TLS HTTPS/WSS terminal adapter powered by gin, ginmill, and go-kittyd.
type Gateway struct {
	client       tui.LobbyClient
	cfg          gatewayConfig
	tlsRes       TLSResult
	httpSrv      *http.Server
	stopCh       chan struct{}
	stopOnce     sync.Once
	mu           sync.Mutex
	listener     net.Listener
	boundAddr    string
	serveErrCh   chan error
	activeCount  atomic.Int64
	sessionsWG   sync.WaitGroup
	started      bool
	stopping     bool
	shutdownOnce sync.Once
}

// NewGateway validates options, prepares mandatory TLS credentials, and constructs a Web Gateway.
func NewGateway(client tui.LobbyClient, opts ...Option) (*Gateway, error) {
	if client == nil {
		return nil, fmt.Errorf("lobby client must not be nil: %w", ErrInvalidConfig)
	}
	cfg := gatewayConfig{
		addr:                defaultWebAddr,
		version:             "dev",
		subprotocols:        []string{"telnet"},
		maxSessions:         defaultWebMaxSessions,
		backpressureTimeout: defaultBackpressureTimeout,
		pingInterval:        defaultWSPingInterval,
		pongTimeout:         defaultWSPongTimeout,
		writeTimeout:        defaultWSWriteTimeout,
		ui:                  defaultUIConfig(),
		logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil web gateway option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if err := validateUIConfig(cfg.ui); err != nil {
		return nil, err
	}
	cfg.addr = cmp.Or(cfg.addr, defaultWebAddr)
	if cfg.healthProvider == nil {
		cfg.healthProvider = func() HealthStatus {
			return HealthStatus{
				Status:  "ok",
				Version: cfg.version,
				Node:    client.NodeName(),
			}
		}
	}

	tlsRes, err := LoadOrGenerateTLSConfig(cfg.tlsCertPath, cfg.tlsKeyPath, cfg.tlsHosts)
	if err != nil {
		return nil, err
	}

	g := &Gateway{
		client:     client,
		cfg:        cfg,
		tlsRes:     tlsRes,
		stopCh:     make(chan struct{}),
		serveErrCh: make(chan error, 1),
	}
	cfg.metrics.SetWebSessionsCapacity(cfg.maxSessions)

	kittydPing := cfg.pingInterval
	if kittydPing == 0 {
		kittydPing = -1 // explicitly disable go-kittyd default ping loop
	}
	kittydCfg := kittyd.Config{
		SessionFactoryWithInfo: g.newSessionWithInfo,
		Logger:                 slogKittydLogger{logger: cfg.logger},
		Dist:                   defaultFrontendDist(),
		CheckOrigin:            buildOriginChecker(cfg.allowedOrigins),
		Subprotocols:           cfg.subprotocols,
		PingInterval:           kittydPing,
		PongTimeout:            cfg.pongTimeout,
		WriteTimeout:           cfg.writeTimeout,
		UI:                     cfg.ui,
	}
	indexHTML, err := kittydCfg.RenderIndexHTML()
	if err != nil {
		return nil, fmt.Errorf("render kittyd index.html: %w", err)
	}
	k := guardedKittyd{
		IKittyd: kittyd.New(kittydCfg),
		gw:      g,
	}

	ginReleaseModeOnce.Do(func() {
		gin.SetMode(gin.ReleaseMode)
	})
	engine := gin.New()
	engine.Use(gin.RecoveryWithWriter(io.Discard))

	rootHandler := func(c *gin.Context) {
		if websocket.IsWebSocketUpgrade(c.Request) {
			k.WS(c)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexHTML)
	}
	healthHandler := func(c *gin.Context) {
		c.JSON(http.StatusOK, cfg.healthProvider())
	}

	gm := &ginmill.Server{Engine: engine}
	gm.With(kittyd.Features(k))
	gm.With(ginmill.NewFeatures(gin.RoutesInfo{
		{Method: http.MethodGet, Path: "/", HandlerFunc: rootHandler},
		{Method: http.MethodGet, Path: "/healthz", HandlerFunc: healthHandler},
	}))

	g.httpSrv = &http.Server{
		Handler:           engine,
		TLSConfig:         tlsRes.Config,
		ReadHeaderTimeout: defaultReadHeaderTimout,
		IdleTimeout:       defaultHTTPIdleTimeout,
	}
	return g, nil
}

// SelfSigned reports whether the gateway is serving an auto-generated self-signed TLS certificate.
func (g *Gateway) SelfSigned() bool { return g.tlsRes.SelfSigned }

// CertFingerprint returns the SHA-256 fingerprint of the active leaf TLS certificate.
func (g *Gateway) CertFingerprint() string { return g.tlsRes.Fingerprint }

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

// Start binds the TCP listener, wraps it with mandatory TLS, and starts serving HTTPS/WSS.
func (g *Gateway) Start(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.started {
		return nil
	}
	var lc net.ListenConfig
	rawLn, err := lc.Listen(ctx, "tcp", g.cfg.addr)
	if err != nil {
		return fmt.Errorf("listen web tls addr %q: %w", g.cfg.addr, err)
	}
	tlsLn := tls.NewListener(rawLn, g.tlsRes.Config)
	g.listener = tlsLn
	g.boundAddr = rawLn.Addr().String()
	g.started = true

	g.cfg.logger.Info("web tls gateway listening",
		"addr", g.boundAddr,
		"self_signed", g.tlsRes.SelfSigned,
		"cert_fingerprint", g.tlsRes.Fingerprint,
		"max_sessions", g.cfg.maxSessions,
	)

	go func() {
		if serveErr := g.httpSrv.Serve(tlsLn); serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) &&
			!errors.Is(serveErr, net.ErrClosed) {
			g.serveErrCh <- fmt.Errorf("web gateway serve: %w", serveErr)
		}
	}()
	return nil
}

// Shutdown signals all active WebSocket TUI sessions to exit, shuts down the HTTPS server,
// and waits for all session goroutines to drain within ctx.
func (g *Gateway) Shutdown(ctx context.Context) error {
	var shutErr error
	g.shutdownOnce.Do(func() {
		g.mu.Lock()
		g.stopping = true
		g.mu.Unlock()

		// Signal all active TeaTerminals first so WebSocket read/write pumps unblock cleanly.
		g.stopOnce.Do(func() { close(g.stopCh) })

		if err := g.httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			shutErr = fmt.Errorf("shutdown web tls server: %w", err)
			_ = g.httpSrv.Close()
		}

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
	})
	return shutErr
}

func (g *Gateway) newSessionWithInfo(info kittyd.SessionInfo) (kittyd.Terminal, error) {
	g.mu.Lock()
	if g.stopping {
		g.mu.Unlock()
		return nil, http.ErrServerClosed
	}
	g.sessionsWG.Add(1)
	g.mu.Unlock()

	cur := g.activeCount.Add(1)
	if cur > int64(g.cfg.maxSessions) {
		g.activeCount.Add(-1)
		g.sessionsWG.Done()
		return nil, ErrMaxSessionsReached
	}

	term, err := NewTeaTerminal(
		context.Background(),
		g.client,
		WithBridgeVersion(g.cfg.version),
		WithBridgeMOTDProvider(g.cfg.motdProvider),
		WithBridgeLogger(g.cfg.logger),
		WithBackpressureTimeout(g.cfg.backpressureTimeout),
		WithTelnetMode(strings.EqualFold(info.Subprotocol, "telnet")),
	)
	if err != nil {
		g.activeCount.Add(-1)
		g.sessionsWG.Done()
		return nil, err
	}

	g.cfg.metrics.AddWebSessionsActive(1)
	go func() {
		defer func() {
			g.activeCount.Add(-1)
			g.cfg.metrics.AddWebSessionsActive(-1)
			g.sessionsWG.Done()
		}()
		select {
		case <-g.stopCh:
			_ = term.Close()
			<-term.Done()
		case <-term.Done():
		}
	}()
	return term, nil
}

func buildOriginChecker(allowedOrigins []string) func(*http.Request) bool {
	allowedSet := make(map[string]struct{}, len(allowedOrigins))
	for _, raw := range allowedOrigins {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if parsed, err := url.Parse(trimmed); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			allowedSet[strings.ToLower(parsed.Scheme+"://"+parsed.Host)] = struct{}{}
			continue
		}
		allowedSet[strings.ToLower(trimmed)] = struct{}{}
	}
	if len(allowedSet) == 0 {
		// Explicitly return true instead of nil so gorilla/websocket does not enforce Same-Origin.
		// Safe because go-qkmj uses interactive TUI login with zero cookie/ambient browser credentials.
		return func(*http.Request) bool { return true }
	}

	return func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return true
		}
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return false
		}
		if strings.EqualFold(parsed.Scheme, "https") && strings.EqualFold(parsed.Host, r.Host) {
			return true
		}
		normalized := strings.ToLower(parsed.Scheme + "://" + parsed.Host)
		_, ok := allowedSet[normalized]
		return ok
	}
}

type guardedKittyd struct {
	kittyd.IKittyd
	gw *Gateway
}

func (gk guardedKittyd) WS(c *gin.Context) {
	if gk.gw.activeCount.Load() >= int64(gk.gw.cfg.maxSessions) {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, struct {
			Error string `json:"error"`
		}{Error: "目前 Web 終端連線人數已滿，請稍後再試。"})
		return
	}
	gk.IKittyd.WS(c)
}

type slogKittydLogger struct {
	logger *slog.Logger
}

func (l slogKittydLogger) Printf(format string, v ...any) {
	l.logger.Debug(fmt.Sprintf(format, v...))
}
