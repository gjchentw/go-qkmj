package table_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type fakeHandSettler struct {
	mu          sync.Mutex
	settlements []table.SettlementRequest
	abandoned   []string
	settleErr   error
	onSettle    func(table.SettlementRequest)
}

func (f *fakeHandSettler) SettleHand(_ context.Context, req table.SettlementRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onSettle != nil {
		f.onSettle(req)
	}
	if f.settleErr != nil {
		return f.settleErr
	}
	f.settlements = append(f.settlements, req)
	return nil
}

func (f *fakeHandSettler) RecordAbandonedHand(_ context.Context, username string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.abandoned = append(f.abandoned, username)
	return nil
}

func buildTableTestWall(
	t *testing.T,
	dealer rules.Seat,
	hands map[rules.Seat][]rules.Tile,
	dealerExtra rules.Tile,
	drawQueue []rules.Tile,
) *rules.Wall {
	t.Helper()
	var used [rules.TileMax + 1]int
	tiles := make([]rules.Tile, 0, rules.TotalDeckTiles)
	appendTiles := func(ts ...rules.Tile) {
		for _, tile := range ts {
			used[tile]++
			tiles = append(tiles, tile)
		}
	}
	s := dealer
	for range 4 {
		appendTiles(hands[s]...)
		s = s.Next()
	}
	appendTiles(dealerExtra)
	appendTiles(drawQueue...)
	for _, tile := range rules.FullDeck() {
		maxCount := 4
		if tile.IsFlower() {
			maxCount = 1
		}
		if used[tile] < maxCount {
			used[tile]++
			tiles = append(tiles, tile)
		}
	}
	w, err := rules.NewWallFromTiles(tiles)
	if err != nil {
		t.Fatalf("NewWallFromTiles: %v", err)
	}
	return w
}

func immediateSelfWinHands() (map[rules.Seat][]rules.Tile, rules.Tile) {
	// Seat1 has 5 complete sets + 1 WhiteDragon; extra tile WhiteDragon completes an immediate SelfWin!
	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong2, rules.Tong3, rules.Tong4,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.WhiteDragon,
		},
		rules.Seat2: {
			rules.Wan7, rules.Wan8, rules.Wan9, rules.Wan7,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
		rules.Seat3: {
			rules.Wan1, rules.Wan2, rules.Wan8, rules.Wan9,
			rules.Suo1, rules.Suo1, rules.Suo9, rules.Suo9,
			rules.Tong1, rules.Tong1, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
		rules.Seat4: {
			rules.Wan3, rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
	}
	return hands, rules.WhiteDragon
}

func nineTerminalsHands() (map[rules.Seat][]rules.Tile, rules.Tile) {
	// Seat1 has 9 distinct terminal/honor kinds -> immediate SelfDeclareNineTerminals available.
	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan9, rules.Suo1, rules.Suo9,
			rules.Tong1, rules.Tong9, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.Wan2, rules.Wan4, rules.Suo3,
			rules.Suo5, rules.Tong2, rules.Tong4, rules.Tong6,
		},
		rules.Seat2: {
			rules.Wan2, rules.Wan3, rules.Wan4, rules.Wan5,
			rules.Suo2, rules.Suo3, rules.Suo4, rules.Suo5,
			rules.Tong2, rules.Tong3, rules.Tong4, rules.Tong5,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
		},
		rules.Seat3: {
			rules.Wan3, rules.Wan5, rules.Wan6, rules.Wan7,
			rules.Suo4, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong3, rules.Tong5, rules.Tong7, rules.Tong8,
			rules.RedDragon, rules.GreenDragon, rules.WhiteDragon, rules.NorthWind,
		},
		rules.Seat4: {
			rules.Wan6, rules.Wan7, rules.Wan8, rules.Wan8,
			rules.Suo6, rules.Suo7, rules.Suo8, rules.Suo8,
			rules.Tong7, rules.Tong8, rules.Tong8, rules.RedDragon,
			rules.GreenDragon, rules.WhiteDragon, rules.EastWind, rules.SouthWind,
		},
	}
	return hands, rules.NorthWind
}

