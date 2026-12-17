package bot

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type timestampedEvent struct {
	kind   string // "chat" or "action"
	at     time.Time
	action rules.PlayerAction
	msg    string
}

type recordingTableClient struct {
	mu      sync.Mutex
	log     []timestampedEvent
	actions chan rules.PlayerAction
	chats   chan string
}

func newRecordingTableClient() *recordingTableClient {
	return &recordingTableClient{
		actions: make(chan rules.PlayerAction, 16),
		chats:   make(chan string, 16),
	}
}

func (r *recordingTableClient) SubmitAction(_ context.Context, action rules.PlayerAction) error {
	r.mu.Lock()
	r.log = append(r.log, timestampedEvent{kind: "action", at: time.Now(), action: action})
	r.mu.Unlock()
	r.actions <- action
	return nil
}

func (r *recordingTableClient) SendChat(_ context.Context, _, message string) error {
	r.mu.Lock()
	r.log = append(r.log, timestampedEvent{kind: "chat", at: time.Now(), msg: message})
	r.mu.Unlock()
	r.chats <- message
	return nil
}

func (r *recordingTableClient) Events() []timestampedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]timestampedEvent, len(r.log))
	copy(out, r.log)
	return out
}

type callbackDelayedPolicy struct {
	delay  time.Duration
	inner  DecisionPolicy
	onDone func()
}

func (d *callbackDelayedPolicy) Decide(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error) {
	if d.delay > 0 {
		timer := time.NewTimer(d.delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return rules.PlayerAction{}, ctx.Err()
		case <-timer.C:
		}
	}
	act, err := d.inner.Decide(ctx, req)
	if d.onDone != nil {
		d.onDone()
	}
	return act, err
}

func TestBot_PacingOptionValidation(t *testing.T) {
	t.Parallel()

	id := table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true}
	policy := NewHeuristicPolicy()

	// Verify exported default constants.
	if DefaultThinkScale != 1.0 {
		t.Fatalf("DefaultThinkScale = %v, want 1.0", DefaultThinkScale)
	}
	if MaxThinkScale != 3.0 {
		t.Fatalf("MaxThinkScale = %v, want 3.0", MaxThinkScale)
	}
	if DefaultBanterWaitTimeout != 4*time.Second {
		t.Fatalf("DefaultBanterWaitTimeout = %v, want 4s", DefaultBanterWaitTimeout)
	}
	if DefaultPostBanterBeat != 400*time.Millisecond {
		t.Fatalf("DefaultPostBanterBeat = %v, want 400ms", DefaultPostBanterBeat)
	}

	validScales := []float64{0, 0.5, 1.0, 2.5, 3.0}
	for _, s := range validScales {
		if _, err := NewBot(id, policy, WithThinkScale(s)); err != nil {
			t.Fatalf("WithThinkScale(%v) unexpected err = %v", s, err)
		}
	}

	invalidScales := []float64{-0.01, -1.0, 3.01, 10.0, math.NaN(), math.Inf(1), math.Inf(-1)}
	for _, s := range invalidScales {
		if _, err := NewBot(id, policy, WithThinkScale(s)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("WithThinkScale(%v) err = %v, want ErrInvalidConfig", s, err)
		}
	}

	if _, err := NewBot(id, policy, WithBanterWaitTimeout(0)); err != nil {
		t.Fatalf("WithBanterWaitTimeout(0) unexpected err = %v", err)
	}
	if _, err := NewBot(id, policy, WithBanterWaitTimeout(2*time.Second)); err != nil {
		t.Fatalf("WithBanterWaitTimeout(2s) unexpected err = %v", err)
	}
	if _, err := NewBot(id, policy, WithBanterWaitTimeout(-1*time.Millisecond)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WithBanterWaitTimeout(-1ms) err = %v, want ErrInvalidConfig", err)
	}
}

