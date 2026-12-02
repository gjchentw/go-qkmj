package lobby

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (l *Lobby) dispatchModCommand(ctx context.Context, sessionID string, cmd Command) error {
	switch c := cmd.(type) {
	case KillCommand:
		return l.handleKill(ctx, sessionID, c)
	case BanCommand:
		return l.handleBan(ctx, sessionID, c)
	case UnbanCommand:
		return l.handleUnban(ctx, sessionID, c)
	case RoleCommand:
		return l.handleRole(ctx, sessionID, c)
	case ShutdownCommand:
		return l.handleShutdown(ctx, sessionID)
	default:
		return errUnhandledCommand
	}
}

func (l *Lobby) checkModPermission(ctx context.Context, sessionID string, perm Permission, denyMsg string) (actorUsername string, authorized bool, err error) {
	var opErr error
	if doErr := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if !slot.account.HasPermission(perm) {
			l.deliver(slot, NoticeEvent{Text: denyMsg, IsError: true})
			return
		}
		actorUsername = slot.username
		authorized = true
	}); doErr != nil {
		return "", false, doErr
	}
	return actorUsername, authorized, opErr
}

func (l *Lobby) handleKill(ctx context.Context, sessionID string, cmd KillCommand) error {
	var (
		cleanup *detachCleanup
		opErr   error
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if !slot.account.HasPermission(PermUserKick) {
			l.deliver(slot, NoticeEvent{Text: "權限不足，無法執行強制斷線", IsError: true})
			return
		}
		if cmd.Target == "" {
			l.deliver(slot, NoticeEvent{Text: "用法：/kill <玩家名稱>", IsError: true})
			return
		}
		target, found := l.sessionsByUser[strings.ToLower(cmd.Target)]
		if !found {
			l.deliver(slot, NoticeEvent{Text: fmt.Sprintf("玩家 %s 目前不在線上", cmd.Target), IsError: true})
			return
		}
		if target.id == slot.id {
			l.deliver(slot, NoticeEvent{Text: "無法對自己執行 /kill", IsError: true})
			return
		}
		targetName := target.username
		cleanup = l.removeSessionLocked(target, DisconnectKicked, disconnectMessageFor(DisconnectKicked))
		l.deliver(slot, NoticeEvent{Text: fmt.Sprintf("已強制中斷 %s 的連線", targetName)})
	}); err != nil {
		return err
	}
	l.runDetachCleanup(ctx, cleanup)
	return opErr
}

func (l *Lobby) handleBan(ctx context.Context, sessionID string, cmd BanCommand) error {
	actorUsername, authorized, err := l.checkModPermission(ctx, sessionID, PermUserBan, "權限不足，無法封鎖帳號")
	if err != nil || !authorized {
		return err
	}
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "用法：/ban <玩家名稱> [時長|perm] [原因]", true)
	}
	if cmd.InvalidDuration != "" {
		return l.sendNotice(ctx, sessionID, fmt.Sprintf("無效的封鎖時長：%s（範例：30m、2h、7d、perm）", cmd.InvalidDuration), true)
	}

	var until *time.Time
	if cmd.Duration != nil && !cmd.Permanent {
		exp := l.clock().UTC().Add(*cmd.Duration)
		until = &exp
	}
	reason := cmp.Or(strings.TrimSpace(cmd.Reason), "違反伺服器規範")

	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	banErr := l.accounts.BanAccount(storeCtx, actorUsername, cmd.Target, reason, until)
	cancel()
	if banErr != nil {
		return l.sendNotice(ctx, sessionID, moderationStoreErrorMessage(banErr, cmd.Target, "封鎖帳號失敗，請稍後再試"), true)
	}

	var (
		cleanup *detachCleanup
		opErr   error
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		targetDisplay := cmd.Target
		if target, online := l.sessionsByUser[strings.ToLower(cmd.Target)]; online {
			targetDisplay = target.username
			cleanup = l.removeSessionLocked(target, DisconnectBanned, disconnectMessageFor(DisconnectBanned))
		}
		l.deliver(slot, NoticeEvent{Text: "已封鎖帳號 " + targetDisplay})
	}); err != nil {
		return err
	}
	l.runDetachCleanup(ctx, cleanup)
	return opErr
}

