package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/bot"
	"github.com/gjchentw/go-qkmj/internal/store"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

func TestParseConfig_FlagsEnvDefaultsAndRandomNodeName(t *testing.T) {
	t.Parallel()

	envMap := map[string]string{
		"QKMJ_STORE_DRIVER":          "rqlite",
		"QKMJ_STORE_DSN":             "http://rqlite-1:4001, http://rqlite-2:4001",
		"QKMJ_RQLITE_CONSISTENCY":    "strong",
		"QKMJ_NODE_NAME":             "env-node",
		"GEMINI_API_KEY":             "env-gemini-key",
		"QKMJ_GEMINI_DECISION_MODEL": "gemini-decision-1",
		"QKMJ_GEMINI_CHAT_MODEL":     "gemini-3.8-flash",
		"QKMJ_GEMINI_BASE_URL":       "https://generativelanguage.googleapis.com",
	}
	envFn := mapLookupEnv(envMap)

	cfg, err := parseConfig(nil, envFn)
	if err != nil {
		t.Fatalf("parseConfig(env): %v", err)
	}
	if cfg.storeDriver != "rqlite" || cfg.nodeName != "env-node" || cfg.rqliteConsistency != "strong" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.geminiAPIKey != "env-gemini-key" || cfg.geminiDecisionModel != "gemini-decision-1" || cfg.geminiChatModel != bot.DefaultChatModel {
		t.Fatalf("unexpected AI config: %+v", cfg)
	}

	// Flag overrides env.
	cfg2, err := parseConfig([]string{"--node-name=flag-node", "--store-driver=sqlite", "--store-dsn=:memory:", "--gemini-decision-model=gemini-decision-2"}, envFn)
	if err != nil {
		t.Fatalf("parseConfig(flags): %v", err)
	}
	if cfg2.nodeName != "flag-node" || cfg2.storeDriver != "sqlite" || cfg2.storeDSN != ":memory:" || cfg2.geminiDecisionModel != "gemini-decision-2" {
		t.Fatalf("cfg2 = %+v", cfg2)
	}

	// Empty env & flags generates a readable Docker-style random Node Name (adjective-noun).
	cfg3, err := parseConfig(nil, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(defaults): %v", err)
	}
	if !strings.Contains(cfg3.nodeName, "-") || len(cfg3.nodeName) < 5 {
		t.Fatalf("generated nodeName = %q, want Docker-style adjective-noun", cfg3.nodeName)
	}
	if cfg3.geminiAPIKey != "" {
		t.Fatalf("expected empty default geminiAPIKey, got %q", cfg3.geminiAPIKey)
	}
	if cfg3.geminiDecisionModel != "gemini-decision-2" {
		t.Fatalf("default geminiDecisionModel = %q, want gemini-decision-2", cfg3.geminiDecisionModel)
	}
	if cfg3.geminiChatModel != "gemini-3.8-flash" {
		t.Fatalf("default geminiChatModel = %q, want gemini-3.8-flash", cfg3.geminiChatModel)
	}
	if cfg3.geminiChatTimeout != 8*time.Second || cfg3.geminiDecisionTimeout != 2*time.Second {
		t.Fatalf("default AI timeouts = (chat:%v, decision:%v), want (8s, 2s)", cfg3.geminiChatTimeout, cfg3.geminiDecisionTimeout)
	}
}

