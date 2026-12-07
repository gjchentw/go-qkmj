package lobby

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/table"
)

var generalHelpEntries = []HelpEntry{
	{Command: "/help", Aliases: "/h", Description: "顯示一般指令說明"},
	{Command: "/player", Aliases: "/p, /list", Description: "列出所有線上玩家"},
	{Command: "/table", Aliases: "/t", Description: "列出所有牌桌"},
	{Command: "/free", Aliases: "", Description: "列出未滿四人的牌桌"},
	{Command: "/lurker", Aliases: "", Description: "列出目前閒置中的玩家"},
	{Command: "/find <名稱>", Aliases: "", Description: "查詢玩家目前狀態或上次登入時間"},
	{Command: "/stat [名稱]", Aliases: "", Description: "查詢自己或指定玩家（含 AI）的戰績與排名"},
	{Command: "/who [桌長]", Aliases: "/w", Description: "查詢指定牌桌或目前所在牌桌成員"},
	{Command: "/serv [底/台] [密碼]", Aliases: "/s, /open", Description: "開啟新牌桌成為桌長（可設底/台與密碼）"},
	{Command: "/join <桌長> [密碼]", Aliases: "/j", Description: "加入指定桌長的牌桌"},
	{Command: "/leave", Aliases: "/l", Description: "離開目前牌桌（桌長離開將解散牌桌）"},
	{Command: "/kick <名稱>", Aliases: "", Description: "桌長將指定成員踢出牌桌"},
	{Command: "/invite <名稱>", Aliases: "", Description: "邀請線上玩家加入自己所在的牌桌"},
	{Command: "/note <附註>", Aliases: "", Description: "設定自己的牌桌附註"},
	{Command: "/mute [on|off]", Aliases: "", Description: "桌長查詢或切換牌桌靜音"},
	{Command: "/ai", Aliases: "/addbot", Description: "桌長召喚 AI 機器人入座"},
	{Command: "/delbot <座位>", Aliases: "", Description: "桌長移除指定座位（1-4）之 AI 機器人"},
	{Command: "/msg <名稱> <訊息>", Aliases: "", Description: "傳送私訊（同桌時將轉為公開同桌對話）"},
	{Command: "/block <名稱>", Aliases: "", Description: "將玩家加入個人黑名單"},
	{Command: "/unblock <名稱>", Aliases: "", Description: "將玩家移出個人黑名單"},
	{Command: "/blocks", Aliases: "", Description: "查看個人黑名單"},
	{Command: "/beep [on|off]", Aliases: "", Description: "查詢或切換提示音開關"},
	{Command: "/passwd", Aliases: "", Description: "修改登入密碼"},
	{Command: "/quit", Aliases: "/q, /exit", Description: "離開遊戲"},
}

func (l *Lobby) dispatchQueryCommand(ctx context.Context, sessionID string, cmd Command) error {
	switch c := cmd.(type) {
	case HelpCommand:
		return l.handleHelp(ctx, sessionID)
	case PlayerListCommand:
		return l.handlePlayerList(ctx, sessionID, false)
	case LurkerCommand:
		return l.handlePlayerList(ctx, sessionID, true)
	case TableListCommand:
		return l.handleTableList(ctx, sessionID, c.FreeOnly)
	case FindCommand:
		return l.handleFind(ctx, sessionID, c)
	case StatCommand:
		return l.handleStat(ctx, sessionID, c)
	case WhoCommand:
		return l.handleWho(ctx, sessionID, c)
	default:
		return errUnhandledCommand
	}
}

func (l *Lobby) dispatchCommOrModCommand(ctx context.Context, sessionID string, cmd Command) error {
	switch c := cmd.(type) {
	case ChatCommand:
		return l.handleChat(ctx, sessionID, c)
	case MsgCommand:
		return l.handleMsg(ctx, sessionID, c)
	case InviteCommand:
		return l.handleInvite(ctx, sessionID, c)
	case BlockCommand:
		return l.handleBlock(ctx, sessionID, c)
	case UnblockCommand:
		return l.handleUnblock(ctx, sessionID, c)
	case BlockListCommand:
		return l.handleBlockList(ctx, sessionID)
	case BeepCommand:
		return l.handleBeep(ctx, sessionID, c)
	case PasswdCommand:
		return l.handlePasswd(ctx, sessionID)
	case QuitCommand:
		return l.Disconnect(ctx, sessionID, DisconnectQuit)
	default:
		return l.dispatchModCommand(ctx, sessionID, cmd)
	}
}