func TestBot_ComputeThinkDelayRanges(t *testing.T) {
	t.Parallel()

	id := table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true}
	b, err := NewBot(id, NewHeuristicPolicy(), WithThinkScale(1.0), WithBanterRNG(rand.NewPCG(42, 99)))
	if err != nil {
		t.Fatalf("NewBot() err = %v", err)
	}

	cases := []struct {
		name   string
		action rules.PlayerAction
		minD   time.Duration
		maxD   time.Duration
	}{
		{
			name:   "draw",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDraw},
			minD:   400 * time.Millisecond,
			maxD:   800 * time.Millisecond,
		},
		{
			name:   "discard",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan1},
			minD:   1200 * time.Millisecond,
			maxD:   2600 * time.Millisecond,
		},
		{
			name:   "claim_pong",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionClaim, Claim: rules.ClaimPong},
			minD:   800 * time.Millisecond,
			maxD:   1600 * time.Millisecond,
		},
		{
			name:   "claim_win",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionClaim, Claim: rules.ClaimWin},
			minD:   600 * time.Millisecond,
			maxD:   1000 * time.Millisecond,
		},
		{
			name:   "self_declare_kong",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionSelfDeclare, SelfDeclare: rules.SelfDeclareConcealedKong},
			minD:   800 * time.Millisecond,
			maxD:   1600 * time.Millisecond,
		},
		{
			name:   "self_declare_win",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionSelfDeclare, SelfDeclare: rules.SelfDeclareSelfWin},
			minD:   600 * time.Millisecond,
			maxD:   1000 * time.Millisecond,
		},
		{
			name:   "claim_chow",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionClaim, Claim: rules.ClaimChow},
			minD:   800 * time.Millisecond,
			maxD:   1600 * time.Millisecond,
		},
		{
			name:   "ready",
			action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionReady},
			minD:   1200 * time.Millisecond,
			maxD:   1200 * time.Millisecond,
		},
	}

	for _, tc := range cases {
		for range 30 {
			got := b.computeThinkDelay(tc.action)
			if got < tc.minD || got > tc.maxD {
				t.Fatalf("%s: computeThinkDelay() = %v, want within [%v, %v]", tc.name, got, tc.minD, tc.maxD)
			}
		}
	}

	// Zero scale always yields 0.
	bZero, err := NewBot(id, NewHeuristicPolicy(), WithThinkScale(0))
	if err != nil {
		t.Fatalf("NewBot(0) err = %v", err)
	}
	for _, tc := range cases {
		if got := bZero.computeThinkDelay(tc.action); got != 0 {
			t.Fatalf("%s with thinkScale=0: got %v, want 0", tc.name, got)
		}
	}
}

func TestBot_ThinkCooldownSubtractsDecisionElapsedTime(t *testing.T) {
	t.Parallel()

	hand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Tong2, rules.Tong3, rules.Tong4,
		rules.Suo5, rules.Suo6, rules.Suo7,
		rules.EastWind, rules.EastWind, rules.SouthWind,
		rules.RedDragon, rules.GreenDragon, rules.WhiteDragon,
		rules.Wan9,
	}

	// Scale 0.05 => discard target is 60ms..130ms.
	// Subcase A: fast decision (0ms) should still sleep at least ~60ms.
	t.Run("fast_decision_waits_for_cooldown", func(t *testing.T) {
		t.Parallel()
		b, err := NewBot(
			table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true},
			NewHeuristicPolicy(),
			WithThinkScale(0.05),
			WithBanterRNG(rand.NewPCG(7, 8)),
		)
		if err != nil {
			t.Fatalf("NewBot() err = %v", err)
		}
		player := &fakePlayer{seat: rules.Seat1, identity: b.Identity(), events: make(chan table.Event, 16)}
		client := newRecordingTableClient()
		b.Start(player, client)
		defer b.Stop()

		player.events <- table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}}
		player.events <- table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat1, Tiles: hand}}
		start := time.Now()
		player.events <- table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat1, Tile: rules.Tong9}}

		select {
		case act := <-client.actions:
			if act.Kind != rules.ActionDiscard {
				t.Fatalf("got %v, want ActionDiscard", act.Kind)
			}
			elapsed := time.Since(start)
			if elapsed < 50*time.Millisecond {
				t.Fatalf("discard elapsed = %v, expected >= 50ms (scaled cooldown 60..130ms)", elapsed)
			}
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for discard")
		}
	})

	// Subcase B: slow decision (> max scaled cooldown) should NOT add extra delay after Decide returns.
	t.Run("slow_decision_does_not_double_wait", func(t *testing.T) {
		t.Parallel()
		// Scale 0.15 => discard target is 180ms..390ms; policy takes 420ms (> 390ms).
		var decideDone atomic.Int64
		pol := &callbackDelayedPolicy{
			delay: 420 * time.Millisecond,
			inner: NewHeuristicPolicy(),
			onDone: func() {
				decideDone.Store(time.Now().UnixNano())
			},
		}
		b, err := NewBot(
			table.PlayerIdentity{Username: "QKMJ1", Balance: 20000, IsBot: true},
			pol,
			WithThinkScale(0.15),
			WithBanterRNG(rand.NewPCG(7, 8)),
		)
		if err != nil {
			t.Fatalf("NewBot() err = %v", err)
		}
		player := &fakePlayer{seat: rules.Seat1, identity: b.Identity(), events: make(chan table.Event, 16)}
		client := newRecordingTableClient()
		b.Start(player, client)
		defer b.Stop()

		player.events <- table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}}
		player.events <- table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat1, Tiles: hand}}
		player.events <- table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat1, Tile: rules.Tong9}}

		select {
		case act := <-client.actions:
			if act.Kind != rules.ActionDiscard {
				t.Fatalf("got %v, want ActionDiscard", act.Kind)
			}
			postDecide := time.Since(time.Unix(0, decideDone.Load()))
			if postDecide > 120*time.Millisecond {
				t.Fatalf("post-Decide gap = %v, expected <= 120ms (must subtract decision elapsed time, not add another 180..390ms)", postDecide)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for discard")
		}
	})
}

