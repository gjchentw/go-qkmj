package tui

import (
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// isActiveThinkingPhase reports whether phase actively accrues per-seat thinking time on the backend.
func isActiveThinkingPhase(phase rules.TurnPhase) bool {
	return phase == rules.PhaseWaitSelfDeclare || phase == rules.PhaseWaitDiscard
}

func (m *Model) resetLiveTimer() {
	m.turnStartedAt = time.Time{}
	m.turnSeat = rules.SeatUnknown
	m.liveTurnPhase = rules.PhaseUnknown
	m.liveTurnBase = 0
	m.timerFrozen = false
}

func (m *Model) handleTurnChangedTimer(e rules.TurnChangedEvent) {
	m.turnSeat = e.Seat
	if e.WaitingForDraw {
		m.timerFrozen = true
		m.liveTurnPhase = rules.PhaseWaitDraw
		m.turnStartedAt = time.Time{}
		return
	}
	m.timerFrozen = false
	m.turnStartedAt = m.clock()
}

func (m *Model) freezeLiveTimerOnDiscard(e rules.DiscardedEvent) {
	m.timerFrozen = true
	m.turnStartedAt = time.Time{}
	m.liveTurnPhase = rules.PhaseWaitClaims
	if m.snapshot != nil {
		if m.snapshot.ThinkingTime == nil {
			m.snapshot.ThinkingTime = make(map[rules.Seat]time.Duration, len(rules.AllSeats))
		}
		m.snapshot.ThinkingTime[e.Seat] = e.ThinkingTime
	}
	if e.Seat == m.turnSeat {
		m.liveTurnBase = e.ThinkingTime
	}
}

func (m *Model) syncLiveTimerFromSnapshot(snap *rules.HandSnapshot) {
	active := isActiveThinkingPhase(snap.TurnPhase)
	m.timerFrozen = !active
	if !snap.CurrentTurn.Valid() {
		m.turnSeat = rules.SeatUnknown
		m.liveTurnPhase = snap.TurnPhase
		m.liveTurnBase = 0
		m.turnStartedAt = time.Time{}
		return
	}
	base := snap.ThinkingTime[snap.CurrentTurn]
	if !active {
		m.turnSeat = snap.CurrentTurn
		m.liveTurnPhase = snap.TurnPhase
		m.liveTurnBase = base
		m.turnStartedAt = time.Time{}
		return
	}
	seatChanged := snap.CurrentTurn != m.turnSeat
	enteringActive := !isActiveThinkingPhase(m.liveTurnPhase)
	baseUpdated := !seatChanged && base != m.liveTurnBase
	if seatChanged || enteringActive || baseUpdated || m.turnStartedAt.IsZero() {
		m.turnStartedAt = m.clock()
	}
	m.turnSeat = snap.CurrentTurn
	m.liveTurnPhase = snap.TurnPhase
	m.liveTurnBase = base
}

func (m *Model) computeLiveThinking() map[rules.Seat]time.Duration {
	if m.snapshot == nil {
		return nil
	}
	active := m.overlay == OverlayNone && !m.timerFrozen && isActiveThinkingPhase(m.snapshot.TurnPhase)
	out := make(map[rules.Seat]time.Duration, len(rules.AllSeats))
	for _, s := range rules.AllSeats {
		base := m.snapshot.ThinkingTime[s]
		if active && s == m.turnSeat && !m.turnStartedAt.IsZero() {
			if delta := m.clock().Sub(m.turnStartedAt); delta > 0 {
				base += delta
			}
		}
		out[s] = base
	}
	return out
}
