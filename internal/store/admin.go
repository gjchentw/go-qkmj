package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	defaultListAccountsLimit = 100
	maxListAccountsLimit     = 1000
)

// ListAccounts returns accounts matching filter, ordered by ID ascending, with roles populated.
// By default built-in AI bot accounts (RoleBot) are excluded unless filter.IncludeBots is true.
func (s *Store) ListAccounts(ctx context.Context, filter AccountFilter) ([]Account, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultListAccountsLimit
	}
	limit = min(limit, maxListAccountsLimit)

	var (
		clauses []string
		args    []any
	)
	if !filter.IncludeBots {
		clauses = append(clauses, "NOT EXISTS (SELECT 1 FROM account_roles ar WHERE ar.account_id = accounts.id AND ar.role_name = ?)")
		args = append(args, RoleBot.String())
	}
	if filter.MinBalance != nil {
		clauses = append(clauses, "balance >= ?")
		args = append(args, *filter.MinBalance)
	}
	if filter.MaxBalance != nil {
		clauses = append(clauses, "balance <= ?")
		args = append(args, *filter.MaxBalance)
	}
	if filter.MinGames != nil {
		clauses = append(clauses, "games_played >= ?")
		args = append(args, *filter.MinGames)
	}
	if filter.OnlyBanned {
		clauses = append(clauses, "banned_until IS NOT NULL AND banned_until > ?")
		args = append(args, formatTimeUTC(s.nowUTC()))
	}

	var qb strings.Builder
	qb.WriteString("SELECT ")
	qb.WriteString(accountSelectColumns)
	qb.WriteString(" FROM accounts")
	if len(clauses) > 0 {
		qb.WriteString(" WHERE ")
		qb.WriteString(strings.Join(clauses, " AND "))
	}
	qb.WriteString(" ORDER BY id ASC LIMIT ?")
	args = append(args, limit)

	rows, err := s.exec.Query(ctx, stmt{query: qb.String(), args: args})
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}

	out := make([]Account, 0, len(rows))
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ar, decErr := decodeAccountRow(r)
		if decErr != nil {
			return nil, decErr
		}
		out = append(out, ar.account)
		ids = append(ids, ar.account.ID)
	}

	rolesByID, err := s.loadRolesByAccountIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		roles := rolesByID[out[i].ID]
		slices.SortFunc(roles, cmp.Compare)
		out[i].Roles = roles
	}
	return out, nil
}

func (s *Store) loadRolesByAccountIDs(ctx context.Context, ids []int64) (map[int64][]Role, error) {
	if len(ids) == 0 {
		return map[int64][]Role{}, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.exec.Query(ctx, stmt{
		query: "SELECT account_id, role_name FROM account_roles WHERE account_id IN (" + placeholders + ")",
		args:  args,
	})
	if err != nil {
		return nil, fmt.Errorf("load roles by account ids: %w", err)
	}
	rolesByID := make(map[int64][]Role, len(ids))
	for _, r := range rows {
		role, err := ParseRole(toString(r[1]))
		if err != nil {
			return nil, err
		}
		id := toInt64(r[0])
		rolesByID[id] = append(rolesByID[id], role)
	}
	return rolesByID, nil
}

// ListRecentModerationLogs returns recent immutable moderation_logs entries across all accounts,
// ordered newest first.
func (s *Store) ListRecentModerationLogs(ctx context.Context, limit int) ([]ModerationLog, error) {
	if limit <= 0 {
		limit = 20
	}
	limit = min(limit, maxListAccountsLimit)

	rows, err := s.exec.Query(ctx, stmt{
		query: `SELECT m.id, m.actor_account_id, a.username, m.target_account_id, t.username,
				m.action, m.reason, m.expires_at, m.created_at
			FROM moderation_logs m
			JOIN accounts a ON a.id = m.actor_account_id
			JOIN accounts t ON t.id = m.target_account_id
			ORDER BY m.id DESC
			LIMIT ?`,
		args: []any{limit},
	})
	if err != nil {
		return nil, fmt.Errorf("list recent moderation logs: %w", err)
	}
	return decodeModerationLogRows(rows)
}

func decodeModerationLogRows(rows [][]any) ([]ModerationLog, error) {
	out := make([]ModerationLog, 0, len(rows))
	for _, r := range rows {
		act, err := ParseModerationAction(toString(r[5]))
		if err != nil {
			return nil, err
		}
		var expiresAt *time.Time
		if ts, ok, tsErr := parseOptionalTime(r[7]); tsErr != nil {
			return nil, tsErr
		} else if ok {
			expiresAt = &ts
		}
		createdAt, err := toRequiredTime(r[8])
		if err != nil {
			return nil, err
		}
		out = append(out, ModerationLog{
			ID:              toInt64(r[0]),
			ActorAccountID:  toInt64(r[1]),
			ActorUsername:   toString(r[2]),
			TargetAccountID: toInt64(r[3]),
			TargetUsername:  toString(r[4]),
			Action:          act,
			Reason:          toString(r[6]),
			ExpiresAt:       expiresAt,
			CreatedAt:       createdAt,
		})
	}
	return out, nil
}

func (s *Store) loadHumanAccountForAdmin(ctx context.Context, username string) (Account, error) {
	_, lower, err := ValidateUsername(username)
	if err != nil {
		return Account{}, err
	}
	row, err := s.loadAccountRowByLower(ctx, lower)
	if err != nil {
		return Account{}, err
	}
	if row.account.IsBot() {
		return Account{}, fmt.Errorf("cannot administer bot account %q: %w", row.account.Username, ErrInvalidRole)
	}
	return row.account, nil
}

func formatMJRecReason(tag, reason string) string {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return "mjrec:" + tag
	}
	return "mjrec:" + tag + " " + trimmed
}