func TestBot_ChatBeforeActionAlignmentAndPostBanterBeat(t *testing.T) {
	t.Parallel()

	// Scale 0.1 => ready target = 120ms, post-banter beat = 40ms.
	// Banter takes 60ms and succeeds -> chat at ~60ms, post-banter beat >= 40ms, ready at >= 120ms.
	banter := &stubBanter{
		delay: 60 * time.Millisecond,
		reply: "這把算你厲害啦，下把看我扳回來！",
	}
	b, err := NewBot(
		table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true},
		NewHeuristicPolicy(),
		WithBanterGenerator(banter),
		WithBanterCooldown(0),
		WithBanterProbability(1.0),
		WithBanterRNG(rand.NewPCG(11, 22)),
		WithThinkScale(0.1),
		WithBanterWaitTimeout(2*time.Second),
	)
	if err != nil {
		t.Fatalf("NewBot() err = %v", err)
	}

	player := &fakePlayer{seat: rules.Seat2, identity: b.Identity(), events: make(chan table.Event, 16)}
	client := newRecordingTableClient()
	b.Start(player, client)
	defer b.Stop()

	// HandEndedEvent triggers banter, followed immediately by WaitReadyEvent.
	player.events <- table.RulesEvent{Event: rules.HandEndedEvent{Reason: rules.HandEndExhausted}}
	player.events <- table.RulesEvent{Event: rules.WaitReadyEvent{}}

	select {
	case act := <-client.actions:
		if act.Kind != rules.ActionReady {
			t.Fatalf("got %v, want ActionReady", act.Kind)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ActionReady")
	}

	evs := client.Events()
	if len(evs) != 2 {
		t.Fatalf("recorded events = %d, want 2 (chat then action): %+v", len(evs), evs)
	}
	if evs[0].kind != "chat" || evs[1].kind != "action" {
		t.Fatalf("expected chat before action, got %s then %s", evs[0].kind, evs[1].kind)
	}
	gap := evs[1].at.Sub(evs[0].at)
	if gap < 30*time.Millisecond {
		t.Fatalf("gap between chat and action = %v, want >= 30ms (scaled post-banter beat 40ms)", gap)
	}
}

