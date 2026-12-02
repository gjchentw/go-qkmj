package lobby

import (
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestLobby_EdgeCasesAndErrorPaths(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	st.seedAccount("Carol", "password123", RolePlayer)
	st.seedAccount("Dave", "password123", RolePlayer)
	st.seedAccount("Eve", "password123", RolePlayer)

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("keen-lynx"),
		WithHandSettler(nil),
		WithBlockChecker(st),
		WithStoreTimeout(2*time.Second),
		WithTableOpTimeout(2*time.Second),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(7, 8) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	alice := mustLogin(t, lb, "Alice", "password123")
	bob := mustLogin(t, lb, "Bob", "password123")
	carol := mustLogin(t, lb, "Carol", "password123")
	dave := mustLogin(t, lb, "Dave", "password123")
	eve := mustLogin(t, lb, "Eve", "password123")

	// Empty, invalid control rune, deprecated/unknown commands.
	mustExec(t, lb, alice.ID(), "   ")
	mustExec(t, lb, alice.ID(), "bad\x00input")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
		t.Fatalf("expected error notice for control rune, got %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/exec whoami")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, "沒有這個指令") {
		t.Fatalf("expected unknown command notice, got %+v", n)
	}

	// Unknown session returns ErrSessionNotFound.
	if err := lb.ExecuteLine(ctx, "no-such-session", "/help"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("ExecuteLine(unknown session) = %v, want ErrSessionNotFound", err)
	}
	if err := lb.Disconnect(ctx, "no-such-session", DisconnectUnknown); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("Disconnect(unknown session) = %v, want ErrSessionNotFound", err)
	}
	if err := lb.ChangePassword(ctx, "no-such-session", "old", "newpassword123"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("ChangePassword(unknown session) = %v, want ErrSessionNotFound", err)
	}

	// Idle /leave is a clean no-op, /join missing host, /note empty, /block & /unblock error paths.
	mustExec(t, lb, alice.ID(), "/leave")
	mustExec(t, lb, alice.ID(), "/join")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
		t.Fatalf("expected error notice for empty /join, got %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/note")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError || !strings.Contains(n.Text, "清除") {
		t.Fatalf("expected clear-note notice for empty /note, got %+v", n)
	}

	for _, badCmd := range []string{
		"/msg",
		"/msg Ghost hello",
		"/invite",
		"/block",
		"/block Alice",
		"/block Ghost",
		"/unblock",
		"/unblock Bob",
		"/unblock Ghost",
		"/beep invalid",
		"/mute",
		"/kick",
		"/delbot 2",
	} {
		mustExec(t, lb, alice.ID(), badCmd)
		if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
			t.Fatalf("expected error notice for %q, got %+v", badCmd, n)
		}
	}

	// /beep on and status.
	mustExec(t, lb, alice.ID(), "/beep on")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("/beep on unexpected error: %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/beep")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError || !strings.Contains(n.Text, "開啟") {
		t.Fatalf("/beep status after on = %+v", n)
	}

	// Self whisper delivers single SelfCopy without panic.
	mustExec(t, lb, alice.ID(), "/msg Alice 提醒自己")
	if w := expectEvent[WhisperEvent](t, alice.Events()); !w.SelfCopy || w.Message != "提醒自己" {
		t.Fatalf("self whisper = %+v", w)
	}

	// Mutate Alice's balance in store after login to verify /serv hydrates fresh balance and sets IsHost=true.
	st.mu.Lock()
	st.accounts["alice"].info.Balance = 27500
	st.mu.Unlock()

	// Alice opens table, tests /table, /mute status/on/off/invalid, muted chat rejection, /kick errors, /delbot invalid.
	mustExec(t, lb, alice.ID(), "/serv")
	attached := expectEvent[TableAttachedEvent](t, alice.Events())
	if len(attached.Summary.Seats) != 1 || !attached.Summary.Seats[0].IsHost || attached.Summary.Seats[0].Balance != 27500 {
		t.Fatalf("expected fresh balance 27500 and IsHost=true, got %+v", attached.Summary.Seats)
	}
	_ = expectEvent[NoticeEvent](t, alice.Events())

	mustExec(t, lb, alice.ID(), "/table")
	if tl := expectEvent[TableListEvent](t, alice.Events()); tl.FreeOnly || len(tl.Tables) != 1 {
		t.Fatalf("/table = %+v", tl)
	}

	mustExec(t, lb, alice.ID(), "/invite Ghost")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
		t.Fatalf("expected offline invite error, got %+v", n)
	}

	// /mute query, invalid arg, on (blocks member chat), off.
	mustExec(t, lb, alice.ID(), "/mute")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("/mute status = %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/mute bogus")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
		t.Fatalf("/mute bogus = %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/mute on")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("/mute on = %+v", n)
	}

	// Bob joins, tries to chat while muted -> ErrTableMuted notice.
	mustExec(t, lb, bob.ID(), "/join Alice")
	_ = expectEvent[TableAttachedEvent](t, bob.Events())

	mustExec(t, lb, bob.ID(), "安靜的時候說話")
	if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError || !strings.Contains(n.Text, "靜音") {
		t.Fatalf("expected muted chat notice, got %+v", n)
	}

	// Bob cannot /join again while seated, nor /kick, nor /delbot.
	for _, memberDenied := range []string{"/join Alice", "/kick Alice", "/delbot 2"} {
		mustExec(t, lb, bob.ID(), memberDenied)
		if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError {
			t.Fatalf("expected error notice for member %q, got %+v", memberDenied, n)
		}
	}

	// Host unmutes, tries invalid /kick & /delbot.
	mustExec(t, lb, alice.ID(), "/mute off")
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("/mute off = %+v", n)
	}
	for _, hostErrCmd := range []string{"/kick", "/kick Alice", "/kick Ghost", "/delbot", "/delbot 9", "/delbot 2"} {
		mustExec(t, lb, alice.ID(), hostErrCmd)
		if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError {
			t.Fatalf("expected error notice for host %q, got %+v", hostErrCmd, n)
		}
	}

	// Fill table to 4 seats (Alice, Bob, Carol, Dave) -> Eve rejected with table full!
	mustExec(t, lb, carol.ID(), "/join Alice")
	_ = expectEvent[TableAttachedEvent](t, carol.Events())
	mustExec(t, lb, dave.ID(), "/join Alice")
	_ = expectEvent[TableAttachedEvent](t, dave.Events())
	mustExec(t, lb, eve.ID(), "/join Alice")
	if n := expectEvent[NoticeEvent](t, eve.Events()); !n.IsError || !strings.Contains(n.Text, "已滿") {
		t.Fatalf("expected full table notice for Eve, got %+v", n)
	}

	// Closed lobby rejects all public API calls cleanly.
	lb.Close()
	if _, err := lb.LookupAccount(ctx, "Alice"); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("LookupAccount after Close = %v, want ErrLobbyClosed", err)
	}
	if _, _, err := lb.Login(ctx, "Alice", "password123", false); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("Login after Close = %v, want ErrLobbyClosed", err)
	}
	if _, _, err := lb.Register(ctx, "NewGuy", "password123"); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("Register after Close = %v, want ErrLobbyClosed", err)
	}
	if err := lb.ChangePassword(ctx, alice.ID(), "password123", "newpass1234"); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("ChangePassword after Close = %v, want ErrLobbyClosed", err)
	}
	if err := lb.ExecuteLine(ctx, alice.ID(), "/help"); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("ExecuteLine after Close = %v, want ErrLobbyClosed", err)
	}
}

