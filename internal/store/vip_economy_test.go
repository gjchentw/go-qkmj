package store

import (
	"testing"
)

func TestStore_095p4TieredReliefAndVIPLevel(t *testing.T) {
	t.Parallel()

	runDualBackend(t, func(t *testing.T, s *Store, _ *fakeClock) {
		t.Helper()
		ctx := t.Context()

		acc, err := s.CreateAccount(ctx, "VipHero", "StrongPass123")
		if err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
		if acc.VIPLevel != 0 {
			t.Fatalf("initial VIPLevel = %d, want 0", acc.VIPLevel)
		}

		// 1. Human login relief: < 15000 triggers even when games_played < 16, deducting relief/10 EXP.
		if _, err := s.exec.ExecBatch(ctx, []stmt{{
			query: "UPDATE accounts SET balance = ?, exp = ?, games_played = ?, vip_level = 0 WHERE id = ?",
			args:  []any{int64(10000), int64(50), int64(3), acc.ID},
		}}); err != nil {
			t.Fatalf("seed low balance: %v", err)
		}
		authLow, err := s.Authenticate(ctx, "VipHero", "StrongPass123", "node-a")
		if err != nil {
			t.Fatalf("Authenticate(low): %v", err)
		}
		if !authLow.ReliefGranted || authLow.Account.Balance != 20000 || authLow.ExpPenalty != 1000 ||
			authLow.Account.Exp != 0 || authLow.OldVIPLevel != 0 || authLow.NewVIPLevel != 0 {
			t.Fatalf("authLow = %+v, want ReliefGranted=true balance=20000 penalty=1000 exp=0 level 0->0", authLow)
		}

		// 2. General tier at exact threshold 15000 does NOT trigger relief.
		if _, err := s.exec.ExecBatch(ctx, []stmt{{
			query: "UPDATE accounts SET balance = ?, exp = ?, vip_level = 0 WHERE id = ?",
			args:  []any{int64(15000), int64(500), acc.ID},
		}}); err != nil {
			t.Fatalf("seed exact threshold: %v", err)
		}
		authBoundary, err := s.Authenticate(ctx, "VipHero", "StrongPass123", "node-a")
		if err != nil {
			t.Fatalf("Authenticate(boundary): %v", err)
		}
		if authBoundary.ReliefGranted || authBoundary.Account.Balance != 15000 || authBoundary.Account.Exp != 500 {
			t.Fatalf("authBoundary = %+v, want no relief at 15000", authBoundary)
		}

		// 3. Iron tier (base 50000, threshold 45000, minExp 10000): balance=40000, exp=10200 ->
		// relief 10000 -> penalty 1000 -> exp=9200 -> immediate demotion to Tin (level 1).
		if _, err := s.exec.ExecBatch(ctx, []stmt{{
			query: "UPDATE accounts SET balance = ?, exp = ?, vip_level = 2 WHERE id = ?",
			args:  []any{int64(40000), int64(10200), acc.ID},
		}}); err != nil {
			t.Fatalf("seed iron low: %v", err)
		}
		authIron, err := s.Authenticate(ctx, "VipHero", "StrongPass123", "node-a")
		if err != nil {
			t.Fatalf("Authenticate(iron): %v", err)
		}
		if !authIron.ReliefGranted || authIron.Account.Balance != 50000 || authIron.ExpPenalty != 1000 ||
			authIron.Account.Exp != 9200 || authIron.OldVIPLevel != 2 || authIron.NewVIPLevel != 1 ||
			authIron.Account.VIPLevel != 1 {
			t.Fatalf("authIron = %+v, want balance=50000 penalty=1000 exp=9200 level 2->1", authIron)
		}
	})
}