func (l *Lobby) handleUnban(ctx context.Context, sessionID string, cmd UnbanCommand) error {
	actorUsername, authorized, err := l.checkModPermission(ctx, sessionID, PermUserBan, "權限不足，無法解除封鎖")
	if err != nil || !authorized {
		return err
	}
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "用法：/unban <玩家名稱> [原因]", true)
	}

	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	unbanErr := l.accounts.UnbanAccount(storeCtx, actorUsername, cmd.Target, strings.TrimSpace(cmd.Reason))
	cancel()
	if unbanErr != nil {
		return l.sendNotice(ctx, sessionID, moderationStoreErrorMessage(unbanErr, cmd.Target, "解除封鎖失敗，請稍後再試"), true)
	}
	return l.sendNotice(ctx, sessionID, fmt.Sprintf("已解除帳號 %s 的封鎖", cmd.Target), false)
}

func (l *Lobby) handleRole(ctx context.Context, sessionID string, cmd RoleCommand) error {
	actorUsername, authorized, err := l.checkModPermission(ctx, sessionID, PermRoleAssign, "權限不足，無法變更角色")
	if err != nil || !authorized {
		return err
	}
	if (cmd.Action != "add" && cmd.Action != "del") || cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "用法：/role <add|del> <玩家名稱> <player|moderator|admin>", true)
	}
	if !cmd.Role.Valid() || cmd.Role == RoleBot {
		return l.sendNotice(ctx, sessionID, fmt.Sprintf("無效的角色：%s（可用：player、moderator、admin）", cmd.RawRole), true)
	}

	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	var roleErr error
	if cmd.Action == "add" {
		roleErr = l.accounts.AssignRole(storeCtx, actorUsername, cmd.Target, cmd.Role, "via /role")
	} else {
		roleErr = l.accounts.RevokeRole(storeCtx, actorUsername, cmd.Target, cmd.Role, "via /role")
	}
	cancel()
	if roleErr != nil {
		return l.sendNotice(ctx, sessionID, moderationStoreErrorMessage(roleErr, cmd.Target, "變更角色失敗，請稍後再試"), true)
	}

	refreshed, refreshErr := l.fetchAccountRoles(ctx, cmd.Target)
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		targetDisplay := cmd.Target
		if target, online := l.sessionsByUser[strings.ToLower(cmd.Target)]; online {
			targetDisplay = target.username
			if refreshErr == nil {
				target.account.Roles = slices.Clone(refreshed)
			} else {
				applyRoleDelta(&target.account, cmd.Action, cmd.Role)
			}
		}
		if cmd.Action == "add" {
			l.deliver(slot, NoticeEvent{Text: fmt.Sprintf("已為 %s 指派角色 %s", targetDisplay, cmd.Role)})
		} else {
			l.deliver(slot, NoticeEvent{Text: fmt.Sprintf("已撤銷 %s 的角色 %s", targetDisplay, cmd.Role)})
		}
	}); err != nil {
		return err
	}
	return opErr
}

func (l *Lobby) fetchAccountRoles(ctx context.Context, username string) ([]Role, error) {
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	acc, err := l.accounts.GetAccount(storeCtx, username)
	if err != nil {
		return nil, err
	}
	return acc.Roles, nil
}

func applyRoleDelta(acc *AccountInfo, action string, role Role) {
	if action == "add" {
		if !slices.Contains(acc.Roles, role) {
			acc.Roles = append(acc.Roles, role)
		}
		return
	}
	acc.Roles = slices.DeleteFunc(acc.Roles, func(r Role) bool { return r == role })
}

func (l *Lobby) handleShutdown(ctx context.Context, sessionID string) error {
	var (
		shutdownFn func()
		opErr      error
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if !slot.account.HasRole(RoleAdmin) {
			l.deliver(slot, NoticeEvent{Text: "權限不足，僅管理員可關閉伺服器", IsError: true})
			return
		}
		if l.shutdownFn == nil {
			l.deliver(slot, NoticeEvent{Text: "伺服器未設定優雅關機回呼函式", IsError: true})
			return
		}
		l.deliver(slot, NoticeEvent{Text: "正在啟動伺服器優雅關機流程..."})
		shutdownFn = l.shutdownFn
	}); err != nil {
		return err
	}
	if opErr != nil {
		return opErr
	}
	if shutdownFn != nil {
		shutdownFn()
	}
	return nil
}

func moderationStoreErrorMessage(err error, target, fallback string) string {
	switch {
	case errors.Is(err, ErrAccountNotFound):
		return fmt.Sprintf("沒有 %s 這個人", target)
	case errors.Is(err, ErrPermissionDenied):
		return "權限不足，無法執行此管理操作"
	case errors.Is(err, ErrInvalidRole):
		return "無效的角色設定"
	default:
		return fallback
	}
}