func TestLobby_HelperMappingsAndFallbacks(t *testing.T) {
	t.Parallel()

	// Exercise all join/kick/moderation error mappers and role delta helper.
	for _, err := range []error{
		table.ErrInvalidPassword,
		table.ErrTableFull,
		table.ErrNotOpen,
		table.ErrKickedFromTable,
		table.ErrBlockedByTableMember,
		table.ErrAlreadySeated,
		table.ErrTableClosed,
		errors.New("unexpected"),
	} {
		if msg := mapJoinErrorNotice(err); msg == "" {
			t.Fatalf("mapJoinErrorNotice(%v) returned empty", err)
		}
	}

	for _, err := range []error{
		table.ErrNotSeated,
		table.ErrCannotKickSelf,
		table.ErrNotHost,
		errors.New("unexpected"),
	} {
		if msg := mapKickErrorNotice(err); msg == "" {
			t.Fatalf("mapKickErrorNotice(%v) returned empty", err)
		}
	}

	for _, err := range []error{
		ErrAccountNotFound,
		ErrPermissionDenied,
		ErrInvalidRole,
		errors.New("unexpected"),
	} {
		if msg := moderationStoreErrorMessage(err, "Bob", "fallback"); msg == "" {
			t.Fatalf("moderationStoreErrorMessage(%v) returned empty", err)
		}
	}

	for _, reason := range []DisconnectReason{
		DisconnectUnknown,
		DisconnectQuit,
		DisconnectClientClosed,
		DisconnectDuplicateLogin,
		DisconnectKicked,
		DisconnectBanned,
		DisconnectSlowConsumer,
		DisconnectServerShutdown,
		DisconnectReason(99),
	} {
		if msg := disconnectMessageFor(reason); msg == "" {
			t.Fatalf("disconnectMessageFor(%v) returned empty", reason)
		}
	}

	acc := AccountInfo{Roles: []Role{RolePlayer}}
	applyRoleDelta(&acc, "add", RoleModerator)
	if !acc.HasRole(RoleModerator) {
		t.Fatalf("expected RoleModerator after add, got %v", acc.Roles)
	}
	applyRoleDelta(&acc, "add", RoleModerator) // idempotent
	if len(acc.Roles) != 2 {
		t.Fatalf("expected deduplicated roles, got %v", acc.Roles)
	}
	applyRoleDelta(&acc, "del", RoleModerator)
	if acc.HasRole(RoleModerator) {
		t.Fatalf("expected RoleModerator removed after del, got %v", acc.Roles)
	}
}
