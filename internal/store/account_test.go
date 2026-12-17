package store

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func testArgon2Params() Argon2Params {
	return Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, KeyLen: 32, SaltLen: 16}
}

func runDualBackend(t *testing.T, fn func(t *testing.T, s *Store, clk *fakeClock)) {
	t.Helper()
	for _, backend := range []string{"sqlite", "rqlite"} {
		t.Run(backend, func(t *testing.T) {
			t.Parallel()
			clk := newFakeClock(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
			opts := []Option{
				WithClock(clk.Now),
				WithArgon2Params(testArgon2Params()),
			}
			var (
				s   *Store
				err error
			)
			if backend == "sqlite" {
				s, err = OpenSQLite(t.Context(), ":memory:", opts...)
			} else {
				fake := newFakeRqliteServer(t.Context(), t)
				opts = append(opts, WithHTTPClient(fake.server.Client()), WithReadConsistency(ReadConsistencyWeak))
				s, err = OpenRqlite(t.Context(), []string{fake.server.URL}, opts...)
			}
			if err != nil {
				t.Fatalf("open %s store: %v", backend, err)
			}
			t.Cleanup(func() { _ = s.Close() })
			fn(t, s, clk)
		})
	}
}

func TestStore_OptionsValidation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	cases := []struct {
		name string
		opt  Option
	}{
		{name: "nil option", opt: nil},
		{name: "nil clock", opt: WithClock(nil)},
		{name: "invalid argon2", opt: WithArgon2Params(Argon2Params{})},
		{name: "non-positive max blocks", opt: WithMaxBlocks(0)},
		{name: "non-positive timeout", opt: WithRequestTimeout(0)},
		{name: "unknown read consistency", opt: WithReadConsistency(ReadConsistencyUnknown)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := OpenSQLite(ctx, ":memory:", tc.opt); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("OpenSQLite(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}
}

func TestStore_AccountsAuthReliefRankAndBots(t *testing.T) {
	t.Parallel()

	runDualBackend(t, func(t *testing.T, s *Store, clk *fakeClock) {
		t.Helper()
		ctx := t.Context()

		// 1. Built-in bots QKMJ0..QKMJ9 exist and cannot authenticate.
		bots, err := s.ListBotAccounts(ctx)
		if err != nil {
			t.Fatalf("ListBotAccounts: %v", err)
		}
		if len(bots) != BotAccountCount || bots[0].Username != "QKMJ0" || bots[9].Username != "QKMJ9" {
			t.Fatalf("bots = %+v, want 10 bots QKMJ0..QKMJ9", bots)
		}
		for _, b := range bots {
			if !b.IsBot() || b.Balance != InitialBalance {
				t.Fatalf("bot %s invalid: roles=%v balance=%d", b.Username, b.Roles, b.Balance)
			}
		}
		if _, err := s.Authenticate(ctx, "qkmj0", "anypassword123", "calm-otter"); !errors.Is(err, ErrBotLoginForbidden) {
			t.Fatalf("Authenticate(qkmj0) err = %v, want ErrBotLoginForbidden", err)
		}

		// 2. Reserved prefix & duplicate case-insensitive registration rejected.
		if _, err := s.CreateAccount(ctx, "qkmjHero", "secret1234"); !errors.Is(err, ErrReservedUsername) {
			t.Fatalf("CreateAccount(qkmjHero) err = %v, want ErrReservedUsername", err)
		}
		acc, err := s.CreateAccount(ctx, "Alice99", "secret1234")
		if err != nil {
			t.Fatalf("CreateAccount(Alice99): %v", err)
		}
		if acc.Username != "Alice99" || acc.Balance != InitialBalance || !acc.HasRole(RolePlayer) {
			t.Fatalf("created account = %+v", acc)
		}
		if _, err := s.CreateAccount(ctx, "ALICE99", "anotherpass12"); !errors.Is(err, ErrUsernameTaken) {
			t.Fatalf("duplicate case-insensitive err = %v, want ErrUsernameTaken", err)
		}

		// 3. Authenticate case-insensitive updates login_count, last_login_at, last_node_name; wrong password rejected.
		if _, err := s.Authenticate(ctx, "alice99", "wrongpass123", "calm-otter"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("wrong password err = %v, want ErrInvalidCredentials", err)
		}
		clk.Advance(5 * time.Minute)
		auth1, err := s.Authenticate(ctx, "alice99", "secret1234", "calm-otter")
		if err != nil {
			t.Fatalf("Authenticate(alice99): %v", err)
		}
		if auth1.ReliefGranted || auth1.Account.Username != "Alice99" || auth1.Account.LoginCount != 1 || auth1.Account.LastNodeName != "calm-otter" || auth1.Account.LastLoginAt == nil || !auth1.Account.LastLoginAt.Equal(clk.Now()) {
			t.Fatalf("auth1 = %+v", auth1)
		}

		// 4. ChangePassword verifies old password and rotates hash.
		if err := s.ChangePassword(ctx, "alice99", "wrongold123", "newsecret123"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("ChangePassword(wrong old) err = %v, want ErrInvalidCredentials", err)
		}
		if err := s.ChangePassword(ctx, "alice99", "secret1234", "newsecret123"); err != nil {
			t.Fatalf("ChangePassword: %v", err)
		}
		if _, err := s.Authenticate(ctx, "alice99", "secret1234", "calm-otter"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("old password still accepted: err=%v", err)
		}
		if _, err := s.Authenticate(ctx, "alice99", "newsecret123", "brisk-falcon"); err != nil {
			t.Fatalf("new password login failed: %v", err)
		}

		// 5. QKMJ 0.95p4 login relief: < BaseBalance - 5000 triggers regardless of games_played,
		// while global rank still requires games_played >= 16.
		if _, err := s.exec.ExecBatch(ctx, []stmt{{
			query: "UPDATE accounts SET balance = ?, games_played = ? WHERE username_lower = ?",
			args:  []any{int64(15000), int64(15), "alice99"},
		}}); err != nil {
			t.Fatalf("setup 15 games at threshold: %v", err)
		}
		noRelief, err := s.Authenticate(ctx, "alice99", "newsecret123", "calm-otter")
		if err != nil || noRelief.ReliefGranted || noRelief.Account.Balance != 15000 {
			t.Fatalf("15-game threshold auth = %+v, err=%v; want balance=15000 no relief", noRelief, err)
		}
		rank15, err := s.GetAccountRank(ctx, "alice99")
		if err != nil || rank15.Qualified {
			t.Fatalf("15-game rank = %+v, err=%v; want Qualified=false", rank15, err)
		}

		if _, err := s.exec.ExecBatch(ctx, []stmt{{
			query: "UPDATE accounts SET balance = ?, exp = ?, games_played = ? WHERE username_lower = ?",
			args:  []any{int64(-3500), int64(3000), int64(16), "alice99"},
		}}); err != nil {
			t.Fatalf("setup 16 games negative balance: %v", err)
		}
		withRelief, err := s.Authenticate(ctx, "alice99", "newsecret123", "keen-badger")
		if err != nil || !withRelief.ReliefGranted || withRelief.Account.Balance != InitialBalance ||
			withRelief.ExpPenalty != 2350 || withRelief.Account.Exp != 650 || withRelief.Account.LastNodeName != "keen-badger" {
			t.Fatalf("16-game relief auth = %+v, err=%v; want ReliefGranted=true balance=%d penalty=2350 exp=650", withRelief, err, InitialBalance)
		}

		// 6. Ranking ties among accounts with games_played >= 16: 50000, 30000, 30000, 20000 (Alice99).
		for _, u := range []struct {
			name    string
			balance int64
		}{
			{"Bob", 50000},
			{"Carol", 30000},
			{"Dave", 30000},
		} {
			if _, err := s.CreateAccount(ctx, u.name, "password123"); err != nil {
				t.Fatalf("CreateAccount(%s): %v", u.name, err)
			}
			if _, err := s.exec.ExecBatch(ctx, []stmt{{
				query: "UPDATE accounts SET balance = ?, games_played = 16 WHERE username_lower = ?",
				args:  []any{u.balance, lowerOf(t, u.name)},
			}}); err != nil {
				t.Fatalf("update %s balance: %v", u.name, err)
			}
		}

		for _, tc := range []struct {
			name      string
			wantRank  int64
			wantTotal int64
		}{
			{"Bob", 1, 4},
			{"Carol", 2, 4},
			{"Dave", 2, 4},
			{"Alice99", 4, 4},
		} {
			rk, err := s.GetAccountRank(ctx, tc.name)
			if err != nil {
				t.Fatalf("GetAccountRank(%s): %v", tc.name, err)
			}
			if !rk.Qualified || rk.Rank != tc.wantRank || rk.Total != tc.wantTotal {
				t.Errorf("GetAccountRank(%s) = %+v, want Qualified=true %d/%d", tc.name, rk, tc.wantRank, tc.wantTotal)
			}
		}
	})
}

func lowerOf(t *testing.T, s string) string {
	t.Helper()
	_, lower, err := ValidateUsername(s)
	if err != nil {
		t.Fatalf("ValidateUsername(%q): %v", s, err)
	}
	return lower
}

func TestStore_AccountErrorPathsAndBackendConversions(t *testing.T) {
	t.Parallel()

	t.Run("store open errors and nil HTTP client option", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		if _, err := OpenSQLite(ctx, ":memory:", WithHTTPClient(nil)); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("WithHTTPClient(nil) err = %v, want ErrInvalidConfig", err)
		}
		if _, err := OpenRqlite(ctx, nil, WithArgon2Params(testArgon2Params())); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("OpenRqlite(nil) err = %v, want ErrInvalidConfig", err)
		}
		if _, err := OpenRqlite(ctx, []string{"http://127.0.0.1:4001"}, nil); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("OpenRqlite(nil opt) err = %v, want ErrInvalidConfig", err)
		}
	})

	t.Run("account validation, not found, and bot restrictions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		s, err := OpenSQLite(ctx, ":memory:", WithArgon2Params(testArgon2Params()))
		if err != nil {
			t.Fatalf("OpenSQLite: %v", err)
		}
		defer func() { _ = s.Close() }()

		if _, err := s.CreateAccount(ctx, "Alice", "short"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("weak password err = %v, want ErrInvalidPassword", err)
		}
		if _, err := s.CreateAccount(ctx, "bad name!", "StrongPass123"); !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("bad username err = %v, want ErrInvalidUsername", err)
		}
		if _, err := s.Authenticate(ctx, "bad name!", "StrongPass123", "node"); !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("Authenticate bad username err = %v, want ErrInvalidUsername", err)
		}
		if _, err := s.Authenticate(ctx, "GhostUser", "StrongPass123", "node"); !errors.Is(err, ErrAccountNotFound) {
			t.Fatalf("Authenticate nonexistent err = %v, want ErrAccountNotFound", err)
		}
		if err := s.ChangePassword(ctx, "bad name!", "old12345", "new12345"); !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("ChangePassword bad username err = %v, want ErrInvalidUsername", err)
		}
		if err := s.ChangePassword(ctx, "QKMJ0", "old12345", "new12345"); !errors.Is(err, ErrBotLoginForbidden) {
			t.Fatalf("ChangePassword bot err = %v, want ErrBotLoginForbidden", err)
		}
		if err := s.ChangePassword(ctx, "Alice", "old12345", "short"); !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("ChangePassword weak new err = %v, want ErrInvalidPassword", err)
		}
		if err := s.ChangePassword(ctx, "GhostUser", "old12345", "new12345"); !errors.Is(err, ErrAccountNotFound) {
			t.Fatalf("ChangePassword missing user err = %v, want ErrAccountNotFound", err)
		}
		if _, err := s.GetAccount(ctx, "bad name!"); !errors.Is(err, ErrInvalidUsername) {
			t.Fatalf("GetAccount invalid err = %v, want ErrInvalidUsername", err)
		}
		if _, err := s.GetAccount(ctx, "GhostUser"); !errors.Is(err, ErrAccountNotFound) {
			t.Fatalf("GetAccount missing err = %v, want ErrAccountNotFound", err)
		}
		if _, err := s.GetAccountRank(ctx, "GhostUser"); !errors.Is(err, ErrAccountNotFound) {
			t.Fatalf("GetAccountRank missing err = %v, want ErrAccountNotFound", err)
		}
	})

	t.Run("backend driver type conversions and timestamp parsing", func(t *testing.T) {
		t.Parallel()
		intCases := []struct {
			name string
			in   any
			want int64
		}{
			{name: "int64", in: int64(42), want: 42},
			{name: "int", in: int(7), want: 7},
			{name: "int32", in: int32(9), want: 9},
			{name: "uint64 ok", in: uint64(11), want: 11},
			{name: "uint64 overflow", in: uint64(1 << 63), want: 0},
			{name: "float64", in: float64(123), want: 123},
			{name: "json.Number valid", in: json.Number("99"), want: 99},
			{name: "json.Number invalid", in: json.Number("bad"), want: 0},
			{name: "string valid", in: "55", want: 55},
			{name: "string invalid", in: "abc", want: 0},
			{name: "bytes valid", in: []byte("88"), want: 88},
			{name: "bytes invalid", in: []byte("xyz"), want: 0},
			{name: "nil default", in: nil, want: 0},
		}
		for _, tc := range intCases {
			if got := toInt64(tc.in); got != tc.want {
				t.Errorf("toInt64(%s) = %d, want %d", tc.name, got, tc.want)
			}
		}

		if got := toString([]byte("hi")); got != "hi" {
			t.Errorf("toString([]byte) = %q, want hi", got)
		}
		if got := toString(123); got != "123" {
			t.Errorf("toString(123) = %q, want 123", got)
		}
		if _, _, err := parseOptionalTime("not-a-timestamp"); err == nil {
			t.Error("parseOptionalTime(invalid) expected error")
		}
		if _, err := toRequiredTime("not-a-timestamp"); err == nil {
			t.Error("toRequiredTime(invalid) expected error")
		}
		if isUniqueConstraintErr(nil) {
			t.Error("isUniqueConstraintErr(nil) must be false")
		}
		if _, err := decodeAccountRow([]any{1, 2}); !errors.Is(err, ErrBackendFailure) {
			t.Errorf("decodeAccountRow(short) err = %v, want ErrBackendFailure", err)
		}
	})
}

