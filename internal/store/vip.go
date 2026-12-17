package store

// QKMJ 0.95p4 VIP tier parameters mirrored inside internal/store to preserve
// zero internal/* imports. Cross-package parity with internal/rules is verified in cmd/qkmj.
const (
	vipLevelGeneral = 0
	vipLevelGold    = 5
	reliefMargin    = 5000
	reliefDivisor   = 10
)

type vipTierSpec struct {
	minExp      int64
	baseBalance int64
}

func vipTierFor(level int) vipTierSpec {
	switch level {
	case 1:
		return vipTierSpec{minExp: 5000, baseBalance: 30000}
	case 2:
		return vipTierSpec{minExp: 10000, baseBalance: 50000}
	case 3:
		return vipTierSpec{minExp: 20000, baseBalance: 100000}
	case 4:
		return vipTierSpec{minExp: 50000, baseBalance: 250000}
	case 5:
		return vipTierSpec{minExp: 100000, baseBalance: 500000}
	default:
		return vipTierSpec{minExp: 0, baseBalance: 20000}
	}
}

func normalizeVIPLevel(level int) int {
	if level < vipLevelGeneral || level > vipLevelGold {
		return vipLevelGeneral
	}
	return level
}

func vipLevelForExp(exp int64) int {
	for lv := vipLevelGold; lv >= 1; lv-- {
		if exp >= vipTierFor(lv).minExp {
			return lv
		}
	}
	return vipLevelGeneral
}

func evaluateVIPLevel(current int, exp, balance int64) int {
	current = normalizeVIPLevel(current)
	if exp < vipTierFor(current).minExp {
		return vipLevelForExp(exp)
	}
	for lv := vipLevelGold; lv > current; lv-- {
		spec := vipTierFor(lv)
		if exp >= spec.minExp && balance >= spec.baseBalance {
			return lv
		}
	}
	return current
}

type reliefOutcome struct {
	granted      bool
	threshold    int64
	reliefAmount int64
	newBalance   int64
	expPenalty   int64
	newExp       int64
	oldLevel     int
	newLevel     int
}

func computeRelief(level int, balance, exp int64) reliefOutcome {
	level = normalizeVIPLevel(level)
	spec := vipTierFor(level)
	threshold := spec.baseBalance - reliefMargin
	if balance >= threshold {
		return reliefOutcome{
			granted:    false,
			threshold:  threshold,
			newBalance: balance,
			newExp:     exp,
			oldLevel:   level,
			newLevel:   level,
		}
	}
	reliefAmount := spec.baseBalance - balance
	expPenalty := reliefAmount / reliefDivisor
	newExp := max(int64(0), exp-expPenalty)
	newLevel := evaluateVIPLevel(level, newExp, spec.baseBalance)
	return reliefOutcome{
		granted:      true,
		threshold:    threshold,
		reliefAmount: reliefAmount,
		newBalance:   spec.baseBalance,
		expPenalty:   expPenalty,
		newExp:       newExp,
		oldLevel:     level,
		newLevel:     newLevel,
	}
}
