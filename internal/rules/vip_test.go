package rules_test

import (
	"errors"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestVIPLevelForExp_AndTierTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		exp      int64
		wantLv   rules.VIPLevel
		wantNm   string
		wantMin  int64
		wantBase int64
		wantRel  int64
		wantB    int
		wantP    int
	}{
		{-100, rules.VIPLevelGeneral, "一般", 0, 20000, 15000, 500, 200},
		{0, rules.VIPLevelGeneral, "一般", 0, 20000, 15000, 500, 200},
		{4999, rules.VIPLevelGeneral, "一般", 0, 20000, 15000, 500, 200},
		{5000, rules.VIPLevelTin, "錫卡", 5000, 30000, 25000, 600, 300},
		{9999, rules.VIPLevelTin, "錫卡", 5000, 30000, 25000, 600, 300},
		{10000, rules.VIPLevelIron, "鐵卡", 10000, 50000, 45000, 1000, 500},
		{19999, rules.VIPLevelIron, "鐵卡", 10000, 50000, 45000, 1000, 500},
		{20000, rules.VIPLevelBronze, "銅卡", 20000, 100000, 95000, 1400, 700},
		{49999, rules.VIPLevelBronze, "銅卡", 20000, 100000, 95000, 1400, 700},
		{50000, rules.VIPLevelSilver, "銀卡", 50000, 250000, 245000, 2000, 1000},
		{99999, rules.VIPLevelSilver, "銀卡", 50000, 250000, 245000, 2000, 1000},
		{100000, rules.VIPLevelGold, "金卡", 100000, 500000, 495000, 3000, 1500},
		{250000, rules.VIPLevelGold, "金卡", 100000, 500000, 495000, 3000, 1500},
	}

	for _, tc := range cases {
		got := rules.VIPLevelForExp(tc.exp)
		if got != tc.wantLv {
			t.Errorf("VIPLevelForExp(%d) = %v, want %v", tc.exp, got, tc.wantLv)
			continue
		}
		if !got.Valid() {
			t.Errorf("VIPLevel(%v).Valid() = false", got)
		}
		tier := got.Tier()
		if tier.Level != tc.wantLv || tier.Name != tc.wantNm || tier.MinExp != tc.wantMin ||
			tier.BaseBalance != tc.wantBase || tier.MaxBase != tc.wantB || tier.MaxPerFan != tc.wantP {
			t.Errorf("Tier(%d) = %+v, want {%v %s %d %d %d %d}",
				tc.exp, tier, tc.wantLv, tc.wantNm, tc.wantMin, tc.wantBase, tc.wantB, tc.wantP)
		}
		if got.Name() != tc.wantNm || got.MinExp() != tc.wantMin ||
			got.BaseBalance() != tc.wantBase || got.ReliefThreshold() != tc.wantRel ||
			got.MaxBase() != tc.wantB || got.MaxPerFan() != tc.wantP {
			t.Errorf("methods for %v mismatch tier %+v", got, tier)
		}
	}

	invalid := rules.VIPLevel(99)
	if invalid.Valid() {
		t.Fatal("VIPLevel(99).Valid() = true, want false")
	}
	if invalid.Name() != "一般" || invalid.BaseBalance() != 20000 || invalid.ReliefThreshold() != 15000 ||
		invalid.MaxBase() != 500 || invalid.MaxPerFan() != 200 {
		t.Fatalf("invalid level fallback = (%s, %d, %d, %d, %d)",
			invalid.Name(), invalid.BaseBalance(), invalid.ReliefThreshold(), invalid.MaxBase(), invalid.MaxPerFan())
	}
}

func TestEvaluateVIPLevel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		current rules.VIPLevel
		exp     int64
		balance int64
		want    rules.VIPLevel
	}{
		{"general_exp_only_no_promote", rules.VIPLevelGeneral, 5000, 25000, rules.VIPLevelGeneral},
		{"general_balance_only_no_promote", rules.VIPLevelGeneral, 4999, 50000, rules.VIPLevelGeneral},
		{"general_both_met_promote_tin", rules.VIPLevelGeneral, 5000, 30000, rules.VIPLevelTin},
		{"general_multi_tier_jump_iron", rules.VIPLevelGeneral, 12000, 55000, rules.VIPLevelIron},
		{"general_multi_tier_capped_by_balance", rules.VIPLevelGeneral, 100000, 50000, rules.VIPLevelIron},
		{"iron_low_balance_does_not_demote", rules.VIPLevelIron, 10000, -5000, rules.VIPLevelIron},
		{"iron_low_exp_demotes_to_tin", rules.VIPLevelIron, 9500, 50000, rules.VIPLevelTin},
		{"gold_zero_exp_demotes_to_general", rules.VIPLevelGold, 0, 500000, rules.VIPLevelGeneral},
		{"gold_negative_exp_demotes_to_general", rules.VIPLevelGold, -100, 500000, rules.VIPLevelGeneral},
		{"invalid_current_normalized", rules.VIPLevel(99), 10000, 50000, rules.VIPLevelIron},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := rules.EvaluateVIPLevel(tc.current, tc.exp, tc.balance); got != tc.want {
				t.Fatalf("EvaluateVIPLevel(%v, %d, %d) = %v, want %v", tc.current, tc.exp, tc.balance, got, tc.want)
			}
		})
	}
}

