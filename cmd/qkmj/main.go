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
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/bot"
	"github.com/gjchentw/go-qkmj/internal/lobby"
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

type appConfig struct {
	storeDriver         string
	storeDSN            string
	rqliteConsistency   string
	nodeName            string
	bootstrapAdmin      string
	healthAddr          string
	geminiAPIKey        string
	geminiDecisionModel string
	geminiChatModel     string
	geminiBaseURL       string
	showVersion         bool
	localTUI            bool
}

func main() {
	os.Exit(mainExit())
}

func mainExit() int {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, logger); err != nil {
		logger.Error("qkmj exited with error", "err", err)
		return 1
	}
	return 0
}

func parseConfig(args []string, getenv func(string) string) (appConfig, error) {
	fs := flag.NewFlagSet("qkmj", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	defaultDriver := cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DRIVER")), "sqlite")
	defaultDSN := cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DSN")), "qkmj.db")
	defaultConsistency := cmp.Or(strings.TrimSpace(getenv("QKMJ_RQLITE_CONSISTENCY")), "weak")
	defaultNodeName := strings.TrimSpace(getenv("QKMJ_NODE_NAME"))
	defaultAdmin := strings.TrimSpace(getenv("QKMJ_BOOTSTRAP_ADMIN"))
	defaultHealthAddr := cmp.Or(strings.TrimSpace(getenv("QKMJ_HEALTH_ADDR")), ":8081")
	defaultGeminiKey := strings.TrimSpace(getenv("GEMINI_API_KEY"))
	defaultDecisionModel := cmp.Or(strings.TrimSpace(getenv("QKMJ_GEMINI_DECISION_MODEL")), bot.DefaultDecisionModel)
	defaultChatModel := cmp.Or(strings.TrimSpace(getenv("QKMJ_GEMINI_CHAT_MODEL")), bot.DefaultChatModel)
	defaultBaseURL := cmp.Or(strings.TrimSpace(getenv("QKMJ_GEMINI_BASE_URL")), bot.DefaultGoogleBaseURL)

	var cfg appConfig
	fs.BoolVar(&cfg.showVersion, "version", false, "print build version information and exit")
	fs.BoolVar(&cfg.localTUI, "local-tui", false, "run interactive local terminal TUI against embedded Lobby and AI bots")
	fs.StringVar(&cfg.storeDriver, "store-driver", defaultDriver, "storage backend driver: sqlite or rqlite")
	fs.StringVar(&cfg.storeDSN, "store-dsn", defaultDSN, "sqlite path/:memory: or comma-separated rqlite URLs")
	fs.StringVar(&cfg.rqliteConsistency, "rqlite-consistency", defaultConsistency, "rqlite read consistency: none, weak, or strong")
	fs.StringVar(&cfg.nodeName, "node-name", defaultNodeName, "display node name (defaults to random Docker-style name)")
	fs.StringVar(&cfg.bootstrapAdmin, "bootstrap-admin", defaultAdmin, "optional existing username to grant admin role on startup")
	fs.StringVar(&cfg.healthAddr, "health-addr", defaultHealthAddr, "optional HTTP healthcheck listen address (empty to disable)")
	fs.StringVar(&cfg.geminiAPIKey, "gemini-api-key", defaultGeminiKey, "optional Google AI API key (empty disables all AI bots)")
	fs.StringVar(&cfg.geminiDecisionModel, "gemini-decision-model", defaultDecisionModel, "Google Decisions API model ID")
	fs.StringVar(&cfg.geminiChatModel, "gemini-chat-model", defaultChatModel, "Google GenerateContent model ID for table banter")
	fs.StringVar(&cfg.geminiBaseURL, "gemini-base-url", defaultBaseURL, "Google AI API base URL")

	if err := fs.Parse(args); err != nil {
		return appConfig{}, fmt.Errorf("parse flags: %w", err)
	}
	cfg.storeDriver = strings.ToLower(strings.TrimSpace(cfg.storeDriver))
	cfg.storeDSN = strings.TrimSpace(cfg.storeDSN)
	cfg.rqliteConsistency = strings.ToLower(strings.TrimSpace(cfg.rqliteConsistency))
	cfg.nodeName = strings.TrimSpace(cfg.nodeName)
	if cfg.nodeName == "" {
		cfg.nodeName = generateNodeName()
	}
	cfg.bootstrapAdmin = strings.TrimSpace(cfg.bootstrapAdmin)
	cfg.healthAddr = strings.TrimSpace(cfg.healthAddr)
	cfg.geminiAPIKey = strings.TrimSpace(cfg.geminiAPIKey)
	cfg.geminiDecisionModel = strings.TrimSpace(cfg.geminiDecisionModel)
	cfg.geminiChatModel = strings.TrimSpace(cfg.geminiChatModel)
	cfg.geminiBaseURL = strings.TrimSpace(cfg.geminiBaseURL)
	return cfg, nil
}

type startupHooks struct {
	readyAddr  chan<- string
	readyLobby chan<- *lobby.Lobby
	runTUI     func(ctx context.Context, lb *lobby.Lobby, m *tui.Model) error
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	return runWithBuildInfo(ctx, args, getenv, stdout, logger, currentBuildInfo(), nil)
}

func runWithReady(ctx context.Context, args []string, getenv func(string) string, logger *slog.Logger, readyCh chan<- string) error {
	return runWithBuildInfo(ctx, args, getenv, io.Discard, logger, currentBuildInfo(), readyCh)
}

func runWithBuildInfo(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	stdout io.Writer,
	logger *slog.Logger,
	info buildInfo,
	readyCh chan<- string,
) error {
	return runWithHooks(ctx, args, getenv, stdout, logger, info, startupHooks{readyAddr: readyCh})
}

func runWithHooks(
	ctx context.Context,
	args []string,
	getenv func(string) string,
	stdout io.Writer,
	logger *slog.Logger,
	info buildInfo,
	hooks startupHooks,
) error {
	cfg, err := parseConfig(args, getenv)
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

	if cfg.localTUI {
		return runLocalTUI(runCtx, rt.lobby, info.version, getenv, logger, hooks.runTUI)
	}

	logger.Info("qkmj store ready",
		"version", info.version,
		"node", cfg.nodeName,
		"driver", cfg.storeDriver,
		"bots", rt.botCount,
		"ai_enabled", rt.aiEnabled,
	)

	srv, boundAddr, serveErrCh, err := startHealthServer(runCtx, cfg, info.version, rt.aiEnabled, logger)
	if err != nil {
		return err
	}
	if hooks.readyAddr != nil {
		hooks.readyAddr <- boundAddr
	}

	return waitForShutdown(runCtx, srv, rt.lobby, serveErrCh, cfg.nodeName, logger)
}

type runtimeHandles struct {
	store     *store.Store
	lobby     *lobby.Lobby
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

	lb, err := startLobby(context.WithoutCancel(runCtx), cfg, st, botFactory, runCancel, logger)
	if err != nil {
		return runtimeHandles{}, fmt.Errorf("start lobby actor: %w", err)
	}
	ready = true
	return runtimeHandles{
		store:     st,
		lobby:     lb,
		botCount:  len(bots),
		aiEnabled: aiEnabled,
	}, nil
}

func initBotPool(ctx context.Context, cfg appConfig, st *store.Store, botCount int, logger *slog.Logger) (table.BotFactory, bool, error) {
	botFactory, aiEnabled, err := initAI(ctx, cfg, st, botCount, logger)
	if err != nil {
		return nil, false, err
	}
	if botFactory == nil && cfg.localTUI {
		localPool, poolErr := buildLocalBotFactory(ctx, st, logger)
		if poolErr != nil {
			return nil, false, poolErr
		}
		return localPool, true, nil
	}
	return botFactory, aiEnabled, nil
}

func buildLocalBotFactory(ctx context.Context, st *store.Store, logger *slog.Logger) (table.BotFactory, error) {
	identities, err := loadBotIdentities(ctx, st)
	if err != nil {
		return nil, fmt.Errorf("load local bot identities: %w", err)
	}
	pool, err := bot.NewPool(
		identities,
		bot.NewHeuristicPolicy(),
		bot.WithAccountLoader(func(loadCtx context.Context) ([]table.PlayerIdentity, error) {
			return loadBotIdentities(loadCtx, st)
		}),
		bot.WithPoolLogger(logger),
		bot.WithPoolBotOptions(bot.WithBotLogger(logger)),
	)
	if err != nil {
		return nil, fmt.Errorf("init local heuristic bot pool: %w", err)
	}
	return pool, nil
}

func runLocalTUI(
	ctx context.Context,
	lb *lobby.Lobby,
	appVersion string,
	getenv func(string) string,
	logger *slog.Logger,
	runner func(ctx context.Context, lb *lobby.Lobby, m *tui.Model) error,
) error {
	model, err := tui.NewModel(
		lb,
		tui.WithVersion(appVersion),
		tui.WithNoColor(strings.TrimSpace(getenv("NO_COLOR")) != ""),
		tui.WithLogger(logger),
	)
	if err != nil {
		return fmt.Errorf("init local tui model: %w", err)
	}
	if runner != nil {
		return runner(ctx, lb, model)
	}
	prog := tea.NewProgram(model, tea.WithContext(ctx))
	if _, err := prog.Run(); err != nil {
		return fmt.Errorf("run local tui: %w", err)
	}
	return nil
}

func startLobby(
	ctx context.Context,
	cfg appConfig,
	st *store.Store,
	botFactory table.BotFactory,
	shutdownFn func(),
	logger *slog.Logger,
) (*lobby.Lobby, error) {
	adapter := newStoreAdapter(st)
	opts := []lobby.Option{
		lobby.WithNodeName(cfg.nodeName),
		lobby.WithHandSettler(adapter),
		lobby.WithBlockChecker(adapter),
		lobby.WithShutdownFunc(shutdownFn),
		lobby.WithLogger(logger),
	}
	if botFactory != nil {
		opts = append(opts, lobby.WithBotFactory(botFactory))
	}
	return lobby.NewLobby(ctx, adapter, opts...)
}

func waitForShutdown(
	ctx context.Context,
	srv *http.Server,
	lb *lobby.Lobby,
	serveErrCh <-chan error,
	nodeName string,
	logger *slog.Logger,
) error {
	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutting down qkmj", "node", nodeName)
		if srv != nil {
			shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if shutErr := srv.Shutdown(shutdownCtx); shutErr != nil {
				runErr = fmt.Errorf("shutdown health server: %w", shutErr)
			}
		}
	case srvErr := <-serveErrCh:
		runErr = srvErr
	}
	// Strict shutdown order: HTTP health server -> Lobby Actor -> deferred Store.Close().
	if lb != nil {
		lb.Close()
	}
	return runErr
}

func initAI(ctx context.Context, cfg appConfig, st *store.Store, botCount int, logger *slog.Logger) (table.BotFactory, bool, error) {
	botFactory, err := buildBotFactory(ctx, cfg, st, logger)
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
		"decision_model", cfg.geminiDecisionModel,
		"chat_model", cfg.geminiChatModel,
	)
	return botFactory, true, nil
}

func buildBotFactory(ctx context.Context, cfg appConfig, st *store.Store, logger *slog.Logger) (table.BotFactory, error) {
	if cfg.geminiAPIKey == "" {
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
		bot.WithGoogleLogger(logger),
	}
	pool, _, err := bot.NewGooglePool(
		cfg.geminiAPIKey,
		identities,
		googleOpts,
		bot.WithAccountLoader(func(loadCtx context.Context) ([]table.PlayerIdentity, error) {
			return loadBotIdentities(loadCtx, st)
		}),
		bot.WithPoolLogger(logger),
		bot.WithPoolBotOptions(bot.WithBotLogger(logger)),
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

func startHealthServer(ctx context.Context, cfg appConfig, appVersion string, aiEnabled bool, logger *slog.Logger) (srv *http.Server, boundAddr string, errCh <-chan error, err error) {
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