func TestStore_SettleHand_DualConditionVIPPromotionAndHysteresis(t *testing.T) {
	t.Parallel()

	runDualBackend(t, func(t *testing.T, s *Store, _ *fakeClock) {
		t.Helper()
		ctx := t.Context()

		for _, name := range []string{"P1", "P2", "P3"} {
			if _, err := s.CreateAccount(ctx, name, "StrongPass123"); err != nil {
				t.Fatalf("CreateAccount(%s): %v", name, err)
			}
		}

		// P1: exp=4990, balance=25000 -> after +10 exp (5000) & +1000 balance (26000) -> still General (balance < 30000).
		// P2: exp=4990, balance=29500 -> after +10 exp (5000) & +1000 balance (30500) -> promotes to Tin (1).
		// P3: Iron (2), exp=10000, balance=20000 -> after +10 exp & -2000 balance (18000) -> stays Iron (hysteresis).
		if _, err := s.exec.ExecBatch(ctx, []stmt{
			{query: "UPDATE accounts SET exp = 4990, balance = 25000, vip_level = 0 WHERE username_lower = 'p1'"},
			{query: "UPDATE accounts SET exp = 4990, balance = 29500, vip_level = 0 WHERE username_lower = 'p2'"},
			{query: "UPDATE accounts SET exp = 10000, balance = 20000, vip_level = 2 WHERE username_lower = 'p3'"},
		}); err != nil {
			t.Fatalf("seed players: %v", err)
		}

		res, err := s.SettleHand(ctx, HandSettlement{
			HandID:    "h-vip-dual-1",
			NodeName:  "node-1",
			EndReason: "win",
			Entries: []SettlementEntry{
				{Username: "P1", Delta: 1000, ExpDelta: 10, IncrementGames: true},
				{Username: "P2", Delta: 1000, ExpDelta: 10, IncrementGames: true, DiscardWin: true},
				{Username: "P3", Delta: -2000, ExpDelta: 10, IncrementGames: true, DealIn: true},
				{Username: "QKMJ0", Delta: 0, ExpDelta: 10, IncrementGames: true},
			},
		})
		if err != nil {
			t.Fatalf("SettleHand: %v", err)
		}

		if res.Seats[0].OldLevel != 0 || res.Seats[0].NewLevel != 0 {
			t.Fatalf("P1 level = %d->%d, want 0->0 (balance too low)", res.Seats[0].OldLevel, res.Seats[0].NewLevel)
		}
		if res.Seats[1].OldLevel != 0 || res.Seats[1].NewLevel != 1 {
			t.Fatalf("P2 level = %d->%d, want 0->1 (both met)", res.Seats[1].OldLevel, res.Seats[1].NewLevel)
		}
		if res.Seats[2].OldLevel != 2 || res.Seats[2].NewLevel != 2 {
			t.Fatalf("P3 level = %d->%d, want 2->2 (hysteresis on loss)", res.Seats[2].OldLevel, res.Seats[2].NewLevel)
		}

		// Verify persisted vip_level matches.
		p2, err := s.GetAccount(ctx, "P2")
		if err != nil || p2.VIPLevel != 1 {
			t.Fatalf("GetAccount(P2) = %+v, err=%v; want VIPLevel=1", p2, err)
		}
		p3, err := s.GetAccount(ctx, "P3")
		if err != nil || p3.VIPLevel != 2 {
			t.Fatalf("GetAccount(P3) = %+v, err=%v; want VIPLevel=2", p3, err)
		}

		// AdminSetBalance & AdminSetExp re-evaluate vip_level atomically.
		if err := s.AdminSetBalance(ctx, "P1", 50000, "grant"); err != nil {
			t.Fatalf("AdminSetBalance: %v", err)
		}
		p1AfterMoney, err := s.GetAccount(ctx, "P1")
		if err != nil || p1AfterMoney.VIPLevel != 1 {
			t.Fatalf("P1 after setmoney(50000) = %+v, err=%v; want VIPLevel=1 (exp=5000)", p1AfterMoney, err)
		}
		if err := s.AdminSetExp(ctx, "P1", 12000, "bonus"); err != nil {
			t.Fatalf("AdminSetExp(12000): %v", err)
		}
		p1AfterExp, err := s.GetAccount(ctx, "P1")
		if err != nil || p1AfterExp.VIPLevel != 2 {
			t.Fatalf("P1 after setexp(12000) = %+v, err=%v; want VIPLevel=2 (Iron)", p1AfterExp, err)
		}
		if err := s.AdminSetExp(ctx, "P1", 4000, "penalty"); err != nil {
			t.Fatalf("AdminSetExp(4000): %v", err)
		}
		p1Demoted, err := s.GetAccount(ctx, "P1")
		if err != nil || p1Demoted.VIPLevel != 0 {
			t.Fatalf("P1 after setexp(4000) = %+v, err=%v; want VIPLevel=0 (demoted)", p1Demoted, err)
		}
	})
}
