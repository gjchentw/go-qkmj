package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestModerationAction_AdminActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action ModerationAction
		want   string
	}{
		{ModActionResetPassword, "reset_password"},
		{ModActionSetBalance, "set_balance"},
		{ModActionSetExp, "set_exp"},
	}
	for _, tc := range cases {
		if !tc.action.Valid() {
			t.Fatalf("%v.Valid() = false, want true", tc.action)
		}
		if got := tc.action.String(); got != tc.want {
			t.Fatalf("%v.String() = %q, want %q", tc.action, got, tc.want)
		}
		parsed, err := ParseModerationAction(tc.want)
		if err != nil || parsed != tc.action {
			t.Fatalf("ParseModerationAction(%q) = (%v, %v), want (%v, nil)", tc.want, parsed, err, tc.action)
		}
	}
}

func TestStore_AdminResetPasswordBalanceExpRoleBanAndAudit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	if _, err := st.CreateAccount(ctx, "Alice", "oldpass123"); err != nil {
		t.Fatalf("CreateAccount(Alice): %v", err)
	}

	// 1. AdminResetPassword: new password works, old password fails, audit log recorded.
	if err := st.AdminResetPassword(ctx, "Alice", "newpass456"); err != nil {
		t.Fatalf("AdminResetPassword: %v", err)
	}
	if _, err := st.Authenticate(ctx, "Alice", "oldpass123", "node-1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Authenticate(oldpass) err = %v, want ErrInvalidCredentials", err)
	}
	if _, err := st.Authenticate(ctx, "Alice", "newpass456", "node-1"); err != nil {
		t.Fatalf("Authenticate(newpass) err = %v, want nil", err)
	}
	if err := st.AdminResetPassword(ctx, "Alice", "123"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("AdminResetPassword(weak) err = %v, want ErrInvalidPassword", err)
	}
	if err := st.AdminResetPassword(ctx, "QKMJ0", "newpass456"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("AdminResetPassword(bot) err = %v, want ErrInvalidRole", err)
	}

	// 2. AdminSetBalance & AdminSetExp.
	if err := st.AdminSetBalance(ctx, "Alice", 55000, "活動補發"); err != nil {
		t.Fatalf("AdminSetBalance: %v", err)
	}
	if err := st.AdminSetExp(ctx, "Alice", 12500, "資料校正"); err != nil {
		t.Fatalf("AdminSetExp: %v", err)
	}
	if err := st.AdminSetExp(ctx, "Alice", -1, "bad"); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("AdminSetExp(-1) err = %v, want ErrInvalidConfig", err)
	}
	if err := st.AdminSetBalance(ctx, "QKMJ0", 99999, "bad"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("AdminSetBalance(bot) err = %v, want ErrInvalidRole", err)
	}
	if err := st.AdminSetExp(ctx, "QKMJ0", 100, "bad"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("AdminSetExp(bot) err = %v, want ErrInvalidRole", err)
	}

	acc, err := st.GetAccount(ctx, "Alice")
	if err != nil {
		t.Fatalf("GetAccount(Alice): %v", err)
	}
	if acc.Balance != 55000 || acc.Exp != 12500 {
		t.Fatalf("Alice balance/exp = (%d, %d), want (55000, 12500)", acc.Balance, acc.Exp)
	}

	// 3. AdminAssignRole / AdminRevokeRole.
	if err := st.AdminAssignRole(ctx, "Alice", RoleModerator, "promoted"); err != nil {
		t.Fatalf("AdminAssignRole: %v", err)
	}
	acc, err = st.GetAccount(ctx, "Alice")
	if err != nil || !acc.HasRole(RoleModerator) {
		t.Fatalf("expected Alice to have RoleModerator: acc=%+v err=%v", acc, err)
	}
	if err := st.AdminRevokeRole(ctx, "Alice", RoleModerator, "demoted"); err != nil {
		t.Fatalf("AdminRevokeRole: %v", err)
	}
	acc, err = st.GetAccount(ctx, "Alice")
	if err != nil || acc.HasRole(RoleModerator) {
		t.Fatalf("expected RoleModerator revoked: acc=%+v err=%v", acc, err)
	}
	if err := st.AdminAssignRole(ctx, "QKMJ0", RoleAdmin, "no"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("AdminAssignRole(bot) err = %v, want ErrInvalidRole", err)
	}

	// 4. AdminBanAccount / AdminUnbanAccount.
	until := time.Now().UTC().Add(2 * time.Hour)
	if err := st.AdminBanAccount(ctx, "Alice", "違規測試", &until); err != nil {
		t.Fatalf("AdminBanAccount: %v", err)
	}
	if _, err := st.Authenticate(ctx, "Alice", "newpass456", "node-1"); !errors.Is(err, ErrAccountBanned) {
		t.Fatalf("Authenticate(banned) err = %v, want ErrAccountBanned", err)
	}
	if err := st.AdminUnbanAccount(ctx, "Alice", "解除測試"); err != nil {
		t.Fatalf("AdminUnbanAccount: %v", err)
	}
	if _, err := st.Authenticate(ctx, "Alice", "newpass456", "node-1"); err != nil {
		t.Fatalf("Authenticate(unbanned) err = %v, want nil", err)
	}
	if err := st.AdminBanAccount(ctx, "QKMJ0", "no", nil); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AdminBanAccount(bot) err = %v, want ErrPermissionDenied", err)
	}

	// 5. Audit logs contain all 7 operations and ListRecentModerationLogs returns them newest first.
	logs, err := st.ListModerationLogs(ctx, "Alice", 20)
	if err != nil {
		t.Fatalf("ListModerationLogs: %v", err)
	}
	if len(logs) != 7 {
		t.Fatalf("Alice moderation logs len = %d, want 7: %+v", len(logs), logs)
	}
	if logs[0].Action != ModActionUnban || !strings.Contains(logs[0].Reason, "mjrec:") {
		t.Fatalf("newest log = %+v, want unban with mjrec prefix", logs[0])
	}
	recent, err := st.ListRecentModerationLogs(ctx, 5)
	if err != nil {
		t.Fatalf("ListRecentModerationLogs: %v", err)
	}
	if len(recent) != 5 {
		t.Fatalf("ListRecentModerationLogs(5) len = %d, want 5", len(recent))
	}
}

