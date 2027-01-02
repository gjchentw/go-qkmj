package bot

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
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
			WithThinkScale(0),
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
		WithThinkScale(0),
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

func TestPool_RandomSelectionOfFreeBots(t *testing.T) {
	t.Parallel()

	t.Run("nil RNG option fails validation", func(t *testing.T) {
		t.Parallel()
		if _, err := NewPool(sampleBotAccounts(2), NewHeuristicPolicy(), WithPoolRNG(nil)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("WithPoolRNG(nil) err = %v, want ErrInvalidConfig", err)
		}
	})

	t.Run("deterministic RNG selects non-sequentially without duplicates", func(t *testing.T) {
		t.Parallel()

		acquireOrder := func(seed1, seed2 uint64) []string {
			pool, err := NewPool(
				sampleBotAccounts(10),
				NewHeuristicPolicy(),
				WithPoolRNG(rand.NewPCG(seed1, seed2)),
			)
			if err != nil {
				t.Fatalf("NewPool(): %v", err)
			}
			got := make([]string, 0, 10)
			handles := make([]table.BotHandle, 0, 10)
			seen := make(map[string]bool, 10)
			for range 10 {
				h, acqErr := pool.AcquireBot(t.Context(), "tbl", nil)
				if acqErr != nil {
					t.Fatalf("AcquireBot(): %v", acqErr)
				}
				name := h.Identity().Username
				if seen[name] {
					t.Fatalf("duplicate bot %q acquired", name)
				}
				seen[name] = true
				got = append(got, name)
				handles = append(handles, h)
			}
			for _, h := range handles {
				pool.ReleaseBot(h)
			}
			return got
		}

		sequential := make([]string, 10)
		for i := range 10 {
			sequential[i] = fmt.Sprintf("QKMJ%d", i)
		}

		orderA := acquireOrder(42, 99)
		orderB := acquireOrder(123, 456)
		if slices.Equal(orderA, sequential) {
			t.Fatalf("expected non-sequential bot selection, got sequential %v", orderA)
		}
		if slices.Equal(orderA, orderB) {
			t.Fatalf("expected distinct RNG seeds to produce different orders, both got %v", orderA)
		}
	})

	t.Run("respects exclusions and re-includes released bots in random candidates", func(t *testing.T) {
		t.Parallel()

		pool, err := NewPool(
			sampleBotAccounts(10),
			NewHeuristicPolicy(),
			WithPoolRNG(rand.NewPCG(7, 13)),
		)
		if err != nil {
			t.Fatalf("NewPool(): %v", err)
		}

		excluded := []string{"QKMJ0", "QKMJ1", "QKMJ2", "QKMJ3", "QKMJ4", "QKMJ5", "QKMJ6"}
		allowed := map[string]bool{"QKMJ7": true, "QKMJ8": true, "QKMJ9": true}
		held := make([]table.BotHandle, 0, 3)
		for range 3 {
			h, acqErr := pool.AcquireBot(t.Context(), "tbl", excluded)
			if acqErr != nil {
				t.Fatalf("AcquireBot(excluded): %v", acqErr)
			}
			if !allowed[h.Identity().Username] {
				t.Fatalf("acquired excluded bot %q", h.Identity().Username)
			}
			held = append(held, h)
		}
		if _, err := pool.AcquireBot(t.Context(), "tbl", excluded); !errors.Is(err, ErrNoAvailableBot) {
			t.Fatalf("expected ErrNoAvailableBot when all non-excluded are in use, got %v", err)
		}

		// Release two of the three bots and verify repeated acquire/release samples both released accounts.
		rel1Name := held[0].Identity().Username
		rel2Name := held[1].Identity().Username
		pool.ReleaseBot(held[0])
		pool.ReleaseBot(held[1])
		defer pool.ReleaseBot(held[2])

		picked := make(map[string]int, 2)
		for range 40 {
			h, acqErr := pool.AcquireBot(t.Context(), "tbl", excluded)
			if acqErr != nil {
				t.Fatalf("re-AcquireBot(): %v", acqErr)
			}
			name := h.Identity().Username
			if name != rel1Name && name != rel2Name {
				t.Fatalf("unexpected bot %q, want %q or %q", name, rel1Name, rel2Name)
			}
			picked[name]++
			pool.ReleaseBot(h)
		}
		if picked[rel1Name] == 0 || picked[rel2Name] == 0 {
			t.Fatalf("expected both released bots to be randomly chosen, got counts=%v", picked)
		}
	})

	t.Run("concurrent acquires under race detector produce zero duplicates", func(t *testing.T) {
		t.Parallel()

		pool, err := NewPool(
			sampleBotAccounts(10),
			NewHeuristicPolicy(),
			WithPoolRNG(rand.NewPCG(99, 101)),
		)
		if err != nil {
			t.Fatalf("NewPool(): %v", err)
		}

		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			handles = make([]table.BotHandle, 0, 10)
			seen    = make(map[string]bool, 10)
		)
		for range 10 {
			wg.Go(func() {
				h, acqErr := pool.AcquireBot(t.Context(), "tbl", nil)
				if acqErr != nil {
					t.Errorf("concurrent AcquireBot(): %v", acqErr)
					return
				}
				mu.Lock()
				name := h.Identity().Username
				if seen[name] {
					t.Errorf("duplicate concurrent bot %q", name)
				}
				seen[name] = true
				handles = append(handles, h)
				mu.Unlock()
			})
		}
		wg.Wait()

		if len(seen) != 10 {
			t.Fatalf("acquired %d unique bots, want 10", len(seen))
		}
		for _, h := range handles {
			pool.ReleaseBot(h)
		}
		if got := pool.InUseCount(); got != 0 {
			t.Fatalf("InUseCount() = %d after releasing all, want 0", got)
		}
	})

	t.Run("default crypto-seeded RNG varies across fresh pools instead of sequential QKMJ0..QKMJ2", func(t *testing.T) {
		t.Parallel()

		distinctFirst := make(map[string]bool)
		nonSequentialFound := false
		for range 20 {
			pool, err := NewPool(sampleBotAccounts(10), NewHeuristicPolicy())
			if err != nil {
				t.Fatalf("NewPool(): %v", err)
			}
			var got [3]string
			var handles [3]table.BotHandle
			for i := range 3 {
				h, acqErr := pool.AcquireBot(t.Context(), "tbl", nil)
				if acqErr != nil {
					t.Fatalf("AcquireBot(%d): %v", i, acqErr)
				}
				got[i] = h.Identity().Username
				handles[i] = h
			}
			for _, h := range handles {
				pool.ReleaseBot(h)
			}
			distinctFirst[got[0]] = true
			if got != [3]string{"QKMJ0", "QKMJ1", "QKMJ2"} {
				nonSequentialFound = true
			}
		}
		if !nonSequentialFound {
			t.Fatal("all 20 fresh pools returned sequential [QKMJ0 QKMJ1 QKMJ2]")
		}
		if len(distinctFirst) < 2 {
			t.Fatalf("expected default RNG to vary first summoned bot across 20 pools, only saw %v", distinctFirst)
		}
	})
}

