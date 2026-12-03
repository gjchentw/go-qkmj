package table

import (
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestState_And_LeaveReason_Enums(t *testing.T) {
	t.Parallel()

	t.Run("State zero value is unknown", func(t *testing.T) {
		t.Parallel()
		var zero State
		if zero != StateUnknown || zero.Valid() {
			t.Fatalf("zero State = %v, Valid() = %v", zero, zero.Valid())
		}
		for _, s := range []State{StateOpen, StatePlaying, StateDissolved} {
			if !s.Valid() || s.String() == "" || s.String() == "unknown" {
				t.Fatalf("state %d: Valid=%v String=%q", s, s.Valid(), s.String())
			}
		}
		if State(99).Valid() || State(99).String() != "unknown" {
			t.Fatalf("out-of-range State(99) invalid check failed")
		}
	})

	t.Run("LeaveReason zero value and abandon policy", func(t *testing.T) {
		t.Parallel()
		var zero LeaveReason
		if zero != LeaveReasonUnknown || zero.Valid() || zero.CountsAsAbandon() {
			t.Fatalf("zero LeaveReason = %v, Valid=%v CountsAsAbandon=%v", zero, zero.Valid(), zero.CountsAsAbandon())
		}

		cases := []struct {
			name        string
			reason      LeaveReason
			wantAbandon bool
		}{
			{name: "voluntary", reason: LeaveReasonVoluntary, wantAbandon: true},
			{name: "disconnected", reason: LeaveReasonDisconnected, wantAbandon: true},
			{name: "slow_consumer", reason: LeaveReasonSlowConsumer, wantAbandon: true},
			{name: "kicked", reason: LeaveReasonKicked, wantAbandon: false},
			{name: "host_left", reason: LeaveReasonHostLeft, wantAbandon: false},
			{name: "table_closed", reason: LeaveReasonTableClosed, wantAbandon: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if !tc.reason.Valid() || tc.reason.String() == "unknown" {
					t.Fatalf("reason %d invalid: %q", tc.reason, tc.reason.String())
				}
				if got := tc.reason.CountsAsAbandon(); got != tc.wantAbandon {
					t.Fatalf("CountsAsAbandon() = %v, want %v", got, tc.wantAbandon)
				}
			})
		}
	})
}