func TestTable_ThinkTimeAndSynchronousWinSettlement(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	hands, extra := immediateSelfWinHands()
	settler := &fakeHandSettler{}
	botFactory := newFakeBotFactory("QKMJ0")

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-settle-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithNodeName("brisk-falcon"),
		table.WithClock(clock),
		table.WithHandSettler(settler),
		table.WithBotFactory(botFactory),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	sessB, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}
	sessC, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Carol", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Carol: %v", err)
	}
	// Seat4 is bot QKMJ0 -> auto-starts match!
	if _, err := tbl.AddBot(ctx, "Alice"); err != nil {
		t.Fatalf("AddBot: %v", err)
	}

	// Advance clock by 4 seconds before Alice declares SelfWin.
	advance(4 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("SubmitAction SelfWin: %v", err)
	}

	// Verify HandSettledEvent arrives AND SettleHand has already synchronously completed!
	var settledEv rules.HandSettledEvent
	for {
		re := waitForEvent[table.RulesEvent](t, hostSess.Events())
		if hs, ok := re.Event.(rules.HandSettledEvent); ok {
			settledEv = hs
			break
		}
	}

	settler.mu.Lock()
	if len(settler.settlements) != 1 {
		settler.mu.Unlock()
		t.Fatalf("settlements count = %d, want 1", len(settler.settlements))
	}
	req := settler.settlements[0]
	settler.mu.Unlock()

	if req.HandID != "tbl-settle-1-1" || req.NodeName != "brisk-falcon" || req.EndReason != "win" || req.IsDraw {
		t.Fatalf("unexpected settlement header: %+v", req)
	}
	if len(req.Entries) != 4 {
		t.Fatalf("entries len = %d, want 4", len(req.Entries))
	}
	var sumDelta int64
	var sawBot bool
	for _, e := range req.Entries {
		sumDelta += e.Delta
		if !e.IncrementGames || e.Draw {
			t.Fatalf("unexpected win entry flags: %+v", e)
		}
		if e.Username == "Alice" && !e.SelfDrawWin {
			t.Fatalf("Alice should have SelfDrawWin=true: %+v", e)
		}
		if e.Username == "QKMJ0" {
			sawBot = true
			if e.Delta >= 0 {
				t.Fatalf("QKMJ0 loser delta = %d, want < 0", e.Delta)
			}
		}
	}
	if sumDelta != 0 || !sawBot {
		t.Fatalf("sumDelta=%d sawBot=%v; want 0 and true", sumDelta, sawBot)
	}

	// Table Summary balances must reflect updated post-settlement balances.
	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary after settle: %v", err)
	}
	if sum.Seats[0].Balance != settledEv.Balances[rules.Seat1].After {
		t.Fatalf("Alice summary balance = %d, want %d", sum.Seats[0].Balance, settledEv.Balances[rules.Seat1].After)
	}

	_ = sessB
	_ = sessC
}

func TestTable_ThinkingTimeAccumulatedOnDiscard(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	now := time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	hands, extra := immediateSelfWinHands()
	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-think-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithClock(clock),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	for _, name := range []string{"Bob", "Carol", "Dave"} {
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, ""); err != nil {
			t.Fatalf("Join %s: %v", name, err)
		}
	}

	// Pass SelfDeclare, advance clock 3s, then discard Wan1 -> DiscardedEvent.ThinkingTime == 3s.
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclarePass,
	}); err != nil {
		t.Fatalf("Pass SelfDeclare: %v", err)
	}
	advance(3 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat: rules.Seat1,
		Kind: rules.ActionDiscard,
		Tile: rules.Wan1,
	}); err != nil {
		t.Fatalf("Discard Wan1: %v", err)
	}

	for {
		re := waitForEvent[table.RulesEvent](t, hostSess.Events())
		if de, ok := re.Event.(rules.DiscardedEvent); ok {
			if de.ThinkingTime != 3*time.Second {
				t.Fatalf("DiscardedEvent.ThinkingTime = %v, want 3s", de.ThinkingTime)
			}
			break
		}
	}
}

