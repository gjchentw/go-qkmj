package rules

import (
	"errors"
	"fmt"
)

// QKMJ 0.95p4 experience awards, relief margin/divisor, and minimum table stakes.
const (
	ExpPerHand       int64 = 10
	ReliefMargin     int64 = 5000
	ReliefExpDivisor int64 = 10
	MinTableBase     int   = DefaultBase
	MinTablePerFan   int   = DefaultPerFan
)

var (
	// ErrStakesBelowMinimum reports that requested table stakes are below the 500/200 floor.
	ErrStakesBelowMinimum = errors.New("stakes below minimum 500/200")
	// ErrStakesExceedCap reports that requested table stakes exceed the host's VIP cap.
	ErrStakesExceedCap = errors.New("stakes exceed vip cap")
)

// VIPLevel identifies one of the 6 QKMJ 0.95p4 player VIP tiers (0=一般 through 5=金卡).
// Level 0 (VIPLevelGeneral) is intentionally the zero value so newly created accounts default safely.
type VIPLevel uint8

const (
	VIPLevelGeneral VIPLevel = iota
	VIPLevelTin
	VIPLevelIron
	VIPLevelBronze
	VIPLevelSilver
	VIPLevelGold
)

// VIPTier holds the immutable metadata, base balance, and stakes caps for a single VIP tier.
type VIPTier struct {
	Level       VIPLevel
	Name        string
	MinExp      int64
	BaseBalance int64
	MaxBase     int
	MaxPerFan   int
}

// ReliefCalc holds the pure outcome of evaluating QKMJ 0.95p4 tiered bankruptcy relief.
type ReliefCalc struct {
	Granted      bool
	ReliefAmount int64
	NewBalance   int64
	ExpPenalty   int64
	NewExp       int64
	OldLevel     VIPLevel
	NewLevel     VIPLevel
}

// Valid reports whether l is a defined VIP tier (VIPLevelGeneral..VIPLevelGold).
func (l VIPLevel) Valid() bool {
	return l <= VIPLevelGold
}

// Tier returns the immutable VIPTier metadata for l, falling back to VIPLevelGeneral if invalid.
func (l VIPLevel) Tier() VIPTier {
	switch l {
	case VIPLevelGeneral:
		return VIPTier{Level: VIPLevelGeneral, Name: "一般", MinExp: 0, BaseBalance: 20000, MaxBase: 500, MaxPerFan: 200}
	case VIPLevelTin:
		return VIPTier{Level: VIPLevelTin, Name: "錫卡", MinExp: 5000, BaseBalance: 30000, MaxBase: 600, MaxPerFan: 300}
	case VIPLevelIron:
		return VIPTier{Level: VIPLevelIron, Name: "鐵卡", MinExp: 10000, BaseBalance: 50000, MaxBase: 1000, MaxPerFan: 500}
	case VIPLevelBronze:
		return VIPTier{Level: VIPLevelBronze, Name: "銅卡", MinExp: 20000, BaseBalance: 100000, MaxBase: 1400, MaxPerFan: 700}
	case VIPLevelSilver:
		return VIPTier{Level: VIPLevelSilver, Name: "銀卡", MinExp: 50000, BaseBalance: 250000, MaxBase: 2000, MaxPerFan: 1000}
	case VIPLevelGold:
		return VIPTier{Level: VIPLevelGold, Name: "金卡", MinExp: 100000, BaseBalance: 500000, MaxBase: 3000, MaxPerFan: 1500}
	default:
		return VIPTier{Level: VIPLevelGeneral, Name: "一般", MinExp: 0, BaseBalance: 20000, MaxBase: 500, MaxPerFan: 200}
	}
}

// Name returns the Traditional Chinese tier display name.
func (l VIPLevel) Name() string { return l.Tier().Name }

// MinExp returns the minimum cumulative EXP required to reach or hold this tier.
func (l VIPLevel) MinExp() int64 { return l.Tier().MinExp }

// BaseBalance returns the QKMJ 0.95p4 base balance required to promote to and top up at this tier.
func (l VIPLevel) BaseBalance() int64 { return l.Tier().BaseBalance }

// ReliefThreshold returns the balance strictly below which automatic relief triggers (BaseBalance - 5000).
func (l VIPLevel) ReliefThreshold() int64 { return l.Tier().BaseBalance - ReliefMargin }

// MaxBase returns the maximum table base stake a host at this tier may serve.
func (l VIPLevel) MaxBase() int { return l.Tier().MaxBase }

// MaxPerFan returns the maximum table per-fan stake a host at this tier may serve.
func (l VIPLevel) MaxPerFan() int { return l.Tier().MaxPerFan }

// VIPLevelForExp derives the highest VIP tier whose EXP threshold is met by exp.
// Negative EXP values are treated as 0 (VIPLevelGeneral).
func VIPLevelForExp(exp int64) VIPLevel {
	switch {
	case exp >= VIPLevelGold.MinExp():
		return VIPLevelGold
	case exp >= VIPLevelSilver.MinExp():
		return VIPLevelSilver
	case exp >= VIPLevelBronze.MinExp():
		return VIPLevelBronze
	case exp >= VIPLevelIron.MinExp():
		return VIPLevelIron
	case exp >= VIPLevelTin.MinExp():
		return VIPLevelTin
	default:
		return VIPLevelGeneral
	}
}

