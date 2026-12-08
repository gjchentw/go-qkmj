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

func waitForEvent[T table.Event](t *testing.T, ch <-chan table.Event) T {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				var zero T
				t.Fatalf("event channel closed before receiving %T", zero)
			}
			if typed, ok := ev.(T); ok {
				return typed
			}
		case <-deadline:
			var zero T
			t.Fatalf("timed out waiting for %T", zero)
		}
	}
}

func waitForChannelClose(t *testing.T, ch <-chan table.Event) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for player event channel to close")
		}
	}
}

func TestTable_LifecycleSeatingAndAutoStart(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-life-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(1, 2),
		table.WithNote("新手桌"),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	if hostSess.Seat() != rules.Seat1 {
		t.Fatalf("host seat = %v, want Seat1", hostSess.Seat())
	}
	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.State != table.StateOpen || len(sum.Seats) != 1 || sum.HostUsername != "Alice" || sum.Note != "新手桌" {
		t.Fatalf("unexpected initial summary: %+v", sum)
	}

	// Duplicate username (case-insensitive) is rejected.
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "alice", Balance: 20000}, ""); !errors.Is(err, table.ErrAlreadySeated) {
		t.Fatalf("duplicate join err = %v, want ErrAlreadySeated", err)
	}

	// Negative balance player can join (QKMJ 95p3+ has no negative seating threshold).
	sessB, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: -5000}, "")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}
	if sessB.Seat() != rules.Seat2 {
		t.Fatalf("Bob seat = %v, want Seat2", sessB.Seat())
	}

	sessC, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Carol", Balance: 18000}, "")
	if err != nil {
		t.Fatalf("Join Carol: %v", err)
	}
	if sessC.Seat() != rules.Seat3 {
		t.Fatalf("Carol seat = %v, want Seat3", sessC.Seat())
	}

	// Bob leaves -> Seat2 becomes the lowest available seat -> Dave takes Seat2.
	if err := tbl.Leave(ctx, "Bob"); err != nil {
		t.Fatalf("Leave Bob: %v", err)
	}
	waitForChannelClose(t, sessB.Events())

	sessD, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Dave", Balance: 22000}, "")
	if err != nil {
		t.Fatalf("Join Dave: %v", err)
	}
	if sessD.Seat() != rules.Seat2 {
		t.Fatalf("Dave seat = %v, want Seat2 (lowest empty seat)", sessD.Seat())
	}

	// 4th player Eve takes Seat4 -> match auto-starts immediately!
	sessE, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Eve", Balance: 25000}, "")
	if err != nil {
		t.Fatalf("Join Eve: %v", err)
	}
	if sessE.Seat() != rules.Seat4 {
		t.Fatalf("Eve seat = %v, want Seat4", sessE.Seat())
	}

	sum, err = tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary playing: %v", err)
	}
	if sum.State != table.StatePlaying || len(sum.Seats) != 4 {
		t.Fatalf("summary after 4th join = %+v, want Playing with 4 seats", sum)
	}

	// 5th player rejected with ErrTableFull.
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Frank", Balance: 20000}, ""); !errors.Is(err, table.ErrTableFull) {
		t.Fatalf("5th join err = %v, want ErrTableFull", err)
	}

	// All 4 seats must receive MatchStartedEvent wrapped in RulesEvent.
	for _, s := range []*table.PlayerSession{hostSess, sessD, sessC, sessE} {
		re := waitForEvent[table.RulesEvent](t, s.Events())
		if _, ok := re.Event.(rules.MatchStartedEvent); !ok {
			t.Fatalf("seat %v first rules event = %T, want MatchStartedEvent", s.Seat(), re.Event)
		}
	}

	// Member Dave leaves mid-hand -> hand aborts, table returns to Open with 3 remaining players.
	if err := tbl.Leave(ctx, "Dave"); err != nil {
		t.Fatalf("Leave Dave mid-hand: %v", err)
	}
	waitForChannelClose(t, sessD.Events())

	sum, err = tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary after member leave: %v", err)
	}
	if sum.State != table.StateOpen || len(sum.Seats) != 3 {
		t.Fatalf("summary after member leave = %+v, want Open with 3 seats", sum)
	}

	// Host Alice leaves -> table dissolves immediately and closes all channels.
	if err := tbl.Leave(ctx, "Alice"); err != nil {
		t.Fatalf("Leave Alice (host): %v", err)
	}
	waitForEvent[table.DissolvedEvent](t, sessC.Events())
	waitForChannelClose(t, sessC.Events())
	waitForChannelClose(t, sessE.Events())
	waitForChannelClose(t, hostSess.Events())

	select {
	case <-tbl.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("table actor did not exit after host left")
	}

	// Any subsequent call on a dissolved table returns ErrTableClosed immediately.
	if _, err := tbl.Summary(ctx); !errors.Is(err, table.ErrTableClosed) {
		t.Fatalf("Summary after dissolve = %v, want ErrTableClosed", err)
	}
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Grace", Balance: 20000}, ""); !errors.Is(err, table.ErrTableClosed) {
		t.Fatalf("Join after dissolve = %v, want ErrTableClosed", err)
	}
}

