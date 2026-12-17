package table_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

var errDuplicateHandID = errors.New("duplicate hand settlement")

type capturedLogRecord struct {
	level   slog.Level
	message string
	attrs   map[string]any
}

type capturingLogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *capturingLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *capturingLogHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]any)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, capturedLogRecord{
		level:   r.Level,
		message: r.Message,
		attrs:   attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *capturingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *capturingLogHandler) WithGroup(string) slog.Handler      { return h }

func (h *capturingLogHandler) snapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]capturedLogRecord(nil), h.records...)
}

type fakeHandSettler struct {
	mu          sync.Mutex
	settlements []table.SettlementRequest
	seenHandIDs map[string]struct{}
	expByUser   map[string]int64
	rejectDup   bool
	abandoned   []string
	settleErr   error
	abandonErr  error
	onSettle    func(table.SettlementRequest)
}

func (f *fakeHandSettler) SettleHand(_ context.Context, req table.SettlementRequest) (table.SettlementResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onSettle != nil {
		f.onSettle(req)
	}
	if f.settleErr != nil {
		return table.SettlementResult{}, f.settleErr
	}
	if f.rejectDup {
		if f.seenHandIDs == nil {
			f.seenHandIDs = make(map[string]struct{})
		}
		if _, dup := f.seenHandIDs[req.HandID]; dup {
			return table.SettlementResult{}, fmt.Errorf("hand_id %q: %w", req.HandID, errDuplicateHandID)
		}
		f.seenHandIDs[req.HandID] = struct{}{}
	}
	f.settlements = append(f.settlements, req)
	if f.expByUser == nil {
		f.expByUser = make(map[string]int64)
	}
	seats := make([]table.SettlementSeatOutcome, len(req.Entries))
	for i, e := range req.Entries {
		oldExp := f.expByUser[e.Username]
		newExp := oldExp + e.ExpDelta
		f.expByUser[e.Username] = newExp
		oldLv := rules.VIPLevelForExp(oldExp)
		newLv := rules.EvaluateVIPLevel(oldLv, newExp, 500000)
		seats[i] = table.SettlementSeatOutcome{
			Username: e.Username,
			OldExp:   oldExp,
			NewExp:   newExp,
			OldLevel: oldLv,
			NewLevel: newLv,
		}
	}
	return table.SettlementResult{Seats: seats}, nil
}

