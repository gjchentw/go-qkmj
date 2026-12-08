package table

import (
	"context"
	"slices"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// SnapshotFor builds a visibility-safe PlayerView snapshot strictly from seat's perspective.
// Concealed hands, concealed kong faces of opponents, wall order, and other seats' claim options
// are never included before rules permit disclosure.
func (t *Table) SnapshotFor(ctx context.Context, seat rules.Seat) (PlayerView, error) {
	if !seat.Valid() {
		return PlayerView{}, ErrInvalidSeat
	}
	var (
		view  PlayerView
		opErr error
	)
	if err := t.do(ctx, func(context.Context) {
		if t.seats[seat] == nil {
			opErr = ErrNotSeated
			return
		}
		view = PlayerView{
			Table:      t.buildSummary(),
			ViewerSeat: seat,
		}
		if t.state == StatePlaying && t.match != nil {
			if snap, ok := t.match.HandSnapshotFor(seat); ok {
				view.Hand = new(snap)
			}
		}
	}); err != nil {
		return PlayerView{}, err
	}
	return view, opErr
}

func (t *Table) routeRulesEvents(events []rules.Event) {
	for _, ev := range events {
		t.routeSingleRulesEvent(ev)
	}
}

func (t *Table) routeSingleRulesEvent(ev rules.Event) {
	if dp, ok := ev.(rules.DrawPromptEvent); ok && t.isRiichiSeat(dp.Seat) {
		return
	}
	wrapped := RulesEvent{Event: ev}
	switch ev.Audience() {
	case rules.AudiencePublic:
		t.broadcastEvent(wrapped)
	case rules.AudiencePrivate:
		target := ev.TargetSeat()
		if target.Valid() {
			t.deliverToSlot(t.seats[target], wrapped)
		}
	case rules.AudienceUnknown:
	}
}

func (t *Table) broadcastEvent(ev Event) {
	for _, s := range rules.AllSeats {
		if slot := t.seats[s]; slot != nil {
			t.deliverToSlot(slot, ev)
		}
	}
}

// deliverToSlot performs a non-blocking send to slot's bounded event channel.
// If the buffer is full, slot is immediately marked slow and closed so the Table Actor
// never stalls; eviction runs cleanly via flushSlowConsumers at the end of the step.
func (t *Table) deliverToSlot(slot *seatSlot, ev Event) {
	if slot == nil || slot.closed {
		return
	}
	select {
	case slot.events <- ev:
	default:
		slot.slow = true
		slot.closeEvents()
		if !slices.Contains(t.pendingSlowSeats, slot.seat) {
			t.pendingSlowSeats = append(t.pendingSlowSeats, slot.seat)
		}
	}
}

func (t *Table) flushSlowConsumers(actorCtx context.Context) {
	for len(t.pendingSlowSeats) > 0 {
		seats := slices.Clone(t.pendingSlowSeats)
		clear(t.pendingSlowSeats)
		t.pendingSlowSeats = t.pendingSlowSeats[:0]

		for _, seat := range seats {
			if t.state == StateDissolved {
				return
			}
			slot := t.seats[seat]
			if slot == nil || !slot.slow {
				continue
			}
			bot := t.handleRemoveSeat(actorCtx, seat, LeaveReasonSlowConsumer)
			if bot != nil {
				t.botWG.Go(func() {
					t.stopAndReleaseBot(bot)
				})
			}
		}
	}
}