func TestParseConfig_GeminiTimeoutsAndInitAILogging(t *testing.T) {
	t.Parallel()

	t.Run("env overrides defaults and flags override env", func(t *testing.T) {
		t.Parallel()
		envMap := map[string]string{
			"QKMJ_GEMINI_CHAT_TIMEOUT":     "12s",
			"QKMJ_GEMINI_DECISION_TIMEOUT": "3500ms",
		}
		envFn := mapLookupEnv(envMap)

		cfgEnv, err := parseConfig(nil, envFn)
		if err != nil {
			t.Fatalf("parseConfig(env): %v", err)
		}
		if cfgEnv.geminiChatTimeout != 12*time.Second || cfgEnv.geminiDecisionTimeout != 3500*time.Millisecond {
			t.Fatalf("env AI timeouts = (chat:%v, decision:%v), want (12s, 3.5s)", cfgEnv.geminiChatTimeout, cfgEnv.geminiDecisionTimeout)
		}

		cfgFlag, err := parseConfig([]string{"--gemini-chat-timeout=15s", "--gemini-decision-timeout=4s"}, envFn)
		if err != nil {
			t.Fatalf("parseConfig(flags): %v", err)
		}
		if cfgFlag.geminiChatTimeout != 15*time.Second || cfgFlag.geminiDecisionTimeout != 4*time.Second {
			t.Fatalf("flag AI timeouts = (chat:%v, decision:%v), want (15s, 4s)", cfgFlag.geminiChatTimeout, cfgFlag.geminiDecisionTimeout)
		}
	})

	invalidCases := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{name: "invalid chat timeout env", env: map[string]string{"QKMJ_GEMINI_CHAT_TIMEOUT": "bad"}},
		{name: "zero chat timeout env", env: map[string]string{"QKMJ_GEMINI_CHAT_TIMEOUT": "0s"}},
		{name: "negative chat timeout env", env: map[string]string{"QKMJ_GEMINI_CHAT_TIMEOUT": "-2s"}},
		{name: "invalid decision timeout env", env: map[string]string{"QKMJ_GEMINI_DECISION_TIMEOUT": "nope"}},
		{name: "zero decision timeout env", env: map[string]string{"QKMJ_GEMINI_DECISION_TIMEOUT": "0s"}},
		{name: "negative decision timeout env", env: map[string]string{"QKMJ_GEMINI_DECISION_TIMEOUT": "-1s"}},
		{name: "zero chat timeout flag", args: []string{"--gemini-chat-timeout=0s"}},
		{name: "negative chat timeout flag", args: []string{"--gemini-chat-timeout=-500ms"}},
		{name: "zero decision timeout flag", args: []string{"--gemini-decision-timeout=0s"}},
		{name: "negative decision timeout flag", args: []string{"--gemini-decision-timeout=-100ms"}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			envFn := mapLookupEnv(tc.env)
			if _, err := parseConfig(tc.args, envFn); err == nil {
				t.Fatalf("parseConfig(%v, %v) succeeded, want validation error", tc.args, tc.env)
			}
		})
	}

	t.Run("initAI passes timeouts to factory and logs effective timeouts without leaking key", func(t *testing.T) {
		t.Parallel()
		st, err := store.OpenSQLite(t.Context(), ":memory:")
		if err != nil {
			t.Fatalf("OpenSQLite: %v", err)
		}
		defer func() { _ = st.Close() }()

		const secretKey = "super-secret-gemini-key-xyz"
		cfg, err := parseConfig(
			[]string{"--gemini-chat-timeout=11s", "--gemini-decision-timeout=3s"},
			mapLookupEnv(map[string]string{"GEMINI_API_KEY": secretKey}),
		)
		if err != nil {
			t.Fatalf("parseConfig: %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		factory, enabled, err := initAI(t.Context(), cfg, st, 10, logger)
		if err != nil {
			t.Fatalf("initAI: %v", err)
		}
		if !enabled || factory == nil {
			t.Fatalf("initAI enabled=%v factory=%v, want true and non-nil", enabled, factory)
		}

		logged := logBuf.String()
		if strings.Contains(logged, secretKey) {
			t.Fatalf("initAI log leaked GEMINI_API_KEY: %s", logged)
		}
		if !strings.Contains(logged, "chat_timeout=11s") || !strings.Contains(logged, "decision_timeout=3s") {
			t.Fatalf("initAI log missing effective timeouts: %s", logged)
		}
	})
}

func TestBuildBotFactory_DisabledWithoutKeyAndEnabledWithKey(t *testing.T) {
	t.Parallel()

	st, err := store.OpenSQLite(t.Context(), ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Without GEMINI_API_KEY: factory MUST be nil with bot.ErrAINotConfigured (all AI disabled).
	cfgNoKey, err := parseConfig(nil, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(no key): %v", err)
	}
	factory, err := buildBotFactory(t.Context(), cfgNoKey, st, logger)
	if !errors.Is(err, bot.ErrAINotConfigured) {
		t.Fatalf("buildBotFactory(no key) err = %v, want bot.ErrAINotConfigured", err)
	}
	if factory != nil {
		t.Fatalf("expected nil BotFactory when GEMINI_API_KEY is empty, got %T", factory)
	}

	// With GEMINI_API_KEY: factory is wired with built-in QKMJ0..QKMJ9 accounts.
	cfgWithKey, err := parseConfig(nil, mapLookupEnv(map[string]string{"GEMINI_API_KEY": "test-gemini-key"}))
	if err != nil {
		t.Fatalf("parseConfig(with key): %v", err)
	}
	factory, err = buildBotFactory(t.Context(), cfgWithKey, st, logger)
	if err != nil {
		t.Fatalf("buildBotFactory(with key): %v", err)
	}
	if factory == nil {
		t.Fatal("expected non-nil BotFactory when GEMINI_API_KEY is set")
	}
	h, err := factory.AcquireBot(t.Context(), "tbl-1", nil)
	if err != nil {
		t.Fatalf("AcquireBot: %v", err)
	}
	if !strings.HasPrefix(h.Identity().Username, "QKMJ") {
		t.Fatalf("acquired unexpected bot username %q", h.Identity().Username)
	}
	factory.ReleaseBot(h)
}

func TestRun_SQLiteBootstrapAndGracefulShutdown(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "qkmj.db")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	const secretKey = "super-secret-gemini-token-999"

	readyCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWithReady(ctx, []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--node-name=test-node",
			"--ssh-addr=127.0.0.1:0",
			"--web-addr=127.0.0.1:0",
			"--health-addr=127.0.0.1:0",
		}, mapLookupEnv(map[string]string{"GEMINI_API_KEY": secretKey}), logger, readyCh)
	}()

	var boundAddr string
	select {
	case boundAddr = <-readyCh:
	case err := <-errCh:
		t.Fatalf("run exited early before ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for qkmj startup")
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+boundAddr+"/healthz", http.NoBody)
	if err != nil {
		t.Fatalf("build healthz request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read /healthz: %v", err)
	}
	if strings.Contains(string(bodyBytes), secretKey) {
		t.Fatal("/healthz leaked GEMINI_API_KEY")
	}
	var payload map[string]string
	if err := json.Unmarshal(bodyBytes, &payload); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	if payload["status"] != "ok" ||
		payload["version"] != version ||
		payload["node"] != "test-node" ||
		payload["driver"] != "sqlite" ||
		payload["ai"] != "enabled" {
		t.Fatalf("/healthz payload = %+v", payload)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("run returned unexpected error on graceful shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not shut down within 3s after context cancel")
	}

	logOutput := logBuf.String()
	if !strings.Contains(logOutput, "version="+version) {
		t.Fatalf("startup logs missing version=%s: %s", version, logOutput)
	}
	if strings.Contains(logOutput, secretKey) {
		t.Fatal("startup/shutdown logs leaked GEMINI_API_KEY")
	}
}

