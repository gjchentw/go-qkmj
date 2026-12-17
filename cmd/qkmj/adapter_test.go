package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/bot"
	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/store"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func expectLobbyEvent[T lobby.Event](t *testing.T, ch <-chan lobby.Event) T {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("lobby event channel closed before receiving %T", *new(T))
			}
			if typed, ok := ev.(T); ok {
				return typed
			}
		case <-deadline:
			t.Fatalf("timed out waiting for lobby event %T", *new(T))
		}
	}
}

func expectTableEvent[T table.Event](t *testing.T, ch <-chan table.Event) T {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("table event channel closed before receiving %T", *new(T))
			}
			if typed, ok := ev.(T); ok {
				return typed
			}
		case <-deadline:
			t.Fatalf("timed out waiting for table event %T", *new(T))
		}
	}
}

func TestStoreAdapter_ErrorMappingAndPorts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	adapter := newStoreAdapter(st)

	// Registration validation & error mapping.
	if _, err := adapter.CreateAccount(ctx, "bad name", "StrongPass123!"); !errors.Is(err, lobby.ErrInvalidUsername) {
		t.Fatalf("invalid username err = %v, want lobby.ErrInvalidUsername", err)
	}
	if _, err := adapter.CreateAccount(ctx, "QKMJ99", "StrongPass123!"); !errors.Is(err, lobby.ErrReservedUsername) {
		t.Fatalf("reserved username err = %v, want lobby.ErrReservedUsername", err)
	}
	if _, err := adapter.CreateAccount(ctx, "Alice", "short"); !errors.Is(err, lobby.ErrInvalidPassword) {
		t.Fatalf("short password err = %v, want lobby.ErrInvalidPassword", err)
	}

	alice, err := adapter.CreateAccount(ctx, "Alice", "StrongPass123!")
	if err != nil {
		t.Fatalf("CreateAccount Alice: %v", err)
	}
	if alice.Username != "Alice" || alice.Balance != store.InitialBalance || !alice.HasRole(lobby.RolePlayer) {
		t.Fatalf("unexpected Alice account: %+v", alice)
	}
	if _, err := adapter.CreateAccount(ctx, "alice", "StrongPass123!"); !errors.Is(err, lobby.ErrUsernameTaken) {
		t.Fatalf("duplicate username err = %v, want lobby.ErrUsernameTaken", err)
	}

	if _, err := adapter.CreateAccount(ctx, "Bob", "StrongPass123!"); err != nil {
		t.Fatalf("CreateAccount Bob: %v", err)
	}
	if _, err := adapter.CreateAccount(ctx, "Admin", "StrongPass123!"); err != nil {
		t.Fatalf("CreateAccount Admin: %v", err)
	}
	if err := st.BootstrapAdmin(ctx, "Admin"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}

	// Lookup & authentication errors.
	if _, err := adapter.GetAccount(ctx, "Nobody"); !errors.Is(err, lobby.ErrAccountNotFound) {
		t.Fatalf("GetAccount Nobody err = %v, want lobby.ErrAccountNotFound", err)
	}
	if _, err := adapter.Authenticate(ctx, "Alice", "wrongpass", "node-1"); !errors.Is(err, lobby.ErrInvalidCredentials) {
		t.Fatalf("Authenticate wrong pass err = %v, want lobby.ErrInvalidCredentials", err)
	}
	if _, err := adapter.Authenticate(ctx, "QKMJ0", "anypassword123", "node-1"); !errors.Is(err, lobby.ErrBotLoginForbidden) {
		t.Fatalf("Authenticate bot err = %v, want lobby.ErrBotLoginForbidden", err)
	}

	outcome, err := adapter.Authenticate(ctx, "Alice", "StrongPass123!", "node-1")
	if err != nil {
		t.Fatalf("Authenticate Alice: %v", err)
	}
	if outcome.Account.Username != "Alice" || outcome.Account.LoginCount != 1 {
		t.Fatalf("unexpected auth outcome: %+v", outcome)
	}

	// Password change.
	if err := adapter.ChangePassword(ctx, "Alice", "StrongPass123!", "NewPass456!"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, err := adapter.Authenticate(ctx, "Alice", "NewPass456!", "node-1"); err != nil {
		t.Fatalf("Authenticate after ChangePassword: %v", err)
	}

	// Preferences round-trip.
	prefs, err := adapter.GetPreferences(ctx, "Alice")
	if err != nil {
		t.Fatalf("GetPreferences: %v", err)
	}
	prefs.DefaultNote = "歡迎加入"
	prefs.Beep.Chat = false
	if err := adapter.SavePreferences(ctx, "Alice", prefs); err != nil {
		t.Fatalf("SavePreferences: %v", err)
	}
	reloaded, err := adapter.GetPreferences(ctx, "Alice")
	if err != nil || reloaded.DefaultNote != "歡迎加入" || reloaded.Beep.Chat {
		t.Fatalf("reloaded prefs = %+v, err = %v", reloaded, err)
	}

	// Personal blocklist & table.BlockChecker.
	if err := adapter.BlockUser(ctx, "Alice", "Alice"); !errors.Is(err, lobby.ErrSelfBlock) {
		t.Fatalf("self block err = %v, want lobby.ErrSelfBlock", err)
	}
	if err := adapter.BlockUser(ctx, "Alice", "Bob"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
	blocked, err := adapter.IsBlocked(ctx, "Alice", "Bob")
	if err != nil || !blocked {
		t.Fatalf("IsBlocked = %v, err = %v", blocked, err)
	}
	list, err := adapter.ListBlockedUsers(ctx, "Alice")
	if err != nil || len(list) != 1 || list[0] != "Bob" {
		t.Fatalf("ListBlockedUsers = %v, err = %v", list, err)
	}
	if err := adapter.UnblockUser(ctx, "Alice", "Bob"); err != nil {
		t.Fatalf("UnblockUser: %v", err)
	}
	if err := adapter.UnblockUser(ctx, "Alice", "Bob"); !errors.Is(err, lobby.ErrNotBlocked) {
		t.Fatalf("second UnblockUser err = %v, want lobby.ErrNotBlocked", err)
	}

	// Roles & Bans error mapping.
	if err := adapter.AssignRole(ctx, "Alice", "Bob", lobby.RoleModerator, "no perm"); !errors.Is(err, lobby.ErrPermissionDenied) {
		t.Fatalf("unauthorized AssignRole err = %v, want lobby.ErrPermissionDenied", err)
	}
	if err := adapter.AssignRole(ctx, "Admin", "Bob", lobby.RoleUnknown, "bad"); !errors.Is(err, lobby.ErrInvalidRole) {
		t.Fatalf("invalid role err = %v, want lobby.ErrInvalidRole", err)
	}
	if err := adapter.AssignRole(ctx, "Admin", "Bob", lobby.RoleModerator, "promote"); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	if err := adapter.RevokeRole(ctx, "Admin", "Bob", lobby.RoleModerator, "demote"); err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}

	exp := time.Now().UTC().Add(time.Hour)
	if err := adapter.BanAccount(ctx, "Admin", "Bob", "洗版", &exp); err != nil {
		t.Fatalf("BanAccount: %v", err)
	}
	_, err = adapter.Authenticate(ctx, "Bob", "StrongPass123!", "node-1")
	var bannedErr *lobby.AccountBannedError
	if !errors.As(err, &bannedErr) || !errors.Is(err, lobby.ErrAccountBanned) || bannedErr.Reason != "洗版" {
		t.Fatalf("expected *lobby.AccountBannedError, got %v", err)
	}
	if err := adapter.UnbanAccount(ctx, "Admin", "Bob", "unbanned"); err != nil {
		t.Fatalf("UnbanAccount: %v", err)
	}

	// table.HandSettler port: SettleHand + RecordAbandonedHand + GetAccountRank.
	settleRes, err := adapter.SettleHand(ctx, table.SettlementRequest{
		HandID:    "hand-1",
		NodeName:  "node-1",
		EndReason: "discard_win",
		Entries: []table.SettlementEntry{
			{Username: "Alice", Delta: 1500, ExpDelta: 15, IncrementGames: true, DiscardWin: true},
			{Username: "Bob", Delta: -1500, ExpDelta: 5, IncrementGames: true, DealIn: true},
			{Username: "QKMJ0", Delta: 0, ExpDelta: 10, IncrementGames: true},
			{Username: "QKMJ1", Delta: 0, ExpDelta: 10, IncrementGames: true},
		},
	})
	if err != nil {
		t.Fatalf("SettleHand: %v", err)
	}
	if len(settleRes.Seats) != 4 || settleRes.Seats[0].OldExp != 0 || settleRes.Seats[0].NewExp != 15 {
		t.Fatalf("SettleHand result = %+v", settleRes)
	}
	if err := adapter.RecordAbandonedHand(ctx, "Bob"); err != nil {
		t.Fatalf("RecordAbandonedHand: %v", err)
	}
	updatedAlice, err := adapter.GetAccount(ctx, "Alice")
	if err != nil || updatedAlice.Balance != store.InitialBalance+1500 || updatedAlice.GamesPlayed != 1 {
		t.Fatalf("updated Alice = %+v, err = %v", updatedAlice, err)
	}
	rank, err := adapter.GetAccountRank(ctx, "Alice")
	if err != nil || rank.Qualified {
		t.Fatalf("rank = %+v, err = %v (expected unqualified with 1 game)", rank, err)
	}
}

