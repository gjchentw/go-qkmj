package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	sshadapter "github.com/gjchentw/go-qkmj/internal/adapter/ssh"
	webadapter "github.com/gjchentw/go-qkmj/internal/adapter/web"
	"github.com/gjchentw/go-qkmj/internal/bot"
	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/store"
	"github.com/gjchentw/go-qkmj/internal/table"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

// Build metadata injected at link time via -ldflags -X.
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

type buildInfo struct {
	version   string
	commit    string
	buildDate string
}

func currentBuildInfo() buildInfo {
	return buildInfo{
		version:   version,
		commit:    commit,
		buildDate: buildDate,
	}
}

func formatBuildInfo(info buildInfo) string {
	return fmt.Sprintf("qkmj %s (commit=%s, built=%s)", info.version, info.commit, info.buildDate)
}

func formatVersion() string {
	return formatBuildInfo(currentBuildInfo())
}

func writeVersion(stdout io.Writer, info buildInfo) error {
	if stdout == nil {
		stdout = io.Discard
	}
	if _, err := fmt.Fprintln(stdout, formatBuildInfo(info)); err != nil {
		return fmt.Errorf("write version output: %w", err)
	}
	return nil
}

type envLookupFunc func(string) (string, bool)

func lookupEnvString(lookup envLookupFunc, key string) string {
	if lookup == nil {
		return ""
	}
	val, _ := lookup(key)
	return val
}

type appConfig struct {
	storeDriver           string
	storeDSN              string
	rqliteConsistency     string
	nodeName              string
	bootstrapAdmin        string
	sshAddr               string
	sshHostKeyPath        string
	webAddr               string
	webTLSCert            string
	webTLSKey             string
	webTLSHosts           []string
	webAllowedOrigins     []string
	healthAddr            string
	motdFile              string
	maxBots               int
	botThinkScale         float64
	botPersonasFile       string
	geminiAPIKey          string
	geminiDecisionModel   string
	geminiChatModel       string
	geminiBaseURL         string
	geminiDecisionTimeout time.Duration
	geminiChatTimeout     time.Duration
	showVersion           bool
	localTUI              bool
}

func main() {
	os.Exit(mainExit())
}

func mainExit() int {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, logger); err != nil {
		logger.Error("qkmj exited with error", "err", err)
		return 1
	}
	return 0
}

func parseDurationEnv(name, raw string, fallback time.Duration) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("parse %s %q: %w", name, trimmed, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s %v must be positive", name, d)
	}
	return d, nil
}

func parseIntRangeEnv(name, raw string, fallback, minVal, maxVal int) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("parse %s %q: %w", name, trimmed, err)
	}
	if n < minVal || n > maxVal {
		return 0, fmt.Errorf("%s %d must be between %d and %d", name, n, minVal, maxVal)
	}
	return n, nil
}

func parseFloatRangeEnv(name, raw string, fallback, minVal, maxVal float64) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s %q: %w", name, trimmed, err)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < minVal || v > maxVal {
		return 0, fmt.Errorf("%s %v must be between %v and %v", name, v, minVal, maxVal)
	}
	return v, nil
}