// AdminResetPassword replaces a human account's password hash with an Argon2id hash of newPassword
// and records an audit entry in moderation_logs.
func (s *Store) AdminResetPassword(ctx context.Context, username, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	hash, err := HashPassword(newPassword, s.cfg.argon2)
	if err != nil {
		return fmt.Errorf("hash reset password: %w", err)
	}
	nowStr := formatTimeUTC(s.nowUTC())
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "UPDATE accounts SET password_hash = ? WHERE id = ?",
			args:  []any{hash, target.ID},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionResetPassword.String(), "mjrec:resetpw", nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin reset password %q: %w", target.Username, err)
	}
	return nil
}

// AdminSetBalance sets a human account's balance, re-evaluates vip_level, and writes an audit entry in moderation_logs.
func (s *Store) AdminSetBalance(ctx context.Context, username string, balance int64, reason string) error {
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	newLevel := evaluateVIPLevel(target.VIPLevel, target.Exp, balance)
	nowStr := formatTimeUTC(s.nowUTC())
	auditReason := formatMJRecReason(fmt.Sprintf("setmoney %d->%d", target.Balance, balance), reason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "UPDATE accounts SET balance = ?, vip_level = ? WHERE id = ?",
			args:  []any{balance, newLevel, target.ID},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionSetBalance.String(), auditReason, nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin set balance %q: %w", target.Username, err)
	}
	return nil
}

// AdminSetExp sets a human account's VIP experience (must be >= 0), re-evaluates vip_level, and writes an audit entry.
func (s *Store) AdminSetExp(ctx context.Context, username string, exp int64, reason string) error {
	if exp < 0 {
		return fmt.Errorf("exp %d must not be negative: %w", exp, ErrInvalidConfig)
	}
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	newLevel := evaluateVIPLevel(target.VIPLevel, exp, target.Balance)
	nowStr := formatTimeUTC(s.nowUTC())
	auditReason := formatMJRecReason(fmt.Sprintf("setexp %d->%d", target.Exp, exp), reason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "UPDATE accounts SET exp = ?, vip_level = ? WHERE id = ?",
			args:  []any{exp, newLevel, target.ID},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionSetExp.String(), auditReason, nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin set exp %q: %w", target.Username, err)
	}
	return nil
}

// AdminAssignRole grants a non-bot role to a human account via CLI administration and writes an audit entry.
func (s *Store) AdminAssignRole(ctx context.Context, username string, role Role, reason string) error {
	if !role.Valid() || role == RoleBot {
		return fmt.Errorf("role %v cannot be manually assigned: %w", role, ErrInvalidRole)
	}
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	nowStr := formatTimeUTC(s.nowUTC())
	auditReason := formatMJRecReason("role="+role.String(), reason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "INSERT OR IGNORE INTO account_roles (account_id, role_name) VALUES (?, ?)",
			args:  []any{target.ID, role.String()},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionAssignRole.String(), auditReason, nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin assign role %s to %q: %w", role, target.Username, err)
	}
	return nil
}