func (l *Lobby) handleHelp(ctx context.Context, sessionID string) error {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		l.deliver(slot, HelpEvent{Entries: slices.Clone(generalHelpEntries)})
	}); err != nil {
		return err
	}
	return opErr
}

func (l *Lobby) handlePlayerList(ctx context.Context, sessionID string, lurkersOnly bool) error {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		names := make([]string, 0, len(l.sessionsByID))
		for _, s := range l.sessionsByID {
			if lurkersOnly && s.position != PositionIdle {
				continue
			}
			names = append(names, s.username)
		}
		slices.SortFunc(names, func(a, b string) int {
			return cmp.Compare(strings.ToLower(a), strings.ToLower(b))
		})
		title := "目前上線使用者"
		if lurkersOnly {
			title = "目前閒置使用者"
		}
		l.deliver(slot, PlayerListEvent{
			Title:       title,
			Usernames:   names,
			LurkersOnly: lurkersOnly,
		})
	}); err != nil {
		return err
	}
	return opErr
}

func (l *Lobby) handleTableList(ctx context.Context, sessionID string, freeOnly bool) error {
	var (
		opErr   error
		entries []*tableEntry
	)
	if err := l.do(ctx, func(context.Context) {
		if _, ok := l.sessionsByID[sessionID]; !ok {
			opErr = ErrSessionNotFound
			return
		}
		entries = make([]*tableEntry, 0, len(l.tablesByID))
		for _, e := range l.tablesByID {
			entries = append(entries, e)
		}
	}); err != nil {
		return err
	}
	if opErr != nil {
		return opErr
	}

	listings := l.collectTableListings(ctx, entries, freeOnly)
	return l.do(ctx, func(context.Context) {
		if slot, ok := l.sessionsByID[sessionID]; ok {
			l.deliver(slot, TableListEvent{FreeOnly: freeOnly, Tables: listings})
		}
	})
}

func (l *Lobby) handleFind(ctx context.Context, sessionID string, cmd FindCommand) error {
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "你要找誰呢?", true)
	}
	var (
		opErr  error
		online bool
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		targetSlot, found := l.sessionsByUser[strings.ToLower(cmd.Target)]
		if !found {
			return
		}
		online = true
		var hostName string
		if targetSlot.tableID != "" {
			if e, exists := l.tablesByID[targetSlot.tableID]; exists {
				hostName = e.hostUsername
			}
		}
		l.deliver(slot, FindEvent{
			Target:       targetSlot.username,
			Found:        true,
			Online:       true,
			HostUsername: hostName,
		})
	}); err != nil {
		return err
	}
	if opErr != nil || online {
		return opErr
	}

	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	acc, err := l.accounts.GetAccount(storeCtx, cmd.Target)
	cancel()
	if err != nil {
		return l.sendNotice(ctx, sessionID, fmt.Sprintf("沒有 %s 這個人", cmd.Target), true)
	}

	return l.do(ctx, func(context.Context) {
		if slot, ok := l.sessionsByID[sessionID]; ok {
			l.deliver(slot, FindEvent{
				Target:      acc.Username,
				Found:       true,
				Online:      false,
				LastLoginAt: acc.LastLoginAt,
			})
		}
	})
}

func (l *Lobby) handleStat(ctx context.Context, sessionID string, cmd StatCommand) error {
	var (
		opErr       error
		targetName  string
		onlineCount int
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		onlineCount = len(l.sessionsByID)
		targetName = cmp.Or(cmd.Target, slot.username)
	}); err != nil {
		return err
	}
	if opErr != nil {
		return opErr
	}

	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	acc, accErr := l.accounts.GetAccount(storeCtx, targetName)
	var rank AccountRank
	if accErr == nil {
		var rankErr error
		rank, rankErr = l.accounts.GetAccountRank(storeCtx, acc.Username)
		if rankErr != nil {
			l.logger.DebugContext(storeCtx, "get account rank failed", "username", acc.Username, "err", rankErr)
		}
	}
	cancel()
	if accErr != nil {
		return l.sendNotice(ctx, sessionID, "找不到這個人!", true)
	}

	return l.do(ctx, func(context.Context) {
		if slot, ok := l.sessionsByID[sessionID]; ok {
			var (
				online   bool
				hostName string
			)
			if targetSlot, found := l.sessionsByUser[strings.ToLower(acc.Username)]; found {
				online = true
				if targetSlot.tableID != "" {
					if e, exists := l.tablesByID[targetSlot.tableID]; exists {
						hostName = e.hostUsername
					}
				}
			}
			l.deliver(slot, StatEvent{
				Account:      acc,
				Rank:         rank,
				OnlineCount:  onlineCount,
				Online:       online,
				HostUsername: hostName,
			})
		}
	})
}