func TestBot_BanterTimeoutAndErrorNeverStallAction(t *testing.T) {
	t.Parallel()

	t.Run("banter_timeout_releases_action", func(t *testing.T) {
		t.Parallel()
		// Banter takes 2s, but wait timeout is 70ms and ready cooldown (scale 0.05) is 60ms.
		banter := &stubBanter{
			delay: 2 * time.Second,
			reply: "慢吞吞的聊天",
		}
		b, err := NewBot(
			table.PlayerIdentity{Username: "QKMJ2", Balance: 20000, IsBot: true},
			NewHeuristicPolicy(),
			WithBanterGenerator(banter),
			WithBanterCooldown(0),
			WithBanterProbability(1.0),
			WithBanterRNG(rand.NewPCG(3, 4)),
			WithThinkScale(0.05),
			WithBanterWaitTimeout(70*time.Millisecond),
		)
		if err != nil {
			t.Fatalf("NewBot() err = %v", err)
		}

		player := &fakePlayer{seat: rules.Seat2, identity: b.Identity(), events: make(chan table.Event, 16)}
		client := newRecordingTableClient()
		b.Start(player, client)
		defer b.Stop()

		start := time.Now()
		player.events <- table.RulesEvent{Event: rules.HandEndedEvent{Reason: rules.HandEndExhausted}}
		player.events <- table.RulesEvent{Event: rules.WaitReadyEvent{}}

		select {
		case act := <-client.actions:
			if act.Kind != rules.ActionReady {
				t.Fatalf("got %v, want ActionReady", act.Kind)
			}
			elapsed := time.Since(start)
			if elapsed > 400*time.Millisecond {
				t.Fatalf("action took %v, expected prompt release after 70ms banter timeout", elapsed)
			}
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for ActionReady after banter timeout")
		}
	})

	t.Run("banter_error_releases_action_immediately", func(t *testing.T) {
		t.Parallel()
		banter := &stubBanter{
			delay: 20 * time.Millisecond,
			err:   errors.New("429 rate limited"),
		}
		b, err := NewBot(
			table.PlayerIdentity{Username: "QKMJ3", Balance: 20000, IsBot: true},
			NewHeuristicPolicy(),
			WithBanterGenerator(banter),
			WithBanterCooldown(0),
			WithBanterProbability(1.0),
			WithBanterRNG(rand.NewPCG(5, 6)),
			WithThinkScale(0.05),
			WithBanterWaitTimeout(2*time.Second),
		)
		if err != nil {
			t.Fatalf("NewBot() err = %v", err)
		}

		player := &fakePlayer{seat: rules.Seat2, identity: b.Identity(), events: make(chan table.Event, 16)}
		client := newRecordingTableClient()
		b.Start(player, client)
		defer b.Stop()

		start := time.Now()
		player.events <- table.RulesEvent{Event: rules.HandEndedEvent{Reason: rules.HandEndExhausted}}
		player.events <- table.RulesEvent{Event: rules.WaitReadyEvent{}}

		select {
		case act := <-client.actions:
			if act.Kind != rules.ActionReady {
				t.Fatalf("got %v, want ActionReady", act.Kind)
			}
			if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
				t.Fatalf("action took %v, expected prompt release on banter error", elapsed)
			}
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for ActionReady on banter error")
		}
	})
}

func TestBot_ActionDrawDoesNotWaitForBanter(t *testing.T) {
	t.Parallel()

	banter := &stubBanter{
		delay: 1 * time.Second,
		reply: "還在想話術",
	}
	b, err := NewBot(
		table.PlayerIdentity{Username: "QKMJ4", Balance: 20000, IsBot: true},
		NewHeuristicPolicy(),
		WithBanterGenerator(banter),
		WithBanterCooldown(0),
		WithBanterProbability(1.0),
		WithBanterRNG(rand.NewPCG(9, 10)),
		WithThinkScale(0.05), // Draw delay: 20ms..40ms
		WithBanterWaitTimeout(2*time.Second),
	)
	if err != nil {
		t.Fatalf("NewBot() err = %v", err)
	}

	player := &fakePlayer{seat: rules.Seat2, identity: b.Identity(), events: make(chan table.Event, 16)}
	client := newRecordingTableClient()
	b.Start(player, client)
	defer b.Stop()

	start := time.Now()
	player.events <- table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}}
	player.events <- table.RulesEvent{Event: rules.DrawPromptEvent{Seat: rules.Seat2}}

	select {
	case act := <-client.actions:
		if act.Kind != rules.ActionDraw {
			t.Fatalf("got %v, want ActionDraw", act.Kind)
		}
		if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
			t.Fatalf("ActionDraw took %v, must NOT wait for 1s banter", elapsed)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for ActionDraw")
	}
}

func TestBot_StopCancelsPendingThinkAndBanterWaitCleanly(t *testing.T) {
	t.Parallel()

	banter := &stubBanter{
		delay: 5 * time.Second,
		reply: "很長的回應",
	}
	b, err := NewBot(
		table.PlayerIdentity{Username: "QKMJ5", Balance: 20000, IsBot: true},
		NewHeuristicPolicy(),
		WithBanterGenerator(banter),
		WithBanterCooldown(0),
		WithBanterProbability(1.0),
		WithBanterRNG(rand.NewPCG(13, 14)),
		WithThinkScale(1.0),
		WithBanterWaitTimeout(4*time.Second),
	)
	if err != nil {
		t.Fatalf("NewBot() err = %v", err)
	}

	player := &fakePlayer{seat: rules.Seat2, identity: b.Identity(), events: make(chan table.Event, 16)}
	client := newRecordingTableClient()
	b.Start(player, client)

	player.events <- table.RulesEvent{Event: rules.HandEndedEvent{Reason: rules.HandEndExhausted}}
	player.events <- table.RulesEvent{Event: rules.WaitReadyEvent{}}

	time.Sleep(30 * time.Millisecond)
	stopStart := time.Now()
	b.Stop()
	if elapsed := time.Since(stopStart); elapsed > 300*time.Millisecond {
		t.Fatalf("Stop() took %v, expected immediate cancellation during banter/think wait", elapsed)
	}
}