func TestComputeRelief(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		level   rules.VIPLevel
		balance int64
		exp     int64
		want    rules.ReliefCalc
	}{
		{
			name:    "general_at_threshold_no_relief",
			level:   rules.VIPLevelGeneral,
			balance: 15000,
			exp:     1000,
			want: rules.ReliefCalc{
				Granted:    false,
				NewBalance: 15000,
				NewExp:     1000,
				OldLevel:   rules.VIPLevelGeneral,
				NewLevel:   rules.VIPLevelGeneral,
			},
		},
		{
			name:    "general_below_threshold_deducts_exp",
			level:   rules.VIPLevelGeneral,
			balance: -3500,
			exp:     3000,
			want: rules.ReliefCalc{
				Granted:      true,
				ReliefAmount: 23500,
				NewBalance:   20000,
				ExpPenalty:   2350,
				NewExp:       650,
				OldLevel:     rules.VIPLevelGeneral,
				NewLevel:     rules.VIPLevelGeneral,
			},
		},
		{
			name:    "general_exp_clamped_at_zero",
			level:   rules.VIPLevelGeneral,
			balance: -5000,
			exp:     100,
			want: rules.ReliefCalc{
				Granted:      true,
				ReliefAmount: 25000,
				NewBalance:   20000,
				ExpPenalty:   2500,
				NewExp:       0,
				OldLevel:     rules.VIPLevelGeneral,
				NewLevel:     rules.VIPLevelGeneral,
			},
		},
		{
			name:    "iron_relief_demotes_to_tin",
			level:   rules.VIPLevelIron,
			balance: 40000,
			exp:     10200,
			want: rules.ReliefCalc{
				Granted:      true,
				ReliefAmount: 10000,
				NewBalance:   50000,
				ExpPenalty:   1000,
				NewExp:       9200,
				OldLevel:     rules.VIPLevelIron,
				NewLevel:     rules.VIPLevelTin,
			},
		},
		{
			name:    "gold_relief_keeps_gold_when_exp_sufficient",
			level:   rules.VIPLevelGold,
			balance: 494999,
			exp:     120000,
			want: rules.ReliefCalc{
				Granted:      true,
				ReliefAmount: 5001,
				NewBalance:   500000,
				ExpPenalty:   500,
				NewExp:       119500,
				OldLevel:     rules.VIPLevelGold,
				NewLevel:     rules.VIPLevelGold,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := rules.ComputeRelief(tc.level, tc.balance, tc.exp)
			if got != tc.want {
				t.Fatalf("ComputeRelief(%v, %d, %d) = %+v, want %+v", tc.level, tc.balance, tc.exp, got, tc.want)
			}
		})
	}
}

func TestExpDeltaForHand(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		delta          int64
		incrementGames bool
		want           int64
	}{
		{"win_gain", 1100, true, 10},
		{"win_loss", -1100, true, 10},
		{"win_unchanged", 0, true, 10},
		{"draw_unchanged", 0, false, 0},
		{"draw_non_zero_ignored", 500, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := rules.ExpDeltaForHand(tc.delta, tc.incrementGames); got != tc.want {
				t.Fatalf("ExpDeltaForHand(%d, %v) = %d, want %d", tc.delta, tc.incrementGames, got, tc.want)
			}
		})
	}
}

