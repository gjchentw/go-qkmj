package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/bot"
	"github.com/gjchentw/go-qkmj/internal/store"
)

func TestParseConfig_BotPersonasFileFlagAndEnvPriority(t *testing.T) {
	t.Parallel()

	cfgDefault, err := parseConfig(nil, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(default): %v", err)
	}
	if cfgDefault.botPersonasFile != "" {
		t.Fatalf("default botPersonasFile = %q, want empty", cfgDefault.botPersonasFile)
	}

	envFn := mapLookupEnv(map[string]string{
		"QKMJ_BOT_PERSONAS_FILE": " /etc/qkmj/env-personas.yaml ",
	})
	cfgEnv, err := parseConfig(nil, envFn)
	if err != nil {
		t.Fatalf("parseConfig(env): %v", err)
	}
	if cfgEnv.botPersonasFile != "/etc/qkmj/env-personas.yaml" {
		t.Fatalf("env botPersonasFile = %q, want /etc/qkmj/env-personas.yaml", cfgEnv.botPersonasFile)
	}

	cfgFlag, err := parseConfig([]string{"--bot-personas-file=/etc/qkmj/flag-personas.yaml"}, envFn)
	if err != nil {
		t.Fatalf("parseConfig(flag): %v", err)
	}
	if cfgFlag.botPersonasFile != "/etc/qkmj/flag-personas.yaml" {
		t.Fatalf("flag botPersonasFile = %q, want /etc/qkmj/flag-personas.yaml", cfgFlag.botPersonasFile)
	}
}

