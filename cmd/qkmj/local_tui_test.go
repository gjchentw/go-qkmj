package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/tui"
)

func TestParseConfig_LocalTUIFlag(t *testing.T) {
	t.Parallel()

	cfg, err := parseConfig([]string{"--local-tui", "--store-dsn=:memory:"}, func(string) string { return "" })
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
		func(k string) string {
			if k == "NO_COLOR" {
				return "1"
			}
			return ""
		},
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
