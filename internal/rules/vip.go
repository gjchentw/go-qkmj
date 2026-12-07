package rules

import (
	"errors"
	"fmt"
)

// QKMJ 0.95p4+ experience awards per settled winning hand and minimum table stakes.
const (
	ExpLoss        int64 = 5
	ExpUnchanged   int64 = 10
	ExpWin         int64 = 15
	MinTableBase   int   = DefaultBase
	MinTablePerFan int   = DefaultPerFan
)

var (
	// ErrStakesBelowMinimum reports that requested table stakes are below the 500/200 floor.
	ErrStakesBelowMinimum = errors.New("stakes below minimum 500/200")
	// ErrStakesExceedCap reports that requested table stakes exceed the host's VIP cap.
	ErrStakesExceedCap = errors.New("stakes exceed vip cap")
)

// VIPLevel identifies one of the 6 QKMJ 0.95p4+ player VIP tiers (0=一般 through 5=金卡).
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

// VIPTier holds the immutable metadata and stakes caps for a single VIP tier.
type VIPTier struct {
	Level     VIPLevel
	Name      string
	MinExp    int64
	MaxBase   int
	MaxPerFan int
}

// Valid reports whether l is a defined VIP tier (VIPLevelGeneral..VIPLevelGold).
func (l VIPLevel) Valid() bool {
	return l <= VIPLevelGold
}

// Tier returns the immutable VIPTier metadata for l, falling back to VIPLevelGeneral if invalid.
func (l VIPLevel) Tier() VIPTier {
	switch l {
	case VIPLevelGeneral:
		return VIPTier{Level: VIPLevelGeneral, Name: "一般", MinExp: 0, MaxBase: 500, MaxPerFan: 200}
	case VIPLevelTin:
		return VIPTier{Level: VIPLevelTin, Name: "錫卡", MinExp: 5000, MaxBase: 600, MaxPerFan: 300}
	case VIPLevelIron:
		return VIPTier{Level: VIPLevelIron, Name: "鐵卡", MinExp: 10000, MaxBase: 1000, MaxPerFan: 500}
	case VIPLevelBronze:
		return VIPTier{Level: VIPLevelBronze, Name: "銅卡", MinExp: 20000, MaxBase: 1400, MaxPerFan: 700}
	case VIPLevelSilver:
		return VIPTier{Level: VIPLevelSilver, Name: "銀卡", MinExp: 50000, MaxBase: 2000, MaxPerFan: 1000}
	case VIPLevelGold:
		return VIPTier{Level: VIPLevelGold, Name: "金卡", MinExp: 100000, MaxBase: 3000, MaxPerFan: 1500}
	default:
		return VIPTier{Level: VIPLevelGeneral, Name: "一般", MinExp: 0, MaxBase: 500, MaxPerFan: 200}
	}
}

// Name returns the Traditional Chinese tier display name.
func (l VIPLevel) Name() string { return l.Tier().Name }

// MinExp returns the minimum cumulative EXP required to reach this tier.
func (l VIPLevel) MinExp() int64 { return l.Tier().MinExp }

// MaxBase returns the maximum table base stake a host at this tier may serve.
func (l VIPLevel) MaxBase() int { return l.Tier().MaxBase }

// MaxPerFan returns the maximum table per-fan stake a host at this tier may serve.
func (l VIPLevel) MaxPerFan() int { return l.Tier().MaxPerFan }

// VIPLevelForExp derives the effective VIP tier deterministically from cumulative EXP.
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

// ExpDeltaForHand computes the QKMJ 0.95p4+ EXP award for one seat after hand settlement.
// Draws (incrementGames == false) award 0 EXP; winning hands award 5 (loss), 10 (unchanged), or 15 (gain).
func ExpDeltaForHand(balanceDelta int64, incrementGames bool) int64 {
	if !incrementGames {
		return 0
	}
	switch {
	case balanceDelta > 0:
		return ExpWin
	case balanceDelta < 0:
		return ExpLoss
	default:
		return ExpUnchanged
	}
}

// ServeStakesCap returns the maximum (base, perFan) stakes a player with exp and admin status may serve.
func ServeStakesCap(exp int64, isAdmin bool) (maxBase, maxPerFan int) {
	if isAdmin {
		return VIPLevelGold.MaxBase(), VIPLevelGold.MaxPerFan()
	}
	tier := VIPLevelForExp(exp).Tier()
	return tier.MaxBase, tier.MaxPerFan
}

// ValidateServeStakes checks whether (base, perFan) is legal to open for a host with exp and isAdmin.
func ValidateServeStakes(exp int64, isAdmin bool, base, perFan int) error {
	if base < MinTableBase || perFan < MinTablePerFan {
		return fmt.Errorf("base=%d perFan=%d (min %d/%d): %w",
			base, perFan, MinTableBase, MinTablePerFan, ErrStakesBelowMinimum)
	}
	maxBase, maxPerFan := ServeStakesCap(exp, isAdmin)
	if base > maxBase || perFan > maxPerFan {
		return fmt.Errorf("base=%d perFan=%d (cap %d/%d): %w",
			base, perFan, maxBase, maxPerFan, ErrStakesExceedCap)
	}
	return nil
}

// JoinStakesCap returns the maximum (base, perFan) stakes a player may join.
// Level 0 is capped at own stakes (500/200), levels 1..4 may join up to the next tier's cap,
// and level 5 (Gold) or administrators have unlimited join access.
func JoinStakesCap(exp int64, isAdmin bool) (maxBase, maxPerFan int, unlimited bool) {
	if isAdmin {
		return 0, 0, true
	}
	lv := VIPLevelForExp(exp)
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

// CanJoinStakes reports whether a player with exp and isAdmin may join a table with (base, perFan).
func CanJoinStakes(exp int64, isAdmin bool, base, perFan int) bool {
	maxBase, maxPerFan, unlimited := JoinStakesCap(exp, isAdmin)
	if unlimited {
		return true
	}
	return base <= maxBase && perFan <= maxPerFan
}