func TestPlayerIdentity_And_OptionsValidation(t *testing.T) {
	t.Parallel()

	validHost := PlayerIdentity{Username: "Alice", Balance: 20000}
	rng := rand.NewPCG(1, 2)

	t.Run("valid default config", func(t *testing.T) {
		t.Parallel()
		customLogger := slog.New(slog.DiscardHandler)
		customGen := func(tableID string, handSeq uint64) string {
			return fmt.Sprintf("custom-%s-%d", tableID, handSeq)
		}
		cfg, err := applyOptions("tbl-1", validHost, rng,
			WithNodeName("calm-otter"),
			WithNote("新手歡迎"),
			WithMuted(true),
			WithPassword("secret"),
			WithEventBuffer(16),
			WithSettleTimeout(2*time.Second),
			WithHandIDGenerator(customGen),
			WithLogger(customLogger),
		)
		if err != nil {
			t.Fatalf("applyOptions: %v", err)
		}
		if cfg.nodeName != "calm-otter" || cfg.note != "新手歡迎" || !cfg.muted || cfg.password != "secret" || cfg.eventBuffer != 16 || cfg.settleTimeout != 2*time.Second {
			t.Fatalf("unexpected config: %+v", cfg)
		}
		if cfg.logger != customLogger {
			t.Fatalf("logger not applied: got %v, want %v", cfg.logger, customLogger)
		}
		if got := cfg.handIDGen("tbl-1", 3); got != "custom-tbl-1-3" {
			t.Fatalf("handIDGen = %q, want %q", got, "custom-tbl-1-3")
		}
	})

	invalidCases := []struct {
		name string
		id   string
		host PlayerIdentity
		rng  rand.Source
		opts []Option
	}{
		{name: "empty table id", id: "  ", host: validHost, rng: rng},
		{name: "empty host username", id: "tbl-1", host: PlayerIdentity{Username: ""}, rng: rng},
		{name: "host cannot be bot", id: "tbl-1", host: PlayerIdentity{Username: "QKMJ0", IsBot: true}, rng: rng},
		{name: "nil option", id: "tbl-1", host: validHost, rng: rng, opts: []Option{nil}},
		{name: "nil clock", id: "tbl-1", host: validHost, rng: rng, opts: []Option{WithClock(nil)}},
		{name: "nil hand id generator", id: "tbl-1", host: validHost, rng: rng, opts: []Option{WithHandIDGenerator(nil)}},
		{name: "nil logger", id: "tbl-1", host: validHost, rng: rng, opts: []Option{WithLogger(nil)}},
		{name: "zero event buffer", id: "tbl-1", host: validHost, rng: rng, opts: []Option{WithEventBuffer(0)}},
		{name: "negative settle timeout", id: "tbl-1", host: validHost, rng: rng, opts: []Option{WithSettleTimeout(-time.Second)}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := applyOptions(tc.id, tc.host, tc.rng, tc.opts...); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestHandID_DefaultUUIDv7AndPerHandCaching(t *testing.T) {
	t.Parallel()

	cfg, err := applyOptions("qkmj-node-1-tbl-2", PlayerIdentity{Username: "Alice", Balance: 20000}, rand.NewPCG(1, 2))
	if err != nil {
		t.Fatalf("applyOptions: %v", err)
	}
	if cfg.logger == nil {
		t.Fatal("default logger must not be nil")
	}
	if cfg.handIDGen == nil {
		t.Fatal("default handIDGen must not be nil")
	}

	id1 := cfg.handIDGen("qkmj-node-1-tbl-2", 1)
	id2 := cfg.handIDGen("qkmj-node-1-tbl-2", 1)
	if id1 == id2 {
		t.Fatalf("two default HandIDs collided: %q", id1)
	}
	for _, id := range []string{id1, id2} {
		suffix, ok := strings.CutPrefix(id, "qkmj-node-1-tbl-2-1-")
		if !ok {
			t.Fatalf("HandID %q missing expected prefix", id)
		}
		parsed, parseErr := uuid.Parse(suffix)
		if parseErr != nil {
			t.Fatalf("HandID %q suffix %q is not a valid UUID: %v", id, suffix, parseErr)
		}
		if ver := parsed[6] >> 4; ver != 7 {
			t.Fatalf("HandID %q UUID version = %d, want 7", id, ver)
		}
	}

	// Verify Table caches handID within a single hand (idempotent retries) and updates on advanceHand().
	tbl := &Table{
		id:        "tbl-cache",
		handIDGen: defaultHandIDGenerator,
	}
	// Defensive generation when handID is empty.
	defID := tbl.currentHandID()
	if defID == "" || tbl.currentHandID() != defID {
		t.Fatalf("defensive currentHandID not cached: first=%q second=%q", defID, tbl.currentHandID())
	}
	tbl.advanceHand()
	hand1A := tbl.currentHandID()
	hand1B := tbl.currentHandID()
	if hand1A != hand1B {
		t.Fatalf("currentHandID changed within same hand: %q != %q", hand1A, hand1B)
	}
	if !strings.HasPrefix(hand1A, "tbl-cache-1-") {
		t.Fatalf("hand1 ID = %q, want prefix tbl-cache-1-", hand1A)
	}
	tbl.advanceHand()
	hand2 := tbl.currentHandID()
	if hand2 == hand1A || !strings.HasPrefix(hand2, "tbl-cache-2-") {
		t.Fatalf("hand2 ID = %q (hand1=%q), want distinct prefix tbl-cache-2-", hand2, hand1A)
	}
}

func TestPlayerSession_And_SealedEvents(t *testing.T) {
	t.Parallel()

	ch := make(chan Event, 1)
	sess := newPlayerSession(rules.Seat1, PlayerIdentity{Username: "Alice", Balance: 20000}, ch)
	var p Player = sess
	if p.Seat() != rules.Seat1 || p.Identity().Username != "Alice" {
		t.Fatalf("unexpected session: seat=%v id=%+v", p.Seat(), p.Identity())
	}

	events := []Event{
		RulesEvent{Event: rules.WaitReadyEvent{}},
		SeatJoinedEvent{Seat: rules.Seat2, Player: PlayerIdentity{Username: "Bob"}, SeatedCount: 2},
		SeatLeftEvent{Seat: rules.Seat2, Username: "Bob", Reason: LeaveReasonVoluntary, SeatedCount: 1},
		ChatEvent{Seat: rules.Seat1, Username: "Alice", Message: "hi"},
		MutedChangedEvent{Muted: true, ByUsername: "Alice"},
		NoteChangedEvent{Note: "三缺一"},
		DissolvedEvent{Reason: LeaveReasonHostLeft, HostUsername: "Alice"},
		SettlementFailedEvent{HandID: "tbl-1-1", Err: errors.New("db down")},
	}
	for _, ev := range events {
		ch <- ev
		got := <-p.Events()
		if got == nil {
			t.Fatal("received nil event")
		}
	}
}

func TestHandEndReasonNameAndInvalidLeaveReason(t *testing.T) {
	t.Parallel()

	if LeaveReason(99).String() != "unknown" || LeaveReason(99).CountsAsAbandon() {
		t.Fatal("out-of-range LeaveReason must format as unknown and not count as abandon")
	}

	cases := []struct {
		reason rules.HandEndReason
		want   string
	}{
		{rules.HandEndWin, "win"},
		{rules.HandEndExhausted, "exhausted"},
		{rules.HandEndFourWinds, "four_winds"},
		{rules.HandEndFourKongs, "four_kongs"},
		{rules.HandEndTripleRon, "triple_ron"},
		{rules.HandEndNineTerminals, "nine_terminals"},
		{rules.HandEndAborted, "aborted"},
		{rules.HandEndUnknown, "unknown"},
		{rules.HandEndReason(99), "unknown"},
	}
	for _, tc := range cases {
		if got := handEndReasonName(tc.reason); got != tc.want {
			t.Errorf("handEndReasonName(%v) = %q, want %q", tc.reason, got, tc.want)
		}
	}
}