func (f *fakeHandSettler) RecordAbandonedHand(_ context.Context, username string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.abandonErr != nil {
		return f.abandonErr
	}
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
		table.WithHandIDGenerator(func(tableID string, handSeq uint64) string {
			return fmt.Sprintf("%s-%d", tableID, handSeq)
		}),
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

func TestTable_ThinkingTimeAcrossPhases(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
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
		"tbl-think-phases",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithClock(clock),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, []rules.Tile{rules.EastWind}), nil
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

	// 1. WaitSelfDeclare (2s) -> SelfDeclarePass -> ThinkingTime[Seat1] == 2s.
	advance(2 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclarePass,
	}); err != nil {
		t.Fatalf("Pass SelfDeclare: %v", err)
	}
	view, err := tbl.SnapshotFor(ctx, rules.Seat1)
	if err != nil {
		t.Fatalf("Snapshot after SelfDeclarePass: %v", err)
	}
	if got := view.Hand.ThinkingTime[rules.Seat1]; got != 2*time.Second {
		t.Fatalf("after SelfDeclarePass: ThinkingTime[Seat1] = %v, want 2s", got)
	}

	// 2. WaitDiscard (3s) -> Discard Suo4 (triggers Seat2 Chow claim window) -> ThinkingTime[Seat1] == 5s.
	advance(3 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat: rules.Seat1,
		Kind: rules.ActionDiscard,
		Tile: rules.Suo4,
	}); err != nil {
		t.Fatalf("Discard Suo4: %v", err)
	}
	for {
		re := waitForEvent[table.RulesEvent](t, hostSess.Events())
		if de, ok := re.Event.(rules.DiscardedEvent); ok && de.Seat == rules.Seat1 {
			if de.ThinkingTime != 5*time.Second {
				t.Fatalf("Seat1 DiscardedEvent.ThinkingTime = %v, want 5s", de.ThinkingTime)
			}
			break
		}
	}

	view, err = tbl.SnapshotFor(ctx, rules.Seat1)
	if err != nil {
		t.Fatalf("Snapshot in WaitClaims: %v", err)
	}
	if view.Hand.TurnPhase != rules.PhaseWaitClaims {
		t.Fatalf("TurnPhase = %v, want PhaseWaitClaims", view.Hand.TurnPhase)
	}

	// 3. WaitClaims (5s) -> Seat2 ClaimPass -> no seat accumulates time.
	advance(5 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:  rules.Seat2,
		Kind:  rules.ActionClaim,
		Claim: rules.ClaimPass,
	}); err != nil {
		t.Fatalf("Seat2 ClaimPass: %v", err)
	}
	view, err = tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil {
		t.Fatalf("Snapshot in WaitDraw: %v", err)
	}
	if view.Hand.TurnPhase != rules.PhaseWaitDraw {
		t.Fatalf("TurnPhase = %v, want PhaseWaitDraw", view.Hand.TurnPhase)
	}
	if got := view.Hand.ThinkingTime[rules.Seat1]; got != 5*time.Second {
		t.Fatalf("after WaitClaims: ThinkingTime[Seat1] = %v, want 5s", got)
	}
	if got := view.Hand.ThinkingTime[rules.Seat2]; got != 0 {
		t.Fatalf("after WaitClaims: ThinkingTime[Seat2] = %v, want 0", got)
	}

	// 4. WaitDraw (4s) -> Seat2 ActionDraw -> still 0s for Seat2.
	advance(4 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat: rules.Seat2,
		Kind: rules.ActionDraw,
	}); err != nil {
		t.Fatalf("Seat2 ActionDraw: %v", err)
	}
	view, err = tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil {
		t.Fatalf("Snapshot after Draw: %v", err)
	}
	if got := view.Hand.ThinkingTime[rules.Seat2]; got != 0 {
		t.Fatalf("after WaitDraw: ThinkingTime[Seat2] = %v, want 0", got)
	}

	// 5. WaitDiscard (6s) -> Seat2 Discard -> ThinkingTime[Seat2] == 6s (not 15s).
	advance(6 * time.Second)
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat: rules.Seat2,
		Kind: rules.ActionDiscard,
		Tile: rules.RedDragon,
	}); err != nil {
		t.Fatalf("Seat2 Discard: %v", err)
	}
	for {
		re := waitForEvent[table.RulesEvent](t, hostSess.Events())
		if de, ok := re.Event.(rules.DiscardedEvent); ok && de.Seat == rules.Seat2 {
			if de.ThinkingTime != 6*time.Second {
				t.Fatalf("Seat2 DiscardedEvent.ThinkingTime = %v, want 6s", de.ThinkingTime)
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
	logHandler := &capturingLogHandler{}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-fail-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithNodeName("test-node"),
		table.WithLogger(slog.New(logHandler)),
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
	suffix, ok := strings.CutPrefix(sf1.HandID, "tbl-fail-1-1-")
	if !ok {
		t.Fatalf("sf1.HandID = %q, want prefix tbl-fail-1-1-", sf1.HandID)
	}
	if parsed, parseErr := uuid.Parse(suffix); parseErr != nil || parsed[6]>>4 != 7 {
		t.Fatalf("sf1.HandID = %q suffix %q is not UUIDv7: err=%v ver=%d", sf1.HandID, suffix, parseErr, parsed[6]>>4)
	}
	if sf2.HandID != sf1.HandID || !errors.Is(sf1.Err, dbErr) || !errors.Is(sf2.Err, dbErr) {
		t.Fatalf("unexpected SettlementFailedEvent: host=%+v bob=%+v", sf1, sf2)
	}

	records := logHandler.snapshot()
	if len(records) != 1 {
		t.Fatalf("structured log records = %d, want 1 (%+v)", len(records), records)
	}
	rec := records[0]
	if rec.level != slog.LevelError || rec.message != "hand settlement failed" {
		t.Fatalf("log record = {level:%v msg:%q}, want {ERROR, \"hand settlement failed\"}", rec.level, rec.message)
	}
	if rec.attrs["table_id"] != "tbl-fail-1" || rec.attrs["hand_id"] != sf1.HandID || rec.attrs["node_name"] != "test-node" {
		t.Fatalf("unexpected structured attrs: %+v", rec.attrs)
	}
	loggedErr, ok := rec.attrs["error"].(error)
	if !ok || !errors.Is(loggedErr, dbErr) {
		t.Fatalf("logged error attr = %T(%v), want error wrapping %v", rec.attrs["error"], rec.attrs["error"], dbErr)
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

	t.Run("abandon write failure logs via injected logger", func(t *testing.T) {
		t.Parallel()
		abErr := errors.New("abandon write failed")
		settler := &fakeHandSettler{abandonErr: abErr}
		logHandler := &capturingLogHandler{}
		tbl, _, err := table.NewTable(
			ctx,
			"tbl-ab-5",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(7, 8),
			table.WithHandSettler(settler),
			table.WithLogger(slog.New(logHandler)),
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
		if err := tbl.Leave(ctx, "Bob"); err != nil {
			t.Fatalf("Leave Bob: %v", err)
		}
		records := logHandler.snapshot()
		if len(records) != 1 {
			t.Fatalf("log records = %d, want 1 (%+v)", len(records), records)
		}
		if records[0].message != "record abandoned hand failed" || records[0].attrs["table_id"] != "tbl-ab-5" || records[0].attrs["username"] != "Bob" {
			t.Fatalf("unexpected abandon log record: %+v", records[0])
		}
	})
}

func TestTable_DefaultHandID_GloballyUniqueAcrossRestarts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	hands, extra := immediateSelfWinHands()
	settler := &fakeHandSettler{rejectDup: true}

	startTable := func() (*table.Table, *table.PlayerSession) {
		tbl, hostSess, err := table.NewTable(
			ctx,
			"qkmj-node-1-tbl-2",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			nil,
			table.WithNodeName("qkmj-node-1"),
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
		for _, name := range []string{"Bob", "Carol", "Dave"} {
			if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, ""); err != nil {
				t.Fatalf("Join %s: %v", name, err)
			}
		}
		return tbl, hostSess
	}

	waitSettled := func(sess *table.PlayerSession) {
		for {
			re := waitForEvent[table.RulesEvent](t, sess.Events())
			if _, ok := re.Event.(rules.HandSettledEvent); ok {
				return
			}
		}
	}

	// Table 1 completes hand 1 and progresses to hand 2.
	tbl1, host1 := startTable()
	defer tbl1.Close()
	if err := tbl1.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("tbl1 hand 1 SelfWin: %v", err)
	}
	waitSettled(host1)

	for _, seat := range rules.AllSeats {
		if err := tbl1.SubmitAction(ctx, rules.PlayerAction{Seat: seat, Kind: rules.ActionReady}); err != nil {
			t.Fatalf("tbl1 ready %v: %v", seat, err)
		}
	}
	if err := tbl1.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("tbl1 hand 2 SelfWin: %v", err)
	}
	waitSettled(host1)
	tbl1.Close()

	// Table 2 simulates a server restart reusing the exact same tableID and nodeName.
	tbl2, host2 := startTable()
	defer tbl2.Close()
	if err := tbl2.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("tbl2 hand 1 SelfWin: %v", err)
	}
	waitSettled(host2)

	settler.mu.Lock()
	reqs := append([]table.SettlementRequest(nil), settler.settlements...)
	settler.mu.Unlock()
	if len(reqs) != 3 {
		t.Fatalf("settlements count = %d, want 3", len(reqs))
	}

	wantPrefixes := []string{
		"qkmj-node-1-tbl-2-1-",
		"qkmj-node-1-tbl-2-2-",
		"qkmj-node-1-tbl-2-1-",
	}
	seen := make(map[string]struct{}, len(reqs))
	for i, req := range reqs {
		suffix, ok := strings.CutPrefix(req.HandID, wantPrefixes[i])
		if !ok {
			t.Fatalf("reqs[%d].HandID = %q, want prefix %q", i, req.HandID, wantPrefixes[i])
		}
		parsed, err := uuid.Parse(suffix)
		if err != nil || parsed[6]>>4 != 7 {
			t.Fatalf("reqs[%d].HandID = %q suffix %q is not UUIDv7: err=%v ver=%d", i, req.HandID, suffix, err, parsed[6]>>4)
		}
		if _, dup := seen[req.HandID]; dup {
			t.Fatalf("duplicate HandID across settlements: %q", req.HandID)
		}
		seen[req.HandID] = struct{}{}
	}
}