func TestRun_RejectsUnsupportedDriver(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err := run(t.Context(), []string{"--store-driver=postgres"}, emptyLookupEnv, io.Discard, logger)
	if err == nil {
		t.Fatal("expected error for unsupported store driver, got nil")
	}
}

func TestParseReadConsistency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    store.ReadConsistency
		wantErr bool
	}{
		{name: "none", raw: "none", want: store.ReadConsistencyNone},
		{name: "weak explicit", raw: "weak", want: store.ReadConsistencyWeak},
		{name: "empty defaults weak", raw: "", want: store.ReadConsistencyWeak},
		{name: "strong", raw: "strong", want: store.ReadConsistencyStrong},
		{name: "invalid rejected", raw: "linearizable", want: store.ReadConsistencyUnknown, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseReadConsistency(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseReadConsistency(%q) err = %v, wantErr %v", tt.raw, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("parseReadConsistency(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestSplitEndpoints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "empty", raw: " , , ", want: nil},
		{name: "single trimmed", raw: " http://node1:4001 ", want: []string{"http://node1:4001"}},
		{name: "multiple with blanks", raw: "http://n1:4001, ,http://n2:4001,", want: []string{"http://n1:4001", "http://n2:4001"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := splitEndpoints(tt.raw); !slices.Equal(got, tt.want) {
				t.Fatalf("splitEndpoints(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestRun_StartupEdgeCasesAndErrors(t *testing.T) {
	t.Parallel()

	emptyEnv := emptyLookupEnv

	t.Run("invalid flag returns parse error", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		if err := run(t.Context(), []string{"--nonexistent-flag=1"}, emptyEnv, io.Discard, logger); err == nil {
			t.Fatal("expected parse error for unknown flag")
		}
	})

	t.Run("rqlite with invalid consistency fails fast", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := run(t.Context(), []string{
			"--store-driver=rqlite",
			"--store-dsn=http://127.0.0.1:1",
			"--rqlite-consistency=bogus",
		}, emptyEnv, io.Discard, logger)
		if !errors.Is(err, store.ErrInvalidConfig) {
			t.Fatalf("err = %v, want store.ErrInvalidConfig", err)
		}
	})

	t.Run("rqlite with empty endpoints fails fast", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := run(t.Context(), []string{
			"--store-driver=rqlite",
			"--store-dsn= , ",
			"--rqlite-consistency=weak",
		}, emptyEnv, io.Discard, logger)
		if err == nil {
			t.Fatal("expected error for empty rqlite endpoints")
		}
	})

	t.Run("bootstrap admin for missing user fails", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		dbPath := filepath.Join(t.TempDir(), "boot.db")
		err := run(t.Context(), []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--bootstrap-admin=nobody",
			"--health-addr=",
		}, emptyEnv, io.Discard, logger)
		if err == nil {
			t.Fatal("expected error when bootstrapping nonexistent admin")
		}
	})

	t.Run("invalid gemini base url fails ai initialization", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		dbPath := filepath.Join(t.TempDir(), "badai.db")
		err := run(t.Context(), []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--gemini-api-key=test-key",
			"--gemini-base-url=not-a-valid-url",
			"--health-addr=",
		}, emptyEnv, io.Discard, logger)
		if !errors.Is(err, bot.ErrInvalidConfig) {
			t.Fatalf("err = %v, want bot.ErrInvalidConfig", err)
		}
	})

	t.Run("health server disabled starts and shuts down cleanly", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		dbPath := filepath.Join(t.TempDir(), "nohealth.db")

		// Seed a user so --bootstrap-admin success path is also exercised.
		seedStore, err := store.OpenSQLite(t.Context(), dbPath)
		if err != nil {
			t.Fatalf("OpenSQLite: %v", err)
		}
		if _, err := seedStore.CreateAccount(t.Context(), "adminuser", "StrongPass123!"); err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
		if err := seedStore.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		readyCh := make(chan string, 1)
		errCh := make(chan error, 1)
		go func() {
			errCh <- runWithReady(ctx, []string{
				"--store-driver=sqlite",
				"--store-dsn=" + dbPath,
				"--bootstrap-admin=adminuser",
				"--ssh-addr=",
				"--web-addr=",
				"--health-addr=",
			}, emptyEnv, logger, readyCh)
		}()

		select {
		case addr := <-readyCh:
			if addr != "" {
				t.Fatalf("expected empty bound addr when health disabled, got %q", addr)
			}
		case err := <-errCh:
			t.Fatalf("run exited early: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for startup")
		}
		cancel()
		if err := <-errCh; err != nil {
			t.Fatalf("run returned error on shutdown: %v", err)
		}
	})
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestFormatBuildInfoAndDefaultVersion(t *testing.T) {
	t.Parallel()

	if got, want := formatVersion(), "qkmj dev (commit=none, built=unknown)"; got != want {
		t.Fatalf("formatVersion() = %q, want %q", got, want)
	}

	tests := []struct {
		name string
		info buildInfo
		want string
	}{
		{
			name: "default metadata",
			info: buildInfo{version: "dev", commit: "none", buildDate: "unknown"},
			want: "qkmj dev (commit=none, built=unknown)",
		},
		{
			name: "release semver metadata",
			info: buildInfo{version: "v1.2.3", commit: "abc1234", buildDate: "2026-12-01T00:00:00Z"},
			want: "qkmj v1.2.3 (commit=abc1234, built=2026-12-01T00:00:00Z)",
		},
		{
			name: "prerelease semver metadata",
			info: buildInfo{version: "v0.1.0-rc.1", commit: "0123456789abcdef", buildDate: "2026-12-02T04:00:00Z"},
			want: "qkmj v0.1.0-rc.1 (commit=0123456789abcdef, built=2026-12-02T04:00:00Z)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := formatBuildInfo(tt.info); got != tt.want {
				t.Fatalf("formatBuildInfo(%+v) = %q, want %q", tt.info, got, tt.want)
			}
		})
	}
}

