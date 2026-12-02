package lobby

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLobby_Moderation_BroadcastAndShutdownPermissions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := newFakeAccountStore()
	store.seedAccount("Player1", "secret123", RolePlayer)
	store.seedAccount("Mod1", "secret123", RoleModerator)
	store.seedAccount("Admin1", "secret123", RoleAdmin)

	var shutdownCalls atomic.Int32
	l, err := NewLobby(ctx, store, WithShutdownFunc(func() {
		shutdownCalls.Add(1)
	}))
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer l.Close()

	player, _, err := l.Login(ctx, "Player1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Player1: %v", err)
	}
	mod, _, err := l.Login(ctx, "Mod1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Mod1: %v", err)
	}
	admin, _, err := l.Login(ctx, "Admin1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Admin1: %v", err)
	}

	// Player cannot /broadcast or /shutdown.
	if err := l.ExecuteLine(ctx, player.ID(), "/broadcast unauthorized"); err != nil {
		t.Fatalf("player /broadcast: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, player.Events()); !n.IsError {
		t.Fatalf("expected error notice for player /broadcast, got %+v", n)
	}

	if err := l.ExecuteLine(ctx, player.ID(), "/shutdown"); err != nil {
		t.Fatalf("player /shutdown: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, player.Events()); !n.IsError {
		t.Fatalf("expected error notice for player /shutdown, got %+v", n)
	}

	// Moderator can /broadcast (non-empty) but cannot /shutdown.
	if err := l.ExecuteLine(ctx, mod.ID(), "/broadcast"); err != nil {
		t.Fatalf("mod empty /broadcast: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
		t.Fatalf("expected error notice for empty /broadcast, got %+v", n)
	}

	if err := l.ExecuteLine(ctx, mod.ID(), "/broadcast 系統維護公告"); err != nil {
		t.Fatalf("mod /broadcast: %v", err)
	}
	for _, sess := range []*ClientSession{player, mod, admin} {
		ev := expectEvent[BroadcastEvent](t, sess.Events())
		if ev.From != "Mod1" || ev.Message != "系統維護公告" {
			t.Fatalf("unexpected broadcast for %s: %+v", sess.Username(), ev)
		}
	}

	if err := l.ExecuteLine(ctx, mod.ID(), "/shutdown"); err != nil {
		t.Fatalf("mod /shutdown: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
		t.Fatalf("expected error notice for mod /shutdown, got %+v", n)
	}
	if shutdownCalls.Load() != 0 {
		t.Fatalf("shutdown should not have been triggered by player/mod, got %d", shutdownCalls.Load())
	}

	// Admin can trigger /shutdown.
	if err := l.ExecuteLine(ctx, admin.ID(), "/shutdown"); err != nil {
		t.Fatalf("admin /shutdown: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, admin.Events()); n.IsError {
		t.Fatalf("expected success notice for admin /shutdown, got %+v", n)
	}
	if shutdownCalls.Load() != 1 {
		t.Fatalf("expected shutdown callback invoked once, got %d", shutdownCalls.Load())
	}
}

func TestLobby_Moderation_ShutdownWithoutCallback(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := newFakeAccountStore()
	store.seedAccount("Admin1", "secret123", RoleAdmin)

	l, err := NewLobby(ctx, store)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer l.Close()

	admin, _, err := l.Login(ctx, "Admin1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Admin1: %v", err)
	}

	if err := l.ExecuteLine(ctx, admin.ID(), "/shutdown"); err != nil {
		t.Fatalf("admin /shutdown: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, admin.Events()); !n.IsError || !strings.Contains(n.Text, "關機") {
		t.Fatalf("expected error notice about unconfigured shutdown callback, got %+v", n)
	}
}

func TestLobby_Moderation_KillOnlinePlayerAndCleanupTable(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := newFakeAccountStore()
	store.seedAccount("Player1", "secret123", RolePlayer)
	store.seedAccount("Mod1", "secret123", RoleModerator)
	store.seedAccount("Host1", "secret123", RolePlayer)
	store.seedAccount("BadUser", "secret123", RolePlayer)

	l, err := NewLobby(ctx, store)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer l.Close()

	player, _, err := l.Login(ctx, "Player1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Player1: %v", err)
	}
	mod, _, err := l.Login(ctx, "Mod1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Mod1: %v", err)
	}
	host, _, err := l.Login(ctx, "Host1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Host1: %v", err)
	}
	bad, _, err := l.Login(ctx, "BadUser", "secret123", false)
	if err != nil {
		t.Fatalf("Login BadUser: %v", err)
	}

	// Seat Host1 and BadUser at a table.
	if err := l.ExecuteLine(ctx, host.ID(), "/serv"); err != nil {
		t.Fatalf("Host1 /serv: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, host.Events())
	_ = expectEvent[NoticeEvent](t, host.Events())

	if err := l.ExecuteLine(ctx, bad.ID(), "/join Host1"); err != nil {
		t.Fatalf("BadUser /join: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, bad.Events())

	// Player1 cannot /kill.
	if err := l.ExecuteLine(ctx, player.ID(), "/kill BadUser"); err != nil {
		t.Fatalf("Player1 /kill: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, player.Events()); !n.IsError {
		t.Fatalf("expected error notice for player /kill, got %+v", n)
	}

	// Mod1 validation: missing target, offline target, self.
	if err := l.ExecuteLine(ctx, mod.ID(), "/kill"); err != nil {
		t.Fatalf("Mod1 empty /kill: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
		t.Fatalf("expected error notice for missing /kill target, got %+v", n)
	}

	if err := l.ExecuteLine(ctx, mod.ID(), "/kill Ghost"); err != nil {
		t.Fatalf("Mod1 /kill Ghost: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
		t.Fatalf("expected error notice for offline /kill target, got %+v", n)
	}

	if err := l.ExecuteLine(ctx, mod.ID(), "/kill Mod1"); err != nil {
		t.Fatalf("Mod1 /kill self: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
		t.Fatalf("expected error notice for self /kill, got %+v", n)
	}

	// Mod1 kills BadUser -> BadUser disconnected with DisconnectKicked and removed from table.
	if err := l.ExecuteLine(ctx, mod.ID(), "/kill baduser"); err != nil {
		t.Fatalf("Mod1 /kill baduser: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for /kill, got %+v", n)
	}

	disc := expectEvent[DisconnectedEvent](t, bad.Events())
	if disc.Reason != DisconnectKicked {
		t.Fatalf("expected DisconnectKicked, got %v", disc.Reason)
	}
	assertChannelClosed(t, bad.Events())

	// Verify table seat count dropped back to 1.
	if err := l.ExecuteLine(ctx, host.ID(), "/who"); err != nil {
		t.Fatalf("Host1 /who: %v", err)
	}
	who := expectEvent[WhoEvent](t, host.Events())
	if len(who.Seats) != 1 {
		t.Fatalf("expected 1 seat remaining after /kill cleanup, got %+v", who.Seats)
	}
}

func TestLobby_Moderation_BanAndUnban(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	store := newFakeAccountStore()
	store.nowFn = func() time.Time { return now }
	store.seedAccount("Player1", "secret123", RolePlayer)
	store.seedAccount("Mod1", "secret123", RoleModerator)
	store.seedAccount("BadUser", "secret123", RolePlayer)
	store.seedAccount("OfflineBad", "secret123", RolePlayer)
	store.seedAccount("QKMJ0", "botpass123", RoleBot)

	l, err := NewLobby(ctx, store, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer l.Close()

	player, _, err := l.Login(ctx, "Player1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Player1: %v", err)
	}
	mod, _, err := l.Login(ctx, "Mod1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Mod1: %v", err)
	}
	bad, _, err := l.Login(ctx, "BadUser", "secret123", false)
	if err != nil {
		t.Fatalf("Login BadUser: %v", err)
	}

	// Player1 cannot /ban or /unban.
	if err := l.ExecuteLine(ctx, player.ID(), "/ban BadUser 2h spam"); err != nil {
		t.Fatalf("Player1 /ban: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, player.Events()); !n.IsError {
		t.Fatalf("expected error notice for player /ban, got %+v", n)
	}
	if err := l.ExecuteLine(ctx, player.ID(), "/unban BadUser"); err != nil {
		t.Fatalf("Player1 /unban: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, player.Events()); !n.IsError {
		t.Fatalf("expected error notice for player /unban, got %+v", n)
	}

	// Mod1 validation errors.
	for _, cmd := range []string{"/ban", "/ban BadUser 99x bad", "/ban QKMJ0 1h bot", "/ban Ghost 1h", "/unban", "/unban Ghost"} {
		if err := l.ExecuteLine(ctx, mod.ID(), cmd); err != nil {
			t.Fatalf("Mod1 %q: %v", cmd, err)
		}
		if n := expectEvent[NoticeEvent](t, mod.Events()); !n.IsError {
			t.Fatalf("expected error notice for %q, got %+v", cmd, n)
		}
	}

	// Mod1 bans online BadUser for 2h -> persisted + immediately kicked with DisconnectBanned.
	if err := l.ExecuteLine(ctx, mod.ID(), "/ban BadUser 2h 惡意洗版"); err != nil {
		t.Fatalf("Mod1 /ban BadUser: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for /ban BadUser, got %+v", n)
	}
	disc := expectEvent[DisconnectedEvent](t, bad.Events())
	if disc.Reason != DisconnectBanned {
		t.Fatalf("expected DisconnectBanned, got %v", disc.Reason)
	}
	assertChannelClosed(t, bad.Events())

	// Re-login by BadUser MUST fail with *AccountBannedError.
	_, _, err = l.Login(ctx, "BadUser", "secret123", false)
	var bannedErr *AccountBannedError
	if !errors.As(err, &bannedErr) {
		t.Fatalf("expected *AccountBannedError, got %v", err)
	}
	if bannedErr.Reason != "惡意洗版" || bannedErr.Until == nil {
		t.Fatalf("unexpected bannedErr: %+v", bannedErr)
	}

	// Mod1 permanently bans offline user.
	if err := l.ExecuteLine(ctx, mod.ID(), "/ban OfflineBad perm 嚴重違規"); err != nil {
		t.Fatalf("Mod1 /ban OfflineBad: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for perm ban, got %+v", n)
	}
	_, _, err = l.Login(ctx, "OfflineBad", "secret123", false)
	bannedErr = nil
	if !errors.As(err, &bannedErr) || bannedErr.Until != nil {
		t.Fatalf("expected permanent *AccountBannedError (Until==nil), got err=%v bannedErr=%+v", err, bannedErr)
	}

	// Mod1 unbans BadUser -> BadUser can log in again.
	if err := l.ExecuteLine(ctx, mod.ID(), "/unban BadUser 申訴通過"); err != nil {
		t.Fatalf("Mod1 /unban BadUser: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, mod.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for /unban, got %+v", n)
	}
	relogged, _, err := l.Login(ctx, "BadUser", "secret123", false)
	if err != nil {
		t.Fatalf("expected BadUser to log in after /unban, got %v", err)
	}
	if relogged.Username() != "BadUser" {
		t.Fatalf("unexpected relogged username: %q", relogged.Username())
	}
}

func TestLobby_Moderation_RoleAssignAndRevokeSyncsOnlineSession(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store := newFakeAccountStore()
	store.seedAccount("Player1", "secret123", RolePlayer)
	store.seedAccount("Mod1", "secret123", RoleModerator)
	store.seedAccount("Admin1", "secret123", RoleAdmin)
	store.seedAccount("Bob", "secret123", RolePlayer)
	store.seedAccount("OfflineUser", "secret123", RolePlayer)

	l, err := NewLobby(ctx, store)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer l.Close()

	player, _, err := l.Login(ctx, "Player1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Player1: %v", err)
	}
	mod, _, err := l.Login(ctx, "Mod1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Mod1: %v", err)
	}
	admin, _, err := l.Login(ctx, "Admin1", "secret123", false)
	if err != nil {
		t.Fatalf("Login Admin1: %v", err)
	}
	bob, _, err := l.Login(ctx, "Bob", "secret123", false)
	if err != nil {
		t.Fatalf("Login Bob: %v", err)
	}

	// Player and Moderator cannot run /role.
	for _, s := range []*ClientSession{player, mod} {
		if err := l.ExecuteLine(ctx, s.ID(), "/role add Bob moderator"); err != nil {
			t.Fatalf("%s /role: %v", s.Username(), err)
		}
		if n := expectEvent[NoticeEvent](t, s.Events()); !n.IsError {
			t.Fatalf("expected permission denied notice for %s /role, got %+v", s.Username(), n)
		}
	}

	// Admin syntax / validation errors.
	for _, badCmd := range []string{"/role", "/role set Bob moderator", "/role add Bob superuser", "/role add Ghost moderator"} {
		if err := l.ExecuteLine(ctx, admin.ID(), badCmd); err != nil {
			t.Fatalf("Admin %q: %v", badCmd, err)
		}
		if n := expectEvent[NoticeEvent](t, admin.Events()); !n.IsError {
			t.Fatalf("expected error notice for %q, got %+v", badCmd, n)
		}
	}

	// Initially Bob cannot /broadcast.
	if err := l.ExecuteLine(ctx, bob.ID(), "/broadcast before"); err != nil {
		t.Fatalf("Bob /broadcast before: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError {
		t.Fatalf("expected error notice before role promotion, got %+v", n)
	}

	// Admin grants moderator to online Bob -> cached roles refresh immediately.
	if err := l.ExecuteLine(ctx, admin.ID(), "/role add Bob moderator"); err != nil {
		t.Fatalf("Admin /role add Bob moderator: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, admin.Events()); n.IsError || !strings.Contains(n.Text, "moderator") {
		t.Fatalf("expected confirmation notice for /role add, got %+v", n)
	}

	// Bob can now /broadcast immediately without re-logging in!
	if err := l.ExecuteLine(ctx, bob.ID(), "/broadcast 大家好"); err != nil {
		t.Fatalf("Bob /broadcast after add: %v", err)
	}
	ev := expectEvent[BroadcastEvent](t, admin.Events())
	if ev.From != "Bob" || ev.Message != "大家好" {
		t.Fatalf("unexpected broadcast from newly promoted Bob: %+v", ev)
	}
	_ = expectEvent[BroadcastEvent](t, bob.Events())

	// Admin revokes moderator from online Bob -> cached roles update immediately.
	if err := l.ExecuteLine(ctx, admin.ID(), "/role del Bob moderator"); err != nil {
		t.Fatalf("Admin /role del Bob moderator: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, admin.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for /role del, got %+v", n)
	}

	// Bob can no longer /broadcast.
	if err := l.ExecuteLine(ctx, bob.ID(), "/broadcast after revoke"); err != nil {
		t.Fatalf("Bob /broadcast after revoke: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError {
		t.Fatalf("expected error notice after role revocation, got %+v", n)
	}

	// Admin can also assign roles to an offline user cleanly.
	if err := l.ExecuteLine(ctx, admin.ID(), "/role add OfflineUser moderator"); err != nil {
		t.Fatalf("Admin /role add OfflineUser: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, admin.Events()); n.IsError {
		t.Fatalf("expected confirmation notice for offline /role add, got %+v", n)
	}
}