func (l *Lobby) handleWho(ctx context.Context, sessionID string, cmd WhoCommand) error {
	var (
		opErr  error
		target *tableEntry
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if cmd.Host == "" {
			if slot.tableID == "" {
				l.deliver(slot, NoticeEvent{Text: "你要查看那一桌?", IsError: true})
				return
			}
			e, exists := l.tablesByID[slot.tableID]
			if !exists {
				l.deliver(slot, NoticeEvent{Text: "找不到此桌", IsError: true})
				return
			}
			target = e
			return
		}
		e, exists := l.tablesByHost[strings.ToLower(cmd.Host)]
		if !exists {
			l.deliver(slot, NoticeEvent{Text: "找不到此桌", IsError: true})
			return
		}
		target = e
	}); err != nil {
		return err
	}
	if opErr != nil || target == nil {
		return opErr
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	sum, sumErr := target.tbl.Summary(opCtx)
	cancel()
	if sumErr != nil {
		return l.sendNotice(ctx, sessionID, "找不到此桌", true)
	}

	return l.do(ctx, func(context.Context) {
		if slot, ok := l.sessionsByID[sessionID]; ok {
			l.deliver(slot, WhoEvent{
				HostUsername: target.hostUsername,
				Seats:        sum.Seats,
			})
		}
	})
}

func (l *Lobby) handleChat(ctx context.Context, sessionID string, cmd ChatCommand) error {
	var (
		opErr    error
		tbl      *table.Table
		username string
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if slot.tableID == "" {
			l.deliver(slot, NoticeEvent{Text: "目前沒有對話對象，請使用 /msg 私訊或加入牌桌", IsError: true})
			return
		}
		entry, exists := l.tablesByID[slot.tableID]
		if !exists {
			l.deliver(slot, NoticeEvent{Text: "目前沒有對話對象，請使用 /msg 私訊或加入牌桌", IsError: true})
			return
		}
		tbl = entry.tbl
		username = slot.username
	}); err != nil {
		return err
	}
	if opErr != nil || tbl == nil {
		return opErr
	}

	return l.sendTableChat(ctx, sessionID, tbl, username, cmd.Text)
}

func (l *Lobby) sendTableChat(ctx context.Context, sessionID string, tbl *table.Table, username, text string) error {
	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	err := tbl.SendChat(opCtx, username, text)
	cancel()
	if err == nil {
		return nil
	}
	if errors.Is(err, table.ErrTableMuted) {
		return l.sendNotice(ctx, sessionID, "目前牌桌已靜音，無法發言", true)
	}
	return l.sendNotice(ctx, sessionID, "訊息發送失敗，請稍後再試", true)
}

func (l *Lobby) handleMsg(ctx context.Context, sessionID string, cmd MsgCommand) error {
	if cmd.Target == "" || cmd.Text == "" {
		return l.sendNotice(ctx, sessionID, "用法：/msg <玩家名稱> <訊息>", true)
	}
	var (
		opErr          error
		senderName     string
		targetName     string
		targetID       string
		sameTable      *table.Table
		needBlockCheck bool
	)
	if err := l.do(ctx, func(context.Context) {
		sender, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		target, online := l.sessionsByUser[strings.ToLower(cmd.Target)]
		if !online {
			l.deliver(sender, NoticeEvent{Text: "對方目前不在線上", IsError: true})
			return
		}
		senderName = sender.username
		targetName = target.username
		targetID = target.id
		if sender.tableID != "" && sender.tableID == target.tableID {
			if entry, exists := l.tablesByID[sender.tableID]; exists {
				sameTable = entry.tbl
				return
			}
		}
		needBlockCheck = true
	}); err != nil {
		return err
	}
	if opErr != nil {
		return opErr
	}
	if sameTable != nil {
		return l.sendTableChat(ctx, sessionID, sameTable, senderName, cmd.Text)
	}
	if !needBlockCheck {
		return nil
	}

	if blocked, err := l.isEitherBlocked(ctx, senderName, targetName); err != nil {
		return l.sendNotice(ctx, sessionID, "檢查黑名單失敗，請稍後再試", true)
	} else if blocked {
		return l.sendNotice(ctx, sessionID, "因個人黑名單限制，無法傳送私訊", true)
	}

	return l.deliverWhisper(ctx, sessionID, targetID, senderName, targetName, cmd.Text)
}