func TestFilePersonaProvider_ValidationJSONHotReloadAndFaultTolerance(t *testing.T) {
	t.Parallel()

	t.Run("startup fail-fast rejects missing, oversized, bad syntax, unknown fields, unknown bots, and >480 runes", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if _, err := newFilePersonaProvider(filepath.Join(dir, "missing.yaml"), slog.New(slog.DiscardHandler)); err == nil {
			t.Fatal("expected error for missing personas file")
		}

		oversizedPath := filepath.Join(dir, "oversized.yaml")
		if err := os.WriteFile(oversizedPath, bytes.Repeat([]byte("#"), maxBotPersonasFileBytes+10), 0o600); err != nil {
			t.Fatalf("write oversized: %v", err)
		}
		if _, err := newFilePersonaProvider(oversizedPath, slog.New(slog.DiscardHandler)); err == nil {
			t.Fatal("expected error for oversized personas file")
		}

		badFiles := []struct {
			name    string
			content string
		}{
			{
				name:    "invalid YAML syntax",
				content: "personas:\n  QKMJ0:\n    title: [unclosed\n",
			},
			{
				name:    "unknown top-level field",
				content: "unknown_root: true\npersonas:\n  QKMJ0:\n    title: 測試\n",
			},
			{
				name:    "unknown persona field typo speechStyle",
				content: "personas:\n  QKMJ0:\n    speechStyle: 寫錯欄位名\n",
			},
			{
				name:    "unknown bot username QKMJ10",
				content: "personas:\n  QKMJ10:\n    title: 幽靈玩家\n",
			},
			{
				name: "combined system prompt exceeds 480 runes",
				content: "personas:\n  QKMJ0:\n" +
					"    title: " + strings.Repeat("稱", bot.MaxPersonaTitleRunes) + "\n" +
					"    background: " + strings.Repeat("背", bot.MaxPersonaTraitRunes) + "\n" +
					"    personality: " + strings.Repeat("性", bot.MaxPersonaTraitRunes) + "\n" +
					"    speech_style: " + strings.Repeat("吻", bot.MaxPersonaTraitRunes) + "\n" +
					"    examples:\n      - " + strings.Repeat("例", bot.MaxPersonaExampleRunes) + "\n",
			},
		}

		for _, tc := range badFiles {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				p := filepath.Join(t.TempDir(), "personas.yaml")
				if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
					t.Fatalf("write %s: %v", tc.name, err)
				}
				if _, err := newFilePersonaProvider(p, slog.New(slog.DiscardHandler)); err == nil {
					t.Fatalf("newFilePersonaProvider(%s) succeeded, want error", tc.name)
				}
			})
		}
	})

	t.Run("supports JSON partial override natively", func(t *testing.T) {
		t.Parallel()

		p := filepath.Join(t.TempDir(), "personas.json")
		raw := `{"personas":{"QKMJ3":{"title":"巷口熱炒主廚","talkativeness":1.5}}}`
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatalf("write json: %v", err)
		}
		prov, err := newFilePersonaProvider(p, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatalf("newFilePersonaProvider(json): %v", err)
		}
		got := prov.Resolve("QKMJ3")
		base := bot.PersonaFor("QKMJ3")
		if got.Title != "巷口熱炒主廚" || got.Talkativeness != 1.5 || got.Background != base.Background {
			t.Fatalf("Resolve(QKMJ3) = %+v, want partial override on top of %+v", got, base)
		}
	})

	t.Run("hot-reloads valid updates and preserves last-known-good with warning on corrupt edit", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		p := filepath.Join(dir, "personas.yaml")
		v1 := "personas:\n  QKMJ0:\n    title: 第一版軍師\n    talkativeness: 0.9\n"
		if err := os.WriteFile(p, []byte(v1), 0o600); err != nil {
			t.Fatalf("write v1: %v", err)
		}

		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
		prov, err := newFilePersonaProvider(p, logger)
		if err != nil {
			t.Fatalf("newFilePersonaProvider(v1): %v", err)
		}
		if got := prov.Resolve("QKMJ0"); got.Title != "第一版軍師" || got.Talkativeness != 0.9 {
			t.Fatalf("v1 Resolve(QKMJ0) = %+v", got)
		}

		// Atomic rename swap (simulating vim/sed) with updated content.
		tmp := filepath.Join(dir, "personas.yaml.tmp")
		v2 := "personas:\n  QKMJ0:\n    title: 第二版牌王\n    talkativeness: 1.4\n"
		if err := os.WriteFile(tmp, []byte(v2), 0o600); err != nil {
			t.Fatalf("write v2 tmp: %v", err)
		}
		future := time.Now().Add(2 * time.Second)
		if err := os.Chtimes(tmp, future, future); err != nil {
			t.Fatalf("chtimes v2 tmp: %v", err)
		}
		if err := os.Rename(tmp, p); err != nil {
			t.Fatalf("rename v2: %v", err)
		}

		if got := prov.Resolve("QKMJ0"); got.Title != "第二版牌王" || got.Talkativeness != 1.4 {
			t.Fatalf("v2 Resolve(QKMJ0) = %+v, want hot-reloaded 第二版牌王 / 1.4", got)
		}

		// Corrupt file after startup: must log warning and keep v2 (last-known-good).
		if err := os.WriteFile(p, []byte("personas:\n  QKMJ0:\n    badField: oops\n"), 0o600); err != nil {
			t.Fatalf("write bad v3: %v", err)
		}
		future2 := future.Add(2 * time.Second)
		if err := os.Chtimes(p, future2, future2); err != nil {
			t.Fatalf("chtimes v3: %v", err)
		}

		if got := prov.Resolve("QKMJ0"); got.Title != "第二版牌王" || got.Talkativeness != 1.4 {
			t.Fatalf("after corrupt edit Resolve(QKMJ0) = %+v, want last-known-good 第二版牌王", got)
		}
		if !strings.Contains(logBuf.String(), "level=WARN") {
			t.Fatalf("expected WARN log after corrupt reload, got: %q", logBuf.String())
		}
	})
}