func TestTable_CustomStakesAndImmediateLevelUpEvent(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// Invalid stakes below 500/200 must be rejected at construction time.
	for _, bad := range [][2]int{{400, 200}, {500, 100}, {-100, 200}} {
		if _, _, err := table.NewTable(
			ctx,
			"tbl-bad-stakes",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			nil,
			table.WithStakes(bad[0], bad[1]),
		); !errors.Is(err, table.ErrInvalidConfig) {
			t.Fatalf("NewTable(WithStakes(%d,%d)) err = %v, want ErrInvalidConfig", bad[0], bad[1], err)
		}
	}

	hands, extra := immediateSelfWinHands()
	settler := &fakeHandSettler{
		expByUser: map[string]int64{
			"Alice": 4990, // +15 on win -> 5005 (VIPLevelGeneral -> VIPLevelTin)
			"Bob":   100,
			"Carol": 100,
			"Dave":  100,
		},
	}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-stakes-vip",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithStakes(1000, 500),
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

	if b, pf := tbl.Stakes(); b != 1000 || pf != 500 {
		t.Fatalf("Stakes() = (%d,%d), want (1000,500)", b, pf)
	}
	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Base != 1000 || sum.PerFan != 500 {
		t.Fatalf("Summary stakes = (%d,%d), want (1000,500)", sum.Base, sum.PerFan)
	}

	for _, name := range []string{"Bob", "Carol", "Dave"} {
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, ""); err != nil {
			t.Fatalf("Join %s: %v", name, err)
		}
	}

	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("SelfWin: %v", err)
	}

	var gotSettled *rules.HandSettledEvent
	var gotLevelUp *table.LevelUpEvent
	deadline := time.After(2 * time.Second)
	for gotSettled == nil || gotLevelUp == nil {
		select {
		case ev := <-hostSess.Events():
			switch typed := ev.(type) {
			case table.RulesEvent:
				if hs, ok := typed.Event.(rules.HandSettledEvent); ok {
					gotSettled = &hs
				}
			case table.LevelUpEvent:
				gotLevelUp = &typed
			}
		case <-deadline:
			t.Fatalf("timed out waiting for settled (%v) and LevelUpEvent (%v)", gotSettled != nil, gotLevelUp != nil)
		}
	}

	// Verify 1000/500 stakes applied: per loser payment = 1000 + fan*500 (at least 1000 + 500 = 1500 each, >= 4500 total).
	if gotSettled.Balances[rules.Seat1].Delta < 4500 {
		t.Fatalf("Seat1 delta with 1000/500 stakes = %d, expected >= 4500", gotSettled.Balances[rules.Seat1].Delta)
	}
	if gotLevelUp.Seat != rules.Seat1 || gotLevelUp.Username != "Alice" ||
		gotLevelUp.OldLevel != rules.VIPLevelGeneral || gotLevelUp.NewLevel != rules.VIPLevelTin ||
		gotLevelUp.NewExp != 5000 {
		t.Fatalf("LevelUpEvent = %+v, want Alice General->Tin exp=5000", *gotLevelUp)
	}

	settler.mu.Lock()
	reqs := append([]table.SettlementRequest(nil), settler.settlements...)
	settler.mu.Unlock()
	if len(reqs) != 1 || reqs[0].Entries[0].ExpDelta != 10 || reqs[0].Entries[1].ExpDelta != 10 {
		t.Fatalf("recorded settlement EXP deltas = %+v", reqs)
	}
}

