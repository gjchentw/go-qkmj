package tui

import (
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func newTimerTestModel(t *testing.T, viewer rules.Seat) (model *Model, advance func(time.Duration)) {
	t.Helper()

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance = func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow), WithClock(clock))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.phase = PhasePlaying
	m.tableID = "tbl-timer"
	m.viewerSeat = viewer
	m.tableSummary = table.Summary{
		TableID: "tbl-timer",
		State:   table.StatePlaying,
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Alice", Balance: 20000, IsHost: true},
			{Seat: rules.Seat2, Username: "Bob", Balance: 20000},
			{Seat: rules.Seat3, Username: "Carol", Balance: 20000},
			{Seat: rules.Seat4, Username: "Dave", Balance: 20000},
		},
	}
	return m, advance
}

func makeTimerSnapshot(phase rules.TurnPhase, currentTurn, viewer rules.Seat, thinking map[rules.Seat]time.Duration) *rules.HandSnapshot {
	return &rules.HandSnapshot{
		RoundWind:         rules.WindEast,
		Dealer:            rules.Seat1,
		TurnPhase:         phase,
		CurrentTurn:       currentTurn,
		DrawableRemaining: 60,
		Seats: map[rules.Seat]rules.SeatPublicView{
			rules.Seat1: {Seat: rules.Seat1, SeatWind: rules.WindEast, ConcealedCount: 16},
			rules.Seat2: {Seat: rules.Seat2, SeatWind: rules.WindSouth, ConcealedCount: 16},
			rules.Seat3: {Seat: rules.Seat3, SeatWind: rules.WindWest, ConcealedCount: 16},
			rules.Seat4: {Seat: rules.Seat4, SeatWind: rules.WindNorth, ConcealedCount: 16},
		},
		Riichi:       map[rules.Seat]bool{},
		TianTing:     map[rules.Seat]bool{},
		ThinkingTime: maps.Clone(thinking),
		Private: rules.PlayerPrivateView{
			Seat:        viewer,
			WaitingDraw: phase == rules.PhaseWaitDraw && currentTurn == viewer,
		},
	}
}

func deliverTimerSnapshot(m *Model, snap *rules.HandSnapshot) {
	m.Update(tableSnapshotMsg{
		tableID: m.tableID,
		seq:     m.snapshotSeq,
		view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		},
	})
}