func TestInitRuntime_BotPersonasFailFastWithoutAPIKeyAndLocalPoolHotReload(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	// Fail-fast even when GEMINI_API_KEY is empty.
	badPath := filepath.Join(t.TempDir(), "bad-personas.yaml")
	if err := os.WriteFile(badPath, []byte("personas:\n  QKMJ99:\n    title: 錯誤\n"), 0o600); err != nil {
		t.Fatalf("write bad personas: %v", err)
	}
	cfg, err := parseConfig([]string{
		"--store-driver=sqlite",
		"--store-dsn=:memory:",
		"--bot-personas-file=" + badPath,
	}, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(): %v", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, err := setupRuntime(runCtx, cfg, cancel, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("setupRuntime() succeeded with invalid --bot-personas-file and empty GEMINI_API_KEY, want fail-fast error")
	}

	// Verify local bot factory resolves personas via provider on AcquireBot.
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite(): %v", err)
	}
	defer func() { _ = st.Close() }()

	goodPath := filepath.Join(t.TempDir(), "good-personas.yaml")
	if err := os.WriteFile(goodPath, []byte("personas:\n  QKMJ0:\n    title: 本地測試雀聖\n"), 0o600); err != nil {
		t.Fatalf("write good personas: %v", err)
	}
	localCfg, err := parseConfig([]string{
		"--local-tui",
		"--max-bots=1",
		"--bot-think-scale=0",
		"--bot-personas-file=" + goodPath,
	}, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(local): %v", err)
	}
	factory, aiEnabled, err := initBotPool(ctx, localCfg, st, 10, slog.New(slog.DiscardHandler))
	if err != nil || !aiEnabled || factory == nil {
		t.Fatalf("initBotPool(local) = (%v, %v, %v), want enabled factory", factory, aiEnabled, err)
	}
	handle, err := factory.AcquireBot(ctx, "tbl-local", []string{"QKMJ1", "QKMJ2", "QKMJ3", "QKMJ4", "QKMJ5", "QKMJ6", "QKMJ7", "QKMJ8", "QKMJ9"})
	if err != nil {
		t.Fatalf("AcquireBot(QKMJ0): %v", err)
	}
	defer factory.ReleaseBot(handle)
	if handle.Identity().Username != "QKMJ0" {
		t.Fatalf("acquired username = %q, want QKMJ0", handle.Identity().Username)
	}

	// Verify Google pool path also succeeds with botPersonasFile and logs personas_file.
	var logBuf bytes.Buffer
	googleCfg, err := parseConfig([]string{
		"--gemini-api-key=test-key-secret",
		"--bot-personas-file=" + goodPath,
	}, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(google): %v", err)
	}
	gFactory, gEnabled, err := initBotPool(ctx, googleCfg, st, 10, slog.New(slog.NewTextHandler(&logBuf, nil)))
	if err != nil || !gEnabled || gFactory == nil {
		t.Fatalf("initBotPool(google) = (%v, %v, %v), want enabled factory", gFactory, gEnabled, err)
	}
	if !strings.Contains(logBuf.String(), "personas_file="+goodPath) {
		t.Fatalf("expected initAI log to contain personas_file=%s, got: %s", goodPath, logBuf.String())
	}
}

func TestExampleBotPersonasYAML_MatchesDefaultPersonas(t *testing.T) {
	t.Parallel()

	examplePath := filepath.Join("..", "..", "deploy", "bot-personas.example.yaml")
	prov, err := newFilePersonaProvider(examplePath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("newFilePersonaProvider(%s): %v", examplePath, err)
	}

	got := prov.Catalog().All()
	want := bot.DefaultPersonas()
	if len(got) != len(want) {
		t.Fatalf("len(example personas) = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Username != want[i].Username ||
			got[i].Title != want[i].Title ||
			got[i].Background != want[i].Background ||
			got[i].Personality != want[i].Personality ||
			got[i].SpeechStyle != want[i].SpeechStyle ||
			!slices.Equal(got[i].Examples, want[i].Examples) ||
			got[i].Talkativeness != want[i].Talkativeness {
			t.Fatalf("example persona[%d] (%s) mismatch:\n got=%+v\nwant=%+v", i, want[i].Username, got[i], want[i])
		}
	}
}
