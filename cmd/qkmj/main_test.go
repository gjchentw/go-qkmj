package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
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
		"QKMJ_GEMINI_CHAT_MODEL":     "gemini-4-hydrogen",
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
	if payload["status"] != "ok" || payload["node"] != "test-node" || payload["driver"] != "sqlite" || payload["ai"] != "enabled" {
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

	if strings.Contains(logBuf.String(), secretKey) {
		t.Fatal("startup/shutdown logs leaked GEMINI_API_KEY")
	}
}

func TestRun_RejectsUnsupportedDriver(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err := run(t.Context(), []string{"--store-driver=postgres"}, func(string) string { return "" }, logger)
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
		if err := run(t.Context(), []string{"--nonexistent-flag=1"}, emptyEnv, logger); err == nil {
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
		}, emptyEnv, logger)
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
		}, emptyEnv, logger)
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
		}, emptyEnv, logger)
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
		}, emptyEnv, logger)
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