// EvaluateVIPLevel computes the next VIP tier using QKMJ 0.95p4 hysteresis rules:
//   - Promotion requires BOTH exp >= target.MinExp and balance >= target.BaseBalance.
//   - Demotion occurs ONLY when exp < current.MinExp (dropping to VIPLevelForExp(exp)).
//   - Losing balance while exp remains >= current.MinExp does not demote.
func EvaluateVIPLevel(current VIPLevel, exp, balance int64) VIPLevel {
	if !current.Valid() {
		current = VIPLevelGeneral
	}
	if exp < current.MinExp() {
		return VIPLevelForExp(exp)
	}
	for lv := VIPLevelGold; lv > current; lv-- {
		tier := lv.Tier()
		if exp >= tier.MinExp && balance >= tier.BaseBalance {
			return lv
		}
	}
	return current
}

// ComputeRelief evaluates QKMJ 0.95p4 automatic tiered relief.
// When balance < level.ReliefThreshold(), balance is restored to level.BaseBalance(),
// EXP is penalized by reliefAmount / 10 (clamped at 0), and VIP level is immediately re-evaluated.
func ComputeRelief(level VIPLevel, balance, exp int64) ReliefCalc {
	if !level.Valid() {
		level = VIPLevelGeneral
	}
	tier := level.Tier()
	threshold := tier.BaseBalance - ReliefMargin
	if balance >= threshold {
		return ReliefCalc{
			Granted:    false,
			NewBalance: balance,
			NewExp:     exp,
			OldLevel:   level,
			NewLevel:   level,
		}
	}
	reliefAmount := tier.BaseBalance - balance
	expPenalty := reliefAmount / ReliefExpDivisor
	newExp := max(int64(0), exp-expPenalty)
	newLevel := EvaluateVIPLevel(level, newExp, tier.BaseBalance)
	return ReliefCalc{
		Granted:      true,
		ReliefAmount: reliefAmount,
		NewBalance:   tier.BaseBalance,
		ExpPenalty:   expPenalty,
		NewExp:       newExp,
		OldLevel:     level,
		NewLevel:     newLevel,
	}
}

// ExpDeltaForHand computes the QKMJ 0.95p4 EXP award for one seat after hand settlement.
// Draws (incrementGames == false) award 0 EXP; winning hands award a flat +10 EXP to all 4 seats.
func ExpDeltaForHand(_ int64, incrementGames bool) int64 {
	if !incrementGames {
		return 0
	}
	return ExpPerHand
}

// ServeStakesCap returns the maximum (base, perFan) stakes a player at lv with isAdmin may serve.
func ServeStakesCap(lv VIPLevel, isAdmin bool) (maxBase, maxPerFan int) {
	if isAdmin {
		return VIPLevelGold.MaxBase(), VIPLevelGold.MaxPerFan()
	}
	tier := lv.Tier()
	return tier.MaxBase, tier.MaxPerFan
}

// ValidateServeStakes checks whether (base, perFan) is legal to open for a host at lv with isAdmin.
func ValidateServeStakes(lv VIPLevel, isAdmin bool, base, perFan int) error {
	if base < MinTableBase || perFan < MinTablePerFan {
		return fmt.Errorf("base=%d perFan=%d (min %d/%d): %w",
			base, perFan, MinTableBase, MinTablePerFan, ErrStakesBelowMinimum)
	}
	maxBase, maxPerFan := ServeStakesCap(lv, isAdmin)
	if base > maxBase || perFan > maxPerFan {
		return fmt.Errorf("base=%d perFan=%d (cap %d/%d): %w",
			base, perFan, maxBase, maxPerFan, ErrStakesExceedCap)
	}
	return nil
}

// JoinStakesCap returns the maximum (base, perFan) stakes a player at lv may join.
// Level 0 is capped at own stakes (500/200), levels 1..4 may join up to the next tier's cap,
// and level 5 (Gold) or administrators have unlimited join access.
func JoinStakesCap(lv VIPLevel, isAdmin bool) (maxBase, maxPerFan int, unlimited bool) {
	if isAdmin {
		return 0, 0, true
	}
	switch lv {
	case VIPLevelGeneral:
		return lv.MaxBase(), lv.MaxPerFan(), false
	case VIPLevelTin, VIPLevelIron, VIPLevelBronze, VIPLevelSilver:
		next := (lv + 1).Tier()
		return next.MaxBase, next.MaxPerFan, false
	case VIPLevelGold:
		return 0, 0, true
	default:
		return VIPLevelGeneral.MaxBase(), VIPLevelGeneral.MaxPerFan(), false
	}
}

// CanJoinStakes reports whether a player at lv with isAdmin may join a table with (base, perFan).
func CanJoinStakes(lv VIPLevel, isAdmin bool, base, perFan int) bool {
	maxBase, maxPerFan, unlimited := JoinStakesCap(lv, isAdmin)
	if unlimited {
		return true
	}
	return base <= maxBase && perFan <= maxPerFan
}