func TestIntegration_SQLiteLobbyTableAndBotEndToEnd(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	identities, err := loadBotIdentities(ctx, st)
	if err != nil {
		t.Fatalf("loadBotIdentities: %v", err)
	}
	botPool, err := bot.NewPool(identities, bot.NewHeuristicPolicy())
	if err != nil {
		t.Fatalf("bot.NewPool: %v", err)
	}

	adapter := newStoreAdapter(st)
	if _, err := adapter.CreateAccount(ctx, "Admin", "StrongPass123!"); err != nil {
		t.Fatalf("create Admin: %v", err)
	}
	if err := st.BootstrapAdmin(ctx, "Admin"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}

	lb, err := lobby.NewLobby(ctx, adapter,
		lobby.WithNodeName("e2e-node"),
		lobby.WithHandSettler(adapter),
		lobby.WithBlockChecker(adapter),
		lobby.WithBotFactory(botPool),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	admin, _, err := lb.Login(ctx, "Admin", "StrongPass123!", false)
	if err != nil {
		t.Fatalf("Login Admin: %v", err)
	}
	alice, _, err := lb.Register(ctx, "Alice", "StrongPass123!")
	if err != nil {
		t.Fatalf("Register Alice: %v", err)
	}
	bob, _, err := lb.Register(ctx, "Bob", "StrongPass123!")
	if err != nil {
		t.Fatalf("Register Bob: %v", err)
	}

	// Alice opens table, adds an AI bot from the real bot.Pool, Bob joins.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/note 實戰整合桌"); err != nil {
		t.Fatalf("Alice /note: %v", err)
	}
	_ = expectLobbyEvent[lobby.NoticeEvent](t, alice.Events())

	if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
		t.Fatalf("Alice /serv: %v", err)
	}
	aliceAttached := expectLobbyEvent[lobby.TableAttachedEvent](t, alice.Events())
	_ = expectLobbyEvent[lobby.NoticeEvent](t, alice.Events())

	if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
		t.Fatalf("Alice /ai: %v", err)
	}
	if n := expectLobbyEvent[lobby.NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("expected AI bot join notice, got error %+v", n)
	}

	if err := lb.ExecuteLine(ctx, bob.ID(), "/join Alice"); err != nil {
		t.Fatalf("Bob /join Alice: %v", err)
	}
	bobAttached := expectLobbyEvent[lobby.TableAttachedEvent](t, bob.Events())

	// /who shows 3 seats (Alice, QKMJ*, Bob).
	if err := lb.ExecuteLine(ctx, alice.ID(), "/who"); err != nil {
		t.Fatalf("Alice /who: %v", err)
	}
	who := expectLobbyEvent[lobby.WhoEvent](t, alice.Events())
	if len(who.Seats) != 3 {
		t.Fatalf("expected 3 seats (Alice + AI + Bob), got %+v", who.Seats)
	}

	// /stat QKMJ0 queries built-in bot account from real SQLite store.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/stat QKMJ0"); err != nil {
		t.Fatalf("Alice /stat QKMJ0: %v", err)
	}
	stat := expectLobbyEvent[lobby.StatEvent](t, alice.Events())
	if stat.Account.Username != "QKMJ0" || !stat.Account.IsBot() {
		t.Fatalf("unexpected bot stat: %+v", stat)
	}

	// Anti-collusion: same-table /msg redirects to public table chat.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/msg Bob 我聽五萬"); err != nil {
		t.Fatalf("Alice same-table /msg: %v", err)
	}
	chatA := expectTableEvent[table.ChatEvent](t, aliceAttached.PlayerSession.Events())
	chatB := expectTableEvent[table.ChatEvent](t, bobAttached.PlayerSession.Events())
	if chatA.Username != "Alice" || chatA.Message != "我聽五萬" || chatB.Message != "我聽五萬" {
		t.Fatalf("expected public chat redirect, got A=%+v B=%+v", chatA, chatB)
	}

	// Admin bans Bob -> immediately kicked & persisted in SQLite moderation_logs.
	if err := lb.ExecuteLine(ctx, admin.ID(), "/ban Bob 1h 測試封鎖"); err != nil {
		t.Fatalf("Admin /ban Bob: %v", err)
	}
	if n := expectLobbyEvent[lobby.NoticeEvent](t, admin.Events()); n.IsError {
		t.Fatalf("expected ban confirmation, got %+v", n)
	}
	disc := expectLobbyEvent[lobby.DisconnectedEvent](t, bob.Events())
	if disc.Reason != lobby.DisconnectBanned {
		t.Fatalf("expected DisconnectBanned, got %v", disc.Reason)
	}
	logs, err := st.ListModerationLogs(ctx, "Bob", 10)
	if err != nil || len(logs) != 1 || logs[0].Action != store.ModActionBan {
		t.Fatalf("expected ban audit log in SQLite, got logs=%+v err=%v", logs, err)
	}
}

