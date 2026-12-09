package bot

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/table"
)

func sampleBotAccounts(n int) []table.PlayerIdentity {
	out := make([]table.PlayerIdentity, n)
	for i := range n {
		out[i] = table.PlayerIdentity{
			Username: fmt.Sprintf("QKMJ%d", i),
			Balance:  20000,
			IsBot:    true,
		}
	}
	return out
}

func TestPool_AcquireReleaseExhaustionAndBalanceRefresh(t *testing.T) {
	t.Parallel()

	// Validation: nil policy or empty accounts rejected.
	if _, err := NewPool(nil, NewHeuristicPolicy()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty accounts err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewPool(sampleBotAccounts(2), nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil policy err = %v, want ErrInvalidConfig", err)
	}

	refreshedBalance := 25000
	loader := func(context.Context) ([]table.PlayerIdentity, error) {
		return []table.PlayerIdentity{
			{Username: "QKMJ0", Balance: refreshedBalance, IsBot: true},
			{Username: "QKMJ1", Balance: refreshedBalance, IsBot: true},
		}, nil
	}

	pool, err := NewPool(
		sampleBotAccounts(2),
		NewHeuristicPolicy(),
		WithAccountLoader(loader),
	)
	if err != nil {
		t.Fatalf("NewPool() err = %v", err)
	}

	b1, err := pool.AcquireBot(t.Context(), "tbl-1", []string{"QKMJ0"})
	if err != nil {
		t.Fatalf("AcquireBot(1) err = %v", err)
	}
	if b1.Identity().Username != "QKMJ1" {
		t.Fatalf("got %q, want QKMJ1 (excluded QKMJ0)", b1.Identity().Username)
	}
	if b1.Identity().Balance != refreshedBalance {
		t.Fatalf("balance = %d, want refreshed %d", b1.Identity().Balance, refreshedBalance)
	}

	b2, err := pool.AcquireBot(t.Context(), "tbl-1", nil)
	if err != nil {
		t.Fatalf("AcquireBot(2) err = %v", err)
	}
	if b2.Identity().Username != "QKMJ0" {
		t.Fatalf("got %q, want QKMJ0", b2.Identity().Username)
	}

	// Exhausted pool returns ErrNoAvailableBot.
	if _, err := pool.AcquireBot(t.Context(), "tbl-1", nil); !errors.Is(err, ErrNoAvailableBot) {
		t.Fatalf("exhausted pool err = %v, want ErrNoAvailableBot", err)
	}

	// Release b1 and re-acquire cleanly.
	pool.ReleaseBot(b1)
	b3, err := pool.AcquireBot(t.Context(), "tbl-1", nil)
	if err != nil {
		t.Fatalf("re-acquire after release err = %v", err)
	}
	if b3.Identity().Username != "QKMJ1" {
		t.Fatalf("re-acquired %q, want QKMJ1", b3.Identity().Username)
	}
	pool.ReleaseBot(b2)
	pool.ReleaseBot(b3)
	pool.ReleaseBot(nil)
}

func TestPool_ValidationNewGooglePoolAndEdgeCases(t *testing.T) {
	t.Parallel()

	// Pool option & account validation.
	if _, err := NewPool(sampleBotAccounts(1), NewHeuristicPolicy(), nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil pool opt err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewPool(sampleBotAccounts(1), NewHeuristicPolicy(), WithPoolBotOptions(nil)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil bot opt err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewPool(sampleBotAccounts(1), NewHeuristicPolicy(), WithPoolLogger(nil)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("nil logger err = %v, want ErrInvalidConfig", err)
	}
	dup := []table.PlayerIdentity{
		{Username: "QKMJ0", Balance: 20000, IsBot: true},
		{Username: "qkmj0", Balance: 20000, IsBot: true},
	}
	if _, err := NewPool(dup, NewHeuristicPolicy()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("duplicate account err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewPool([]table.PlayerIdentity{{Username: "", Balance: 0, IsBot: true}}, NewHeuristicPolicy()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid account err = %v, want ErrInvalidConfig", err)
	}

	// NewGooglePool rejects empty API key with ErrAINotConfigured and succeeds with valid key.
	if _, _, err := NewGooglePool("", sampleBotAccounts(2), nil); !errors.Is(err, ErrAINotConfigured) {
		t.Fatalf("NewGooglePool(empty) err = %v, want ErrAINotConfigured", err)
	}
	gPool, gClient, err := NewGooglePool("valid-key", sampleBotAccounts(2), nil)
	if err != nil || gPool == nil || gClient == nil {
		t.Fatalf("NewGooglePool(valid) = (%v, %v, %v)", gPool, gClient, err)
	}

	// AccountLoader error falls back cleanly to cached balance; canceled ctx fails AcquireBot.
	pool, err := NewPool(
		sampleBotAccounts(1),
		NewHeuristicPolicy(),
		WithAccountLoader(func(context.Context) ([]table.PlayerIdentity, error) {
			return nil, errors.New("temporary db hiccup")
		}),
	)
	if err != nil {
		t.Fatalf("NewPool() err = %v", err)
	}
	b, err := pool.AcquireBot(t.Context(), "tbl", nil)
	if err != nil || b.Identity().Balance != 20000 {
		t.Fatalf("AcquireBot fallback = (%v, %v)", b, err)
	}
	pool.ReleaseBot(b)

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := pool.AcquireBot(canceledCtx, "tbl", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("AcquireBot(canceled) err = %v, want context.Canceled", err)
	}
}

type recordingSettler struct {
	mu      sync.Mutex
	settled []table.SettlementRequest
}

func (r *recordingSettler) SettleHand(_ context.Context, req table.SettlementRequest) (table.SettlementResult, error) {
	r.mu.Lock()
	r.settled = append(r.settled, req)
	r.mu.Unlock()
	return table.SettlementResult{}, nil
}

func (r *recordingSettler) RecordAbandonedHand(_ context.Context, _ string) error {
	return nil
}

func (r *recordingSettler) Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.settled)
}

func TestPool_RealTableIntegration_MultiHandMatchWithGoogleClient(t *testing.T) {
	t.Parallel()

	// Simulated Google AI API server returning 429 for decisions (testing live heuristic fallback)
	// and a cheerful self-deprecating line for Gemini 3.8 Flash banter.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1beta/decisions" {
			http.Error(w, "simulated 429 burst", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"這局手氣有點迷，大家手下留情哈哈"}]}}]}`)); err != nil {
			t.Errorf("write banter response: %v", err)
		}
	}))
	defer srv.Close()

	client, err := NewGoogleClient("test-integration-key",
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithDecisionTimeout(500*time.Millisecond),
		WithChatTimeout(500*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewGoogleClient() err = %v", err)
	}

	pool, err := NewPool(
		sampleBotAccounts(10),
		client,
		WithPoolBotOptions(
			WithBanterGenerator(client),
			WithBanterCooldown(0),
			WithBanterProbability(1.0),
			WithBotReplyProbability(1.0),
			WithBotReplyDelay(0),
			WithMaxBanterPerHand(1),
		),
	)
	if err != nil {
		t.Fatalf("NewPool() err = %v", err)
	}

	// Table without BotFactory must fail AddBot cleanly with ErrBotFactoryNotConfigured.
	tblNoAI, _, err := table.NewTable(
		t.Context(),
		"tbl-no-ai",
		table.PlayerIdentity{Username: "alice", Balance: 20000},
		rand.NewPCG(1, 2),
	)
	if err != nil {
		t.Fatalf("NewTable(no-ai) err = %v", err)
	}
	if _, err := tblNoAI.AddBot(t.Context(), "alice"); !errors.Is(err, table.ErrBotFactoryNotConfigured) {
		t.Fatalf("AddBot without factory err = %v, want ErrBotFactoryNotConfigured", err)
	}
	tblNoAI.Close()

	// Real 4-seat Table: 1 human (driven by Bot harness on Seat1) + 3 Pool AI bots (Seat2..Seat4).
	settler := &recordingSettler{}
	tbl, hostSess, err := table.NewTable(
		t.Context(),
		"tbl-ai-match",
		table.PlayerIdentity{Username: "alice", Balance: 20000},
		rand.NewPCG(42, 99),
		table.WithBotFactory(pool),
		table.WithHandSettler(settler),
	)
	if err != nil {
		t.Fatalf("NewTable() err = %v", err)
	}
	defer tbl.Close()

	// Drive human host via a local heuristic driver over the exact same public Player + SubmitAction interfaces.
	hostDriver, err := NewBot(
		table.PlayerIdentity{Username: "alice", Balance: 20000},
		NewHeuristicPolicy(),
	)
	if err != nil {
		t.Fatalf("NewBot(hostDriver) err = %v", err)
	}
	hostDriver.Start(hostSess, tbl)
	defer hostDriver.Stop()

	// Host summons 3 AI bots -> 4th seat auto-starts match!
	seenBots := make(map[string]bool)
	for i := range 3 {
		seatSum, addErr := tbl.AddBot(t.Context(), "alice")
		if addErr != nil {
			t.Fatalf("AddBot(%d) err = %v", i+1, addErr)
		}
		if seenBots[seatSum.Username] {
			t.Fatalf("duplicate bot seated: %q", seatSum.Username)
		}
		seenBots[seatSum.Username] = true
	}

	// Wait for at least 2 full hands to complete and settle synchronously!
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if settler.Count() >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if settler.Count() < 2 {
		t.Fatalf("expected >= 2 settled hands in real 4-seat match, got %d", settler.Count())
	}

	// Cleanly close table -> all 3 bots stop and return to pool.
	tbl.Close()
	hostDriver.Stop()

	if got := pool.InUseCount(); got != 0 {
		t.Fatalf("expected 0 bots still in use after table close, got %d", got)
	}
}