func TestTable_DrawSettlement_NineTerminals(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	hands, extra := nineTerminalsHands()
	settler := &fakeHandSettler{}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-draw-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithNodeName("calm-otter"),
		table.WithHandSettler(settler),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	for _, name := range []string{"Bob", "Carol", "Dave"} {
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, ""); err != nil {
			t.Fatalf("Join %s: %v", name, err)
		}
	}

	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareNineTerminals,
	}); err != nil {
		t.Fatalf("SubmitAction NineTerminals: %v", err)
	}

	for {
		re := waitForEvent[table.RulesEvent](t, hostSess.Events())
		if _, ok := re.Event.(rules.HandSettledEvent); ok {
			break
		}
	}

	settler.mu.Lock()
	defer settler.mu.Unlock()
	if len(settler.settlements) != 1 {
		t.Fatalf("settlements count = %d, want 1", len(settler.settlements))
	}
	req := settler.settlements[0]
	if req.EndReason != "nine_terminals" || !req.IsDraw {
		t.Fatalf("unexpected draw settlement: %+v", req)
	}
	for _, e := range req.Entries {
		if e.Delta != 0 || e.IncrementGames || !e.Draw {
			t.Fatalf("unexpected draw entry: %+v", e)
		}
	}
}

func TestTable_SettlementFailure_BroadcastsErrorAndAbortsToOpen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	hands, extra := immediateSelfWinHands()
	dbErr := errors.New("rqlite write timeout")
	settler := &fakeHandSettler{settleErr: dbErr}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-fail-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithHandSettler(settler),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	var sessB *table.PlayerSession
	for _, name := range []string{"Bob", "Carol", "Dave"} {
		s, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, "")
		if err != nil {
			t.Fatalf("Join %s: %v", name, err)
		}
		if name == "Bob" {
			sessB = s
		}
	}

	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("SubmitAction SelfWin: %v", err)
	}

	// Both host and Bob receive SettlementFailedEvent and table falls back to TableStateOpen.
	sf1 := waitForEvent[table.SettlementFailedEvent](t, hostSess.Events())
	sf2 := waitForEvent[table.SettlementFailedEvent](t, sessB.Events())
	if sf1.HandID != "tbl-fail-1-1" || !errors.Is(sf1.Err, dbErr) || !errors.Is(sf2.Err, dbErr) {
		t.Fatalf("unexpected SettlementFailedEvent: host=%+v bob=%+v", sf1, sf2)
	}

	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.State != table.StateOpen {
		t.Fatalf("state after settlement failure = %v, want StateOpen", sum.State)
	}
	// Pre-hand balances remain unchanged (no divergence from failed DB write).
	for _, s := range sum.Seats {
		if s.Balance != 20000 {
			t.Fatalf("seat %s balance mutated despite failed settlement: %d", s.Username, s.Balance)
		}
	}
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionReady}); !errors.Is(err, table.ErrNotPlaying) {
		t.Fatalf("ActionReady after failed settlement err = %v, want ErrNotPlaying", err)
	}
}