func TestParseConfig_VersionFlag(t *testing.T) {
	t.Parallel()

	emptyEnv := emptyLookupEnv
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "omitted defaults false", args: nil, want: false},
		{name: "version flag enables", args: []string{"--version"}, want: true},
		{name: "version explicit true", args: []string{"--version=true"}, want: true},
		{name: "version explicit false", args: []string{"--version=false"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := parseConfig(tt.args, emptyEnv)
			if err != nil {
				t.Fatalf("parseConfig(%v): %v", tt.args, err)
			}
			if cfg.showVersion != tt.want {
				t.Fatalf("cfg.showVersion = %v, want %v", cfg.showVersion, tt.want)
			}
		})
	}
}

func TestRun_VersionFlagExitsBeforeStoreAndHealthInit(t *testing.T) {
	t.Parallel()

	emptyEnv := emptyLookupEnv

	t.Run("does not create sqlite file or start health server", func(t *testing.T) {
		t.Parallel()

		dbPath := filepath.Join(t.TempDir(), "nested-missing", "should-not-exist.db")
		readyCh := make(chan string, 1)
		var out bytes.Buffer
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))

		err := runWithBuildInfo(
			t.Context(),
			[]string{
				"--version",
				"--store-driver=sqlite",
				"--store-dsn=" + dbPath,
				"--health-addr=127.0.0.1:0",
			},
			emptyEnv,
			&out,
			logger,
			currentBuildInfo(),
			readyCh,
		)
		if err != nil {
			t.Fatalf("runWithBuildInfo(--version) err = %v, want nil", err)
		}
		if got, want := out.String(), formatVersion()+"\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
		if _, statErr := os.Stat(dbPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected sqlite file %q not to be created, stat err = %v", dbPath, statErr)
		}
		if len(readyCh) != 0 {
			t.Fatalf("expected health server not to start on --version, readyCh len = %d", len(readyCh))
		}
	})

	t.Run("short circuits before invalid store driver validation", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		custom := buildInfo{version: "v1.2.3", commit: "deadbeef", buildDate: "2026-12-01T00:00:00Z"}

		err := runWithBuildInfo(
			t.Context(),
			[]string{"--version", "--store-driver=postgres", "--store-dsn="},
			emptyEnv,
			&out,
			logger,
			custom,
			nil,
		)
		if err != nil {
			t.Fatalf("runWithBuildInfo(--version, bogus store) err = %v, want nil", err)
		}
		if got, want := out.String(), "qkmj v1.2.3 (commit=deadbeef, built=2026-12-01T00:00:00Z)\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("run writes default version to injected stdout", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		if err := run(t.Context(), []string{"--version"}, emptyEnv, &out, logger); err != nil {
			t.Fatalf("run(--version) err = %v, want nil", err)
		}
		if got, want := out.String(), formatVersion()+"\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("nil stdout writer falls back safely", func(t *testing.T) {
		t.Parallel()

		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		if err := run(t.Context(), []string{"--version"}, emptyEnv, nil, logger); err != nil {
			t.Fatalf("run(--version, nil stdout) err = %v, want nil", err)
		}
	})

	t.Run("write error is returned wrapped", func(t *testing.T) {
		t.Parallel()

		writeErr := errors.New("broken pipe")
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := run(t.Context(), []string{"--version"}, emptyEnv, failingWriter{err: writeErr}, logger)
		if !errors.Is(err, writeErr) {
			t.Fatalf("run(--version, failingWriter) err = %v, want errors.Is(_, %v)", err, writeErr)
		}
	})
}