func TestPool_WithMaxActiveBots(t *testing.T) {
	t.Parallel()

	if DefaultMaxBots != 10 {
		t.Fatalf("DefaultMaxBots = %d, want 10", DefaultMaxBots)
	}

	t.Run("rejects non-positive and exceeding-pool-size limits", func(t *testing.T) {
		t.Parallel()
		for _, limit := range []int{-2, -1, 0, 11} {
			if _, err := NewPool(sampleBotAccounts(10), NewHeuristicPolicy(), WithMaxActiveBots(limit)); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewPool(WithMaxActiveBots(%d)) err = %v, want ErrInvalidConfig", limit, err)
			}
		}
	})

	t.Run("defaults to total account count when unset", func(t *testing.T) {
		t.Parallel()
		pool, err := NewPool(sampleBotAccounts(10), NewHeuristicPolicy())
		if err != nil {
			t.Fatalf("NewPool(): %v", err)
		}
		if got := pool.MaxActive(); got != 10 {
			t.Fatalf("MaxActive() = %d, want 10", got)
		}
	})

	t.Run("enforces concurrent active cap while randomly sampling across all 10 personas", func(t *testing.T) {
		t.Parallel()
		pool, err := NewPool(
			sampleBotAccounts(10),
			NewHeuristicPolicy(),
			WithPoolRNG(rand.NewPCG(42, 99)),
			WithMaxActiveBots(3),
		)
		if err != nil {
			t.Fatalf("NewPool(): %v", err)
		}
		if got := pool.MaxActive(); got != 3 {
			t.Fatalf("MaxActive() = %d, want 3", got)
		}

		seenAcrossRounds := make(map[string]bool, 10)
		for range 12 {
			held := make([]table.BotHandle, 0, 3)
			inRound := make(map[string]bool, 3)
			for i := range 3 {
				h, acqErr := pool.AcquireBot(t.Context(), "tbl", nil)
				if acqErr != nil {
					t.Fatalf("AcquireBot(%d): %v", i, acqErr)
				}
				name := h.Identity().Username
				if inRound[name] {
					t.Fatalf("duplicate bot %q in same round", name)
				}
				inRound[name] = true
				seenAcrossRounds[name] = true
				held = append(held, h)
			}
			if got := pool.InUseCount(); got != 3 {
				t.Fatalf("InUseCount() = %d, want 3", got)
			}
			if _, capErr := pool.AcquireBot(t.Context(), "tbl", nil); !errors.Is(capErr, ErrNoAvailableBot) {
				t.Fatalf("4th AcquireBot() err = %v, want ErrNoAvailableBot", capErr)
			}

			// Releasing one frees exactly one slot.
			pool.ReleaseBot(held[0])
			replacement, acqErr := pool.AcquireBot(t.Context(), "tbl", nil)
			if acqErr != nil {
				t.Fatalf("AcquireBot after release: %v", acqErr)
			}
			if replacement.Identity().Username == held[1].Identity().Username || replacement.Identity().Username == held[2].Identity().Username {
				t.Fatalf("replacement duplicated active bot %q", replacement.Identity().Username)
			}
			seenAcrossRounds[replacement.Identity().Username] = true
			if _, capErr := pool.AcquireBot(t.Context(), "tbl", nil); !errors.Is(capErr, ErrNoAvailableBot) {
				t.Fatalf("AcquireBot at cap again err = %v, want ErrNoAvailableBot", capErr)
			}

			pool.ReleaseBot(replacement)
			pool.ReleaseBot(held[1])
			pool.ReleaseBot(held[2])
		}

		if len(seenAcrossRounds) <= 3 {
			t.Fatalf("expected random selection across all 10 personas, only saw %v", seenAcrossRounds)
		}
	})
}