func parseConfig(args []string, lookupEnv envLookupFunc) (appConfig, error) {
	fs := flag.NewFlagSet("qkmj", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	getenv := func(k string) string { return lookupEnvString(lookupEnv, k) }

	defaultDriver := cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DRIVER")), "sqlite")
	defaultDSN := cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DSN")), "qkmj.db")
	defaultConsistency := cmp.Or(strings.TrimSpace(getenv("QKMJ_RQLITE_CONSISTENCY")), "weak")
	defaultNodeName := strings.TrimSpace(getenv("QKMJ_NODE_NAME"))
	defaultAdmin := strings.TrimSpace(getenv("QKMJ_BOOTSTRAP_ADMIN"))
	defaultSSHAddr := cmp.Or(strings.TrimSpace(getenv("QKMJ_SSH_ADDR")), ":2222")
	defaultSSHKeyPath := strings.TrimSpace(getenv("QKMJ_SSH_HOST_KEY_PATH"))
	defaultWebAddr := cmp.Or(strings.TrimSpace(getenv("QKMJ_WEB_ADDR")), ":8443")
	defaultWebTLSCert := strings.TrimSpace(getenv("QKMJ_WEB_TLS_CERT"))
	defaultWebTLSKey := strings.TrimSpace(getenv("QKMJ_WEB_TLS_KEY"))
	defaultWebTLSHosts := strings.TrimSpace(getenv("QKMJ_WEB_TLS_HOSTS"))
	defaultWebAllowedOrigins := strings.TrimSpace(getenv("QKMJ_WEB_ALLOWED_ORIGINS"))
	defaultHealthAddr := cmp.Or(strings.TrimSpace(getenv("QKMJ_HEALTH_ADDR")), ":8081")
	defaultMOTD := defaultMOTDFile
	if lookupEnv != nil {
		if rawMOTD, ok := lookupEnv("QKMJ_MOTD_FILE"); ok {
			defaultMOTD = strings.TrimSpace(rawMOTD)
		}
	}
	defaultMaxBots, err := parseIntRangeEnv("QKMJ_MAX_BOTS", getenv("QKMJ_MAX_BOTS"), bot.DefaultMaxBots, 0, bot.DefaultMaxBots)
	if err != nil {
		return appConfig{}, err
	}
	defaultBotThinkScale, err := parseFloatRangeEnv("QKMJ_BOT_THINK_SCALE", getenv("QKMJ_BOT_THINK_SCALE"), bot.DefaultThinkScale, 0, bot.MaxThinkScale)
	if err != nil {
		return appConfig{}, err
	}
	defaultBotPersonasFile := strings.TrimSpace(getenv("QKMJ_BOT_PERSONAS_FILE"))
	defaultGeminiKey := strings.TrimSpace(getenv("GEMINI_API_KEY"))
	defaultDecisionModel := cmp.Or(strings.TrimSpace(getenv("QKMJ_GEMINI_DECISION_MODEL")), bot.DefaultDecisionModel)
	defaultChatModel := bot.DefaultChatModel
	if lookupEnv != nil {
		if rawChatModel, ok := lookupEnv("QKMJ_GEMINI_CHAT_MODEL"); ok {
			defaultChatModel = strings.TrimSpace(rawChatModel)
		}
	}
	defaultBaseURL := cmp.Or(strings.TrimSpace(getenv("QKMJ_GEMINI_BASE_URL")), bot.DefaultGoogleBaseURL)
	defaultDecisionTimeout, err := parseDurationEnv("QKMJ_GEMINI_DECISION_TIMEOUT", getenv("QKMJ_GEMINI_DECISION_TIMEOUT"), bot.DefaultDecisionTimeout)
	if err != nil {
		return appConfig{}, err
	}
	defaultChatTimeout, err := parseDurationEnv("QKMJ_GEMINI_CHAT_TIMEOUT", getenv("QKMJ_GEMINI_CHAT_TIMEOUT"), bot.DefaultChatTimeout)
	if err != nil {
		return appConfig{}, err
	}

	var (
		cfg            appConfig
		rawWebTLSHosts string
		rawWebOrigins  string
	)
	fs.BoolVar(&cfg.showVersion, "version", false, "print build version information and exit")
	fs.BoolVar(&cfg.localTUI, "local-tui", false, "run interactive local terminal TUI against embedded Lobby and AI bots")
	fs.StringVar(&cfg.storeDriver, "store-driver", defaultDriver, "storage backend driver: sqlite or rqlite")
	fs.StringVar(&cfg.storeDSN, "store-dsn", defaultDSN, "sqlite path/:memory: or comma-separated rqlite URLs")
	fs.StringVar(&cfg.rqliteConsistency, "rqlite-consistency", defaultConsistency, "rqlite read consistency: none, weak, or strong")
	fs.StringVar(&cfg.nodeName, "node-name", defaultNodeName, "display node name (defaults to random Docker-style name)")
	fs.StringVar(&cfg.bootstrapAdmin, "bootstrap-admin", defaultAdmin, "optional existing username to grant admin role on startup")
	fs.StringVar(&cfg.sshAddr, "ssh-addr", defaultSSHAddr, "SSH gateway listen address (empty to disable)")
	fs.StringVar(&cfg.sshHostKeyPath, "ssh-host-key-path", defaultSSHKeyPath, "optional local file path overriding store-persisted SSH host key")
	fs.StringVar(&cfg.webAddr, "web-addr", defaultWebAddr, "mandatory-TLS Web HTTPS/WSS gateway listen address (empty to disable)")
	fs.StringVar(&cfg.webTLSCert, "web-tls-cert", defaultWebTLSCert, "optional PEM certificate path for Web TLS gateway")
	fs.StringVar(&cfg.webTLSKey, "web-tls-key", defaultWebTLSKey, "optional PEM private key path for Web TLS gateway")
	fs.StringVar(&rawWebTLSHosts, "web-tls-hosts", defaultWebTLSHosts, "comma-separated extra SAN DNS/IP hosts for self-signed Web TLS cert")
	fs.StringVar(&rawWebOrigins, "web-allowed-origins", defaultWebAllowedOrigins, "optional comma-separated WebSocket origin allowlist (default allows any origin)")
	fs.StringVar(&cfg.healthAddr, "health-addr", defaultHealthAddr, "optional HTTP healthcheck listen address (empty to disable)")
	fs.StringVar(&cfg.motdFile, "motd-file", defaultMOTD, "optional plain-text MOTD file hot-reloaded on each connection (empty to disable)")
	fs.IntVar(&cfg.maxBots, "max-bots", defaultMaxBots, "maximum concurrent AI bots allowed across the node (0 disables AI, range 0..10)")
	fs.Float64Var(&cfg.botThinkScale, "bot-think-scale", defaultBotThinkScale, "multiplier for AI human-like thinking cooldowns (0 disables delays, range 0..3.0)")
	fs.StringVar(&cfg.botPersonasFile, "bot-personas-file", defaultBotPersonasFile, "optional YAML/JSON file overriding QKMJ0..QKMJ9 AI bot personas (hot-reloaded on AcquireBot)")
	fs.StringVar(&cfg.geminiAPIKey, "gemini-api-key", defaultGeminiKey, "optional Google AI API key (empty disables all AI bots)")
	fs.StringVar(&cfg.geminiDecisionModel, "gemini-decision-model", defaultDecisionModel, "Google Decisions API model ID")
	fs.StringVar(&cfg.geminiChatModel, "gemini-chat-model", defaultChatModel, "Google GenerateContent model ID for table banter (explicit empty disables AI chat)")
	fs.StringVar(&cfg.geminiBaseURL, "gemini-base-url", defaultBaseURL, "Google AI API base URL")
	fs.DurationVar(&cfg.geminiDecisionTimeout, "gemini-decision-timeout", defaultDecisionTimeout, "Google Decisions API per-request timeout")
	fs.DurationVar(&cfg.geminiChatTimeout, "gemini-chat-timeout", defaultChatTimeout, "Google GenerateContent table banter per-request timeout")

	if err := fs.Parse(args); err != nil {
		return appConfig{}, fmt.Errorf("parse flags: %w", err)
	}
	if err := validateConfig(cfg); err != nil {
		return appConfig{}, err
	}
	cfg.storeDriver = strings.ToLower(strings.TrimSpace(cfg.storeDriver))
	cfg.storeDSN = strings.TrimSpace(cfg.storeDSN)
	cfg.rqliteConsistency = strings.ToLower(strings.TrimSpace(cfg.rqliteConsistency))
	cfg.nodeName = strings.TrimSpace(cfg.nodeName)
	if cfg.nodeName == "" {
		cfg.nodeName = generateNodeName()
	}
	cfg.bootstrapAdmin = strings.TrimSpace(cfg.bootstrapAdmin)
	cfg.sshAddr = strings.TrimSpace(cfg.sshAddr)
	cfg.sshHostKeyPath = strings.TrimSpace(cfg.sshHostKeyPath)
	cfg.webAddr = strings.TrimSpace(cfg.webAddr)
	cfg.webTLSCert = strings.TrimSpace(cfg.webTLSCert)
	cfg.webTLSKey = strings.TrimSpace(cfg.webTLSKey)
	cfg.webTLSHosts = splitEndpoints(rawWebTLSHosts)
	cfg.webAllowedOrigins = splitEndpoints(rawWebOrigins)
	cfg.healthAddr = strings.TrimSpace(cfg.healthAddr)
	cfg.motdFile = strings.TrimSpace(cfg.motdFile)
	cfg.botPersonasFile = strings.TrimSpace(cfg.botPersonasFile)
	cfg.geminiAPIKey = strings.TrimSpace(cfg.geminiAPIKey)
	cfg.geminiDecisionModel = strings.TrimSpace(cfg.geminiDecisionModel)
	cfg.geminiChatModel = strings.TrimSpace(cfg.geminiChatModel)
	cfg.geminiBaseURL = strings.TrimSpace(cfg.geminiBaseURL)
	return cfg, nil
}

func validateConfig(cfg appConfig) error {
	if cfg.maxBots < 0 || cfg.maxBots > bot.DefaultMaxBots {
		return fmt.Errorf("max-bots %d must be between 0 and %d", cfg.maxBots, bot.DefaultMaxBots)
	}
	if math.IsNaN(cfg.botThinkScale) || math.IsInf(cfg.botThinkScale, 0) || cfg.botThinkScale < 0 || cfg.botThinkScale > bot.MaxThinkScale {
		return fmt.Errorf("bot-think-scale %v must be between 0 and %v", cfg.botThinkScale, bot.MaxThinkScale)
	}
	if cfg.geminiDecisionTimeout <= 0 {
		return fmt.Errorf("gemini-decision-timeout %v must be positive", cfg.geminiDecisionTimeout)
	}
	if cfg.geminiChatTimeout <= 0 {
		return fmt.Errorf("gemini-chat-timeout %v must be positive", cfg.geminiChatTimeout)
	}
	return nil
}

type readyEndpoints struct {
	healthAddr string
	sshAddr    string
	sshFP      string
	webAddr    string
	webCertFP  string
}

type startupHooks struct {
	readyAddr      chan<- string
	readyEndpoints chan<- readyEndpoints
	readyLobby     chan<- *lobby.Lobby
	runTUI         func(ctx context.Context, lb *lobby.Lobby, m *tui.Model) error
}

func run(ctx context.Context, args []string, lookupEnv envLookupFunc, stdout io.Writer, logger *slog.Logger) error {
	return runWithBuildInfo(ctx, args, lookupEnv, stdout, logger, currentBuildInfo(), nil)
}

func runWithReady(ctx context.Context, args []string, lookupEnv envLookupFunc, logger *slog.Logger, readyCh chan<- string) error {
	return runWithBuildInfo(ctx, args, lookupEnv, io.Discard, logger, currentBuildInfo(), readyCh)
}

func runWithBuildInfo(
	ctx context.Context,
	args []string,
	lookupEnv envLookupFunc,
	stdout io.Writer,
	logger *slog.Logger,
	info buildInfo,
	readyCh chan<- string,
) error {
	return runWithHooks(ctx, args, lookupEnv, stdout, logger, info, startupHooks{readyAddr: readyCh})
}

func runWithHooks(
	ctx context.Context,
	args []string,
	lookupEnv envLookupFunc,
	stdout io.Writer,
	logger *slog.Logger,
	info buildInfo,
	hooks startupHooks,
) error {
	if len(args) > 0 && args[0] == "mjrec" {
		return runMJRec(ctx, args[1:], lookupEnv, stdout)
	}
	cfg, err := parseConfig(args, lookupEnv)
	if err != nil {
		return err
	}
	if cfg.showVersion {
		return writeVersion(stdout, info)
	}
	if cfg.localTUI && hooks.runTUI == nil {
		// Prevent structured logs from corrupting the interactive AltScreen terminal.
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	rt, err := setupRuntime(runCtx, cfg, runCancel, logger)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := rt.store.Close(); closeErr != nil {
			logger.Error("close store failed", "err", closeErr)
		}
	}()
	// Guarantee Lobby stops before deferred store.Close() on any early return path.
	defer rt.lobby.Close()

	if hooks.readyLobby != nil {
		hooks.readyLobby <- rt.lobby
	}

	motdProvider := newFileMOTDProvider(cfg.motdFile, logger)
	if cfg.localTUI {
		return runLocalTUI(runCtx, rt.lobby, info.version, motdProvider, lookupEnv, logger, hooks.runTUI)
	}

	logger.Info("qkmj store ready",
		"version", info.version,
		"node", cfg.nodeName,
		"driver", cfg.storeDriver,
		"bots", rt.botCount,
		"ai_enabled", rt.aiEnabled,
	)

	gws, err := startGateways(runCtx, cfg, rt, info.version, motdProvider, logger)
	if err != nil {
		return err
	}
	if hooks.readyAddr != nil {
		hooks.readyAddr <- gws.endpoints.healthAddr
	}
	if hooks.readyEndpoints != nil {
		hooks.readyEndpoints <- gws.endpoints
	}

	return waitForShutdown(runCtx, gws, rt.lobby, cfg.nodeName, logger)
}

type runtimeHandles struct {
	store     *store.Store
	lobby     *lobby.Lobby
	metrics   *metrics.Registry
	botCount  int
	aiEnabled bool
}

func setupRuntime(
	runCtx context.Context,
	cfg appConfig,
	runCancel context.CancelFunc,
	logger *slog.Logger,
) (runtimeHandles, error) {
	st, err := openStore(runCtx, cfg)
	if err != nil {
		return runtimeHandles{}, err
	}
	ready := false
	defer func() {
		if !ready {
			if closeErr := st.Close(); closeErr != nil {
				logger.Error("close store failed", "err", closeErr)
			}
		}
	}()

	if cfg.bootstrapAdmin != "" {
		if bootErr := st.BootstrapAdmin(runCtx, cfg.bootstrapAdmin); bootErr != nil {
			return runtimeHandles{}, fmt.Errorf("bootstrap admin %q: %w", cfg.bootstrapAdmin, bootErr)
		}
		logger.Info("bootstrapped admin role", "username", cfg.bootstrapAdmin)
	}

	bots, err := st.ListBotAccounts(runCtx)
	if err != nil {
		return runtimeHandles{}, fmt.Errorf("verify built-in bot accounts: %w", err)
	}
	botFactory, aiEnabled, err := initBotPool(runCtx, cfg, st, len(bots), logger)
	if err != nil {
		return runtimeHandles{}, err
	}

	reg := metrics.NewRegistry()
	lb, err := startLobby(context.WithoutCancel(runCtx), cfg, st, botFactory, reg, runCancel, logger)
	if err != nil {
		return runtimeHandles{}, fmt.Errorf("start lobby actor: %w", err)
	}
	ready = true
	return runtimeHandles{
		store:     st,
		lobby:     lb,
		metrics:   reg,
		botCount:  len(bots),
		aiEnabled: aiEnabled,
	}, nil
}

func initBotPool(ctx context.Context, cfg appConfig, st *store.Store, botCount int, logger *slog.Logger) (table.BotFactory, bool, error) {
	var personaResolver bot.PersonaResolver
	if cfg.botPersonasFile != "" {
		prov, err := newFilePersonaProvider(cfg.botPersonasFile, logger)
		if err != nil {
			return nil, false, fmt.Errorf("load bot personas: %w", err)
		}
		personaResolver = prov.Resolve
		logger.Info("loaded bot personas file",
			"node", cfg.nodeName,
			"path", cfg.botPersonasFile,
		)
	}
	if cfg.maxBots == 0 {
		logger.Info("qkmj ai disabled",
			"node", cfg.nodeName,
			"reason", "max_bots is 0",
		)
		return nil, false, nil
	}
	botFactory, aiEnabled, err := initAIWithPersonas(ctx, cfg, st, botCount, personaResolver, logger)
	if err != nil {
		return nil, false, err
	}
	if botFactory == nil && cfg.localTUI {
		localPool, poolErr := buildLocalBotFactoryWithPersonas(ctx, cfg.maxBots, cfg.botThinkScale, personaResolver, st, logger)
		if poolErr != nil {
			return nil, false, poolErr
		}
		return localPool, true, nil
	}
	return botFactory, aiEnabled, nil
}

func buildLocalBotFactory(ctx context.Context, maxBots int, thinkScale float64, st *store.Store, logger *slog.Logger) (table.BotFactory, error) {
	return buildLocalBotFactoryWithPersonas(ctx, maxBots, thinkScale, nil, st, logger)
}

func buildLocalBotFactoryWithPersonas(
	ctx context.Context,
	maxBots int,
	thinkScale float64,
	personaResolver bot.PersonaResolver,
	st *store.Store,
	logger *slog.Logger,
) (table.BotFactory, error) {
	identities, err := loadBotIdentities(ctx, st)
	if err != nil {
		return nil, fmt.Errorf("load local bot identities: %w", err)
	}
	poolOpts := []bot.PoolOption{
		bot.WithMaxActiveBots(min(maxBots, len(identities))),
		bot.WithAccountLoader(func(loadCtx context.Context) ([]table.PlayerIdentity, error) {
			return loadBotIdentities(loadCtx, st)
		}),
		bot.WithPoolLogger(logger),
		bot.WithPoolBotOptions(
			bot.WithBotLogger(logger),
			bot.WithThinkScale(thinkScale),
		),
	}
	if personaResolver != nil {
		poolOpts = append(poolOpts, bot.WithPersonaResolver(personaResolver))
	}
	pool, err := bot.NewPool(identities, bot.NewHeuristicPolicy(), poolOpts...)
	if err != nil {
		return nil, fmt.Errorf("init local heuristic bot pool: %w", err)
	}
	return pool, nil
}

func runLocalTUI(
	ctx context.Context,
	lb *lobby.Lobby,
	appVersion string,
	motdProvider func() []string,
	lookupEnv envLookupFunc,
	logger *slog.Logger,
	runner func(ctx context.Context, lb *lobby.Lobby, m *tui.Model) error,
) error {
	model, err := tui.NewModel(
		lb,
		tui.WithVersion(appVersion),
		tui.WithMOTDProvider(motdProvider),
		tui.WithNoColor(strings.TrimSpace(lookupEnvString(lookupEnv, "NO_COLOR")) != ""),
		tui.WithLogger(logger),
	)
	if err != nil {
		return fmt.Errorf("init local tui model: %w", err)
	}
	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if closeErr := model.Close(cleanCtx, lobby.DisconnectClientClosed); closeErr != nil {
			logger.Warn("local tui session disconnect cleanup failed", "err", closeErr)
		}
	}()

	var runErr error
	if runner != nil {
		runErr = runner(ctx, lb, model)
	} else {
		prog := tea.NewProgram(model, tea.WithContext(ctx))
		_, runErr = prog.Run()
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, tea.ErrProgramKilled) {
		return fmt.Errorf("run local tui: %w", runErr)
	}
	return nil
}

