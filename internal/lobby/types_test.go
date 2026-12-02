package lobby

import (
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestEnums_ValidStringAndParse(t *testing.T) {
	t.Parallel()

	t.Run("Role valid string parse and permissions", func(t *testing.T) {
		t.Parallel()
		if RoleUnknown.Valid() || RoleUnknown.String() != "unknown" || Role(99).String() != "unknown" {
			t.Fatal("RoleUnknown / invalid role check failed")
		}
		for _, tc := range []struct {
			role Role
			str  string
		}{
			{RolePlayer, "player"},
			{RoleModerator, "moderator"},
			{RoleAdmin, "admin"},
			{RoleBot, "bot"},
		} {
			if !tc.role.Valid() || tc.role.String() != tc.str {
				t.Errorf("Role(%d) = (%v, %q), want (true, %q)", tc.role, tc.role.Valid(), tc.role.String(), tc.str)
			}
			parsed, err := ParseRole(tc.str)
			if err != nil || parsed != tc.role {
				t.Errorf("ParseRole(%q) = (%v, %v), want (%v, nil)", tc.str, parsed, err, tc.role)
			}
		}
		if _, err := ParseRole("superadmin"); !errors.Is(err, ErrInvalidRole) {
			t.Errorf("ParseRole(superadmin) err = %v, want ErrInvalidRole", err)
		}

		player := AccountInfo{Username: "Alice", Roles: []Role{RolePlayer}}
		if !player.HasRole(RolePlayer) || !player.HasPermission(PermTablePlay) || player.HasPermission(PermUserKick) || player.IsBot() {
			t.Fatalf("player RBAC mismatch: %+v", player)
		}
		mod := AccountInfo{Username: "Mod", Roles: []Role{RoleModerator}}
		if !mod.HasPermission(PermUserKick) || !mod.HasPermission(PermUserBan) || !mod.HasPermission(PermServerAnnounce) || mod.HasPermission(PermRoleAssign) {
			t.Fatalf("moderator RBAC mismatch: %+v", mod)
		}
		admin := AccountInfo{Username: "Admin", Roles: []Role{RoleAdmin}}
		if !admin.HasPermission(PermRoleAssign) || admin.HasPermission(PermUnknown) {
			t.Fatalf("admin RBAC mismatch: %+v", admin)
		}
		botAcc := AccountInfo{Username: "QKMJ0", Roles: []Role{RoleBot}}
		if !botAcc.IsBot() || !botAcc.HasPermission(PermTablePlay) || botAcc.HasPermission(PermUserBan) {
			t.Fatalf("bot RBAC mismatch: %+v", botAcc)
		}
		if (AccountInfo{Roles: []Role{RoleUnknown, Role(99)}}).HasPermission(PermTablePlay) {
			t.Fatal("invalid roles must not grant permissions")
		}
	})

	t.Run("Permission Position DisconnectReason ToggleMode enums", func(t *testing.T) {
		t.Parallel()
		if PermUnknown.Valid() || PermUnknown.String() != "unknown" || Permission(99).String() != "unknown" {
			t.Fatal("Permission zero/invalid check failed")
		}
		for _, p := range []Permission{PermTablePlay, PermUserKick, PermUserBan, PermServerAnnounce, PermRoleAssign} {
			if !p.Valid() || p.String() == "unknown" {
				t.Errorf("Permission(%d) invalid", p)
			}
		}

		if PositionUnknown.Valid() || PositionUnknown.String() != "unknown" || Position(99).String() != "unknown" {
			t.Fatal("Position zero/invalid check failed")
		}
		for _, pos := range []Position{PositionIdle, PositionHost, PositionMember} {
			if !pos.Valid() || pos.String() == "unknown" {
				t.Errorf("Position(%d) invalid", pos)
			}
		}

		if DisconnectUnknown.Valid() || DisconnectUnknown.String() != "unknown" || DisconnectReason(99).String() != "unknown" {
			t.Fatal("DisconnectReason zero/invalid check failed")
		}
		for _, r := range []DisconnectReason{
			DisconnectQuit,
			DisconnectClientClosed,
			DisconnectDuplicateLogin,
			DisconnectKicked,
			DisconnectBanned,
			DisconnectSlowConsumer,
			DisconnectServerShutdown,
		} {
			if !r.Valid() || r.String() == "unknown" {
				t.Errorf("DisconnectReason(%d) invalid", r)
			}
		}

		if ToggleUnknown.Valid() || ToggleUnknown.String() != "unknown" || ToggleMode(99).String() != "unknown" {
			t.Fatal("ToggleMode zero/invalid check failed")
		}
		for _, m := range []ToggleMode{ToggleStatus, ToggleOn, ToggleOff} {
			if !m.Valid() || m.String() == "unknown" {
				t.Errorf("ToggleMode(%d) invalid", m)
			}
		}
	})

	t.Run("AccountBannedError formatting and Unwrap", func(t *testing.T) {
		t.Parallel()
		until := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		timed := &AccountBannedError{Reason: "洗版", Until: &until}
		if !errors.Is(timed, ErrAccountBanned) || timed.Error() == "" {
			t.Fatalf("timed AccountBannedError = %v", timed)
		}
		perm := &AccountBannedError{Reason: "作弊"}
		if !errors.Is(perm, ErrAccountBanned) || perm.Error() == "" {
			t.Fatalf("permanent AccountBannedError = %v", perm)
		}
	})
}

func TestApplyOptions_Validation(t *testing.T) {
	t.Parallel()

	t.Run("valid options", func(t *testing.T) {
		t.Parallel()
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		cfg, err := applyOptions(
			WithNodeName("calm-otter"),
			WithMaxOnline(128),
			WithEventBuffer(32),
			WithStoreTimeout(2*time.Second),
			WithTableOpTimeout(2*time.Second),
			WithTableOptions(table.WithEventBuffer(16)),
			WithShutdownFunc(func() {}),
			WithClock(time.Now),
			WithRNGFactory(func() rand.Source { return rand.NewPCG(1, 2) }),
			WithLogger(logger),
		)
		if err != nil {
			t.Fatalf("applyOptions() err = %v", err)
		}
		if cfg.nodeName != "calm-otter" || cfg.maxOnline != 128 || cfg.eventBuffer != 32 || cfg.storeTimeout != 2*time.Second || cfg.tableOpTimeout != 2*time.Second {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	invalidCases := []struct {
		name string
		opt  Option
	}{
		{name: "nil option", opt: nil},
		{name: "empty node name", opt: WithNodeName("   ")},
		{name: "non-positive max online", opt: WithMaxOnline(0)},
		{name: "non-positive event buffer", opt: WithEventBuffer(0)},
		{name: "non-positive store timeout", opt: WithStoreTimeout(0)},
		{name: "non-positive table op timeout", opt: WithTableOpTimeout(-time.Second)},
		{name: "nil clock", opt: WithClock(nil)},
		{name: "nil rng factory", opt: WithRNGFactory(nil)},
		{name: "nil logger", opt: WithLogger(nil)},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := applyOptions(tc.opt); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("applyOptions(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}
}

func TestClientSession_And_SealedEvents(t *testing.T) {
	t.Parallel()

	ch := make(chan Event, 16)
	sess := newClientSession("sess-1", "Alice", ch)
	if sess.ID() != "sess-1" || sess.Username() != "Alice" {
		t.Fatalf("unexpected session metadata: id=%q user=%q", sess.ID(), sess.Username())
	}

	allEvents := []Event{
		NoticeEvent{Text: "hi"},
		HelpEvent{Entries: []HelpEntry{{Command: "/help", Aliases: "/h", Description: "說明"}}},
		PlayerListEvent{Title: "目前上線使用者", Usernames: []string{"Alice"}},
		TableListEvent{FreeOnly: true},
		FindEvent{Target: "Alice", Found: true, Online: true},
		StatEvent{Account: AccountInfo{Username: "Alice"}},
		WhoEvent{HostUsername: "Alice", Seats: []table.SeatSummary{{Seat: rules.Seat1, Username: "Alice"}}},
		BlockListEvent{Blocked: []string{"Bob"}},
		WhisperEvent{From: "Alice", To: "Bob", Message: "hi"},
		InviteEvent{From: "Alice", HostUsername: "Alice"},
		BroadcastEvent{From: "Admin", Message: "公告"},
		TableAttachedEvent{TableID: "tbl-1", HostUsername: "Alice", Seat: rules.Seat1},
		TableDetachedEvent{TableID: "tbl-1", HostUsername: "Alice", Reason: "離開牌桌"},
		PasswordPromptEvent{},
		DisconnectedEvent{Reason: DisconnectQuit, Message: "再見"},
	}
	for _, ev := range allEvents {
		ch <- ev
		got := <-sess.Events()
		if got == nil {
			t.Fatal("received nil event")
		}
	}
}
