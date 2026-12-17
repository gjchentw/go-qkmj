package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/store"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

func TestParseConfig_LocalTUIFlag(t *testing.T) {
	t.Parallel()

	cfg, err := parseConfig([]string{"--local-tui", "--store-dsn=:memory:"}, emptyLookupEnv)
	if err != nil {
		t.Fatalf("parseConfig(--local-tui): %v", err)
	}
	if !cfg.localTUI || cfg.storeDSN != ":memory:" {
		t.Fatalf("cfg = %+v, want localTUI=true storeDSN=:memory:", cfg)
	}
}

func TestRun_LocalTUIFallbackHeuristicAIAndGracefulShutdown(t *testing.T) {
	t.Parallel()

	var (
		capturedLobby *lobby.Lobby
		capturedModel *tui.Model
	)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	err := runWithHooks(
		t.Context(),
		[]string{
			"--local-tui",
			"--store-driver=sqlite",
			"--store-dsn=:memory:",
			"--node-name=local-demo",
		},
		mapLookupEnv(map[string]string{"NO_COLOR": "1"}),
		io.Discard,
		logger,
		currentBuildInfo(),
		startupHooks{
			runTUI: func(ctx context.Context, lb *lobby.Lobby, m *tui.Model) error {
				capturedLobby = lb
				capturedModel = m

				// Verify local Heuristic AI bot pool is wired even without GEMINI_API_KEY!
				alice, _, err := lb.Register(ctx, "Alice", "StrongPass123!")
				if err != nil {
					return err
				}
				if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
					return err
				}
				_ = expectLobbyEvent[lobby.TableAttachedEvent](t, alice.Events())
				_ = expectLobbyEvent[lobby.NoticeEvent](t, alice.Events())

				if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
					return err
				}
				if n := expectLobbyEvent[lobby.NoticeEvent](t, alice.Events()); n.IsError {
					t.Fatalf("expected local Heuristic AI /ai to succeed, got error %+v", n)
				}
				return nil
			},
		},
	)
	if err != nil {
		t.Fatalf("runWithHooks(--local-tui): %v", err)
	}
	if capturedLobby == nil || capturedModel == nil {
		t.Fatal("expected runTUI hook to receive live Lobby and tui.Model")
	}
	select {
	case <-capturedLobby.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("expected Lobby.Done() closed cleanly after --local-tui exits")
	}
}

func TestRunLocalTUI_DeferredCloseAndCleanCancelExit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	lb, err := lobby.NewLobby(ctx, newStoreAdapter(st), lobby.WithNodeName("local-close-node"), lobby.WithLogger(logger))
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	// Drive login through the tui.Model inside runner, then return context.Canceled without /quit.
	err = runLocalTUI(ctx, lb, "v-test", nil, emptyLookupEnv, logger, func(_ context.Context, _ *lobby.Lobby, m *tui.Model) error {
		driveLocalTUIRegister(m, "LocalGuy", "SecretPass1!") //nolint:contextcheck // tea.Model.Update does not accept context.Context
		sum, sumErr := lb.Summary(ctx)
		if sumErr != nil || sum.OnlineCount != 1 {
			t.Fatalf("expected 1 online user after local TUI register, got sum=%+v err=%v", sum, sumErr)
		}
		return context.Canceled
	})
	if err != nil {
		t.Fatalf("runLocalTUI(context.Canceled) = %v, want nil", err)
	}

	sum, err := lb.Summary(ctx)
	if err != nil {
		t.Fatalf("lb.Summary after runLocalTUI: %v", err)
	}
	if sum.OnlineCount != 0 {
		t.Fatalf("OnlineCount after runLocalTUI exit = %d, want 0", sum.OnlineCount)
	}
}

func driveLocalTUIRegister(m *tui.Model, username, password string) {
	for _, ch := range username {
		m.Update(tea.KeyPressMsg(tea.Key{Text: string(ch)}))
	}
	_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if cmd != nil {
		m.Update(cmd())
	}
	m.Update(tea.KeyPressMsg(tea.Key{Text: "y"}))
	m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	for _, ch := range password {
		m.Update(tea.KeyPressMsg(tea.Key{Text: string(ch)}))
	}
	m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	for _, ch := range password {
		m.Update(tea.KeyPressMsg(tea.Key{Text: string(ch)}))
	}
	_, regCmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if regCmd != nil {
		m.Update(regCmd())
	}
}

func TestRun_LocalTUI_MaxBotsCapAndZeroDisable(t *testing.T) {
	t.Parallel()

	t.Run("max_bots=0 disables local heuristic AI pool", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := runWithHooks(
			t.Context(),
			[]string{"--local-tui", "--store-driver=sqlite", "--store-dsn=:memory:", "--max-bots=0"},
			emptyLookupEnv,
			io.Discard,
			logger,
			currentBuildInfo(),
			startupHooks{
				runTUI: func(ctx context.Context, lb *lobby.Lobby, _ *tui.Model) error {
					alice, _, err := lb.Register(ctx, "Alice", "StrongPass123!")
					if err != nil {
						return err
					}
					if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
						return err
					}
					_ = expectLobbyEvent[lobby.TableAttachedEvent](t, alice.Events())
					_ = expectLobbyEvent[lobby.NoticeEvent](t, alice.Events())

					if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
						return err
					}
					if n := expectLobbyEvent[lobby.NoticeEvent](t, alice.Events()); !n.IsError {
						t.Fatalf("expected /ai error when --max-bots=0, got %+v", n)
					}
					return nil
				},
			},
		)
		if err != nil {
			t.Fatalf("runWithHooks(--local-tui --max-bots=0): %v", err)
		}
	})

	t.Run("max_bots=2 allows two bots and rejects third /ai", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		err := runWithHooks(
			t.Context(),
			[]string{"--local-tui", "--store-driver=sqlite", "--store-dsn=:memory:", "--max-bots=2"},
			emptyLookupEnv,
			io.Discard,
			logger,
			currentBuildInfo(),
			startupHooks{
				runTUI: func(ctx context.Context, lb *lobby.Lobby, _ *tui.Model) error {
					alice, _, err := lb.Register(ctx, "Alice", "StrongPass123!")
					if err != nil {
						return err
					}
					if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
						return err
					}
					_ = expectLobbyEvent[lobby.TableAttachedEvent](t, alice.Events())
					_ = expectLobbyEvent[lobby.NoticeEvent](t, alice.Events())

					for i := range 2 {
						if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
							return err
						}
						if n := expectLobbyEvent[lobby.NoticeEvent](t, alice.Events()); n.IsError {
							t.Fatalf("/ai #%d failed unexpectedly: %+v", i+1, n)
						}
					}
					if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
						return err
					}
					if n := expectLobbyEvent[lobby.NoticeEvent](t, alice.Events()); !n.IsError {
						t.Fatalf("expected 3rd /ai error at --max-bots=2, got %+v", n)
					}
					return nil
				},
			},
		)
		if err != nil {
			t.Fatalf("runWithHooks(--local-tui --max-bots=2): %v", err)
		}
	})
}