func TestRunWithBuildInfo_CustomVersionInHealthzAndStartupLog(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "custom-ver.db")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	custom := buildInfo{version: "v0.9.0-test", commit: "abc1234", buildDate: "2026-12-01T00:00:00Z"}

	readyCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWithBuildInfo(ctx, []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--node-name=ver-node",
			"--ssh-addr=127.0.0.1:0",
			"--web-addr=127.0.0.1:0",
			"--health-addr=127.0.0.1:0",
		}, emptyLookupEnv, io.Discard, logger, custom, readyCh)
	}()

	var boundAddr string
	select {
	case boundAddr = <-readyCh:
	case err := <-errCh:
		t.Fatalf("runWithBuildInfo exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for qkmj startup")
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+boundAddr+"/healthz", http.NoBody)
	if err != nil {
		t.Fatalf("build healthz request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	if payload["status"] != "ok" ||
		payload["version"] != "v0.9.0-test" ||
		payload["node"] != "ver-node" ||
		payload["driver"] != "sqlite" ||
		payload["ai"] != "disabled" {
		t.Fatalf("/healthz payload = %+v", payload)
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("runWithBuildInfo shutdown err = %v", err)
	}
	if !strings.Contains(logBuf.String(), "version=v0.9.0-test") {
		t.Fatalf("startup log missing version=v0.9.0-test: %s", logBuf.String())
	}
}

func emptyLookupEnv(string) (string, bool) { return "", false }

func mapLookupEnv(m map[string]string) envLookupFunc {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestParseConfig_MaxBotsAndChatModelDisable(t *testing.T) {
	t.Parallel()

	t.Run("max_bots default, env, flag override, and zero", func(t *testing.T) {
		t.Parallel()

		cfgDef, err := parseConfig(nil, emptyLookupEnv)
		if err != nil {
			t.Fatalf("parseConfig(default): %v", err)
		}
		if cfgDef.maxBots != bot.DefaultMaxBots {
			t.Fatalf("default maxBots = %d, want %d", cfgDef.maxBots, bot.DefaultMaxBots)
		}

		cfgEnv, err := parseConfig(nil, mapLookupEnv(map[string]string{"QKMJ_MAX_BOTS": "3"}))
		if err != nil {
			t.Fatalf("parseConfig(env=3): %v", err)
		}
		if cfgEnv.maxBots != 3 {
			t.Fatalf("env maxBots = %d, want 3", cfgEnv.maxBots)
		}

		cfgFlag, err := parseConfig([]string{"--max-bots=2"}, mapLookupEnv(map[string]string{"QKMJ_MAX_BOTS": "3"}))
		if err != nil {
			t.Fatalf("parseConfig(flag=2): %v", err)
		}
		if cfgFlag.maxBots != 2 {
			t.Fatalf("flag maxBots = %d, want 2", cfgFlag.maxBots)
		}

		cfgZero, err := parseConfig(nil, mapLookupEnv(map[string]string{"QKMJ_MAX_BOTS": "0"}))
		if err != nil {
			t.Fatalf("parseConfig(env=0): %v", err)
		}
		if cfgZero.maxBots != 0 {
			t.Fatalf("zero maxBots = %d, want 0", cfgZero.maxBots)
		}
	})

	t.Run("max_bots rejects invalid and out-of-range values", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
			env  map[string]string
		}{
			{name: "negative env", env: map[string]string{"QKMJ_MAX_BOTS": "-1"}},
			{name: "exceeds 10 env", env: map[string]string{"QKMJ_MAX_BOTS": "11"}},
			{name: "non-int env", env: map[string]string{"QKMJ_MAX_BOTS": "abc"}},
			{name: "negative flag", args: []string{"--max-bots=-1"}},
			{name: "exceeds 10 flag", args: []string{"--max-bots=11"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if _, err := parseConfig(tc.args, mapLookupEnv(tc.env)); err == nil {
					t.Fatalf("parseConfig(%v, %v) succeeded, want error", tc.args, tc.env)
				}
			})
		}
	})

	t.Run("chat_model LookupEnv distinguishes unset from explicitly empty", func(t *testing.T) {
		t.Parallel()

		// 1. Unset -> default gemini-3.8-flash.
		cfgUnset, err := parseConfig(nil, emptyLookupEnv)
		if err != nil {
			t.Fatalf("parseConfig(unset): %v", err)
		}
		if cfgUnset.geminiChatModel != bot.DefaultChatModel {
			t.Fatalf("unset chatModel = %q, want %q", cfgUnset.geminiChatModel, bot.DefaultChatModel)
		}

		// 2. Explicitly empty or whitespace env -> empty (chat disabled).
		for _, raw := range []string{"", "   "} {
			cfgEmpty, err := parseConfig(nil, mapLookupEnv(map[string]string{"QKMJ_GEMINI_CHAT_MODEL": raw}))
			if err != nil {
				t.Fatalf("parseConfig(env=%q): %v", raw, err)
			}
			if cfgEmpty.geminiChatModel != "" {
				t.Fatalf("explicit empty env (%q) chatModel = %q, want empty", raw, cfgEmpty.geminiChatModel)
			}
		}

		// 3. Empty env overridden by non-empty flag -> flag wins (chat enabled).
		cfgFlagEnable, err := parseConfig(
			[]string{"--gemini-chat-model=gemini-2.5-flash"},
			mapLookupEnv(map[string]string{"QKMJ_GEMINI_CHAT_MODEL": ""}),
		)
		if err != nil {
			t.Fatalf("parseConfig(flag override enable): %v", err)
		}
		if cfgFlagEnable.geminiChatModel != "gemini-2.5-flash" {
			t.Fatalf("flag override chatModel = %q, want gemini-2.5-flash", cfgFlagEnable.geminiChatModel)
		}

		// 4. Default/non-empty env overridden by empty flag -> flag wins (chat disabled).
		cfgFlagDisable, err := parseConfig(
			[]string{"--gemini-chat-model="},
			mapLookupEnv(map[string]string{"QKMJ_GEMINI_CHAT_MODEL": "gemini-3.8-flash"}),
		)
		if err != nil {
			t.Fatalf("parseConfig(flag override disable): %v", err)
		}
		if cfgFlagDisable.geminiChatModel != "" {
			t.Fatalf("flag disable chatModel = %q, want empty", cfgFlagDisable.geminiChatModel)
		}
	})
}