func TestRun_AdminShutdownCommandGracefulShutdown(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "shutdown.db")
	seedStore, err := store.OpenSQLite(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite seed: %v", err)
	}
	if _, err := seedStore.CreateAccount(t.Context(), "Admin", "StrongPass123!"); err != nil {
		t.Fatalf("CreateAccount Admin: %v", err)
	}
	if err := seedStore.Close(); err != nil {
		t.Fatalf("Close seed: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	addrCh := make(chan string, 1)
	lobbyCh := make(chan *lobby.Lobby, 1)
	errCh := make(chan error, 1)

	go func() {
		errCh <- runWithHooks(ctx, []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--node-name=shutdown-node",
			"--bootstrap-admin=Admin",
			"--health-addr=127.0.0.1:0",
		}, emptyLookupEnv, io.Discard, logger, currentBuildInfo(), startupHooks{
			readyAddr:  addrCh,
			readyLobby: lobbyCh,
		})
	}()

	var (
		boundAddr string
		lb        *lobby.Lobby
	)
	select {
	case lb = <-lobbyCh:
	case err := <-errCh:
		t.Fatalf("runWithHooks exited early before lobby ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for lobby")
	}
	select {
	case boundAddr = <-addrCh:
	case err := <-errCh:
		t.Fatalf("runWithHooks exited early before health ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for health server")
	}

	// Health endpoint is live before /shutdown.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+boundAddr+"/healthz", http.NoBody)
	if err != nil {
		t.Fatalf("build /healthz req: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", resp.StatusCode)
	}

	// Admin logs in and issues /shutdown -> triggers full graceful shutdown (HTTP -> Lobby -> Store).
	admin, _, err := lb.Login(t.Context(), "Admin", "StrongPass123!", false)
	if err != nil {
		t.Fatalf("Login Admin: %v", err)
	}
	if err := lb.ExecuteLine(t.Context(), admin.ID(), "/shutdown"); err != nil {
		t.Fatalf("Admin /shutdown: %v", err)
	}
	if n := expectLobbyEvent[lobby.NoticeEvent](t, admin.Events()); n.IsError || !strings.Contains(n.Text, "關機") {
		t.Fatalf("unexpected /shutdown notice: %+v", n)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runWithHooks returned error after /shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runWithHooks did not exit after admin /shutdown")
	}

	// Lobby Actor must be fully stopped.
	select {
	case <-lb.Done():
	default:
		t.Fatal("expected Lobby.Done() to be closed after graceful shutdown")
	}
}