func TestNewGooglePool_EmptyChatModelOmitsBanterGenerator(t *testing.T) {
	t.Parallel()

	var chatCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1beta/decisions" {
			if _, err := w.Write([]byte(`{"answers":{"move":{"type":"choice","choice":"discard_w1","confidence":0.95}}}`)); err != nil {
				t.Errorf("write decisions response: %v", err)
			}
			return
		}
		chatCalls.Add(1)
		http.Error(w, "unexpected chat request", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	pool, client, err := NewGooglePool(
		"secret-key",
		sampleBotAccounts(4),
		[]GoogleOption{
			WithBaseURL(srv.URL),
			WithChatModel(""),
			WithHTTPClient(srv.Client()),
		},
		WithPoolBotOptions(WithBanterProbability(1.0), WithBanterCooldown(0)),
	)
	if err != nil {
		t.Fatalf("NewGooglePool(empty chat model) err = %v", err)
	}
	if client.ChatEnabled() {
		t.Fatal("client.ChatEnabled() = true, want false")
	}

	h, err := pool.AcquireBot(t.Context(), "tbl", nil)
	if err != nil {
		t.Fatalf("AcquireBot(): %v", err)
	}
	defer pool.ReleaseBot(h)

	botImpl, ok := h.(*Bot)
	if !ok {
		t.Fatalf("AcquireBot() returned %T, want *Bot", h)
	}
	if botImpl.banter != nil {
		t.Fatalf("bot.banter = %v, want nil when chat model is empty", botImpl.banter)
	}

	// Verify active bot plays through a real Table with chat events and sends zero chat messages or chat HTTP requests.
	tbl, hostSess, err := table.NewTable(
		t.Context(),
		"t-nochat",
		table.PlayerIdentity{Username: "Host", Balance: 20000},
		rand.NewPCG(1, 2),
		table.WithBotFactory(pool),
	)
	if err != nil {
		t.Fatalf("NewTable(): %v", err)
	}
	defer tbl.Close()

	if _, err := tbl.AddBot(t.Context(), "Host"); err != nil {
		t.Fatalf("AddBot(): %v", err)
	}
	if err := tbl.SendChat(t.Context(), "Host", "哈囉大家早安"); err != nil {
		t.Fatalf("SendChat(): %v", err)
	}
	// Drain brief window to verify no bot chat arrives.
	drainTimer := time.NewTimer(50 * time.Millisecond)
	defer drainTimer.Stop()
	for done := false; !done; {
		select {
		case ev := <-hostSess.Events():
			if ce, isChat := ev.(table.ChatEvent); isChat && ce.IsBot {
				t.Fatalf("unexpected bot chat event when chat disabled: %+v", ce)
			}
		case <-drainTimer.C:
			done = true
		}
	}

	// Also confirm direct decision on the disabled-chat client still works cleanly.
	act, err := client.Decide(t.Context(), DecisionRequest{
		Kind:       DecisionDiscard,
		PromptText: "test",
		Options: []CandidateOption{
			{Key: "discard_w1", Label: "打一萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan1}},
			{Key: "discard_w2", Label: "打二萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan2}},
		},
	})
	if err != nil || act.Tile != rules.Wan1 {
		t.Fatalf("client.Decide() = (%+v, %v), want Wan1", act, err)
	}
	if got := chatCalls.Load(); got != 0 {
		t.Fatalf("chat HTTP calls = %d, want 0", got)
	}
}

func TestPool_WithPersonaResolver(t *testing.T) {
	t.Parallel()

	t.Run("rejects nil PersonaResolver", func(t *testing.T) {
		t.Parallel()
		if _, err := NewPool(sampleBotAccounts(1), NewHeuristicPolicy(), WithPersonaResolver(nil)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("NewPool(WithPersonaResolver(nil)) err = %v, want ErrInvalidConfig", err)
		}
	})

	t.Run("resolves latest persona dynamically on every AcquireBot", func(t *testing.T) {
		t.Parallel()

		var version atomic.Int32
		version.Store(1)
		resolver := func(username string) Persona {
			p := PersonaFor(username)
			if version.Load() == 1 {
				p.Title = "第一版神算"
				p.Talkativeness = 0.5
			} else {
				p.Title = "第二版熱血王"
				p.Talkativeness = 1.8
			}
			return p
		}

		pool, err := NewPool(
			sampleBotAccounts(1),
			NewHeuristicPolicy(),
			WithPersonaResolver(resolver),
		)
		if err != nil {
			t.Fatalf("NewPool(): %v", err)
		}

		h1, err := pool.AcquireBot(t.Context(), "tbl-1", nil)
		if err != nil {
			t.Fatalf("AcquireBot(v1): %v", err)
		}
		b1, ok := h1.(*Bot)
		if !ok {
			t.Fatalf("AcquireBot(v1) returned %T, want *Bot", h1)
		}
		if b1.persona.Title != "第一版神算" || b1.persona.Talkativeness != 0.5 {
			t.Fatalf("v1 persona = %+v, want 第一版神算 / 0.5", b1.persona)
		}
		pool.ReleaseBot(h1)

		version.Store(2)
		h2, err := pool.AcquireBot(t.Context(), "tbl-2", nil)
		if err != nil {
			t.Fatalf("AcquireBot(v2): %v", err)
		}
		defer pool.ReleaseBot(h2)

		b2, ok := h2.(*Bot)
		if !ok {
			t.Fatalf("AcquireBot(v2) returned %T, want *Bot", h2)
		}
		if b2.persona.Title != "第二版熱血王" || b2.persona.Talkativeness != 1.8 {
			t.Fatalf("v2 persona = %+v, want 第二版熱血王 / 1.8", b2.persona)
		}
	})
}