func TestServeAndJoinStakesRules(t *testing.T) {
	t.Parallel()

	serveCases := []struct {
		name    string
		level   rules.VIPLevel
		isAdmin bool
		base    int
		perFan  int
		wantErr error
	}{
		{"general_default_ok", rules.VIPLevelGeneral, false, 500, 200, nil},
		{"general_below_min_base", rules.VIPLevelGeneral, false, 400, 200, rules.ErrStakesBelowMinimum},
		{"general_below_min_perfan", rules.VIPLevelGeneral, false, 500, 100, rules.ErrStakesBelowMinimum},
		{"general_exceed_base", rules.VIPLevelGeneral, false, 600, 200, rules.ErrStakesExceedCap},
		{"general_exceed_perfan", rules.VIPLevelGeneral, false, 500, 300, rules.ErrStakesExceedCap},
		{"tin_at_cap_ok", rules.VIPLevelTin, false, 600, 300, nil},
		{"tin_above_cap", rules.VIPLevelTin, false, 1000, 300, rules.ErrStakesExceedCap},
		{"iron_at_cap_ok", rules.VIPLevelIron, false, 1000, 500, nil},
		{"bronze_at_cap_ok", rules.VIPLevelBronze, false, 1400, 700, nil},
		{"silver_at_cap_ok", rules.VIPLevelSilver, false, 2000, 1000, nil},
		{"gold_at_cap_ok", rules.VIPLevelGold, false, 3000, 1500, nil},
		{"gold_above_cap", rules.VIPLevelGold, false, 3500, 1500, rules.ErrStakesExceedCap},
		{"admin_general_max_cap_ok", rules.VIPLevelGeneral, true, 3000, 1500, nil},
		{"admin_below_min_rejected", rules.VIPLevelGeneral, true, 499, 200, rules.ErrStakesBelowMinimum},
		{"admin_above_max_rejected", rules.VIPLevelGeneral, true, 3001, 1500, rules.ErrStakesExceedCap},
	}

	for _, tc := range serveCases {
		t.Run("serve_"+tc.name, func(t *testing.T) {
			t.Parallel()
			err := rules.ValidateServeStakes(tc.level, tc.isAdmin, tc.base, tc.perFan)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("ValidateServeStakes = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateServeStakes = %v, want errors.Is(_, %v)", err, tc.wantErr)
			}
		})
	}

	joinCases := []struct {
		name      string
		level     rules.VIPLevel
		isAdmin   bool
		base      int
		perFan    int
		wantAllow bool
		wantUnlim bool
		wantCapB  int
		wantCapP  int
	}{
		{"general_500_200_ok", rules.VIPLevelGeneral, false, 500, 200, true, false, 500, 200},
		{"general_600_300_denied", rules.VIPLevelGeneral, false, 600, 300, false, false, 500, 200},
		{"tin_1000_500_ok_next_tier", rules.VIPLevelTin, false, 1000, 500, true, false, 1000, 500},
		{"tin_1400_700_denied", rules.VIPLevelTin, false, 1400, 700, false, false, 1000, 500},
		{"iron_1400_700_ok_next_tier", rules.VIPLevelIron, false, 1400, 700, true, false, 1400, 700},
		{"iron_2000_1000_denied", rules.VIPLevelIron, false, 2000, 1000, false, false, 1400, 700},
		{"bronze_2000_1000_ok_next_tier", rules.VIPLevelBronze, false, 2000, 1000, true, false, 2000, 1000},
		{"bronze_3000_1500_denied", rules.VIPLevelBronze, false, 3000, 1500, false, false, 2000, 1000},
		{"silver_3000_1500_ok_next_tier", rules.VIPLevelSilver, false, 3000, 1500, true, false, 3000, 1500},
		{"silver_above_gold_denied", rules.VIPLevelSilver, false, 3500, 1500, false, false, 3000, 1500},
		{"gold_unlimited", rules.VIPLevelGold, false, 9999, 9999, true, true, 0, 0},
		{"admin_unlimited", rules.VIPLevelGeneral, true, 9999, 9999, true, true, 0, 0},
	}

	for _, tc := range joinCases {
		t.Run("join_"+tc.name, func(t *testing.T) {
			t.Parallel()
			capB, capP, unlim := rules.JoinStakesCap(tc.level, tc.isAdmin)
			if unlim != tc.wantUnlim || capB != tc.wantCapB || capP != tc.wantCapP {
				t.Fatalf("JoinStakesCap(%v, %v) = (%d,%d,%v), want (%d,%d,%v)",
					tc.level, tc.isAdmin, capB, capP, unlim, tc.wantCapB, tc.wantCapP, tc.wantUnlim)
			}
			if got := rules.CanJoinStakes(tc.level, tc.isAdmin, tc.base, tc.perFan); got != tc.wantAllow {
				t.Fatalf("CanJoinStakes(%v, %v, %d, %d) = %v, want %v",
					tc.level, tc.isAdmin, tc.base, tc.perFan, got, tc.wantAllow)
			}
		})
	}
}