func TestRuntime_MaxBotsAndDisabledChatModel(t *testing.T) {
	t.Parallel()

	t.Run("max_bots=0 disables AI even when GEMINI_API_KEY is configured and /healthz reports disabled", func(t *testing.T) {
		t.Parallel()

		dbPath := filepath.Join(t.TempDir(), "maxbots0.db")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		readyCh := make(chan string, 1)
		errCh := make(chan error, 1)
		go func() {
			errCh <- runWithReady(ctx, []string{
				"--store-driver=sqlite",
				"--store-dsn=" + dbPath,
				"--node-name=zero-bot-node",
				"--ssh-addr=",
				"--web-addr=",
				"--health-addr=127.0.0.1:0",
			}, mapLookupEnv(map[string]string{
				"GEMINI_API_KEY": "secret-key",
				"QKMJ_MAX_BOTS":  "0",
			}), logger, readyCh)
		}()

		var boundAddr string
		select {
		case boundAddr = <-readyCh:
		case err := <-errCh:
			t.Fatalf("runWithReady exited early: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for health endpoint")
		}

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+boundAddr+"/healthz", http.NoBody)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /healthz: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var payload map[string]string
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode /healthz: %v", err)
		}
		if payload["ai"] != "disabled" {
			t.Fatalf("/healthz ai = %q, want disabled (payload=%+v)", payload["ai"], payload)
		}

		cancel()
		if err := <-errCh; err != nil {
			t.Fatalf("shutdown err = %v", err)
		}
		if !strings.Contains(logBuf.String(), "qkmj ai disabled") {
			t.Fatalf("expected ai disabled log, got: %s", logBuf.String())
		}
	})

	t.Run("max_bots=2 caps Google AI pool to 2 concurrent bots and empty chat model logs chat_enabled=false", func(t *testing.T) {
		t.Parallel()

		st, err := store.OpenSQLite(t.Context(), ":memory:")
		if err != nil {
			t.Fatalf("OpenSQLite: %v", err)
		}
		defer func() { _ = st.Close() }()

		cfg, err := parseConfig(nil, mapLookupEnv(map[string]string{
			"GEMINI_API_KEY":         "secret-key",
			"QKMJ_MAX_BOTS":          "2",
			"QKMJ_GEMINI_CHAT_MODEL": "",
		}))
		if err != nil {
			t.Fatalf("parseConfig: %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		factory, enabled, err := initBotPool(t.Context(), cfg, st, 10, logger)
		if err != nil {
			t.Fatalf("initBotPool: %v", err)
		}
		if !enabled || factory == nil {
			t.Fatalf("initBotPool = (enabled=%v, factory=%v), want true and non-nil", enabled, factory)
		}

		h1, err := factory.AcquireBot(t.Context(), "tbl", nil)
		if err != nil {
			t.Fatalf("1st AcquireBot: %v", err)
		}
		defer factory.ReleaseBot(h1)
		h2, err := factory.AcquireBot(t.Context(), "tbl", nil)
		if err != nil {
			t.Fatalf("2nd AcquireBot: %v", err)
		}
		defer factory.ReleaseBot(h2)
		if _, err := factory.AcquireBot(t.Context(), "tbl", nil); !errors.Is(err, bot.ErrNoAvailableBot) {
			t.Fatalf("3rd AcquireBot err = %v, want ErrNoAvailableBot", err)
		}

		logged := logBuf.String()
		if !strings.Contains(logged, "max_bots=2") || !strings.Contains(logged, "chat_enabled=false") {
			t.Fatalf("startup log missing max_bots=2 or chat_enabled=false: %s", logged)
		}
		if strings.Contains(logged, "secret-key") {
			t.Fatalf("startup log leaked API key: %s", logged)
		}
	})
}

func TestParseConfig_MOTDFile(t *testing.T) {
	t.Parallel()

	cfgDefault, err := parseConfig(nil, mapLookupEnv(nil))
	if err != nil {
		t.Fatalf("parseConfig(default): %v", err)
	}
	if cfgDefault.motdFile != "motd.txt" {
		t.Fatalf("default motdFile = %q, want %q", cfgDefault.motdFile, "motd.txt")
	}

	cfgEnv, err := parseConfig(nil, mapLookupEnv(map[string]string{"QKMJ_MOTD_FILE": "/etc/qkmj/motd.txt"}))
	if err != nil {
		t.Fatalf("parseConfig(env): %v", err)
	}
	if cfgEnv.motdFile != "/etc/qkmj/motd.txt" {
		t.Fatalf("env motdFile = %q, want %q", cfgEnv.motdFile, "/etc/qkmj/motd.txt")
	}

	cfgEnvEmpty, err := parseConfig(nil, mapLookupEnv(map[string]string{"QKMJ_MOTD_FILE": ""}))
	if err != nil {
		t.Fatalf("parseConfig(env empty): %v", err)
	}
	if cfgEnvEmpty.motdFile != "" {
		t.Fatalf("explicit empty env motdFile = %q, want empty", cfgEnvEmpty.motdFile)
	}

	cfgFlag, err := parseConfig([]string{"--motd-file=/tmp/custom.txt"}, mapLookupEnv(map[string]string{"QKMJ_MOTD_FILE": "/etc/qkmj/motd.txt"}))
	if err != nil {
		t.Fatalf("parseConfig(flag override): %v", err)
	}
	if cfgFlag.motdFile != "/tmp/custom.txt" {
		t.Fatalf("flag motdFile = %q, want %q", cfgFlag.motdFile, "/tmp/custom.txt")
	}
}

func TestFileMOTDProvider(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Empty path returns nil provider.
	if p := newFileMOTDProvider("", logger); p != nil {
		t.Fatal("expected nil provider for empty path")
	}

	motdPath := filepath.Join(t.TempDir(), "motd.txt")
	provider := newFileMOTDProvider(motdPath, logger)

	// Missing file returns nil safely.
	if got := provider(); got != nil {
		t.Fatalf("missing file returned %v, want nil", got)
	}

	// Write v1 and verify hot-reload.
	if err := os.WriteFile(motdPath, []byte("第一版公告\r\n\t縮排列\r\n\r\n"), 0o600); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	got1 := provider()
	if len(got1) != 2 || got1[0] != "第一版公告" || got1[1] != "  縮排列" {
		t.Fatalf("v1 = %#v, want [第一版公告, '  縮排列']", got1)
	}

	// Overwrite with v2 containing ESC / NUL control bytes and > 16 lines.
	var sb strings.Builder
	sb.WriteString("第二版公告\x1b[31m\x00測試\n")
	for range 20 {
		sb.WriteString("extra line\n")
	}
	if err := os.WriteFile(motdPath, []byte(sb.String()), 0o600); err != nil {
		t.Fatalf("write v2: %v", err)
	}
	got2 := provider()
	if len(got2) != maxMOTDLines {
		t.Fatalf("v2 len = %d, want %d", len(got2), maxMOTDLines)
	}
	if got2[0] != "第二版公告[31m測試" {
		t.Fatalf("v2[0] = %q, want control bytes stripped", got2[0])
	}

	// Oversized file (> 8 KiB) is bounded cleanly.
	if err := os.WriteFile(motdPath, []byte(strings.Repeat("A", maxMOTDBytes*2)), 0o600); err != nil {
		t.Fatalf("write oversized: %v", err)
	}
	got3 := provider()
	if len(got3) != 1 || len(got3[0]) != maxMOTDBytes {
		t.Fatalf("oversized len = (%d, %d), want (1, %d)", len(got3), len(got3[0]), maxMOTDBytes)
	}
}

func TestDefaultMOTDFile_FitsLobbyWidth(t *testing.T) {
	t.Parallel()

	provider := newFileMOTDProvider(filepath.Join("..", "..", defaultMOTDFile), slog.New(slog.NewTextHandler(io.Discard, nil)))
	got := provider()
	want := []string{
		"※ 本站為重製 QKMJ，原始碼與 QKMJ 發展史：",
		"https://github.com/gjchentw/go-qkmj",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("default motd.txt = %#v, want %#v", got, want)
	}
	for i, line := range got {
		for _, mode := range []tui.GlyphMode{tui.GlyphModeNarrow, tui.GlyphModeWide} {
			if w := tui.StringDisplayWidth(line, mode); w > tui.LobbyMsgW {
				t.Fatalf("motd.txt line[%d] width (%v) = %d, exceeds %d: %q", i, mode, w, tui.LobbyMsgW, line)
			}
		}
	}
}

func TestParseConfig_BotThinkScaleAndWiring(t *testing.T) {
	t.Parallel()

	t.Run("default, env override, flag override, and zero", func(t *testing.T) {
		t.Parallel()

		cfgDefault, err := parseConfig(nil, emptyLookupEnv)
		if err != nil {
			t.Fatalf("parseConfig(default): %v", err)
		}
		if cfgDefault.botThinkScale != bot.DefaultThinkScale {
			t.Fatalf("default botThinkScale = %v, want %v", cfgDefault.botThinkScale, bot.DefaultThinkScale)
		}

		envFn := mapLookupEnv(map[string]string{"QKMJ_BOT_THINK_SCALE": "0.5"})
		cfgEnv, err := parseConfig(nil, envFn)
		if err != nil {
			t.Fatalf("parseConfig(env): %v", err)
		}
		if cfgEnv.botThinkScale != 0.5 {
			t.Fatalf("env botThinkScale = %v, want 0.5", cfgEnv.botThinkScale)
		}

		cfgFlag, err := parseConfig([]string{"--bot-think-scale=1.5"}, envFn)
		if err != nil {
			t.Fatalf("parseConfig(flag): %v", err)
		}
		if cfgFlag.botThinkScale != 1.5 {
			t.Fatalf("flag botThinkScale = %v, want 1.5", cfgFlag.botThinkScale)
		}

		cfgZero, err := parseConfig([]string{"--bot-think-scale=0"}, envFn)
		if err != nil {
			t.Fatalf("parseConfig(zero): %v", err)
		}
		if cfgZero.botThinkScale != 0 {
			t.Fatalf("zero botThinkScale = %v, want 0", cfgZero.botThinkScale)
		}
	})

	invalidCases := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{name: "negative env", env: map[string]string{"QKMJ_BOT_THINK_SCALE": "-0.1"}},
		{name: "above max env", env: map[string]string{"QKMJ_BOT_THINK_SCALE": "3.1"}},
		{name: "NaN env", env: map[string]string{"QKMJ_BOT_THINK_SCALE": "NaN"}},
		{name: "Inf env", env: map[string]string{"QKMJ_BOT_THINK_SCALE": "Inf"}},
		{name: "non-numeric env", env: map[string]string{"QKMJ_BOT_THINK_SCALE": "abc"}},
		{name: "negative flag", args: []string{"--bot-think-scale=-0.5"}},
		{name: "above max flag", args: []string{"--bot-think-scale=3.5"}},
		{name: "NaN flag", args: []string{"--bot-think-scale=NaN"}},
		{name: "Inf flag", args: []string{"--bot-think-scale=+Inf"}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := parseConfig(tc.args, mapLookupEnv(tc.env)); err == nil {
				t.Fatalf("parseConfig(%v, %v) succeeded, want validation error", tc.args, tc.env)
			}
		})
	}

	t.Run("initAI logs think_scale and local bot factory wires think_scale", func(t *testing.T) {
		t.Parallel()
		st, err := store.OpenSQLite(t.Context(), ":memory:")
		if err != nil {
			t.Fatalf("OpenSQLite: %v", err)
		}
		defer func() { _ = st.Close() }()

		cfg, err := parseConfig(
			[]string{"--bot-think-scale=0.75"},
			mapLookupEnv(map[string]string{"GEMINI_API_KEY": "test-key"}),
		)
		if err != nil {
			t.Fatalf("parseConfig: %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		factory, enabled, err := initAI(t.Context(), cfg, st, 10, logger)
		if err != nil || !enabled || factory == nil {
			t.Fatalf("initAI = (%v, %v, %v), want enabled non-nil factory", factory, enabled, err)
		}
		if !strings.Contains(logBuf.String(), "think_scale=0.75") {
			t.Fatalf("initAI log missing think_scale=0.75: %s", logBuf.String())
		}

		localFactory, err := buildLocalBotFactory(t.Context(), cfg.maxBots, cfg.botThinkScale, st, logger)
		if err != nil || localFactory == nil {
			t.Fatalf("buildLocalBotFactory = (%v, %v), want non-nil", localFactory, err)
		}
		h, err := localFactory.AcquireBot(t.Context(), "tbl-local", nil)
		if err != nil {
			t.Fatalf("AcquireBot(local): %v", err)
		}
		localFactory.ReleaseBot(h)
	})
}
