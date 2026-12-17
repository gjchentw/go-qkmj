package table_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type stubBotReliefGranter struct {
	mu       sync.Mutex
	outcomes map[string]table.BotReliefOutcome
	err      error
	calls    []string
}

func (g *stubBotReliefGranter) GrantBotRelief(_ context.Context, username string) (table.BotReliefOutcome, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, username)
	if g.err != nil {
		return table.BotReliefOutcome{}, g.err
	}
	if out, ok := g.outcomes[username]; ok {
		return out, nil
	}
	return table.BotReliefOutcome{Username: username, ReliefGranted: false}, nil
}

type negativeBalanceBotFactory struct {
	mu       sync.Mutex
	ident    table.PlayerIdentity
	released int
}

func (f *negativeBalanceBotFactory) AcquireBot(_ context.Context, _ string, _ []string) (table.BotHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &noopBotHandle{id: f.ident}, nil
}

func (f *negativeBalanceBotFactory) ReleaseBot(_ table.BotHandle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released++
}

type noopBotHandle struct {
	id table.PlayerIdentity
}

func (b *noopBotHandle) Identity() table.PlayerIdentity                { return b.id }
func (b *noopBotHandle) Start(_ table.Player, _ table.ActionSubmitter) {}
func (b *noopBotHandle) Stop()                                         {}

func TestTable_WithBotReliefGranter_NilValidation(t *testing.T) {
	t.Parallel()

	_, _, err := table.NewTable(
		t.Context(),
		"tbl-nil-relief",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(1, 2),
		table.WithBotReliefGranter(nil),
	)
	if !errors.Is(err, table.ErrInvalidConfig) {
		t.Fatalf("WithBotReliefGranter(nil) err = %v, want ErrInvalidConfig", err)
	}
}

func TestTable_BotRelief_OnAddBotAndGracefulErrorFallback(t *testing.T) {
	t.Parallel()

	t.Run("grants relief before seating and broadcasts BotReliefEvent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()

		factory := &negativeBalanceBotFactory{
			ident: table.PlayerIdentity{Username: "QKMJ0", Balance: -5000, IsBot: true},
		}
		granter := &stubBotReliefGranter{
			outcomes: map[string]table.BotReliefOutcome{
				"QKMJ0": {
					Username:      "QKMJ0",
					OldBalance:    -5000,
					NewBalance:    20000,
					ExpPenalty:    2500,
					OldLevel:      rules.VIPLevelGeneral,
					NewLevel:      rules.VIPLevelGeneral,
					ReliefGranted: true,
				},
			},
		}

		tbl, hostSess, err := table.NewTable(
			ctx,
			"tbl-addbot-relief",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(3, 4),
			table.WithBotFactory(factory),
			table.WithBotReliefGranter(granter),
			table.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()

		sum, err := tbl.AddBot(ctx, "Alice")
		if err != nil {
			t.Fatalf("AddBot: %v", err)
		}
		if sum.Balance != 20000 {
			t.Fatalf("AddBot seat summary balance = %d, want 20000", sum.Balance)
		}

		var joined *table.SeatJoinedEvent
		var relief *table.BotReliefEvent
		deadline := time.After(2 * time.Second)
		for joined == nil || relief == nil {
			select {
			case ev := <-hostSess.Events():
				switch typed := ev.(type) {
				case table.SeatJoinedEvent:
					if typed.Player.Username == "QKMJ0" {
						joined = &typed
					}
				case table.BotReliefEvent:
					relief = &typed
				}
			case <-deadline:
				t.Fatalf("timed out waiting for SeatJoinedEvent (%v) and BotReliefEvent (%v)", joined != nil, relief != nil)
			}
		}

		if joined.Player.Balance != 20000 {
			t.Fatalf("SeatJoinedEvent balance = %d, want 20000", joined.Player.Balance)
		}
		if relief.Seat != sum.Seat || relief.Username != "QKMJ0" ||
			relief.OldBalance != -5000 || relief.NewBalance != 20000 || relief.ExpPenalty != 2500 {
			t.Fatalf("BotReliefEvent = %+v, want seat=%v QKMJ0 -5000->20000 penalty=2500", *relief, sum.Seat)
		}
	})

	t.Run("granter error degrades gracefully without blocking AddBot", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()

		factory := &negativeBalanceBotFactory{
			ident: table.PlayerIdentity{Username: "QKMJ1", Balance: -3000, IsBot: true},
		}
		granter := &stubBotReliefGranter{err: errors.New("rqlite timeout")}

		tbl, hostSess, err := table.NewTable(
			ctx,
			"tbl-addbot-relief-err",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(5, 6),
			table.WithBotFactory(factory),
			table.WithBotReliefGranter(granter),
			table.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()

		sum, err := tbl.AddBot(ctx, "Alice")
		if err != nil {
			t.Fatalf("AddBot should succeed despite relief error: %v", err)
		}
		if sum.Balance != -3000 {
			t.Fatalf("AddBot fallback balance = %d, want -3000", sum.Balance)
		}

		deadline := time.After(200 * time.Millisecond)
		gotJoin := false
		for {
			select {
			case ev := <-hostSess.Events():
				switch typed := ev.(type) {
				case table.SeatJoinedEvent:
					if typed.Player.Username == "QKMJ1" {
						gotJoin = true
					}
				case table.BotReliefEvent:
					t.Fatalf("unexpected BotReliefEvent on granter error: %+v", typed)
				}
			case <-deadline:
				if !gotJoin {
					t.Fatal("missing SeatJoinedEvent")
				}
				return
			}
		}
	})
}