func TestTable_GracefulCloseAndNoGoroutineLeaks(t *testing.T) {
	// Not parallel so goroutine count measurement is clean.
	runtime.GC()
	time.Sleep(10 * time.Millisecond)
	before := runtime.NumGoroutine()

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			tblCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tbl, hostSess, err := table.NewTable(
				tblCtx,
				"tbl-leak",
				table.PlayerIdentity{Username: "Host", Balance: 20000},
				rand.NewPCG(uint64(i+1), 99),
			)
			if err != nil {
				t.Errorf("NewTable: %v", err)
				return
			}
			if _, err := tbl.Join(tblCtx, table.PlayerIdentity{Username: "P2", Balance: 20000}, ""); err != nil {
				t.Errorf("Join P2: %v", err)
				return
			}
			if i%2 == 0 {
				cancel()
				<-tbl.Done()
			} else {
				tbl.Close()
				tbl.Close() // idempotent
			}
			waitForChannelClose(t, hostSess.Events())
			if err := tbl.Leave(t.Context(), "Host"); !errors.Is(err, table.ErrTableClosed) {
				t.Errorf("Leave after close = %v, want ErrTableClosed", err)
			}
		})
	}
	wg.Wait()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= before+2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("possible goroutine leak: before=%d after=%d", before, runtime.NumGoroutine())
}

type fakeBlockChecker struct {
	mu      sync.Mutex
	blocked map[[2]string]bool
}

func (f *fakeBlockChecker) IsBlocked(_ context.Context, blocker, blocked string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.blocked[[2]string{blocker, blocked}], nil
}

