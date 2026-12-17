package table

import (
	"context"
	"fmt"
	"log/slog"
	"time"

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

func (t *Table) generateHandID() string {
	gen := t.handIDGen
	if gen == nil {
		gen = defaultHandIDGenerator
	}
	return gen(t.id, t.handSeq)
}

func (t *Table) advanceHand() {
	t.handSeq++
	t.handID = t.generateHandID()
}

func (t *Table) currentHandID() string {
	if t.handID == "" {
		t.handID = t.generateHandID()
	}
	return t.handID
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
		delta := int64(ev.Balances[s].Delta)
		entry := SettlementEntry{
			Username:       username,
			Delta:          delta,
			ExpDelta:       rules.ExpDeltaForHand(delta, ev.IncrementPlayedCount),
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

func (t *Table) log() *slog.Logger {
	if t.logger != nil {
		return t.logger
	}
	return slog.Default()
}

func (t *Table) processMatchEvents(actorCtx context.Context, events []rules.Event) {
	for _, ev := range events {
		switch typed := ev.(type) {
		case rules.HandSettledEvent:
			res, err := t.persistSettlement(actorCtx, typed)
			if err != nil {
				t.handleSettlementFailure(actorCtx, t.currentHandID(), err)
				return
			}
			t.applySettledBalances(typed)
			t.routeSingleRulesEvent(ev)
			t.broadcastLevelUps(res)
		case rules.RoundCycleCompletedEvent:
			if !t.cycleStartedAt.IsZero() {
				typed.Elapsed = max(time.Duration(0), t.clock().Sub(t.cycleStartedAt)).Truncate(time.Second)
			}
			t.routeSingleRulesEvent(typed)
			t.grantPostCycleBotRelief(actorCtx)
		case rules.MatchProgressedEvent:
			t.advanceHand()
			if typed.RoundWind == rules.WindEast && typed.Dealer == rules.Seat1 && typed.DealerStreak == 0 {
				t.cycleStartedAt = t.clock()
			}
			t.routeSingleRulesEvent(ev)
		default:
			t.routeSingleRulesEvent(ev)
		}
	}
}

func (t *Table) persistSettlement(actorCtx context.Context, ev rules.HandSettledEvent) (SettlementResult, error) {
	if t.settler == nil {
		return SettlementResult{}, nil
	}
	req := t.buildSettlementRequest(ev)
	settleCtx, cancel := context.WithTimeout(actorCtx, t.settleTimeout)
	defer cancel()
	start := time.Now()
	res, err := t.settler.SettleHand(settleCtx, req)
	t.metrics.ObserveHandSettlement(err == nil, time.Since(start))
	if err != nil {
		return SettlementResult{}, fmt.Errorf("settle hand %s: %w", req.HandID, err)
	}
	return res, nil
}

func (t *Table) tryGrantBotRelief(actorCtx context.Context, username string) (BotReliefOutcome, bool) {
	if t.botRelief == nil {
		return BotReliefOutcome{}, false
	}
	reliefCtx, cancel := context.WithTimeout(actorCtx, t.settleTimeout)
	defer cancel()
	outcome, err := t.botRelief.GrantBotRelief(reliefCtx, username)
	if err != nil {
		t.log().WarnContext(actorCtx, "bot relief grant failed",
			"table_id", t.id,
			"username", username,
			"error", err,
		)
		return BotReliefOutcome{}, false
	}
	if !outcome.ReliefGranted {
		return outcome, false
	}
	t.log().InfoContext(actorCtx, "bot relief granted",
		"table_id", t.id,
		"username", username,
		"old_balance", outcome.OldBalance,
		"new_balance", outcome.NewBalance,
	)
	return outcome, true
}

func (t *Table) grantPostCycleBotRelief(actorCtx context.Context) {
	if t.botRelief == nil {
		return
	}
	for _, s := range rules.AllSeats {
		slot := t.seats[s]
		if slot == nil || !slot.identity.IsBot {
			continue
		}
		outcome, granted := t.tryGrantBotRelief(actorCtx, slot.identity.Username)
		if !granted {
			continue
		}
		if err := t.match.SetSeatBalance(s, outcome.NewBalance); err != nil {
			t.log().WarnContext(actorCtx, "sync post-cycle bot relief balance into match failed",
				"table_id", t.id,
				"seat", s,
				"username", slot.identity.Username,
				"error", err,
			)
			continue
		}
		slot.identity.Balance = outcome.NewBalance
		t.broadcastEvent(BotReliefEvent{
			Seat:       s,
			Username:   slot.identity.Username,
			OldBalance: outcome.OldBalance,
			NewBalance: outcome.NewBalance,
			ExpPenalty: outcome.ExpPenalty,
			OldLevel:   outcome.OldLevel,
			NewLevel:   outcome.NewLevel,
		})
	}
}

func (t *Table) broadcastLevelUps(res SettlementResult) {
	for _, seatOut := range res.Seats {
		if seatOut.NewLevel <= seatOut.OldLevel {
			continue
		}
		t.broadcastEvent(LevelUpEvent{
			Seat:     t.findSeatByUsername(seatOut.Username),
			Username: seatOut.Username,
			OldLevel: seatOut.OldLevel,
			NewLevel: seatOut.NewLevel,
			NewExp:   seatOut.NewExp,
		})
	}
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

func (t *Table) handleSettlementFailure(actorCtx context.Context, handID string, err error) {
	t.log().ErrorContext(actorCtx, "hand settlement failed",
		"table_id", t.id,
		"hand_id", handID,
		"node_name", t.nodeName,
		"error", err,
	)
	t.state = StateOpen
	t.cycleStartedAt = time.Time{}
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
		t.log().ErrorContext(abandonCtx, "record abandoned hand failed",
			"table_id", t.id,
			"username", slot.identity.Username,
			"error", err,
		)
	}
}