func TestStoreAdapter_GrantBotRelief(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := store.OpenSQLite(ctx, ":memory:", store.WithArgon2Params(store.Argon2Params{
		MemoryKiB:   8 * 1024,
		Iterations:  1,
		Parallelism: 1,
		SaltLen:     16,
		KeyLen:      32,
	}))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	for _, name := range []string{"Human1", "Human2", "Human3"} {
		if _, err := st.CreateAccount(ctx, name, "StrongPass123!"); err != nil {
			t.Fatalf("CreateAccount(%s): %v", name, err)
		}
	}
	// Settle 16 hands where QKMJ0 loses -2000 per hand -> balance = -12000, games_played = 16.
	for i := range 16 {
		if _, err := st.SettleHand(ctx, store.HandSettlement{
			HandID:    fmt.Sprintf("relief-seed-%d", i),
			NodeName:  "test-node",
			EndReason: "win",
			Entries: []store.SettlementEntry{
				{Username: "Human1", Delta: 2000, ExpDelta: 15, IncrementGames: true, DiscardWin: true},
				{Username: "Human2", Delta: 0, ExpDelta: 10, IncrementGames: true},
				{Username: "Human3", Delta: 0, ExpDelta: 10, IncrementGames: true},
				{Username: "QKMJ0", Delta: -2000, ExpDelta: 5, IncrementGames: true, DealIn: true},
			},
		}); err != nil {
			t.Fatalf("SettleHand(%d): %v", i, err)
		}
	}

	adapter := newStoreAdapter(st)
	var granter table.BotReliefGranter = adapter
	out, err := granter.GrantBotRelief(ctx, "QKMJ0")
	if err != nil {
		t.Fatalf("GrantBotRelief(QKMJ0): %v", err)
	}
	if !out.ReliefGranted || out.Username != "QKMJ0" || out.OldBalance != -12000 || out.NewBalance != int(store.InitialBalance) {
		t.Fatalf("GrantBotRelief outcome = %+v, want granted -12000->%d", out, store.InitialBalance)
	}

	if _, err := granter.GrantBotRelief(ctx, "Human1"); !errors.Is(err, lobby.ErrInvalidRole) {
		t.Fatalf("GrantBotRelief(Human1) err = %v, want lobby.ErrInvalidRole", err)
	}
}

