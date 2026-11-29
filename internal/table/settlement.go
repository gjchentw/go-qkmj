package table

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func handEndReasonName(r rules.HandEndReason) string {
	switch r {
	case rules.HandEndWin:
		return "win"
	case rules.HandEndExhausted:
		return "exhausted"
	case rules.HandEndFourWinds:
		return "four_winds"
	case rules.HandEndFourKongs:
		return "four_kongs"
	case rules.HandEndTripleRon:
		return "triple_ron"
	case rules.HandEndNineTerminals:
		return "nine_terminals"
	case rules.HandEndAborted:
		return "aborted"
	case rules.HandEndUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

func (t *Table) currentHandID() string {
	return fmt.Sprintf("%s-%d", t.id, t.handSeq)
}

func (t *Table) buildSettlementRequest(ev rules.HandSettledEvent) SettlementRequest {
	entries := make([]SettlementEntry, 0, MaxSeats)
	isDraw := ev.Reason.IsDraw()

	for _, s := range rules.AllSeats {
		slot := t.seats[s]
		username := ""
		if slot != nil {
			username = slot.identity.Username
		}
		entry := SettlementEntry{
			Username:       username,
			Delta:          int64(ev.Balances[s].Delta),
			IncrementGames: ev.IncrementPlayedCount,
			Draw:           isDraw,
		}
		if !isDraw && ev.Score != nil {
			switch ev.Score.WinKind {
			case rules.WinSelfDraw, rules.WinEightImmortals:
				if ev.Score.Winner == s {
					entry.SelfDrawWin = true
				}
			case rules.WinDiscard, rules.WinRobKong, rules.WinSevenRobOne:
				if ev.Score.Winner == s {
					entry.DiscardWin = true
				}
				if ev.Score.Payer == s {
					entry.DealIn = true
				}
			case rules.WinUnknown:
			}
		}
		entries = append(entries, entry)
	}

	return SettlementRequest{
		HandID:    t.currentHandID(),
		NodeName:  t.nodeName,
		EndReason: handEndReasonName(ev.Reason),
		IsDraw:    isDraw,
		Entries:   entries,
	}
}

func (t *Table) processMatchEvents(actorCtx context.Context, events []rules.Event) {
	for _, ev := range events {
		switch typed := ev.(type) {
		case rules.HandSettledEvent:
			if err := t.persistSettlement(actorCtx, typed); err != nil {
				t.handleSettlementFailure(t.currentHandID(), err)
				return
			}
			t.applySettledBalances(typed)
			t.routeSingleRulesEvent(ev)
		case rules.MatchProgressedEvent:
			t.handSeq++
			t.routeSingleRulesEvent(ev)
		default:
			t.routeSingleRulesEvent(ev)
		}
	}
}

func (t *Table) persistSettlement(actorCtx context.Context, ev rules.HandSettledEvent) error {
	if t.settler == nil {
		return nil
	}
	req := t.buildSettlementRequest(ev)
	settleCtx, cancel := context.WithTimeout(actorCtx, t.settleTimeout)
	defer cancel()
	if err := t.settler.SettleHand(settleCtx, req); err != nil {
		return fmt.Errorf("settle hand %s: %w", req.HandID, err)
	}
	return nil
}

func (t *Table) applySettledBalances(ev rules.HandSettledEvent) {
	for _, s := range rules.AllSeats {
		if slot := t.seats[s]; slot != nil {
			if change, ok := ev.Balances[s]; ok {
				slot.identity.Balance = change.After
			}
		}
	}
}

func (t *Table) handleSettlementFailure(handID string, err error) {
	t.state = StateOpen
	if fresh, mErr := rules.NewMatchEngine(t.rng, t.matchOpts...); mErr == nil {
		t.match = fresh
	}
	t.broadcastEvent(SettlementFailedEvent{
		HandID: handID,
		Err:    err,
	})
}

func (t *Table) maybeRecordAbandon(actorCtx context.Context, slot *seatSlot, reason LeaveReason, abortEvents []rules.Event) {
	if t.settler == nil || slot == nil || slot.identity.IsBot || !reason.CountsAsAbandon() {
		return
	}
	var handAborted bool
	for _, ev := range abortEvents {
		if ma, ok := ev.(rules.MatchAbortedEvent); ok && ma.HandAborted {
			handAborted = true
			break
		}
	}
	if !handAborted {
		return
	}

	abandonCtx, cancel := context.WithTimeout(actorCtx, t.settleTimeout)
	defer cancel()
	if err := t.settler.RecordAbandonedHand(abandonCtx, slot.identity.Username); err != nil {
		slog.ErrorContext(abandonCtx, "record abandoned hand failed",
			"table_id", t.id,
			"username", slot.identity.Username,
			"error", err,
		)
	}
}