func TestTable_HostGovernance_MuteNoteKickPasswordAndBlocklist(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	blocker := &fakeBlockChecker{
		blocked: map[[2]string]bool{
			{"Alice", "BlockedByHost"}: true,
			{"BlockedMember", "Bob"}:   true,
		},
	}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-gov-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(7, 8),
		table.WithPassword("secret-42"),
		table.WithMuted(true),
		table.WithBlockChecker(blocker),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()

	sum, err := tbl.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if !sum.HasPassword || !sum.Muted {
		t.Fatalf("Summary = %+v, want HasPassword=true Muted=true", sum)
	}

	// Wrong password rejected.
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "wrong"); !errors.Is(err, table.ErrInvalidPassword) {
		t.Fatalf("wrong password err = %v, want ErrInvalidPassword", err)
	}
	// Blocked by host rejected even with right password.
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "BlockedByHost", Balance: 20000}, "secret-42"); !errors.Is(err, table.ErrBlockedByTableMember) {
		t.Fatalf("blocked by host err = %v, want ErrBlockedByTableMember", err)
	}

	// Valid join with right password succeeds.
	sessB, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "secret-42")
	if err != nil {
		t.Fatalf("Join Bob: %v", err)
	}
	// Mutual block with seated member Bob rejected.
	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "BlockedMember", Balance: 20000}, "secret-42"); !errors.Is(err, table.ErrBlockedByTableMember) {
		t.Fatalf("mutual block with Bob err = %v, want ErrBlockedByTableMember", err)
	}

	// Chat rejected while muted (for both member and host).
	if err := tbl.SendChat(ctx, "Bob", "hello"); !errors.Is(err, table.ErrTableMuted) {
		t.Fatalf("SendChat while muted err = %v, want ErrTableMuted", err)
	}
	if err := tbl.SendChat(ctx, "Alice", "hello"); !errors.Is(err, table.ErrTableMuted) {
		t.Fatalf("host SendChat while muted err = %v, want ErrTableMuted", err)
	}

	// Non-host cannot toggle mute, set note, or kick.
	if err := tbl.SetMuted(ctx, "Bob", false); !errors.Is(err, table.ErrNotHost) {
		t.Fatalf("non-host SetMuted err = %v, want ErrNotHost", err)
	}
	if err := tbl.SetNote(ctx, "Bob", "hack"); !errors.Is(err, table.ErrNotHost) {
		t.Fatalf("non-host SetNote err = %v, want ErrNotHost", err)
	}
	if err := tbl.Kick(ctx, "Bob", "Alice"); !errors.Is(err, table.ErrNotHost) {
		t.Fatalf("non-host Kick err = %v, want ErrNotHost", err)
	}

	// Host unmutes -> chat works; empty chat rejected.
	if err := tbl.SetMuted(ctx, "Alice", false); err != nil {
		t.Fatalf("SetMuted(false): %v", err)
	}
	mc := waitForEvent[table.MutedChangedEvent](t, sessB.Events())
	if mc.Muted || mc.ByUsername != "Alice" {
		t.Fatalf("unexpected MutedChangedEvent: %+v", mc)
	}
	if err := tbl.SendChat(ctx, "Bob", "   "); !errors.Is(err, table.ErrEmptyChat) {
		t.Fatalf("empty chat err = %v, want ErrEmptyChat", err)
	}
	if err := tbl.SendChat(ctx, "Bob", "大家好"); err != nil {
		t.Fatalf("SendChat: %v", err)
	}
	chatEv := waitForEvent[table.ChatEvent](t, hostSess.Events())
	if chatEv.Username != "Bob" || chatEv.Message != "大家好" || chatEv.Seat != rules.Seat2 || chatEv.IsBot {
		t.Fatalf("unexpected ChatEvent: %+v", chatEv)
	}
	var _ table.SummaryReader = tbl

	// Host sets note.
	if err := tbl.SetNote(ctx, "Alice", "歡樂三缺一"); err != nil {
		t.Fatalf("SetNote: %v", err)
	}
	noteEv := waitForEvent[table.NoteChangedEvent](t, sessB.Events())
	if noteEv.Note != "歡樂三缺一" {
		t.Fatalf("unexpected NoteChangedEvent: %+v", noteEv)
	}

	// Host cannot kick self.
	if err := tbl.Kick(ctx, "Alice", "Alice"); !errors.Is(err, table.ErrCannotKickSelf) {
		t.Fatalf("Kick self err = %v, want ErrCannotKickSelf", err)
	}

	// Host kicks Bob -> Bob receives SeatLeftEvent(Kicked), channel closes, and Bob cannot rejoin (case-insensitive).
	if err := tbl.Kick(ctx, "Alice", "Bob"); err != nil {
		t.Fatalf("Kick Bob: %v", err)
	}
	leftEv := waitForEvent[table.SeatLeftEvent](t, sessB.Events())
	if leftEv.Reason != table.LeaveReasonKicked || leftEv.Username != "Bob" {
		t.Fatalf("unexpected kicked event: %+v", leftEv)
	}
	waitForChannelClose(t, sessB.Events())

	if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "BOB", Balance: 20000}, "secret-42"); !errors.Is(err, table.ErrKickedFromTable) {
		t.Fatalf("rejoin after kick err = %v, want ErrKickedFromTable", err)
	}
}

type fakeBot struct {
	id      table.PlayerIdentity
	mu      sync.Mutex
	stopped bool
	cancel  context.CancelFunc
	done    chan struct{}
}

