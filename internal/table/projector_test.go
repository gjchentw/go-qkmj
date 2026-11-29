package table_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type inspectingBot struct {
	id     table.PlayerIdentity
	mu     sync.Mutex
	events []table.Event
	cancel context.CancelFunc
	done   chan struct{}
}

func (b *inspectingBot) Identity() table.PlayerIdentity { return b.id }

func (b *inspectingBot) Start(player table.Player, _ table.ActionSubmitter) {
	ctx, cancel := context.WithCancel(context.Background())
	b.mu.Lock()
	b.cancel = cancel
	b.done = make(chan struct{})
	b.mu.Unlock()
	go func() {
		defer close(b.done)
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-player.Events():
				if !ok {
					return
				}
				b.mu.Lock()
				b.events = append(b.events, ev)
				b.mu.Unlock()
			}
		}
	}()
}

func (b *inspectingBot) Stop() {
	b.mu.Lock()
	cancel := b.cancel
	done := b.done
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (b *inspectingBot) recordedEvents() []table.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]table.Event(nil), b.events...)
}

type singleBotFactory struct {
	bot *inspectingBot
}

func (f *singleBotFactory) AcquireBot(_ context.Context, _ string, _ []string) (table.BotHandle, error) {
	return f.bot, nil
}

func (f *singleBotFactory) ReleaseBot(table.BotHandle) {}

func assertNoPrivateLeakForSeat(t *testing.T, seat rules.Seat, events []table.Event) {
	t.Helper()
	for _, ev := range events {
		re, ok := ev.(table.RulesEvent)
		if !ok {
			continue
		}
		if re.Event.Audience() == rules.AudiencePrivate && re.Event.TargetSeat() != seat {
			t.Fatalf("seat %v received private event belonging to %v: %T", seat, re.Event.TargetSeat(), re.Event)
		}
		if md, ok := re.Event.(rules.MeldDeclaredEvent); ok {
			if md.Meld.Kind == rules.MeldConcealedKong && len(md.Meld.Tiles) != 0 {
				t.Fatalf("seat %v received unmasked concealed kong in MeldDeclaredEvent: %+v", seat, md)
			}
		}
	}
}