func TestTable_BotRelief_PostCycleUpdatesMatchBalanceAndBroadcastsEvent(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dealerMu := sync.Mutex{}
	wallIndex := 0
	wallDealerOrder := []rules.Seat{rules.Seat1, rules.Seat2, rules.Seat3, rules.Seat4}

	factory := &negativeBalanceBotFactory{
		ident: table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true},
	}
	granter := &stubBotReliefGranter{
		outcomes: map[string]table.BotReliefOutcome{},
	}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-post-cycle-relief",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(7, 8),
		table.WithEventBuffer(512),
		table.WithBotFactory(factory),
		table.WithBotReliefGranter(granter),
		table.WithHandSettler(&fakeHandSettler{}),
		table.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				dealerMu.Lock()
				d := wallDealerOrder[wallIndex%len(wallDealerOrder)]
				wallIndex++
				dealerMu.Unlock()
				return buildEightFlowerCycleWall(t, d, d.Next()), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	// Seat2 = QKMJ0 (bot), Seat3 = Bob, Seat4 = Carol.
	if _, err := tbl.AddBot(ctx, "Alice"); err != nil {
		t.Fatalf("AddBot: %v", err)
	}
	sess3, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}
	sess4, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Carol", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Carol: %v", err)
	}

	// Play 16 non-dealer 8-flower wins to complete East/South/West/North cycle.
	dealer := rules.Seat1
	for handIdx := range 16 {
		winner := dealer.Next()
		if handIdx == 15 {
			granter.mu.Lock()
			granter.outcomes["QKMJ0"] = table.BotReliefOutcome{
				Username:      "QKMJ0",
				OldBalance:    -2000,
				NewBalance:    20000,
				ReliefGranted: true,
			}
			granter.mu.Unlock()
		}

		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: winner, Kind: rules.ActionClaim, Claim: rules.ClaimWin}); err != nil {
			t.Fatalf("hand %d win by %v: %v", handIdx, winner, err)
		}
		dealer = winner
		if handIdx < 15 {
			for _, s := range rules.AllSeats {
				if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: s, Kind: rules.ActionReady}); err != nil {
					t.Fatalf("hand %d ready %v: %v", handIdx, s, err)
				}
			}
			drainSessionEvents(hostSess.Events())
			drainSessionEvents(sess3.Events())
			drainSessionEvents(sess4.Events())
		}
	}

	// Verify RoundCycleCompletedEvent arrives BEFORE BotReliefEvent on hostSess.
	var sawCycle, sawRelief bool
	var reliefEv table.BotReliefEvent
	deadline := time.After(3 * time.Second)
	for !sawRelief {
		select {
		case ev := <-hostSess.Events():
			switch typed := ev.(type) {
			case table.RulesEvent:
				if _, ok := typed.Event.(rules.RoundCycleCompletedEvent); ok {
					sawCycle = true
				}
			case table.BotReliefEvent:
				if !sawCycle {
					t.Fatal("BotReliefEvent arrived before RoundCycleCompletedEvent")
				}
				sawRelief = true
				reliefEv = typed
			}
		case <-deadline:
			t.Fatalf("timed out waiting for post-cycle BotReliefEvent (sawCycle=%v)", sawCycle)
		}
	}
	if reliefEv.Seat != rules.Seat2 || reliefEv.Username != "QKMJ0" || reliefEv.NewBalance != 20000 {
		t.Fatalf("post-cycle BotReliefEvent = %+v, want Seat2 QKMJ0 20000", reliefEv)
	}

	// Verify table Summary reflects QKMJ0 balance == 20000.
	summary, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	var qkmj0Bal int
	for _, s := range summary.Seats {
		if s.Username == "QKMJ0" {
			qkmj0Bal = s.Balance
		}
	}
	if qkmj0Bal != 20000 {
		t.Fatalf("Summary QKMJ0 balance = %d, want 20000", qkmj0Bal)
	}

	// Advance into Cycle 2 Hand 1 and settle one hand -> Seat2 Before MUST be 20000!
	drainSessionEvents(hostSess.Events())
	drainSessionEvents(sess3.Events())
	drainSessionEvents(sess4.Events())
	for _, s := range rules.AllSeats {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: s, Kind: rules.ActionReady}); err != nil {
			t.Fatalf("cycle 2 ready %v: %v", s, err)
		}
	}
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionClaim, Claim: rules.ClaimWin}); err != nil {
		t.Fatalf("cycle 2 hand 1 win: %v", err)
	}

	var cycle2Settled *rules.HandSettledEvent
	deadline2 := time.After(3 * time.Second)
	for cycle2Settled == nil {
		select {
		case ev := <-hostSess.Events():
			if re, ok := ev.(table.RulesEvent); ok {
				if hs, ok := re.Event.(rules.HandSettledEvent); ok {
					cycle2Settled = &hs
				}
			}
		case <-deadline2:
			t.Fatal("timed out waiting for Cycle 2 Hand 1 HandSettledEvent")
		}
	}
	if cycle2Settled.Balances[rules.Seat2].Before != 20000 {
		t.Fatalf("Cycle 2 Hand 1 Seat2 Before = %d, want 20000", cycle2Settled.Balances[rules.Seat2].Before)
	}
}
