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
	envFn := func(k string) string { return envMap[k] }

	cfg, err := parseConfig(nil, envFn)
	if err != nil {
		t.Fatalf("parseConfig(env): %v", err)
	}
	if cfg.storeDriver != "rqlite" || cfg.nodeName != "env-node" || cfg.rqliteConsistency != "strong" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.geminiAPIKey != "env-gemini-key" || cfg.geminiDecisionModel != bot.DefaultDecisionModel || cfg.geminiChatModel != bot.DefaultChatModel {
		t.Fatalf("unexpected AI config: %+v", cfg)
	}

	// Flag overrides env.
	cfg2, err := parseConfig([]string{"--node-name=flag-node", "--store-driver=sqlite", "--store-dsn=:memory:"}, envFn)
	if err != nil {
		t.Fatalf("parseConfig(flags): %v", err)
	}
	if cfg2.nodeName != "flag-node" || cfg2.storeDriver != "sqlite" || cfg2.storeDSN != ":memory:" {
		t.Fatalf("cfg2 = %+v", cfg2)
	}

	// Empty env & flags generates a readable Docker-style random Node Name (adjective-noun).
	cfg3, err := parseConfig(nil, func(string) string { return "" })
	if err != nil {
		t.Fatalf("parseConfig(defaults): %v", err)
	}
	if !strings.Contains(cfg3.nodeName, "-") || len(cfg3.nodeName) < 5 {
		t.Fatalf("generated nodeName = %q, want Docker-style adjective-noun", cfg3.nodeName)
	}
	if cfg3.geminiAPIKey != "" {
		t.Fatalf("expected empty default geminiAPIKey, got %q", cfg3.geminiAPIKey)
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
		envFn := func(k string) string { return envMap[k] }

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
			envFn := func(k string) string { return tc.env[k] }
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
			func(k string) string {
				if k == "GEMINI_API_KEY" {
					return secretKey
				}
				return ""
			},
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
	cfgNoKey, err := parseConfig(nil, func(string) string { return "" })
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
	cfgWithKey, err := parseConfig(nil, func(k string) string {
		if k == "GEMINI_API_KEY" {
			return "test-gemini-key"
		}
		return ""
	})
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
		}, func(k string) string {
			if k == "GEMINI_API_KEY" {
				return secretKey
			}
			return ""
		}, logger, readyCh)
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
	err := run(t.Context(), []string{"--store-driver=postgres"}, func(string) string { return "" }, io.Discard, logger)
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

	emptyEnv := func(string) string { return "" }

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

	emptyEnv := func(string) string { return "" }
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

	emptyEnv := func(string) string { return "" }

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
		}, func(string) string { return "" }, io.Discard, logger, custom, readyCh)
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