func buildEightFlowerCycleWall(t *testing.T, dealer, winner rules.Seat) *rules.Wall {
	t.Helper()
	var used [rules.TileMax + 1]int
	var tiles []rules.Tile
	push := func(ts ...rules.Tile) {
		for _, tile := range ts {
			used[tile]++
			tiles = append(tiles, tile)
		}
	}
	nonFlowers := make([]rules.Tile, 0, 136)
	for _, tile := range rules.FullDeck() {
		if !tile.IsFlower() {
			nonFlowers = append(nonFlowers, tile)
		}
	}
	nfIdx := 0
	nextNonFlower := func() rules.Tile {
		for used[nonFlowers[nfIdx]] >= 4 {
			nfIdx++
		}
		tile := nonFlowers[nfIdx]
		nfIdx++
		return tile
	}
	flowers := []rules.Tile{
		rules.FlowerSpring, rules.FlowerSummer, rules.FlowerAutumn, rules.FlowerWinter,
		rules.FlowerPlum, rules.FlowerOrchid, rules.FlowerChrysanthemum, rules.FlowerBamboo,
	}
	s := dealer
	for range 4 {
		if s == winner {
			push(flowers...)
			for range 8 {
				push(nextNonFlower())
			}
		} else {
			for range 16 {
				push(nextNonFlower())
			}
		}
		s = s.Next()
	}
	push(nextNonFlower()) // dealer extra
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

func TestTable_FourRoundCycleWallClockElapsedAndSettlementFailureGuard(t *testing.T) {
	t.Parallel()

	t.Run("injects wall-clock elapsed identically to all 4 seats and resets on cycle 2", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()

		var clockMu sync.Mutex
		now := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
		clockFn := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		setClock := func(ts time.Time) {
			clockMu.Lock()
			now = ts
			clockMu.Unlock()
		}

		curDealer := rules.Seat1
		wallFactory := func(rand.Source) (*rules.Wall, error) {
			winner := curDealer.Next()
			w := buildEightFlowerCycleWall(t, curDealer, winner)
			curDealer = winner
			return w, nil
		}

		settler := &fakeHandSettler{}
		tbl, hostSess, err := table.NewTable(
			ctx,
			"tbl-cycle-clock",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(91, 92),
			table.WithClock(clockFn),
			table.WithEventBuffer(512),
			table.WithHandSettler(settler),
			table.WithMatchOptions(
				rules.WithWallFactory(wallFactory),
				rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
			),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		sessions := seatFourPlayers(t, tbl, hostSess)

		playCycle := func(winAt time.Time, afterReadyAt time.Time) map[rules.Seat]rules.RoundCycleCompletedEvent {
			t.Helper()
			dealer := rules.Seat1
			for i := range 16 {
				if i == 15 {
					setClock(winAt)
				}
				winner := dealer.Next()
				if err := tbl.SubmitAction(ctx, rules.PlayerAction{
					Seat:  winner,
					Kind:  rules.ActionClaim,
					Claim: rules.ClaimWin,
				}); err != nil {
					t.Fatalf("rotation %d win (%v): %v", i, winner, err)
				}
				dealer = winner
				if i < 15 {
					for _, s := range rules.AllSeats {
						if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: s, Kind: rules.ActionReady}); err != nil {
							t.Fatalf("rotation %d ready %v: %v", i, s, err)
						}
					}
					for _, s := range rules.AllSeats {
						drainSessionEvents(sessions[s].Events())
					}
				}
			}

			got := make(map[rules.Seat]rules.RoundCycleCompletedEvent, 4)
			for _, s := range rules.AllSeats {
				ev, _ := waitForRulesEvent(t, sessions[s].Events(), func(rules.RoundCycleCompletedEvent) bool { return true })
				got[s] = ev
			}

			// Confirm all 4 seats at afterReadyAt to start the next cycle.
			setClock(afterReadyAt)
			for _, s := range rules.AllSeats {
				if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: s, Kind: rules.ActionReady}); err != nil {
					t.Fatalf("cycle wrap ready %v: %v", s, err)
				}
			}
			for _, s := range rules.AllSeats {
				drainSessionEvents(sessions[s].Events())
			}
			return got
		}

		// Cycle 1: 20:00:00 -> 21:23:45 (5025s = 1h23m45s), with sub-second remainder truncated.
		c1 := playCycle(
			time.Date(2026, 1, 1, 21, 23, 45, 750_000_000, time.UTC),
			time.Date(2026, 1, 1, 21, 25, 0, 0, time.UTC),
		)
		for _, s := range rules.AllSeats {
			if c1[s].CycleNumber != 1 || c1[s].Elapsed != 5025*time.Second {
				t.Fatalf("seat %v Cycle 1 = (num=%d, elapsed=%v), want (1, 1h23m45s)", s, c1[s].CycleNumber, c1[s].Elapsed)
			}
		}

		// Cycle 2: starts at 21:25:00 -> ends at 21:27:05 (125s = 2m5s).
		c2 := playCycle(
			time.Date(2026, 1, 1, 21, 27, 5, 0, time.UTC),
			time.Date(2026, 1, 1, 21, 28, 0, 0, time.UTC),
		)
		for _, s := range rules.AllSeats {
			if c2[s].CycleNumber != 2 || c2[s].Elapsed != 125*time.Second {
				t.Fatalf("seat %v Cycle 2 = (num=%d, elapsed=%v), want (2, 2m5s)", s, c2[s].CycleNumber, c2[s].Elapsed)
			}
		}
	})

	t.Run("settlement failure on North-4 win aborts without emitting RoundCycleCompletedEvent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()

		curDealer := rules.Seat1
		wallFactory := func(rand.Source) (*rules.Wall, error) {
			winner := curDealer.Next()
			w := buildEightFlowerCycleWall(t, curDealer, winner)
			curDealer = winner
			return w, nil
		}

		settler := &fakeHandSettler{}
		tbl, hostSess, err := table.NewTable(
			ctx,
			"tbl-cycle-fail",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(93, 94),
			table.WithEventBuffer(512),
			table.WithHandSettler(settler),
			table.WithMatchOptions(
				rules.WithWallFactory(wallFactory),
				rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
			),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		sessions := seatFourPlayers(t, tbl, hostSess)

		dealer := rules.Seat1
		for i := range 16 {
			if i == 15 {
				settler.mu.Lock()
				settler.settleErr = errors.New("db unavailable")
				settler.mu.Unlock()
			}
			winner := dealer.Next()
			if err := tbl.SubmitAction(ctx, rules.PlayerAction{
				Seat:  winner,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimWin,
			}); err != nil {
				t.Fatalf("rotation %d win: %v", i, err)
			}
			dealer = winner
			if i < 15 {
				for _, s := range rules.AllSeats {
					if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: s, Kind: rules.ActionReady}); err != nil {
						t.Fatalf("rotation %d ready: %v", i, err)
					}
				}
				for _, s := range rules.AllSeats {
					drainSessionEvents(sessions[s].Events())
				}
			}
		}

		// Wait for SettlementFailedEvent and verify zero RoundCycleCompletedEvent leaked.
		deadline := time.After(2 * time.Second)
		sawFailed := false
		for !sawFailed {
			select {
			case ev := <-hostSess.Events():
				if re, ok := ev.(table.RulesEvent); ok {
					if _, isCycle := re.Event.(rules.RoundCycleCompletedEvent); isCycle {
						t.Fatal("RoundCycleCompletedEvent must not be broadcast when settlement fails")
					}
				}
				if _, ok := ev.(table.SettlementFailedEvent); ok {
					sawFailed = true
				}
			case <-deadline:
				t.Fatal("timed out waiting for SettlementFailedEvent")
			}
		}
	})
}