// AdminRevokeRole revokes a non-bot role from a human account via CLI administration and writes an audit entry.
func (s *Store) AdminRevokeRole(ctx context.Context, username string, role Role, reason string) error {
	if !role.Valid() || role == RoleBot {
		return fmt.Errorf("role %v cannot be manually revoked: %w", role, ErrInvalidRole)
	}
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	nowStr := formatTimeUTC(s.nowUTC())
	auditReason := formatMJRecReason("role="+role.String(), reason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "DELETE FROM account_roles WHERE account_id = ? AND role_name = ?",
			args:  []any{target.ID, role.String()},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionRevokeRole.String(), auditReason, nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin revoke role %s from %q: %w", role, target.Username, err)
	}
	return nil
}

// AdminBanAccount bans a human account until until (or permanently if nil) via CLI administration.
func (s *Store) AdminBanAccount(ctx context.Context, username, reason string, until *time.Time) error {
	_, lower, err := ValidateUsername(username)
	if err != nil {
		return err
	}
	row, err := s.loadAccountRowByLower(ctx, lower)
	if err != nil {
		return err
	}
	if row.account.IsBot() {
		return fmt.Errorf("cannot ban bot account %q: %w", row.account.Username, ErrPermissionDenied)
	}
	target := row.account

	effectiveUntil := permanentBanUntil
	if until != nil {
		effectiveUntil = until.UTC()
	}
	untilStr := formatTimeUTC(effectiveUntil)
	nowStr := formatTimeUTC(s.nowUTC())
	displayReason := cmp.Or(strings.TrimSpace(reason), "違反伺服器規範")
	auditReason := formatMJRecReason("ban", displayReason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "UPDATE accounts SET banned_until = ?, banned_reason = ? WHERE id = ?",
			args:  []any{untilStr, displayReason, target.ID},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionBan.String(), auditReason, untilStr, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin ban account %q: %w", target.Username, err)
	}
	return nil
}

// AdminUnbanAccount lifts a ban on a human account via CLI administration and writes an audit entry.
func (s *Store) AdminUnbanAccount(ctx context.Context, username, reason string) error {
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	nowStr := formatTimeUTC(s.nowUTC())
	auditReason := formatMJRecReason("unban", reason)
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "UPDATE accounts SET banned_until = NULL, banned_reason = '' WHERE id = ?",
			args:  []any{target.ID},
		},
		{
			query: `INSERT INTO moderation_logs
				(actor_account_id, target_account_id, action, reason, expires_at, created_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
			args: []any{target.ID, target.ID, ModActionUnban.String(), auditReason, nil, nowStr},
		},
	}); err != nil {
		return fmt.Errorf("admin unban account %q: %w", target.Username, err)
	}
	return nil
}

// AdminDeleteAccount atomically deletes a human account and all foreign-key-referencing rows.
// Built-in bot accounts (RoleBot) cannot be deleted.
func (s *Store) AdminDeleteAccount(ctx context.Context, username string) error {
	target, err := s.loadHumanAccountForAdmin(ctx, username)
	if err != nil {
		return err
	}
	if _, err := s.exec.ExecBatch(ctx, []stmt{
		{
			query: "DELETE FROM moderation_logs WHERE actor_account_id = ? OR target_account_id = ?",
			args:  []any{target.ID, target.ID},
		},
		{
			query: "DELETE FROM user_blocks WHERE account_id = ? OR blocked_account_id = ?",
			args:  []any{target.ID, target.ID},
		},
		{
			query: "DELETE FROM user_preferences WHERE account_id = ?",
			args:  []any{target.ID},
		},
		{
			query: "DELETE FROM account_roles WHERE account_id = ?",
			args:  []any{target.ID},
		},
		{
			query: "DELETE FROM accounts WHERE id = ?",
			args:  []any{target.ID},
		},
	}); err != nil {
		return fmt.Errorf("admin delete account %q: %w", target.Username, err)
	}
	return nil
}