func startLobby(
	ctx context.Context,
	cfg appConfig,
	st *store.Store,
	botFactory table.BotFactory,
	reg *metrics.Registry,
	shutdownFn func(),
	logger *slog.Logger,
) (*lobby.Lobby, error) {
	adapter := newStoreAdapter(st)
	opts := []lobby.Option{
		lobby.WithNodeName(cfg.nodeName),
		lobby.WithHandSettler(adapter),
		lobby.WithBotReliefGranter(adapter),
		lobby.WithBlockChecker(adapter),
		lobby.WithMetrics(reg),
		lobby.WithShutdownFunc(shutdownFn),
		lobby.WithLogger(logger),
	}
	if botFactory != nil {
		opts = append(opts, lobby.WithBotFactory(botFactory))
	}
	return lobby.NewLobby(ctx, adapter, opts...)
}

const (
	sshHostKeyName  = "ssh_host_ed25519"
	defaultMOTDFile = "motd.txt"
	maxMOTDBytes    = 8192
	maxMOTDLines    = 16
)

func newFileMOTDProvider(path string, logger *slog.Logger) func() []string {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil
	}
	cleanPath = filepath.Clean(cleanPath)
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return func() []string {
		f, err := os.Open(cleanPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				logger.Debug("motd file not found; skipping", "path", cleanPath)
			} else {
				logger.Warn("failed to open motd file; skipping", "path", cleanPath, "err", err)
			}
			return nil
		}
		defer func() { _ = f.Close() }()

		raw, err := io.ReadAll(io.LimitReader(f, maxMOTDBytes))
		if err != nil {
			logger.Warn("failed to read motd file; skipping", "path", cleanPath, "err", err)
			return nil
		}
		normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
		parts := strings.Split(normalized, "\n")
		lines := make([]string, 0, min(len(parts), maxMOTDLines))
		for _, part := range parts {
			if len(lines) >= maxMOTDLines {
				break
			}
			lines = append(lines, sanitizeMOTDLine(part))
		}
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			return nil
		}
		return lines
	}
}