func (l *Lobby) deliverWhisper(ctx context.Context, sessionID, targetID, senderName, targetName, text string) error {
	var sameTable *table.Table
	if err := l.do(ctx, func(context.Context) {
		sender, senderOK := l.sessionsByID[sessionID]
		if !senderOK {
			return
		}
		target, targetOK := l.sessionsByID[targetID]
		if !targetOK {
			l.deliver(sender, NoticeEvent{Text: "對方目前不在線上", IsError: true})
			return
		}
		// Re-check same-table anti-collusion atomically after off-actor blocklist I/O.
		if sender.tableID != "" && sender.tableID == target.tableID {
			if entry, exists := l.tablesByID[sender.tableID]; exists {
				sameTable = entry.tbl
				return
			}
		}
		l.deliver(sender, WhisperEvent{From: senderName, To: targetName, Message: text, SelfCopy: true})
		if target.id != sender.id {
			l.deliver(target, WhisperEvent{From: senderName, To: targetName, Message: text, SelfCopy: false})
		}
	}); err != nil {
		return err
	}
	if sameTable != nil {
		return l.sendTableChat(ctx, sessionID, sameTable, senderName, text)
	}
	return nil
}

func (l *Lobby) handleInvite(ctx context.Context, sessionID string, cmd InviteCommand) error {
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "你打算邀請誰?", true)
	}
	var (
		opErr          error
		senderName     string
		targetName     string
		targetID       string
		hostName       string
		needBlockCheck bool
	)
	if err := l.do(ctx, func(context.Context) {
		sender, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if sender.tableID == "" {
			l.deliver(sender, NoticeEvent{Text: "您目前不在任何牌桌中，無法邀請玩家", IsError: true})
			return
		}
		entry, exists := l.tablesByID[sender.tableID]
		if !exists {
			l.deliver(sender, NoticeEvent{Text: "您目前不在任何牌桌中，無法邀請玩家", IsError: true})
			return
		}
		target, online := l.sessionsByUser[strings.ToLower(cmd.Target)]
		if !online {
			l.deliver(sender, NoticeEvent{Text: "對方目前不在線上", IsError: true})
			return
		}
		senderName = sender.username
		targetName = target.username
		targetID = target.id
		hostName = entry.hostUsername
		needBlockCheck = true
	}); err != nil {
		return err
	}
	if opErr != nil || !needBlockCheck {
		return opErr
	}

	if blocked, err := l.isEitherBlocked(ctx, senderName, targetName); err != nil {
		return l.sendNotice(ctx, sessionID, "檢查黑名單失敗，請稍後再試", true)
	} else if blocked {
		return l.sendNotice(ctx, sessionID, "因個人黑名單限制，無法邀請該玩家", true)
	}

	return l.do(ctx, func(context.Context) {
		sender, senderOK := l.sessionsByID[sessionID]
		target, targetOK := l.sessionsByID[targetID]
		if !senderOK {
			return
		}
		if !targetOK {
			l.deliver(sender, NoticeEvent{Text: "對方目前不在線上", IsError: true})
			return
		}
		l.deliver(target, InviteEvent{From: senderName, HostUsername: hostName})
		l.deliver(sender, NoticeEvent{Text: fmt.Sprintf("已邀請 %s 加入此桌", targetName)})
	})
}