func TestStore_GrantBotRelief(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s, err := OpenSQLite(ctx, ":memory:", WithArgon2Params(testArgon2Params()))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = s.Close() }()

	if _, err := s.CreateAccount(ctx, "Alice99", "StrongPass123"); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	// Validation & role boundary checks.
	if _, err := s.GrantBotRelief(ctx, "bad name!"); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("GrantBotRelief(invalid) err = %v, want ErrInvalidUsername", err)
	}
	if _, err := s.GrantBotRelief(ctx, "GhostBot"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("GrantBotRelief(missing) err = %v, want ErrAccountNotFound", err)
	}
	if _, err := s.GrantBotRelief(ctx, "Alice99"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("GrantBotRelief(human) err = %v, want ErrInvalidRole", err)
	}

	// QKMJ1: at exact general threshold 15000 -> no relief.
	if _, err := s.exec.ExecBatch(ctx, []stmt{{
		query: "UPDATE accounts SET balance = 15000, games_played = 15 WHERE username_lower = ?",
		args:  []any{"qkmj1"},
	}}); err != nil {
		t.Fatalf("seed QKMJ1: %v", err)
	}
	res1, err := s.GrantBotRelief(ctx, "QKMJ1")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ1): %v", err)
	}
	if res1.ReliefGranted || res1.OldBalance != 15000 || res1.Account.Balance != 15000 {
		t.Fatalf("QKMJ1 relief = %+v, want ReliefGranted=false balance=15000", res1)
	}

	// QKMJ2: balance >= 20000 -> no relief.
	if _, err := s.exec.ExecBatch(ctx, []stmt{{
		query: "UPDATE accounts SET balance = 25000, games_played = 20 WHERE username_lower = ?",
		args:  []any{"qkmj2"},
	}}); err != nil {
		t.Fatalf("seed QKMJ2: %v", err)
	}
	res2, err := s.GrantBotRelief(ctx, "QKMJ2")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ2): %v", err)
	}
	if res2.ReliefGranted || res2.OldBalance != 25000 || res2.Account.Balance != 25000 {
		t.Fatalf("QKMJ2 relief = %+v, want ReliefGranted=false balance=25000", res2)
	}

	// QKMJ3: < 16 games but negative balance -> relief triggers under 0.95p4 (no 16-game gate).
	if _, err := s.exec.ExecBatch(ctx, []stmt{{
		query: "UPDATE accounts SET balance = -1000, exp = 500, games_played = 5 WHERE username_lower = ?",
		args:  []any{"qkmj3"},
	}}); err != nil {
		t.Fatalf("seed QKMJ3: %v", err)
	}
	res3, err := s.GrantBotRelief(ctx, "QKMJ3")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ3): %v", err)
	}
	if !res3.ReliefGranted || res3.Account.Balance != InitialBalance || res3.ExpPenalty != 2100 || res3.Account.Exp != 0 {
		t.Fatalf("QKMJ3 relief = %+v, want ReliefGranted=true balance=20000 penalty=2100 exp=0", res3)
	}

	// QKMJ0: negative balance -> atomic relief to 20000 with EXP deduction (case-insensitive lookup).
	if _, err := s.exec.ExecBatch(ctx, []stmt{{
		query: "UPDATE accounts SET balance = -4500, exp = 3000, games_played = 16 WHERE username_lower = ?",
		args:  []any{"qkmj0"},
	}}); err != nil {
		t.Fatalf("seed QKMJ0: %v", err)
	}
	res0, err := s.GrantBotRelief(ctx, "qkmj0")
	if err != nil {
		t.Fatalf("GrantBotRelief(qkmj0): %v", err)
	}
	if !res0.ReliefGranted || res0.OldBalance != -4500 || res0.Account.Balance != InitialBalance ||
		res0.ExpPenalty != 2450 || res0.Account.Exp != 550 || res0.Account.Username != "QKMJ0" {
		t.Fatalf("QKMJ0 relief = %+v, want ReliefGranted=true old=-4500 new=%d penalty=2450 exp=550", res0, InitialBalance)
	}

	// QKMJ4: Iron VIP (level 2, base 50000, threshold 45000) -> relief deducts EXP and demotes to Tin (level 1).
	if _, err := s.exec.ExecBatch(ctx, []stmt{{
		query: "UPDATE accounts SET balance = 40000, exp = 10200, vip_level = 2 WHERE username_lower = ?",
		args:  []any{"qkmj4"},
	}}); err != nil {
		t.Fatalf("seed QKMJ4: %v", err)
	}
	res4, err := s.GrantBotRelief(ctx, "QKMJ4")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ4): %v", err)
	}
	if !res4.ReliefGranted || res4.Account.Balance != 50000 || res4.ExpPenalty != 1000 ||
		res4.Account.Exp != 9200 || res4.OldVIPLevel != 2 || res4.NewVIPLevel != 1 || res4.Account.VIPLevel != 1 {
		t.Fatalf("QKMJ4 relief = %+v, want balance=50000 penalty=1000 exp=9200 level 2->1", res4)
	}

	// Second call immediately after relief -> idempotent no-op.
	res0Again, err := s.GrantBotRelief(ctx, "QKMJ0")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ0 again): %v", err)
	}
	if res0Again.ReliefGranted || res0Again.Account.Balance != InitialBalance {
		t.Fatalf("QKMJ0 second relief = %+v, want ReliefGranted=false balance=%d", res0Again, InitialBalance)
	}
}
