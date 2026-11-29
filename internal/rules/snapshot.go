package rules

import (
	"slices"
	"time"
)

// HandSnapshot is a visibility-safe, defensively-copied projection of the active hand
// rendered strictly from a single viewer seat's perspective.
type HandSnapshot struct {
	RoundWind         Wind
	Dealer            Seat
	DealerStreak      int
	DoorSeat          Seat
	HandPhase         HandPhase
	TurnPhase         TurnPhase
	CurrentTurn       Seat
	DrawableRemaining int
	Discards          []DiscardRecord
	Seats             map[Seat]SeatPublicView
	Riichi            map[Seat]bool
	TianTing          map[Seat]bool
	ThinkingTime      map[Seat]time.Duration
	ReadySeats        map[Seat]bool
	Revealed          map[Seat]SeatReveal
	Private           PlayerPrivateView
}

// HandSnapshotFor returns a visibility-safe snapshot of the active hand from seat's perspective.
// It returns (HandSnapshot{}, false) when no hand is active or seat is invalid.
func (m *MatchEngine) HandSnapshotFor(seat Seat) (HandSnapshot, bool) {
	if m.phase != MatchPhaseInHand || m.hand == nil || !seat.Valid() {
		return HandSnapshot{}, false
	}
	return m.hand.SnapshotFor(seat)
}

// SnapshotFor returns a visibility-safe snapshot of this hand from seat's perspective.
// Concealed kong faces are revealed only for seat's own melds or after the hand has been settled/revealed.
func (h *HandEngine) SnapshotFor(seat Seat) (HandSnapshot, bool) {
	if h.turn == nil || !seat.Valid() {
		return HandSnapshot{}, false
	}
	revealed := h.settled && (h.endReason == HandEndWin || h.endReason.IsDraw())

	riichi := make(map[Seat]bool, len(AllSeats))
	tianTing := make(map[Seat]bool, len(AllSeats))
	thinking := make(map[Seat]time.Duration, len(AllSeats))
	for _, s := range AllSeats {
		riichi[s] = h.turn.Riichi(s)
		tianTing[s] = h.turn.TianTing(s)
		thinking[s] = h.turn.ThinkingTime(s)
	}

	snap := HandSnapshot{
		RoundWind:         h.roundWind,
		Dealer:            h.dealer,
		DealerStreak:      h.dealerStreak,
		DoorSeat:          h.doorSeat,
		HandPhase:         h.phase,
		TurnPhase:         h.turn.Phase(),
		CurrentTurn:       h.turn.CurrentTurn(),
		DrawableRemaining: h.turn.DrawableRemaining(),
		Discards:          h.turn.Discards(),
		Seats:             h.turn.publicSeatsFor(seat, revealed),
		Riichi:            riichi,
		TianTing:          tianTing,
		ThinkingTime:      thinking,
		ReadySeats:        h.ReadySeats(),
		Private:           h.turn.privateViewFor(seat),
	}

	if revealed {
		concealed := make(map[Seat][]Tile, len(AllSeats))
		melds := make(map[Seat][]Meld, len(AllSeats))
		for _, s := range AllSeats {
			concealed[s] = h.turn.Concealed(s)
			melds[s] = h.turn.Melds(s)
		}
		snap.Revealed = NewHandsRevealedEvent(concealed, melds).Seats
	}

	return snap, true
}

func (e *TurnEngine) publicSeatsFor(viewer Seat, revealed bool) map[Seat]SeatPublicView {
	seats := make(map[Seat]SeatPublicView, len(AllSeats))
	for _, s := range AllSeats {
		revealMelds := revealed || s == viewer
		rawMelds := e.melds[s]
		pubMelds := make([]PublicMeld, len(rawMelds))
		for i, m := range rawMelds {
			pubMelds[i] = ProjectMeld(m, revealMelds)
		}
		seats[s] = SeatPublicView{
			Seat:           s,
			SeatWind:       e.seatWinds[s],
			ConcealedCount: len(e.concealed[s]),
			Melds:          pubMelds,
			Flowers:        slices.Clone(e.flowers[s]),
		}
	}
	return seats
}