func (l *Lobby) isEitherBlocked(ctx context.Context, userA, userB string) (bool, error) {
	if strings.EqualFold(userA, userB) {
		return false, nil
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	if blocked, err := l.accounts.IsBlocked(storeCtx, userB, userA); err != nil || blocked {
		return blocked, err
	}
	return l.accounts.IsBlocked(storeCtx, userA, userB)
}

func (l *Lobby) handleBlock(ctx context.Context, sessionID string, cmd BlockCommand) error {
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "用法：/block <玩家名稱>", true)
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	blockErr := l.accounts.BlockUser(storeCtx, username, cmd.Target)
	cancel()
	if blockErr != nil {
		switch {
		case errors.Is(blockErr, ErrSelfBlock):
			return l.sendNotice(ctx, sessionID, "無法將自己加入黑名單", true)
		case errors.Is(blockErr, ErrAccountNotFound):
			return l.sendNotice(ctx, sessionID, "找不到這個人!", true)
		case errors.Is(blockErr, ErrBlockLimitReached):
			return l.sendNotice(ctx, sessionID, "個人黑名單數量已達上限", true)
		default:
			return l.sendNotice(ctx, sessionID, "加入黑名單失敗", true)
		}
	}
	return l.sendNotice(ctx, sessionID, fmt.Sprintf("已將 %s 加入個人黑名單", cmd.Target), false)
}

func (l *Lobby) handleUnblock(ctx context.Context, sessionID string, cmd UnblockCommand) error {
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "用法：/unblock <玩家名稱>", true)
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	unblockErr := l.accounts.UnblockUser(storeCtx, username, cmd.Target)
	cancel()
	if unblockErr != nil {
		switch {
		case errors.Is(unblockErr, ErrNotBlocked):
			return l.sendNotice(ctx, sessionID, "該玩家不在您的黑名單中", true)
		case errors.Is(unblockErr, ErrAccountNotFound):
			return l.sendNotice(ctx, sessionID, "找不到這個人!", true)
		default:
			return l.sendNotice(ctx, sessionID, "移除黑名單失敗", true)
		}
	}
	return l.sendNotice(ctx, sessionID, fmt.Sprintf("已將 %s 移出個人黑名單", cmd.Target), false)
}

func (l *Lobby) handleBlockList(ctx context.Context, sessionID string) error {
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	blocked, listErr := l.accounts.ListBlockedUsers(storeCtx, username)
	cancel()
	if listErr != nil {
		return l.sendNotice(ctx, sessionID, "讀取個人黑名單失敗", true)
	}
	return l.do(ctx, func(context.Context) {
		if slot, ok := l.sessionsByID[sessionID]; ok {
			l.deliver(slot, BlockListEvent{Blocked: blocked})
		}
	})
}

func (l *Lobby) handleBeep(ctx context.Context, sessionID string, cmd BeepCommand) error {
	if cmd.Mode == ToggleUnknown {
		return l.sendNotice(ctx, sessionID, "用法：/beep [on|off]", true)
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	prefs, prefErr := l.accounts.GetPreferences(storeCtx, username)
	if prefErr != nil {
		return l.sendNotice(ctx, sessionID, "讀取提示音設定失敗", true)
	}

	if cmd.Mode == ToggleStatus {
		enabled := prefs.Beep.Turn || prefs.Beep.Chat || prefs.Beep.Invite || prefs.Beep.Prompt || prefs.Beep.Claim
		if enabled {
			return l.sendNotice(ctx, sessionID, "目前提示音狀態：已開啟", false)
		}
		return l.sendNotice(ctx, sessionID, "目前提示音狀態：已關閉", false)
	}

	on := cmd.Mode == ToggleOn
	prefs.Beep = BeepPrefs{Claim: on, Turn: on, Chat: on, Invite: on, Prompt: on}
	if saveErr := l.accounts.SavePreferences(storeCtx, username, prefs); saveErr != nil {
		return l.sendNotice(ctx, sessionID, "儲存提示音設定失敗", true)
	}
	if on {
		return l.sendNotice(ctx, sessionID, "已開啟提示音", false)
	}
	return l.sendNotice(ctx, sessionID, "已關閉提示音", false)
}

func (l *Lobby) handlePasswd(ctx context.Context, sessionID string) error {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		l.deliver(slot, PasswordPromptEvent{})
	}); err != nil {
		return err
	}
	return opErr
}