func drainAvailable(ch <-chan table.Event) []table.Event {
	var out []table.Event
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestTable_HiddenInfoIsolation_HostMemberAndBotSymmetry(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// Seat1 (host) discards EastWind; Seat2 draws Wan1 (completing 4x Wan1 -> concealed kong),
	// declares concealed kong, draws supplement WhiteDragon -> immediate SelfWin!
	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan5, rules.Wan5, rules.Wan6, rules.Wan7,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
		rules.Seat2: {
			rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Wan2, rules.Wan3, rules.Wan4,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong2, rules.Tong3, rules.Tong4,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.WhiteDragon,
		},
		rules.Seat3: {
			rules.Wan8, rules.Wan8, rules.Wan9, rules.Wan9,
			rules.Suo1, rules.Suo1, rules.Suo9, rules.Suo9,
			rules.Tong1, rules.Tong1, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
		rules.Seat4: {
			rules.Wan5, rules.Wan6, rules.Wan7, rules.Wan8,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
	}

	bot := &inspectingBot{id: table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true}}
	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-proj-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		nil,
		table.WithBotFactory(&singleBotFactory{bot: bot}),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				// Dealer extra = EastWind; Seat2 draw = Wan1 (4th Wan1); Seat2 supplement = WhiteDragon (pair -> SelfWin!).
				return buildTableTestWall(t, rules.Seat1, hands, rules.EastWind, []rules.Tile{rules.Wan1, rules.WhiteDragon}), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	// SnapshotFor before match starts has Hand == nil; invalid/unseated seats fail cleanly.
	openView, err := tbl.SnapshotFor(ctx, rules.Seat1)
	if err != nil || openView.Hand != nil || openView.ViewerSeat != rules.Seat1 {
		t.Fatalf("open SnapshotFor(Seat1) = %+v, err=%v", openView, err)
	}
	if _, err := tbl.SnapshotFor(ctx, rules.SeatUnknown); !errors.Is(err, table.ErrInvalidSeat) {
		t.Fatalf("SnapshotFor(SeatUnknown) err = %v, want ErrInvalidSeat", err)
	}
	if _, err := tbl.SnapshotFor(ctx, rules.Seat2); !errors.Is(err, table.ErrNotSeated) {
		t.Fatalf("SnapshotFor(unseated Seat2) err = %v, want ErrNotSeated", err)
	}

	sessB, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}
	sessC, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Carol", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Carol: %v", err)
	}
	if _, err := tbl.AddBot(ctx, "Alice"); err != nil {
		t.Fatalf("AddBot QKMJ0: %v", err)
	}

	// Seat1 (host) discards EastWind (nobody claims it -> Seat2 draws Wan1).
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.EastWind}); err != nil {
		t.Fatalf("Seat1 Discard: %v", err)
	}
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDraw}); err != nil {
		t.Fatalf("Seat2 Draw: %v", err)
	}
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat2,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareConcealedKong,
		Tile:        rules.Wan1,
	}); err != nil {
		t.Fatalf("Seat2 ConcealedKong: %v", err)
	}

	// Pre-reveal check: Host (Seat1), Member (Seat3), and Bot (Seat4) must ALL see masked concealed kong and nil Revealed.
	for _, s := range []rules.Seat{rules.Seat1, rules.Seat3, rules.Seat4} {
		view, err := tbl.SnapshotFor(ctx, s)
		if err != nil {
			t.Fatalf("SnapshotFor(%v): %v", s, err)
		}
		if view.Hand == nil || view.Hand.Revealed != nil {
			t.Fatalf("seat %v unexpected Hand/Revealed before win: %+v", s, view.Hand)
		}
		melds := view.Hand.Seats[rules.Seat2].Melds
		if len(melds) != 1 || melds[0].Kind != rules.MeldConcealedKong || len(melds[0].Tiles) != 0 {
			t.Fatalf("seat %v leaked Seat2 concealed kong: %+v", s, melds)
		}
		if view.Hand.Private.Seat != s {
			t.Fatalf("seat %v Private.Seat = %v", s, view.Hand.Private.Seat)
		}
	}

	// Seat2 sees its OWN concealed kong faces and WaitingDraw=true.
	view2, err := tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil {
		t.Fatalf("SnapshotFor(Seat2): %v", err)
	}
	if len(view2.Hand.Seats[rules.Seat2].Melds[0].Tiles) != 4 || !view2.Hand.Private.WaitingDraw {
		t.Fatalf("Seat2 own view missing concealed kong faces or WaitingDraw: %+v", view2.Hand)
	}

	// Mutating SnapshotFor slices must not affect table state.
	origHost := view2.Table.Seats[0].Username
	view2.Table.Seats[0].Username = "MUTATED"
	view2Fresh, err := tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil {
		t.Fatalf("SnapshotFor(Seat2) fresh: %v", err)
	}
	if view2Fresh.Table.Seats[0].Username != origHost {
		t.Fatalf("TableSummary mutated via snapshot: got %q, want %q", view2Fresh.Table.Seats[0].Username, origHost)
	}

	// Seat2 draws supplement WhiteDragon and declares SelfWin -> all hands revealed!
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDraw}); err != nil {
		t.Fatalf("Seat2 supplement Draw: %v", err)
	}
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat2,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("Seat2 SelfWin: %v", err)
	}

	view1After, err := tbl.SnapshotFor(ctx, rules.Seat1)
	if err != nil {
		t.Fatalf("SnapshotFor(Seat1) after win: %v", err)
	}
	if len(view1After.Hand.Revealed) != 4 || len(view1After.Hand.Seats[rules.Seat2].Melds[0].Tiles) != 4 {
		t.Fatalf("Host view after reveal missing hands or unmasked kong: %+v", view1After.Hand)
	}

	// Verify ZERO private event leakage across all 4 streams (including host and bot!).
	assertNoPrivateLeakForSeat(t, rules.Seat1, drainAvailable(hostSess.Events()))
	assertNoPrivateLeakForSeat(t, rules.Seat2, drainAvailable(sessB.Events()))
	assertNoPrivateLeakForSeat(t, rules.Seat3, drainAvailable(sessC.Events()))
	tbl.Close() // ensures bot goroutine has drained and stopped cleanly before inspecting recordedEvents
	assertNoPrivateLeakForSeat(t, rules.Seat4, bot.recordedEvents())
}