func TestVIPParity_StoreMatchesRulesAllSixTiers(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()
	adapter := newStoreAdapter(st)

	for lv := rules.VIPLevelGeneral; lv <= rules.VIPLevelGold; lv++ {
		tier := lv.Tier()
		user := fmt.Sprintf("TierUser%d", lv)
		if _, err := st.CreateAccount(ctx, user, "StrongPass123!"); err != nil {
			t.Fatalf("CreateAccount(%s): %v", user, err)
		}

		// 1. Verify dual-condition promotion parity: exp met + balance = BaseBalance-1 stays below lv (for lv > 0).
		if lv > rules.VIPLevelGeneral {
			if err := st.AdminSetBalance(ctx, user, tier.BaseBalance-1, "near"); err != nil {
				t.Fatalf("AdminSetBalance(near %s): %v", user, err)
			}
			if err := st.AdminSetExp(ctx, user, tier.MinExp, "exp"); err != nil {
				t.Fatalf("AdminSetExp(%s): %v", user, err)
			}
			nearAcc, err := adapter.GetAccount(ctx, user)
			if err != nil {
				t.Fatalf("GetAccount(near %s): %v", user, err)
			}
			wantNear := rules.EvaluateVIPLevel(rules.VIPLevelGeneral, tier.MinExp, tier.BaseBalance-1)
			if nearAcc.VIPLevel != wantNear {
				t.Fatalf("tier %s near balance: store VIPLevel=%v, rules=%v", tier.Name, nearAcc.VIPLevel, wantNear)
			}
		}

		// Promote to exact tier lv.
		if err := st.AdminSetBalance(ctx, user, tier.BaseBalance, "base"); err != nil {
			t.Fatalf("AdminSetBalance(%s): %v", user, err)
		}
		if err := st.AdminSetExp(ctx, user, tier.MinExp+100, "promote"); err != nil {
			t.Fatalf("AdminSetExp(%s): %v", user, err)
		}
		promoted, err := adapter.GetAccount(ctx, user)
		if err != nil || promoted.VIPLevel != lv {
			t.Fatalf("tier %s promoted = %+v, err=%v; want VIPLevel=%v", tier.Name, promoted, err, lv)
		}

		// 2. Verify exact threshold does NOT trigger relief.
		if err := st.AdminSetBalance(ctx, user, lv.ReliefThreshold(), "at-threshold"); err != nil {
			t.Fatalf("AdminSetBalance(threshold %s): %v", user, err)
		}
		authNo, err := adapter.Authenticate(ctx, user, "StrongPass123!", "parity-node")
		if err != nil || authNo.ReliefGranted || authNo.Account.VIPLevel != lv {
			t.Fatalf("tier %s at threshold: auth=%+v err=%v", tier.Name, authNo, err)
		}

		// 3. Verify below threshold triggers relief matching rules.ComputeRelief exactly.
		belowBal := lv.ReliefThreshold() - 1000
		if err := st.AdminSetBalance(ctx, user, belowBal, "below-threshold"); err != nil {
			t.Fatalf("AdminSetBalance(below %s): %v", user, err)
		}
		wantCalc := rules.ComputeRelief(lv, belowBal, tier.MinExp+100)
		authYes, err := adapter.Authenticate(ctx, user, "StrongPass123!", "parity-node")
		if err != nil {
			t.Fatalf("Authenticate(below %s): %v", user, err)
		}
		if authYes.ReliefGranted != wantCalc.Granted ||
			authYes.Account.Balance != wantCalc.NewBalance ||
			authYes.ExpPenalty != wantCalc.ExpPenalty ||
			authYes.Account.Exp != wantCalc.NewExp ||
			authYes.OldVIPLevel != wantCalc.OldLevel ||
			authYes.NewVIPLevel != wantCalc.NewLevel ||
			authYes.Account.VIPLevel != wantCalc.NewLevel {
			t.Fatalf("tier %s relief parity mismatch:\n  store: %+v\n  rules: %+v", tier.Name, authYes, wantCalc)
		}
	}
}