func sanitizeMOTDLine(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("  ")
		case r < 0x20 || r == 0x7F:
			// Drop ASCII control characters including ESC (0x1B) and NUL (0x00).
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type gatewayHandles struct {
	sshGW       *sshadapter.Gateway
	webGW       *webadapter.Gateway
	healthSrv   *http.Server
	healthErrCh <-chan error
	stopProbe   func()
	endpoints   readyEndpoints
}

func resolveSSHHostKey(ctx context.Context, cfg appConfig, st *store.Store) ([]byte, error) {
	if cfg.sshHostKeyPath != "" {
		pemBytes, err := sshadapter.LoadOrCreateHostKeyFile(cfg.sshHostKeyPath)
		if err != nil {
			return nil, fmt.Errorf("load ssh host key file: %w", err)
		}
		return pemBytes, nil
	}
	pemBytes, err := st.GetOrCreateServerKey(ctx, sshHostKeyName, sshadapter.GenerateEd25519PEM)
	if err != nil {
		return nil, fmt.Errorf("resolve store ssh host key: %w", err)
	}
	return pemBytes, nil
}

func startGateways(
	ctx context.Context,
	cfg appConfig,
	rt runtimeHandles,
	appVersion string,
	motdProvider func() []string,
	logger *slog.Logger,
) (gatewayHandles, error) {
	var gws gatewayHandles
	startedOK := false
	defer func() {
		if !startedOK {
			cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if shutErr := shutdownGateways(cleanCtx, gws); shutErr != nil {
				logger.Error("rollback gateways failed", "err", shutErr)
			}
		}
	}()

	if cfg.sshAddr != "" {
		pemBytes, err := resolveSSHHostKey(ctx, cfg, rt.store)
		if err != nil {
			return gatewayHandles{}, err
		}
		sshGW, err := sshadapter.NewGateway(
			rt.lobby,
			sshadapter.WithAddr(cfg.sshAddr),
			sshadapter.WithVersion(appVersion),
			sshadapter.WithMOTDProvider(motdProvider),
			sshadapter.WithHostKeyPEM(pemBytes),
			sshadapter.WithMetrics(rt.metrics),
			sshadapter.WithLogger(logger),
		)
		if err != nil {
			return gatewayHandles{}, fmt.Errorf("init ssh gateway: %w", err)
		}
		if err := sshGW.Start(ctx); err != nil {
			return gatewayHandles{}, fmt.Errorf("start ssh gateway: %w", err)
		}
		gws.sshGW = sshGW
		gws.endpoints.sshAddr = sshGW.Addr()
		gws.endpoints.sshFP = sshGW.Fingerprint()
	}

	if cfg.webAddr != "" {
		aiStatus := "disabled"
		if rt.aiEnabled {
			aiStatus = "enabled"
		}
		webOpts := []webadapter.Option{
			webadapter.WithAddr(cfg.webAddr),
			webadapter.WithVersion(appVersion),
			webadapter.WithMOTDProvider(motdProvider),
			webadapter.WithTLSCertFiles(cfg.webTLSCert, cfg.webTLSKey),
			webadapter.WithTLSHosts(cfg.webTLSHosts...),
			webadapter.WithAllowedOrigins(cfg.webAllowedOrigins...),
			webadapter.WithHealthProvider(func() webadapter.HealthStatus {
				return webadapter.HealthStatus{
					Status:  "ok",
					Version: appVersion,
					Node:    cfg.nodeName,
					Driver:  cfg.storeDriver,
					AI:      aiStatus,
				}
			}),
			webadapter.WithMetrics(rt.metrics),
			webadapter.WithLogger(logger),
		}
		webGW, err := webadapter.NewGateway(rt.lobby, webOpts...)
		if err != nil {
			return gatewayHandles{}, fmt.Errorf("init web gateway: %w", err)
		}
		if err := webGW.Start(ctx); err != nil {
			return gatewayHandles{}, fmt.Errorf("start web gateway: %w", err)
		}
		gws.webGW = webGW
		gws.endpoints.webAddr = webGW.Addr()
		gws.endpoints.webCertFP = webGW.CertFingerprint()
	}

	gws.stopProbe = startStoreProbe(ctx, rt.store, rt.metrics, defaultStoreProbeInterval, defaultStoreProbeTimeout, logger)

	srv, boundAddr, healthErrCh, err := startHealthServer(ctx, cfg, appVersion, rt.aiEnabled, rt.metrics, logger)
	if err != nil {
		return gatewayHandles{}, err
	}
	gws.healthSrv = srv
	gws.healthErrCh = healthErrCh
	gws.endpoints.healthAddr = boundAddr

	startedOK = true
	return gws, nil
}

func shutdownGateways(ctx context.Context, gws gatewayHandles) error {
	if gws.stopProbe != nil {
		gws.stopProbe()
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	record := func(err error) {
		if err == nil {
			return
		}
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
	}

	if gws.sshGW != nil {
		wg.Go(func() {
			if err := gws.sshGW.Shutdown(ctx); err != nil {
				record(fmt.Errorf("shutdown ssh gateway: %w", err))
			}
		})
	}
	if gws.webGW != nil {
		wg.Go(func() {
			if err := gws.webGW.Shutdown(ctx); err != nil {
				record(fmt.Errorf("shutdown web gateway: %w", err))
			}
		})
	}
	if gws.healthSrv != nil {
		wg.Go(func() {
			if err := gws.healthSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
				record(fmt.Errorf("shutdown health server: %w", err))
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func waitForShutdown(
	ctx context.Context,
	gws gatewayHandles,
	lb *lobby.Lobby,
	nodeName string,
	logger *slog.Logger,
) error {
	var sshErrCh, webErrCh <-chan error
	if gws.sshGW != nil {
		sshErrCh = gws.sshGW.Errs()
	}
	if gws.webGW != nil {
		webErrCh = gws.webGW.Errs()
	}

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutting down qkmj", "node", nodeName)
	case srvErr := <-sshErrCh:
		runErr = srvErr
	case srvErr := <-webErrCh:
		runErr = srvErr
	case srvErr := <-gws.healthErrCh:
		runErr = srvErr
	}

	// Strict shutdown order: Gateways (SSH + Web + Health) -> Lobby Actor -> deferred Store.Close().
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancel()
	if shutErr := shutdownGateways(shutdownCtx, gws); shutErr != nil {
		runErr = errors.Join(runErr, shutErr)
	}
	if lb != nil {
		lb.Close()
	}
	return runErr
}

func initAI(ctx context.Context, cfg appConfig, st *store.Store, botCount int, logger *slog.Logger) (table.BotFactory, bool, error) {
	return initAIWithPersonas(ctx, cfg, st, botCount, nil, logger)
}

func initAIWithPersonas(
	ctx context.Context,
	cfg appConfig,
	st *store.Store,
	botCount int,
	personaResolver bot.PersonaResolver,
	logger *slog.Logger,
) (table.BotFactory, bool, error) {
	if cfg.maxBots == 0 {
		logger.Info("qkmj ai disabled",
			"node", cfg.nodeName,
			"reason", "max_bots is 0",
		)
		return nil, false, nil
	}
	botFactory, err := buildBotFactoryWithPersonas(ctx, cfg, st, personaResolver, logger)
	if errors.Is(err, bot.ErrAINotConfigured) {
		logger.Info("qkmj ai disabled",
			"node", cfg.nodeName,
			"reason", bot.AINotConfiguredMessage,
		)
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if botFactory == nil {
		return nil, false, nil
	}
	logger.Info("qkmj ai ready",
		"node", cfg.nodeName,
		"bots", botCount,
		"max_bots", cfg.maxBots,
		"think_scale", cfg.botThinkScale,
		"personas_file", cfg.botPersonasFile,
		"decision_model", cfg.geminiDecisionModel,
		"chat_model", cfg.geminiChatModel,
		"chat_enabled", cfg.geminiChatModel != "",
		"decision_timeout", cfg.geminiDecisionTimeout,
		"chat_timeout", cfg.geminiChatTimeout,
	)
	return botFactory, true, nil
}

func buildBotFactory(ctx context.Context, cfg appConfig, st *store.Store, logger *slog.Logger) (table.BotFactory, error) {
	return buildBotFactoryWithPersonas(ctx, cfg, st, nil, logger)
}

func buildBotFactoryWithPersonas(
	ctx context.Context,
	cfg appConfig,
	st *store.Store,
	personaResolver bot.PersonaResolver,
	logger *slog.Logger,
) (table.BotFactory, error) {
	if cfg.maxBots == 0 || cfg.geminiAPIKey == "" {
		return nil, bot.ErrAINotConfigured
	}
	identities, err := loadBotIdentities(ctx, st)
	if err != nil {
		return nil, fmt.Errorf("load bot identities: %w", err)
	}
	googleOpts := []bot.GoogleOption{
		bot.WithBaseURL(cfg.geminiBaseURL),
		bot.WithDecisionModel(cfg.geminiDecisionModel),
		bot.WithChatModel(cfg.geminiChatModel),
		bot.WithDecisionTimeout(cfg.geminiDecisionTimeout),
		bot.WithChatTimeout(cfg.geminiChatTimeout),
		bot.WithGoogleLogger(logger),
	}
	poolOpts := []bot.PoolOption{
		bot.WithMaxActiveBots(min(cfg.maxBots, len(identities))),
		bot.WithAccountLoader(func(loadCtx context.Context) ([]table.PlayerIdentity, error) {
			return loadBotIdentities(loadCtx, st)
		}),
		bot.WithPoolLogger(logger),
		bot.WithPoolBotOptions(
			bot.WithBotLogger(logger),
			bot.WithThinkScale(cfg.botThinkScale),
		),
	}
	if personaResolver != nil {
		poolOpts = append(poolOpts, bot.WithPersonaResolver(personaResolver))
	}
	pool, _, err := bot.NewGooglePool(
		cfg.geminiAPIKey,
		identities,
		googleOpts,
		poolOpts...,
	)
	if err != nil {
		return nil, fmt.Errorf("init google ai bot pool: %w", err)
	}
	return pool, nil
}

func loadBotIdentities(ctx context.Context, st *store.Store) ([]table.PlayerIdentity, error) {
	accounts, err := st.ListBotAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]table.PlayerIdentity, len(accounts))
	for i, acc := range accounts {
		out[i] = table.PlayerIdentity{
			Username: acc.Username,
			Balance:  int(acc.Balance),
			IsBot:    true,
		}
	}
	return out, nil
}

func openStore(ctx context.Context, cfg appConfig) (*store.Store, error) {
	switch cfg.storeDriver {
	case "sqlite":
		return store.OpenSQLite(ctx, cfg.storeDSN)
	case "rqlite":
		consistency, err := parseReadConsistency(cfg.rqliteConsistency)
		if err != nil {
			return nil, err
		}
		endpoints := splitEndpoints(cfg.storeDSN)
		return store.OpenRqlite(ctx, endpoints, store.WithReadConsistency(consistency))
	default:
		return nil, fmt.Errorf("unsupported store driver %q: %w", cfg.storeDriver, store.ErrInvalidConfig)
	}
}

func parseReadConsistency(raw string) (store.ReadConsistency, error) {
	switch raw {
	case "none":
		return store.ReadConsistencyNone, nil
	case "weak", "":
		return store.ReadConsistencyWeak, nil
	case "strong":
		return store.ReadConsistencyStrong, nil
	default:
		return store.ReadConsistencyUnknown, fmt.Errorf("invalid rqlite consistency %q: %w", raw, store.ErrInvalidConfig)
	}
}

func splitEndpoints(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func startHealthServer(ctx context.Context, cfg appConfig, appVersion string, aiEnabled bool, reg *metrics.Registry, logger *slog.Logger) (srv *http.Server, boundAddr string, errCh <-chan error, err error) {
	ch := make(chan error, 1)
	if cfg.healthAddr == "" {
		return nil, "", ch, nil
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.healthAddr)
	if err != nil {
		return nil, "", nil, fmt.Errorf("listen health addr %q: %w", cfg.healthAddr, err)
	}

	aiStatus := "disabled"
	if aiEnabled {
		aiStatus = "enabled"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if encErr := json.NewEncoder(w).Encode(map[string]string{
			"status":  "ok",
			"version": appVersion,
			"node":    cfg.nodeName,
			"driver":  cfg.storeDriver,
			"ai":      aiStatus,
		}); encErr != nil {
			logger.Warn("write healthz response failed", "err", encErr)
		}
	})
	if reg != nil {
		mux.Handle("GET /metrics", reg.Handler())
	}

	srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	boundAddr = ln.Addr().String()
	logger.Info("health endpoint listening", "addr", boundAddr)
	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			ch <- fmt.Errorf("health server: %w", serveErr)
		}
	}()
	return srv, boundAddr, ch, nil
}

var (
	nodeAdjectives = []string{"calm", "brisk", "keen", "swift", "lucid", "bold", "warm", "bright"}
	nodeNouns      = []string{"otter", "falcon", "badger", "crane", "fox", "heron", "lynx", "sparrow"}
)

func generateNodeName() string {
	adj := nodeAdjectives[cryptoRandInt(len(nodeAdjectives))]
	noun := nodeNouns[cryptoRandInt(len(nodeNouns))]
	return adj + "-" + noun
}

func cryptoRandInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}