func TestModel_LiveThinkingTimer_PhaseAlignment(t *testing.T) {
	t.Parallel()

	t.Run("freezes_on_discard_event_and_claim_windows_while_keeping_compass_highlight", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		// Active discard phase for Seat1 with 10s already accumulated.
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 10 * time.Second,
			rules.Seat2: 4 * time.Second,
		}))
		advance(3 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 13*time.Second {
			t.Fatalf("during WaitDiscard: Seat1 = %v, want 13s", got)
		}

		// DiscardedEvent arrives BEFORE snapshot refresh -> must immediately sync to 13s and freeze.
		m.Update(tableEventMsg{
			tableID: m.tableID,
			ev:      table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Wan1, ThinkingTime: 13 * time.Second}},
		})
		advance(5 * time.Second)
		live := m.computeLiveThinking()
		if live[rules.Seat1] != 13*time.Second {
			t.Fatalf("after DiscardedEvent + 5s (pre-snapshot): Seat1 = %v, want 13s (frozen)", live[rules.Seat1])
		}
		if live[rules.Seat2] != 4*time.Second {
			t.Fatalf("after DiscardedEvent + 5s: Seat2 = %v, want 4s", live[rules.Seat2])
		}

		// Snapshot arrives in PhaseWaitClaims and PhaseWaitChowChoice -> stays frozen, compass highlight stays on Seat1.
		for _, phase := range []rules.TurnPhase{rules.PhaseWaitClaims, rules.PhaseWaitChowChoice} {
			deliverTimerSnapshot(m, makeTimerSnapshot(phase, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
				rules.Seat1: 13 * time.Second,
				rules.Seat2: 4 * time.Second,
			}))
			advance(5 * time.Second)
			live = m.computeLiveThinking()
			if live[rules.Seat1] != 13*time.Second {
				t.Fatalf("in phase %v + 5s: Seat1 = %v, want 13s (frozen)", phase, live[rules.Seat1])
			}
			c, _, _ := m.RenderCanvas()
			// Viewer is Seat1 -> self wind '東' is at (22, 66) and must remain reverse-highlighted for CurrentTurn.
			cell := c.CellAt(22, 66)
			if !cell.Style.Reverse {
				t.Fatalf("in phase %v: compass CurrentTurn wind highlight should remain Reverse=true", phase)
			}
		}
	})

	t.Run("freezes_during_wait_draw_and_resumes_only_after_tile_drawn", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		m.Update(tableEventMsg{
			tableID: m.tableID,
			ev:      table.RulesEvent{Event: rules.TurnChangedEvent{Seat: rules.Seat2, WaitingForDraw: true}},
		})
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDraw, rules.Seat2, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 13 * time.Second,
			rules.Seat2: 20 * time.Second,
		}))

		// Wait 4 seconds before Seat2 draws -> Seat2 stays frozen at 20s.
		advance(4 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat2]; got != 20*time.Second {
			t.Fatalf("during WaitDraw + 4s: Seat2 = %v, want 20s (frozen)", got)
		}

		// Seat2 draws -> enters WaitDiscard -> starts counting from now, NOT including WaitDraw 4s.
		m.Update(tableEventMsg{
			tableID: m.tableID,
			ev:      table.RulesEvent{Event: rules.TileDrawnPublicEvent{Seat: rules.Seat2, DrawableRemaining: 59}},
		})
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat2, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 13 * time.Second,
			rules.Seat2: 20 * time.Second,
		}))
		advance(3 * time.Second)
		live := m.computeLiveThinking()
		if live[rules.Seat2] != 23*time.Second {
			t.Fatalf("after Draw + 3s: Seat2 = %v, want 23s", live[rules.Seat2])
		}
		if live[rules.Seat1] != 13*time.Second {
			t.Fatalf("Seat1 must stay 13s, got %v", live[rules.Seat1])
		}
	})

	t.Run("self_declare_to_discard_transition_does_not_double_count_or_jump_back", func(t *testing.T) {
		t.Parallel()
		selfModel, advanceSelf := newTimerTestModel(t, rules.Seat1)
		oppModel, advanceOpp := newTimerTestModel(t, rules.Seat2)

		initThinking := map[rules.Seat]time.Duration{rules.Seat1: 10 * time.Second}
		deliverTimerSnapshot(selfModel, makeTimerSnapshot(rules.PhaseWaitSelfDeclare, rules.Seat1, rules.Seat1, initThinking))
		deliverTimerSnapshot(oppModel, makeTimerSnapshot(rules.PhaseWaitSelfDeclare, rules.Seat1, rules.Seat2, initThinking))

		// Both views advance 4s during WaitSelfDeclare -> both show 14s.
		advanceSelf(4 * time.Second)
		advanceOpp(4 * time.Second)
		if got := selfModel.computeLiveThinking()[rules.Seat1]; got != 14*time.Second {
			t.Fatalf("self view in WaitSelfDeclare + 4s = %v, want 14s", got)
		}
		if got := oppModel.computeLiveThinking()[rules.Seat1]; got != 14*time.Second {
			t.Fatalf("opp view in WaitSelfDeclare + 4s = %v, want 14s", got)
		}

		// Seat1 passes SelfDeclare -> backend accumulates 4s into snapshot (14s) and transitions to WaitDiscard.
		// Opponent does NOT receive a new snapshot on SelfDeclarePass; only Seat1 refreshes snapshot.
		deliverTimerSnapshot(selfModel, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 14 * time.Second,
		}))
		if got := selfModel.computeLiveThinking()[rules.Seat1]; got != 14*time.Second {
			t.Fatalf("self view immediately after SelfDeclarePass snapshot = %v, want 14s (no double count)", got)
		}

		// Advance 3s more during WaitDiscard -> both views smoothly reach 17s.
		advanceSelf(3 * time.Second)
		advanceOpp(3 * time.Second)
		if got := selfModel.computeLiveThinking()[rules.Seat1]; got != 17*time.Second {
			t.Fatalf("self view in WaitDiscard + 3s = %v, want 17s", got)
		}
		if got := oppModel.computeLiveThinking()[rules.Seat1]; got != 17*time.Second {
			t.Fatalf("opp view in WaitDiscard + 3s = %v, want 17s", got)
		}
	})

	t.Run("claim_meld_transfers_live_timer_to_claimer", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		// Seat1 discarded and is frozen in WaitClaims.
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitClaims, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 13 * time.Second,
			rules.Seat3: 5 * time.Second,
		}))
		advance(6 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 13*time.Second {
			t.Fatalf("during WaitClaims: Seat1 = %v, want 13s", got)
		}

		// Seat3 pongs -> TurnChangedEvent{WaitingForDraw: false} + WaitDiscard snapshot.
		m.Update(tableEventMsg{
			tableID: m.tableID,
			events: []table.Event{
				table.RulesEvent{Event: rules.MeldDeclaredEvent{
					Seat: rules.Seat3,
					Meld: rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Wan1, rules.Wan1, rules.Wan1}},
				}},
				table.RulesEvent{Event: rules.TurnChangedEvent{Seat: rules.Seat3, WaitingForDraw: false}},
			},
		})
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat3, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 13 * time.Second,
			rules.Seat3: 5 * time.Second,
		}))

		advance(3 * time.Second)
		live := m.computeLiveThinking()
		if live[rules.Seat3] != 8*time.Second {
			t.Fatalf("after Seat3 Pong + 3s: Seat3 = %v, want 8s", live[rules.Seat3])
		}
		if live[rules.Seat1] != 13*time.Second {
			t.Fatalf("Seat1 must stay 13s, got %v", live[rules.Seat1])
		}
	})

	t.Run("hand_started_and_detach_reset_timer_tracking", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitClaims, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 13 * time.Second,
		}))
		advance(5 * time.Second)

		// Next hand starts -> dealer enters WaitDiscard at 0s -> timer must not stay stuck frozen.
		m.Update(tableEventMsg{
			tableID: m.tableID,
			events: []table.Event{
				table.RulesEvent{Event: rules.HandStartedEvent{Dealer: rules.Seat1}},
				table.RulesEvent{Event: rules.TurnChangedEvent{Seat: rules.Seat1, WaitingForDraw: false}},
			},
		})
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 0,
		}))
		advance(2 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 2*time.Second {
			t.Fatalf("next hand WaitDiscard + 2s: Seat1 = %v, want 2s", got)
		}

		// Detaching resets snapshot and live timer state cleanly.
		m.detachTable("left")
		if got := m.computeLiveThinking(); got != nil {
			t.Fatalf("after detachTable: computeLiveThinking() = %v, want nil", got)
		}
	})

	t.Run("unrelated_snapshot_refresh_preserves_running_timer_start", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		snap := makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 10 * time.Second,
		})
		deliverTimerSnapshot(m, snap)
		advance(2 * time.Second)

		// Unrelated snapshot refresh with same turn, active phase, and accumulated base must not reset elapsed.
		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseWaitDiscard, rules.Seat1, rules.Seat1, map[rules.Seat]time.Duration{
			rules.Seat1: 10 * time.Second,
		}))
		advance(3 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 15*time.Second {
			t.Fatalf("after unrelated snapshot refresh + 5s total: Seat1 = %v, want 15s", got)
		}
	})

	t.Run("invalid_current_turn_and_nil_thinking_map_stay_safe", func(t *testing.T) {
		t.Parallel()
		m, advance := newTimerTestModel(t, rules.Seat1)

		deliverTimerSnapshot(m, makeTimerSnapshot(rules.PhaseNotStarted, rules.SeatUnknown, rules.Seat1, nil))
		advance(5 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 0 {
			t.Fatalf("PhaseNotStarted + SeatUnknown: Seat1 = %v, want 0", got)
		}

		// DiscardedEvent with nil ThinkingTime map initializes map safely and freezes.
		m.Update(tableEventMsg{
			tableID: m.tableID,
			ev:      table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Wan1, ThinkingTime: 9 * time.Second}},
		})
		advance(4 * time.Second)
		if got := m.computeLiveThinking()[rules.Seat1]; got != 9*time.Second {
			t.Fatalf("after DiscardedEvent with nil map: Seat1 = %v, want 9s", got)
		}
	})
}