func (b *fakeBot) Identity() table.PlayerIdentity { return b.id }

func (b *fakeBot) Start(player table.Player, submitter table.ActionSubmitter) {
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
				// Exercise reverse calls back into Table to ensure deadlock-free Stop().
				if re, ok := ev.(table.RulesEvent); ok {
					if dp, ok := re.Event.(rules.DrawPromptEvent); ok && dp.Seat == player.Seat() {
						if err := submitter.SubmitAction(ctx, rules.PlayerAction{Seat: player.Seat(), Kind: rules.ActionDraw}); err != nil {
							return
						}
					}
				}
			}
		}
	}()
}

func (b *fakeBot) Stop() {
	b.mu.Lock()
	cancel := b.cancel
	done := b.done
	b.stopped = true
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

type fakeBotFactory struct {
	mu       sync.Mutex
	pool     []string
	inUse    map[string]bool
	released []string
	forceDup string
}

func newFakeBotFactory(names ...string) *fakeBotFactory {
	return &fakeBotFactory{
		pool:  names,
		inUse: make(map[string]bool),
	}
}

func (f *fakeBotFactory) AcquireBot(_ context.Context, _ string, exclude []string) (table.BotHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.forceDup != "" {
		name := f.forceDup
		f.forceDup = ""
		return &fakeBot{id: table.PlayerIdentity{Username: name, Balance: 20000, IsBot: true}}, nil
	}
	excluded := make(map[string]bool, len(exclude))
	for _, n := range exclude {
		excluded[n] = true
	}
	for _, name := range f.pool {
		if !f.inUse[name] && !excluded[name] {
			f.inUse[name] = true
			return &fakeBot{id: table.PlayerIdentity{Username: name, Balance: 20000, IsBot: true}}, nil
		}
	}
	return nil, errors.New("no free bots")
}

func (f *fakeBotFactory) ReleaseBot(bot table.BotHandle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := bot.Identity().Username
	delete(f.inUse, name)
	f.released = append(f.released, name)
}

func TestTable_AddBotRemoveBot_And_DeadlockFreeBotStop(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("AddBot without factory fails", func(t *testing.T) {
		t.Parallel()
		tbl, _, err := table.NewTable(ctx, "tbl-nobot", table.PlayerIdentity{Username: "Alice", Balance: 20000}, rand.NewPCG(1, 2))
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()
		if _, err := tbl.AddBot(ctx, "Alice"); !errors.Is(err, table.ErrBotFactoryNotConfigured) {
			t.Fatalf("AddBot err = %v, want ErrBotFactoryNotConfigured", err)
		}
	})

	t.Run("Host adds bots, kicks bot without rejoin ban, and dissolves cleanly", func(t *testing.T) {
		t.Parallel()
		factory := newFakeBotFactory("QKMJ0", "QKMJ1", "QKMJ2")
		tbl, _, err := table.NewTable(
			ctx,
			"tbl-bot-1",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(3, 4),
			table.WithBotFactory(factory),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		defer tbl.Close()

		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, ""); err != nil {
			t.Fatalf("Join Bob: %v", err)
		}
		// Non-host cannot add bot.
		if _, err := tbl.AddBot(ctx, "Bob"); !errors.Is(err, table.ErrNotHost) {
			t.Fatalf("non-host AddBot err = %v, want ErrNotHost", err)
		}

		// Host adds QKMJ0 at Seat3.
		bot1, err := tbl.AddBot(ctx, "Alice")
		if err != nil {
			t.Fatalf("AddBot 1: %v", err)
		}
		if bot1.Seat != rules.Seat3 || bot1.Username != "QKMJ0" || !bot1.IsBot {
			t.Fatalf("unexpected bot1 seat: %+v", bot1)
		}

		// Buggy factory returning duplicate QKMJ0 must be rejected and released.
		factory.mu.Lock()
		factory.forceDup = "QKMJ0"
		factory.mu.Unlock()
		if _, err := tbl.AddBot(ctx, "Alice"); !errors.Is(err, table.ErrDuplicateBot) {
			t.Fatalf("duplicate bot err = %v, want ErrDuplicateBot", err)
		}

		// Host adds QKMJ1 at Seat4 -> match auto-starts!
		bot2, err := tbl.AddBot(ctx, "Alice")
		if err != nil {
			t.Fatalf("AddBot 2: %v", err)
		}
		if bot2.Seat != rules.Seat4 || bot2.Username != "QKMJ1" {
			t.Fatalf("unexpected bot2 seat: %+v", bot2)
		}
		// Cannot add bot while Playing.
		if _, err := tbl.AddBot(ctx, "Alice"); !errors.Is(err, table.ErrNotOpen) {
			t.Fatalf("AddBot while playing err = %v, want ErrNotOpen", err)
		}

		// Host kicks QKMJ0 mid-hand -> match returns to Open, QKMJ0 is released, and QKMJ0 is NOT banned from re-adding.
		if err := tbl.Kick(ctx, "Alice", "QKMJ0"); err != nil {
			t.Fatalf("Kick QKMJ0: %v", err)
		}
		sum, err := tbl.Summary(ctx)
		if err != nil {
			t.Fatalf("Summary after kick bot: %v", err)
		}
		if sum.State != table.StateOpen || len(sum.Seats) != 3 {
			t.Fatalf("summary after kick bot = %+v, want Open with 3 seats", sum)
		}

		// Re-adding bot gets QKMJ0 back cleanly (proving bot was released and not in kickedUsers).
		botReadded, err := tbl.AddBot(ctx, "Alice")
		if err != nil {
			t.Fatalf("re-AddBot: %v", err)
		}
		if botReadded.Seat != rules.Seat3 || botReadded.Username != "QKMJ0" {
			t.Fatalf("re-added bot = %+v, want Seat3/QKMJ0", botReadded)
		}

		// RemoveBot works on bots and rejects human seats.
		if err := tbl.RemoveBot(ctx, "Alice", rules.Seat2); !errors.Is(err, table.ErrNotBot) {
			t.Fatalf("RemoveBot on human err = %v, want ErrNotBot", err)
		}
		if err := tbl.RemoveBot(ctx, "Alice", rules.Seat3); err != nil {
			t.Fatalf("RemoveBot Seat3: %v", err)
		}

		// Host leaves -> table dissolves and remaining QKMJ1 is stopped & released cleanly.
		if err := tbl.Leave(ctx, "Alice"); err != nil {
			t.Fatalf("Host Leave: %v", err)
		}
		<-tbl.Done()

		factory.mu.Lock()
		inUseCount := len(factory.inUse)
		factory.mu.Unlock()
		if inUseCount != 0 {
			t.Fatalf("bots still in use after dissolve: %d", inUseCount)
		}
	})
}

func TestTable_IDAndErrorGuards(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("NewTable rejects invalid config", func(t *testing.T) {
		t.Parallel()
		//nolint:staticcheck,contextcheck // Intentionally testing nil context guard in NewTable.
		if _, _, err := table.NewTable(nil, "tbl-x", table.PlayerIdentity{Username: "Alice"}, rand.NewPCG(1, 2)); !errors.Is(err, table.ErrInvalidConfig) {
			t.Fatalf("nil ctx err = %v, want ErrInvalidConfig", err)
		}
		if _, _, err := table.NewTable(ctx, "", table.PlayerIdentity{Username: "Alice"}, rand.NewPCG(1, 2)); !errors.Is(err, table.ErrInvalidConfig) {
			t.Fatalf("empty id err = %v, want ErrInvalidConfig", err)
		}
		if _, _, err := table.NewTable(ctx, "tbl-bad-delay", table.PlayerIdentity{Username: "Alice"}, rand.NewPCG(1, 2), table.WithAutoPlayDelay(-time.Millisecond)); !errors.Is(err, table.ErrInvalidConfig) {
			t.Fatalf("negative auto-play delay err = %v, want ErrInvalidConfig", err)
		}
		if table.DefaultAutoPlayDelay <= 0 {
			t.Fatalf("DefaultAutoPlayDelay = %v, want > 0", table.DefaultAutoPlayDelay)
		}
		if table.ErrRiichiAutoPlay == nil {
			t.Fatal("ErrRiichiAutoPlay must be non-nil")
		}
		tblZero, _, err := table.NewTable(ctx, "tbl-zero-delay", table.PlayerIdentity{Username: "Alice"}, rand.NewPCG(1, 2), table.WithAutoPlayDelay(0))
		if err != nil {
			t.Fatalf("WithAutoPlayDelay(0) err = %v", err)
		}
		tblZero.Close()
	})

	t.Run("ID accessor, guard errors, and dissolved table rejection", func(t *testing.T) {
		t.Parallel()
		tbl, _, err := table.NewTable(
			ctx,
			"tbl-guards",
			table.PlayerIdentity{Username: "Alice", Balance: 20000},
			rand.NewPCG(9, 10),
			table.WithPassword("pass123"),
		)
		if err != nil {
			t.Fatalf("NewTable: %v", err)
		}
		if tbl.ID() != "tbl-guards" {
			t.Fatalf("ID() = %q, want tbl-guards", tbl.ID())
		}

		// Join validation: invalid identity, wrong password, success with right password.
		if _, err := tbl.Join(ctx, table.PlayerIdentity{}, "pass123"); !errors.Is(err, table.ErrInvalidConfig) {
			t.Fatalf("Join(empty) err = %v, want ErrInvalidConfig", err)
		}
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob"}, "wrong"); !errors.Is(err, table.ErrInvalidPassword) {
			t.Fatalf("Join(wrong pass) err = %v, want ErrInvalidPassword", err)
		}
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: "Bob", Balance: 20000}, "pass123"); err != nil {
			t.Fatalf("Join(Bob): %v", err)
		}

		// RemoveBot guards: non-host, invalid seat, empty seat.
		if err := tbl.RemoveBot(ctx, "Bob", rules.Seat3); !errors.Is(err, table.ErrNotHost) {
			t.Fatalf("RemoveBot(non-host) err = %v, want ErrNotHost", err)
		}
		if err := tbl.RemoveBot(ctx, "Alice", rules.SeatUnknown); !errors.Is(err, table.ErrInvalidSeat) {
			t.Fatalf("RemoveBot(unknown seat) err = %v, want ErrInvalidSeat", err)
		}
		if err := tbl.RemoveBot(ctx, "Alice", rules.Seat3); !errors.Is(err, table.ErrNotSeated) {
			t.Fatalf("RemoveBot(empty seat) err = %v, want ErrNotSeated", err)
		}

		// Kick / Chat / Mute / Note guards.
		if err := tbl.Kick(ctx, "Bob", "Alice"); !errors.Is(err, table.ErrNotHost) {
			t.Fatalf("Kick(non-host) err = %v, want ErrNotHost", err)
		}
		if err := tbl.Kick(ctx, "Alice", "Nobody"); !errors.Is(err, table.ErrNotSeated) {
			t.Fatalf("Kick(missing) err = %v, want ErrNotSeated", err)
		}
		if err := tbl.SendChat(ctx, "Nobody", "hello"); !errors.Is(err, table.ErrNotSeated) {
			t.Fatalf("SendChat(unseated) err = %v, want ErrNotSeated", err)
		}
		if err := tbl.SetMuted(ctx, "Bob", true); !errors.Is(err, table.ErrNotHost) {
			t.Fatalf("SetMuted(non-host) err = %v, want ErrNotHost", err)
		}
		if err := tbl.SetNote(ctx, "Bob", "hi"); !errors.Is(err, table.ErrNotHost) {
			t.Fatalf("SetNote(non-host) err = %v, want ErrNotHost", err)
		}
		if err := tbl.Leave(ctx, "Nobody"); !errors.Is(err, table.ErrNotSeated) {
			t.Fatalf("Leave(unseated) err = %v, want ErrNotSeated", err)
		}

		// Close table and verify operations fail cleanly with ErrTableClosed.
		tbl.Close()
		if _, err := tbl.Summary(ctx); !errors.Is(err, table.ErrTableClosed) {
			t.Fatalf("Summary after Close err = %v, want ErrTableClosed", err)
		}
	})
}