func (e *TurnEngine) privateViewFor(seat Seat) PlayerPrivateView {
	pv := PlayerPrivateView{
		Seat:      seat,
		Concealed: slices.Clone(e.concealed[seat]),
		PassedWin: e.passedWin[seat],
	}
	if e.currentTurn == seat && e.phase != PhaseWaitDraw && e.phase != PhaseHandEnded {
		pv.LastDrawn = e.lastDrawnTile
	}

	switch e.phase {
	case PhaseWaitDraw:
		if e.currentTurn == seat {
			pv.WaitingDraw = true
			pv.IsSupplementDraw = e.pendingSupplement
		}
	case PhaseWaitSelfDeclare:
		if e.currentTurn == seat {
			detail := cloneSelfDeclarePrompt(e.selfPrompt)
			pv.SelfPromptDetail = new(detail)
			pv.SelfPrompt = selfPromptKinds(detail)
		}
	case PhaseWaitClaims:
		if e.claimWindow != nil {
			if prompt, ok := e.claimWindow.pendingClaimPromptFor(seat); ok {
				pv.ClaimPromptDetail = new(prompt)
				pv.Claims = slices.Clone(prompt.Options)
				pv.ChowChoices = slices.Clone(prompt.ChowOptions)
			}
		}
	case PhaseWaitChowChoice:
		if e.claimWindow != nil {
			if prompt, ok := e.claimWindow.pendingChowPromptFor(seat); ok {
				pv.ChowPromptDetail = new(prompt)
				pv.ChowChoices = slices.Clone(prompt.Choices)
			}
		}
	case PhaseUnknown, PhaseNotStarted, PhaseWaitDiscard, PhaseHandEnded:
	}

	return pv
}

func selfPromptKinds(p SelfDeclarePromptEvent) []SelfDeclareKind {
	var kinds []SelfDeclareKind
	if p.CanSelfWin {
		kinds = append(kinds, SelfDeclareSelfWin)
	}
	if len(p.ConcealedKongTiles) > 0 {
		kinds = append(kinds, SelfDeclareConcealedKong)
	}
	if len(p.AddedKongTiles) > 0 {
		kinds = append(kinds, SelfDeclareAddedKong)
	}
	if p.CanRiichi {
		kinds = append(kinds, SelfDeclareRiichi)
	}
	if p.CanNineTerminals {
		kinds = append(kinds, SelfDeclareNineTerminals)
	}
	return kinds
}

func (w *ClaimWindow) pendingClaimPromptFor(seat Seat) (ClaimPromptEvent, bool) {
	so, ok := w.optionsBySeat[seat]
	if !ok || w.decisions[seat].decided {
		return ClaimPromptEvent{}, false
	}
	return ClaimPromptEvent{
		Seat:          seat,
		WindowKind:    w.kind,
		TriggerSeat:   w.triggerSeat,
		TriggerTile:   w.triggerTile,
		Options:       slices.Clone(so.Options),
		ChowOptions:   slices.Clone(so.ChowOptions),
		FlowerWinKind: so.FlowerWinKind,
	}, true
}

func (w *ClaimWindow) pendingChowPromptFor(seat Seat) (ChowChoicePromptEvent, bool) {
	if w.waitingChowFor != seat {
		return ChowChoicePromptEvent{}, false
	}
	so, ok := w.optionsBySeat[seat]
	if !ok {
		return ChowChoicePromptEvent{}, false
	}
	return ChowChoicePromptEvent{
		Seat:        seat,
		TriggerSeat: w.triggerSeat,
		TriggerTile: w.triggerTile,
		Choices:     slices.Clone(so.ChowOptions),
	}, true
}