func TestTable_RecordAbandonedHand_Policy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("voluntary member leave mid-hand records abandon", func(t *testing.T) {
		t.Parallel()
		settler := &fakeHandSettler{}
		tbl, _, err := table.NewTable(ctx, "tbl-ab-1", table.PlayerIdentity{Username: "Alice", Balance: 20000}, rand.NewPCG(1, 2), table.WithHandSettler(settler))
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		for _, n := range []string{"Bob", "Carol", "Dave"} {
			if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: n, Balance: 20000}, ""); err != nil {
				t.Fatalf("Join %s: %v", n, err)
			}
		}
		if err := tbl.Leave(ctx, "Bob"); err != nil {
			t.Fatalf("Leave Bob: %v", err)
		}
		settler.mu.Lock()
		got := append([]string(nil), settler.abandoned...)
		settler.mu.Unlock()
		if len(got) != 1 || got[0] != "Bob" {
			t.Fatalf("abandoned = %v, want [Bob]", got)
		}
	})

	t.Run("host disconnect mid-hand records abandon and dissolves", func(t *testing.T) {
		t.Parallel()
		settler := &fakeHandSettler{}
		tbl, _, err := table.NewTable(ctx, "tbl-ab-2", table.PlayerIdentity{Username: "Alice", Balance: 20000}, rand.NewPCG(3, 4), table.WithHandSettler(settler))
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		for _, n := range []string{"Bob", "Carol", "Dave"} {
			if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: n, Balance: 20000}, ""); err != nil {
				t.Fatalf("Join %s: %v", n, err)
			}
		}
		if err := tbl.Disconnect(ctx, "Alice"); err != nil {
			t.Fatalf("Disconnect Alice: %v", err)
		}
		<-tbl.Done()
		settler.mu.Lock()
		got := append([]string(nil), settler.abandoned...)
		settler.mu.Unlock()
		if len(got) != 1 || got[0] != "Alice" {
			t.Fatalf("abandoned = %v, want [Alice]", got)
		}
	})

	t.Run("host kick human or bot mid-hand does NOT record abandon", func(t *testing.T) {
		t.Parallel()
		settler := &fakeHandSettler{}
		factory := newFakeBotFactory("QKMJ0")
		tbl, _, err := table.NewTable(
			ctx,
			"tbl-ab-3",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(5, 6),
			table.WithHandSettler(settler),
			table.WithBotFactory(factory),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		for _, n := range []string{"Bob", "Carol"} {
			if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: n, Balance: 20000}, ""); err != nil {
				t.Fatalf("Join %s: %v", n, err)
			}
		}
		if _, err := tbl.AddBot(ctx, "Alice"); err != nil {
			t.Fatalf("AddBot: %v", err)
		}
		// Kick human Bob mid-hand -> NO abandon recorded!
		if err := tbl.Kick(ctx, "Alice", "Bob"); err != nil {
			t.Fatalf("Kick Bob: %v", err)
		}
		// Join Dave to restart match, then kick bot QKMJ0 mid-hand -> NO abandon recorded!
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Dave", Balance: 20000}, ""); err != nil {
			t.Fatalf("Join Dave: %v", err)
		}
		if err := tbl.Kick(ctx, "Alice", "QKMJ0"); err != nil {
			t.Fatalf("Kick QKMJ0: %v", err)
		}
		settler.mu.Lock()
		got := append([]string(nil), settler.abandoned...)
		settler.mu.Unlock()
		if len(got) != 0 {
			t.Fatalf("abandoned = %v, want empty (kicks and bots never count)", got)
		}
	})

	t.Run("leave during WaitReady after settlement does NOT record abandon", func(t *testing.T) {
		t.Parallel()
		hands, extra := immediateSelfWinHands()
		settler := &fakeHandSettler{}
		tbl, _, err := table.NewTable(
			ctx,
			"tbl-ab-4",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			nil,
			table.WithHandSettler(settler),
			table.WithMatchOptions(
				rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
					return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
				}),
				rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
			),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		for _, n := range []string{"Bob", "Carol", "Dave"} {
			if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: n, Balance: 20000}, ""); err != nil {
				t.Fatalf("Join %s: %v", n, err)
			}
		}
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{
			Seat:        rules.Seat1,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareSelfWin,
		}); err != nil {
			t.Fatalf("SubmitAction SelfWin: %v", err)
		}
		if err := tbl.Leave(ctx, "Bob"); err != nil {
			t.Fatalf("Leave Bob in WaitReady: %v", err)
		}
		settler.mu.Lock()
		got := append([]string(nil), settler.abandoned...)
		settler.mu.Unlock()
		if len(got) != 0 {
			t.Fatalf("abandoned in WaitReady = %v, want empty", got)
		}
	})
}