func TestStore_ListAccountsAndAdminDeleteAccount(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = st.Close() }()

	if _, err := st.CreateAccount(ctx, "RichPlayer", "password123"); err != nil {
		t.Fatalf("CreateAccount(RichPlayer): %v", err)
	}
	if _, err := st.CreateAccount(ctx, "PoorPlayer", "password123"); err != nil {
		t.Fatalf("CreateAccount(PoorPlayer): %v", err)
	}
	if _, err := st.CreateAccount(ctx, "BannedPlayer", "password123"); err != nil {
		t.Fatalf("CreateAccount(BannedPlayer): %v", err)
	}

	if err := st.AdminSetBalance(ctx, "RichPlayer", 100000, ""); err != nil {
		t.Fatalf("AdminSetBalance(RichPlayer): %v", err)
	}
	if err := st.AdminSetBalance(ctx, "PoorPlayer", 5000, ""); err != nil {
		t.Fatalf("AdminSetBalance(PoorPlayer): %v", err)
	}
	if err := st.AdminBanAccount(ctx, "BannedPlayer", "spam", nil); err != nil {
		t.Fatalf("AdminBanAccount: %v", err)
	}
	if err := st.BlockUser(ctx, "RichPlayer", "BannedPlayer"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}
	if err := st.SavePreferences(ctx, "BannedPlayer", UserPreferences{}); err != nil {
		t.Fatalf("SavePreferences: %v", err)
	}

	// Default excludes built-in bots QKMJ0..QKMJ9.
	humans, err := st.ListAccounts(ctx, AccountFilter{})
	if err != nil {
		t.Fatalf("ListAccounts(default): %v", err)
	}
	if len(humans) != 3 {
		t.Fatalf("ListAccounts(default) len = %d, want 3", len(humans))
	}

	// IncludeBots returns 3 humans + 10 bots = 13.
	all, err := st.ListAccounts(ctx, AccountFilter{IncludeBots: true})
	if err != nil {
		t.Fatalf("ListAccounts(IncludeBots): %v", err)
	}
	if len(all) != 13 {
		t.Fatalf("ListAccounts(IncludeBots) len = %d, want 13", len(all))
	}

	// Filter by MinBalance >= 50000.
	rich, err := st.ListAccounts(ctx, AccountFilter{MinBalance: new(int64(50000))})
	if err != nil {
		t.Fatalf("ListAccounts(MinBalance): %v", err)
	}
	if len(rich) != 1 || rich[0].Username != "RichPlayer" {
		t.Fatalf("ListAccounts(MinBalance=50000) = %+v, want [RichPlayer]", rich)
	}

	// Filter by MaxBalance <= 10000.
	poor, err := st.ListAccounts(ctx, AccountFilter{MaxBalance: new(int64(10000))})
	if err != nil {
		t.Fatalf("ListAccounts(MaxBalance): %v", err)
	}
	if len(poor) != 1 || poor[0].Username != "PoorPlayer" {
		t.Fatalf("ListAccounts(MaxBalance=10000) = %+v, want [PoorPlayer]", poor)
	}

	// Filter by OnlyBanned.
	banned, err := st.ListAccounts(ctx, AccountFilter{OnlyBanned: true})
	if err != nil {
		t.Fatalf("ListAccounts(OnlyBanned): %v", err)
	}
	if len(banned) != 1 || banned[0].Username != "BannedPlayer" {
		t.Fatalf("ListAccounts(OnlyBanned) = %+v, want [BannedPlayer]", banned)
	}

	// AdminDeleteAccount refuses built-in bot accounts.
	if err := st.AdminDeleteAccount(ctx, "QKMJ0"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("AdminDeleteAccount(QKMJ0) err = %v, want ErrInvalidRole", err)
	}

	// AdminDeleteAccount cleanly removes account with moderation_logs, user_blocks, user_preferences, roles.
	if err := st.AdminDeleteAccount(ctx, "BannedPlayer"); err != nil {
		t.Fatalf("AdminDeleteAccount(BannedPlayer): %v", err)
	}
	if _, err := st.GetAccount(ctx, "BannedPlayer"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("GetAccount(deleted) err = %v, want ErrAccountNotFound", err)
	}
}
