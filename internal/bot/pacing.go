package bot

import (
	"context"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func (b *Bot) waitPacingAndBanter(ctx context.Context, action rules.PlayerAction, turnStart time.Time) bool {
	if b.thinkScale <= 0 {
		return ctx.Err() == nil
	}
	targetDelay := b.computeThinkDelay(action)
	if shouldWaitForBanter(action) && b.banterWaitTimeout > 0 {
		sent, ok := b.waitForActiveBanter(ctx, b.banterWaitTimeout)
		if !ok {
			return false
		}
		if sent {
			beat := time.Duration(float64(DefaultPostBanterBeat) * b.thinkScale)
			if !sleepContext(ctx, beat) {
				return false
			}
		}
	}
	if remaining := targetDelay - time.Since(turnStart); remaining > 0 {
		return sleepContext(ctx, remaining)
	}
	return ctx.Err() == nil
}

func shouldWaitForBanter(action rules.PlayerAction) bool {
	return action.Kind != rules.ActionDraw
}

func (b *Bot) computeThinkDelay(action rules.PlayerAction) time.Duration {
	if b.thinkScale <= 0 {
		return 0
	}
	minD, maxD := thinkDelayRange(action)
	base := minD
	if maxD > minD && b.thinkRNG != nil {
		base += time.Duration(b.thinkRNG.Int64N(int64(maxD-minD) + 1))
	}
	return time.Duration(float64(base) * b.thinkScale)
}

func thinkDelayRange(action rules.PlayerAction) (minDelay, maxDelay time.Duration) {
	switch action.Kind {
	case rules.ActionDraw:
		return 400 * time.Millisecond, 800 * time.Millisecond
	case rules.ActionDiscard:
		return 1200 * time.Millisecond, 2600 * time.Millisecond
	case rules.ActionClaim:
		if action.Claim == rules.ClaimWin {
			return 600 * time.Millisecond, 1000 * time.Millisecond
		}
		return 800 * time.Millisecond, 1600 * time.Millisecond
	case rules.ActionSelfDeclare:
		if action.SelfDeclare == rules.SelfDeclareSelfWin {
			return 600 * time.Millisecond, 1000 * time.Millisecond
		}
		return 800 * time.Millisecond, 1600 * time.Millisecond
	case rules.ActionReady:
		return 1200 * time.Millisecond, 1200 * time.Millisecond
	case rules.ActionUnknown:
		return 0, 0
	default:
		return 0, 0
	}
}

func (b *Bot) waitForActiveBanter(ctx context.Context, timeout time.Duration) (sent, ok bool) {
	b.banterMu.Lock()
	done := b.activeBanterDone
	sentFlag := b.activeBanterSent
	b.banterMu.Unlock()

	if done == nil {
		return false, true
	}

	clearActive := func() {
		b.banterMu.Lock()
		if b.activeBanterDone == done {
			b.activeBanterDone = nil
			b.activeBanterSent = nil
		}
		b.banterMu.Unlock()
	}

	select {
	case <-done:
		clearActive()
		return sentFlag != nil && sentFlag.Load(), true
	case <-ctx.Done():
		return false, false
	default:
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
		clearActive()
		return sentFlag != nil && sentFlag.Load(), true
	case <-timer.C:
		clearActive()
		return false, true
	case <-ctx.Done():
		return false, false
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