func TestTable_SlowConsumer_MemberEvictedWithoutBlockingOthers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	settler := &fakeHandSettler{}
	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-slow-mem",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(11, 12),
		table.WithEventBuffer(24),
		table.WithHandSettler(settler),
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

	// Start active drainers for Alice and Carol before 4th join; Dave will start immediately after Join.
	var wg sync.WaitGroup
	var startedWG sync.WaitGroup
	startedWG.Add(3)
	bobLeftSeen := make(chan table.SeatLeftEvent, 1)
	startDrainer := func(s *table.PlayerSession) {
		wg.Go(func() {
			sawMatchStart := false
			for ev := range s.Events() {
				if re, ok := ev.(table.RulesEvent); ok {
					if _, isStart := re.Event.(rules.MatchStartedEvent); isStart && !sawMatchStart {
						sawMatchStart = true
						startedWG.Done()
					}
				}
				if left, ok := ev.(table.SeatLeftEvent); ok && left.Username == "Bob" {
					select {
					case bobLeftSeen <- left:
					default:
					}
				}
			}
		})
	}
	startDrainer(hostSess)
	startDrainer(sessC)

	sessD, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Dave", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Dave: %v", err)
	}
	startDrainer(sessD)
	startedWG.Wait()

	// Bob never reads sessB.Events(); flood enough chats to overflow Bob's 24-slot buffer.
	for range 30 {
		if err := tbl.SendChat(ctx, "Alice", "ping"); err != nil {
			t.Fatalf("SendChat during slow consumer: %v", err)
		}
	}

	select {
	case left := <-bobLeftSeen:
		if left.Reason != table.LeaveReasonSlowConsumer {
			t.Fatalf("Bob leave reason = %v, want LeaveReasonSlowConsumer", left.Reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow consumer Bob eviction")
	}

	// Bob's channel must eventually drain to closed (not hang).
	waitForChannelClose(t, sessB.Events())

	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary after slow eviction: %v", err)
	}
	if sum.State != table.StateOpen || len(sum.Seats) != 3 {
		t.Fatalf("summary after slow eviction = %+v, want Open with 3 seats", sum)
	}

	settler.mu.Lock()
	abandoned := append([]string(nil), settler.abandoned...)
	settler.mu.Unlock()
	if len(abandoned) != 1 || abandoned[0] != "Bob" {
		t.Fatalf("abandoned = %v, want [Bob]", abandoned)
	}

	tbl.Close()
	wg.Wait()
}

func TestTable_SlowConsumer_HostOverflowDissolvesTable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-slow-host",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(13, 14),
		table.WithEventBuffer(2),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	sessB, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}

	joinedSeen := make(chan struct{})
	dissolvedSeen := make(chan table.DissolvedEvent, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		signaledJoin := false
		for ev := range sessB.Events() {
			if _, ok := ev.(table.SeatJoinedEvent); ok && !signaledJoin {
				signaledJoin = true
				close(joinedSeen)
			}
			if d, ok := ev.(table.DissolvedEvent); ok {
				select {
				case dissolvedSeen <- d:
				default:
				}
			}
		}
	})
	<-joinedSeen

	// Host Alice never reads hostSess.Events(); Bob sends chats past buffer capacity -> host evicted -> table dissolves.
	for range 10 {
		err := tbl.SendChat(ctx, "Bob", "overflow host")
		if errors.Is(err, table.ErrTableClosed) {
			break
		}
		// Give Bob's reader a chance to drain its 2-slot buffer between chats.
		runtime.Gosched()
	}

	select {
	case <-tbl.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("table did not dissolve when host overflowed event queue")
	}
	select {
	case <-dissolvedSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("Bob did not receive DissolvedEvent on host slow-consumer eviction")
	}
	waitForChannelClose(t, hostSess.Events())
	wg.Wait()
}

func TestTable_ConcurrentBroadcastAndDeparture_NoChannelPanic(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-race-storm",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(15, 16),
		table.WithEventBuffer(8),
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

	var wg sync.WaitGroup
	for _, s := range []*table.PlayerSession{hostSess, sessB, sessC} {
		wg.Go(func() {
			for range s.Events() {
			}
		})
	}
	wg.Go(func() {
		for range 30 {
			if err := tbl.SendChat(ctx, "Alice", "storm"); err != nil && !errors.Is(err, table.ErrTableClosed) {
				t.Errorf("unexpected SendChat error: %v", err)
				return
			}
		}
	})
	wg.Go(func() {
		for range 15 {
			if _, err := tbl.SnapshotFor(ctx, rules.Seat1); err != nil && !errors.Is(err, table.ErrTableClosed) {
				t.Errorf("unexpected SnapshotFor error: %v", err)
				return
			}
		}
	})
	wg.Go(func() {
		time.Sleep(time.Millisecond)
		if err := tbl.Kick(ctx, "Alice", "Bob"); err != nil && !errors.Is(err, table.ErrTableClosed) && !errors.Is(err, table.ErrNotSeated) {
			t.Errorf("unexpected Kick error: %v", err)
		}
		if err := tbl.Leave(ctx, "Carol"); err != nil && !errors.Is(err, table.ErrTableClosed) && !errors.Is(err, table.ErrNotSeated) {
			t.Errorf("unexpected Leave error: %v", err)
		}
		tbl.Close()
	})
	wg.Wait()
}
