package rules_test

import (
	"errors"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestVIPLevelForExp_AndTierTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		exp     int64
		wantLv  rules.VIPLevel
		wantNm  string
		wantMin int64
		wantB   int
		wantP   int
	}{
		{-100, rules.VIPLevelGeneral, "一般", 0, 500, 200},
		{0, rules.VIPLevelGeneral, "一般", 0, 500, 200},
		{4999, rules.VIPLevelGeneral, "一般", 0, 500, 200},
		{5000, rules.VIPLevelTin, "錫卡", 5000, 600, 300},
		{9999, rules.VIPLevelTin, "錫卡", 5000, 600, 300},
		{10000, rules.VIPLevelIron, "鐵卡", 10000, 1000, 500},
		{19999, rules.VIPLevelIron, "鐵卡", 10000, 1000, 500},
		{20000, rules.VIPLevelBronze, "銅卡", 20000, 1400, 700},
		{49999, rules.VIPLevelBronze, "銅卡", 20000, 1400, 700},
		{50000, rules.VIPLevelSilver, "銀卡", 50000, 2000, 1000},
		{99999, rules.VIPLevelSilver, "銀卡", 50000, 2000, 1000},
		{100000, rules.VIPLevelGold, "金卡", 100000, 3000, 1500},
		{250000, rules.VIPLevelGold, "金卡", 100000, 3000, 1500},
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
		if tier.Level != tc.wantLv || tier.Name != tc.wantNm || tier.MinExp != tc.wantMin || tier.MaxBase != tc.wantB || tier.MaxPerFan != tc.wantP {
			t.Errorf("Tier(%d) = %+v, want {%v %s %d %d %d}", tc.exp, tier, tc.wantLv, tc.wantNm, tc.wantMin, tc.wantB, tc.wantP)
		}
		if got.Name() != tc.wantNm || got.MinExp() != tc.wantMin || got.MaxBase() != tc.wantB || got.MaxPerFan() != tc.wantP {
			t.Errorf("methods for %v mismatch tier %+v", got, tier)
		}
	}

	invalid := rules.VIPLevel(99)
	if invalid.Valid() {
		t.Fatal("VIPLevel(99).Valid() = true, want false")
	}
	if invalid.Name() != "一般" || invalid.MaxBase() != 500 || invalid.MaxPerFan() != 200 {
		t.Fatalf("invalid level fallback = (%s, %d, %d), want (一般, 500, 200)", invalid.Name(), invalid.MaxBase(), invalid.MaxPerFan())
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
		{"win_gain", 1100, true, 15},
		{"win_loss", -1100, true, 5},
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
		exp     int64
		isAdmin bool
		base    int
		perFan  int
		wantErr error
	}{
		{"general_default_ok", 0, false, 500, 200, nil},
		{"general_below_min_base", 0, false, 400, 200, rules.ErrStakesBelowMinimum},
		{"general_below_min_perfan", 0, false, 500, 100, rules.ErrStakesBelowMinimum},
		{"general_exceed_base", 0, false, 600, 200, rules.ErrStakesExceedCap},
		{"general_exceed_perfan", 0, false, 500, 300, rules.ErrStakesExceedCap},
		{"tin_at_cap_ok", 5000, false, 600, 300, nil},
		{"tin_above_cap", 5000, false, 1000, 300, rules.ErrStakesExceedCap},
		{"iron_at_cap_ok", 10000, false, 1000, 500, nil},
		{"bronze_at_cap_ok", 20000, false, 1400, 700, nil},
		{"silver_at_cap_ok", 50000, false, 2000, 1000, nil},
		{"gold_at_cap_ok", 100000, false, 3000, 1500, nil},
		{"gold_above_cap", 100000, false, 3500, 1500, rules.ErrStakesExceedCap},
		{"admin_zero_exp_max_cap_ok", 0, true, 3000, 1500, nil},
		{"admin_below_min_rejected", 0, true, 499, 200, rules.ErrStakesBelowMinimum},
		{"admin_above_max_rejected", 0, true, 3001, 1500, rules.ErrStakesExceedCap},
	}

	for _, tc := range serveCases {
		t.Run("serve_"+tc.name, func(t *testing.T) {
			t.Parallel()
			err := rules.ValidateServeStakes(tc.exp, tc.isAdmin, tc.base, tc.perFan)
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
		exp       int64
		isAdmin   bool
		base      int
		perFan    int
		wantAllow bool
		wantUnlim bool
		wantCapB  int
		wantCapP  int
	}{
		{"general_500_200_ok", 0, false, 500, 200, true, false, 500, 200},
		{"general_600_300_denied", 0, false, 600, 300, false, false, 500, 200},
		{"tin_1000_500_ok_next_tier", 5000, false, 1000, 500, true, false, 1000, 500},
		{"tin_1400_700_denied", 5000, false, 1400, 700, false, false, 1000, 500},
		{"iron_1400_700_ok_next_tier", 10000, false, 1400, 700, true, false, 1400, 700},
		{"iron_2000_1000_denied", 10000, false, 2000, 1000, false, false, 1400, 700},
		{"bronze_2000_1000_ok_next_tier", 20000, false, 2000, 1000, true, false, 2000, 1000},
		{"bronze_3000_1500_denied", 20000, false, 3000, 1500, false, false, 2000, 1000},
		{"silver_3000_1500_ok_next_tier", 50000, false, 3000, 1500, true, false, 3000, 1500},
		{"silver_above_gold_denied", 50000, false, 3500, 1500, false, false, 3000, 1500},
		{"gold_unlimited", 100000, false, 9999, 9999, true, true, 0, 0},
		{"admin_unlimited", 0, true, 9999, 9999, true, true, 0, 0},
	}

	for _, tc := range joinCases {
		t.Run("join_"+tc.name, func(t *testing.T) {
			t.Parallel()
			capB, capP, unlim := rules.JoinStakesCap(tc.exp, tc.isAdmin)
			if unlim != tc.wantUnlim || capB != tc.wantCapB || capP != tc.wantCapP {
				t.Fatalf("JoinStakesCap(%d, %v) = (%d,%d,%v), want (%d,%d,%v)",
					tc.exp, tc.isAdmin, capB, capP, unlim, tc.wantCapB, tc.wantCapP, tc.wantUnlim)
			}
			if got := rules.CanJoinStakes(tc.exp, tc.isAdmin, tc.base, tc.perFan); got != tc.wantAllow {
				t.Fatalf("CanJoinStakes(%d, %v, %d, %d) = %v, want %v",
					tc.exp, tc.isAdmin, tc.base, tc.perFan, got, tc.wantAllow)
			}
		})
	}
}
