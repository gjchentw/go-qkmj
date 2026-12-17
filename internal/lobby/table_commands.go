package lobby

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func (l *Lobby) dispatchTableOrQueryCommand(ctx context.Context, sessionID string, cmd Command) error {
	switch c := cmd.(type) {
	case ServCommand:
		return l.handleServ(ctx, sessionID, c)
	case JoinCommand:
		return l.handleJoin(ctx, sessionID, c)
	case LeaveCommand:
		return l.handleLeave(ctx, sessionID)
	case KickCommand:
		return l.handleKick(ctx, sessionID, c)
	case NoteCommand:
		return l.handleNote(ctx, sessionID, c)
	case MuteCommand:
		return l.handleMute(ctx, sessionID, c)
	case AddBotCommand:
		return l.handleAddBot(ctx, sessionID)
	case RemoveBotCommand:
		return l.handleRemoveBot(ctx, sessionID, c)
	default:
		return l.dispatchQueryCommand(ctx, sessionID, cmd)
	}
}

func (l *Lobby) handleServ(ctx context.Context, sessionID string, cmd ServCommand) error {
	if cmd.InvalidStakes != "" {
		return l.sendNotice(ctx, sessionID, "底／台格式無效，用法：/serv [底/台] [密碼] 或 /serv <底> <台> [密碼]", true)
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	freshAcc, hasFresh := l.fetchFreshAccount(ctx, username)

	base, perFan := rules.MinTableBase, rules.MinTablePerFan
	if cmd.HasCustomStakes {
		base, perFan = cmd.Base, cmd.PerFan
	}

	var (
		opErr   error
		created *tableEntry
	)
	if err := l.do(ctx, func(actorCtx context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if hasFresh {
			slot.account.Balance = freshAcc.Balance
			slot.account.Exp = freshAcc.Exp
			slot.account.VIPLevel = freshAcc.VIPLevel
			slot.account.Roles = slices.Clone(freshAcc.Roles)
		}
		if slot.position != PositionIdle {
			l.deliver(slot, NoticeEvent{Text: "請先離開此桌", IsError: true})
			return
		}

		isAdmin := slot.account.HasRole(RoleAdmin)
		if stakesErr := rules.ValidateServeStakes(slot.account.VIPLevel, isAdmin, base, perFan); stakesErr != nil {
			l.deliver(slot, NoticeEvent{
				Text:    formatServeStakesError(slot.account.VIPLevel, isAdmin, base, perFan, stakesErr),
				IsError: true,
			})
			return
		}

		l.nextTableSeq++
		tableID := fmt.Sprintf("%s-%s-tbl-%d", l.nodeName, l.bootID, l.nextTableSeq)
		opts := l.buildTableOptions(slot.note, cmd.Password, base, perFan)
		hostID := table.PlayerIdentity{
			Username: slot.username,
			Balance:  int(slot.account.Balance),
			IsBot:    false,
		}
		tbl, hostSess, err := table.NewTable(actorCtx, tableID, hostID, l.rngFactory(), opts...)
		if err != nil {
			l.deliver(slot, NoticeEvent{Text: "開桌失敗，請稍後再試", IsError: true})
			return
		}

		entry := &tableEntry{
			id:           tableID,
			hostUsername: slot.username,
			hostLower:    slot.lower,
			tbl:          tbl,
		}
		l.tablesByID[tableID] = entry
		l.tablesByHost[slot.lower] = entry
		slot.position = PositionHost
		slot.tableID = tableID
		slot.hostLower = slot.lower
		slot.seat = hostSess.Seat()
		created = entry

		sum := table.Summary{
			TableID:      tableID,
			NodeName:     l.nodeName,
			State:        table.StateOpen,
			HostUsername: slot.username,
			Note:         slot.note,
			Base:         base,
			PerFan:       perFan,
			HasPassword:  cmd.Password != "",
			Seats: []table.SeatSummary{{
				Seat:     hostSess.Seat(),
				Username: slot.username,
				Balance:  int(slot.account.Balance),
				IsHost:   true,
			}},
		}
		l.deliver(slot, TableAttachedEvent{
			TableID:       tableID,
			HostUsername:  slot.username,
			Seat:          hostSess.Seat(),
			Table:         tbl,
			PlayerSession: hostSess,
			Summary:       sum,
		})
		l.deliver(slot, NoticeEvent{
			Text: fmt.Sprintf("開桌: 底/台 %d/%d｜您已建立新桌，目前人數 1 人，可使用 /who 查詢本桌清單，/leave 關桌，/kick 踢人，/note 設定附註", base, perFan),
		})
	}); err != nil {
		return err
	}
	if created != nil {
		l.spawnTableWatcher(ctx, created)
	}
	return opErr
}

func formatServeStakesError(level rules.VIPLevel, isAdmin bool, base, perFan int, err error) string {
	if errors.Is(err, rules.ErrStakesBelowMinimum) {
		return fmt.Sprintf("底／台不得低於 %d/%d", rules.MinTableBase, rules.MinTablePerFan)
	}
	maxBase, maxPerFan := rules.ServeStakesCap(level, isAdmin)
	tierName := level.Name()
	if isAdmin {
		tierName = "管理者"
	}
	return fmt.Sprintf("您的等級（%s）底／台上限為 %d/%d，無法開設 %d/%d 牌桌", tierName, maxBase, maxPerFan, base, perFan)
}

func (l *Lobby) fetchFreshAccount(ctx context.Context, username string) (AccountInfo, bool) {
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	acc, err := l.accounts.GetAccount(storeCtx, username)
	if err != nil {
		return AccountInfo{}, false
	}
	return acc, true
}

func (l *Lobby) buildTableOptions(note, password string, base, perFan int) []table.Option {
	opts := make([]table.Option, 0, len(l.tableOpts)+9)
	opts = append(opts,
		table.WithNodeName(l.nodeName),
		table.WithNote(note),
		table.WithPassword(password),
		table.WithStakes(base, perFan),
		table.WithClock(l.clock),
	)
	if l.logger != nil {
		opts = append(opts, table.WithLogger(l.logger))
	}
	if l.handSettler != nil {
		opts = append(opts, table.WithHandSettler(l.handSettler))
	}
	if l.botFactory != nil {
		opts = append(opts, table.WithBotFactory(l.botFactory))
	}
	if l.botRelief != nil {
		opts = append(opts, table.WithBotReliefGranter(l.botRelief))
	}
	if l.blockChecker != nil {
		opts = append(opts, table.WithBlockChecker(l.blockChecker))
	}
	if l.metrics != nil {
		opts = append(opts, table.WithMetrics(l.metrics))
	}
	opts = append(opts, l.tableOpts...)
	return opts
}

func (l *Lobby) spawnTableWatcher(ctx context.Context, entry *tableEntry) {
	reapCtx := context.WithoutCancel(ctx)
	l.tableWatchers.Go(func() {
		select {
		case <-entry.tbl.Done():
		case <-l.stopping:
			return
		}
		l.reapDissolvedTable(reapCtx, entry.id, entry.hostUsername)
	})
}

func (l *Lobby) reapDissolvedTable(ctx context.Context, tableID, hostUsername string) {
	if err := l.do(ctx, func(context.Context) {
		entry, ok := l.tablesByID[tableID]
		if !ok {
			return
		}
		delete(l.tablesByID, tableID)
		if cur, exists := l.tablesByHost[entry.hostLower]; exists && cur.id == tableID {
			delete(l.tablesByHost, entry.hostLower)
		}
		for _, slot := range l.sessionsByID {
			if slot.tableID != tableID {
				continue
			}
			reason := "開桌者已離開牌桌"
			if slot.position == PositionHost {
				reason = "您已關閉牌桌"
			}
			slot.position = PositionIdle
			slot.tableID = ""
			slot.hostLower = ""
			slot.seat = rules.SeatUnknown
			l.deliver(slot, TableDetachedEvent{
				TableID:      tableID,
				HostUsername: hostUsername,
				Reason:       reason,
			})
		}
	}); err != nil && !errors.Is(err, ErrLobbyClosed) {
		l.logger.DebugContext(ctx, "reap dissolved table failed", "table_id", tableID, "err", err)
	}
}

func (l *Lobby) handleJoin(ctx context.Context, sessionID string, cmd JoinCommand) error {
	if cmd.Host == "" {
		return l.sendNotice(ctx, sessionID, "請輸入要加入的桌長名稱", true)
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	freshAcc, hasFresh := l.fetchFreshAccount(ctx, username)

	var (
		opErr    error
		target   *tableEntry
		joinerID table.PlayerIdentity
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if hasFresh {
			slot.account.Balance = freshAcc.Balance
			slot.account.Exp = freshAcc.Exp
			slot.account.VIPLevel = freshAcc.VIPLevel
			slot.account.Roles = slices.Clone(freshAcc.Roles)
		}
		if slot.position != PositionIdle {
			l.deliver(slot, NoticeEvent{Text: "請先離開目前桌，才能加入別桌。(/Leave)", IsError: true})
			return
		}
		entry, exists := l.tablesByHost[strings.ToLower(cmd.Host)]
		if !exists {
			l.deliver(slot, NoticeEvent{Text: "查無此桌，請重新再試。（可用 /FREE 查詢空桌）", IsError: true})
			return
		}
		tableBase, tablePerFan := entry.tbl.Stakes()
		isAdmin := slot.account.HasRole(RoleAdmin)
		if !rules.CanJoinStakes(slot.account.VIPLevel, isAdmin, tableBase, tablePerFan) {
			capB, capP, _ := rules.JoinStakesCap(slot.account.VIPLevel, isAdmin)
			l.deliver(slot, NoticeEvent{
				Text: fmt.Sprintf("你的等級不夠，無法連往此桌（此桌底/台 %d/%d，你的進桌上限為 %d/%d）",
					tableBase, tablePerFan, capB, capP),
				IsError: true,
			})
			return
		}
		target = entry
		joinerID = table.PlayerIdentity{
			Username: slot.username,
			Balance:  int(slot.account.Balance),
			IsBot:    false,
		}
	}); err != nil {
		return err
	}
	if opErr != nil || target == nil {
		return opErr
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	playerSess, joinErr := target.tbl.Join(opCtx, joinerID, cmd.Password)
	var sum table.Summary
	if joinErr == nil {
		var sumErr error
		sum, sumErr = target.tbl.Summary(opCtx)
		if sumErr != nil {
			l.logger.DebugContext(opCtx, "table summary after join failed", "table_id", target.id, "err", sumErr)
		}
	}
	cancel()

	if joinErr != nil {
		return l.sendNotice(ctx, sessionID, mapJoinErrorNotice(joinErr), true)
	}
	return l.commitJoin(ctx, sessionID, target, joinerID.Username, playerSess, sum)
}

func (l *Lobby) commitJoin(
	ctx context.Context,
	sessionID string,
	target *tableEntry,
	username string,
	playerSess *table.PlayerSession,
	sum table.Summary,
) error {
	rollback := false
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok || slot.position != PositionIdle {
			rollback = true
			return
		}
		if _, exists := l.tablesByID[target.id]; !exists {
			rollback = true
			return
		}
		slot.position = PositionMember
		slot.tableID = target.id
		slot.hostLower = target.hostLower
		slot.seat = playerSess.Seat()
		l.deliver(slot, TableAttachedEvent{
			TableID:       target.id,
			HostUsername:  target.hostUsername,
			Seat:          playerSess.Seat(),
			Table:         target.tbl,
			PlayerSession: playerSess,
			Summary:       sum,
		})
	}); err != nil {
		rollback = true
	}
	if rollback {
		rbCtx, rbCancel := context.WithTimeout(context.WithoutCancel(ctx), l.tableOpTimeout)
		if rbErr := target.tbl.Leave(rbCtx, username); rbErr != nil && !errors.Is(rbErr, table.ErrTableClosed) {
			l.logger.DebugContext(rbCtx, "join rollback leave failed", "table_id", target.id, "err", rbErr)
		}
		rbCancel()
	}
	return nil
}

func mapJoinErrorNotice(err error) string {
	switch {
	case errors.Is(err, table.ErrInvalidPassword):
		return "牌桌密碼錯誤"
	case errors.Is(err, table.ErrTableFull), errors.Is(err, table.ErrNotOpen):
		return "此桌人數已滿!"
	case errors.Is(err, table.ErrKickedFromTable):
		return "您曾被踢出此桌，無法重新加入"
	case errors.Is(err, table.ErrBlockedByTableMember):
		return "因個人黑名單限制，無法加入此桌"
	case errors.Is(err, table.ErrTableClosed):
		return "查無此桌，請重新再試。（可用 /FREE 查詢空桌）"
	default:
		return "無法加入牌桌，請稍後再試"
	}
}

func (l *Lobby) handleLeave(ctx context.Context, sessionID string) error {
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
		if slot.position == PositionIdle || slot.tableID == "" {
			return
		}
		entry, exists := l.tablesByID[slot.tableID]
		tableID := slot.tableID
		hostName := slot.username
		if exists {
			tbl = entry.tbl
			hostName = entry.hostUsername
		}
		reason := "您已離開牌桌"
		if slot.position == PositionHost {
			reason = "您已關閉牌桌"
		}
		username = slot.username
		slot.position = PositionIdle
		slot.tableID = ""
		slot.hostLower = ""
		slot.seat = rules.SeatUnknown
		l.deliver(slot, TableDetachedEvent{
			TableID:      tableID,
			HostUsername: hostName,
			Reason:       reason,
		})
	}); err != nil {
		return err
	}
	if opErr != nil || tbl == nil {
		return opErr
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	defer cancel()
	if err := tbl.Leave(opCtx, username); err != nil && !errors.Is(err, table.ErrTableClosed) && !errors.Is(err, table.ErrNotSeated) {
		l.logger.DebugContext(opCtx, "table leave failed", "username", username, "err", err)
	}
	return nil
}

func (l *Lobby) handleKick(ctx context.Context, sessionID string, cmd KickCommand) error {
	entry, actor, ok, err := l.requireHostTable(ctx, sessionID)
	if err != nil || !ok {
		return err
	}
	if cmd.Target == "" {
		return l.sendNotice(ctx, sessionID, "要把誰踢出去呢?", true)
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	kickErr := entry.tbl.Kick(opCtx, actor, cmd.Target)
	cancel()
	if kickErr != nil {
		return l.sendNotice(ctx, sessionID, mapKickErrorNotice(kickErr), true)
	}

	targetLower := strings.ToLower(cmd.Target)
	return l.do(ctx, func(context.Context) {
		if targetSlot, online := l.sessionsByUser[targetLower]; online && targetSlot.tableID == entry.id {
			targetSlot.position = PositionIdle
			targetSlot.tableID = ""
			targetSlot.hostLower = ""
			targetSlot.seat = rules.SeatUnknown
			l.deliver(targetSlot, TableDetachedEvent{
				TableID:      entry.id,
				HostUsername: entry.hostUsername,
				Reason:       "您已被桌長踢出牌桌",
			})
		}
		if hostSlot, online := l.sessionsByID[sessionID]; online {
			l.deliver(hostSlot, NoticeEvent{Text: fmt.Sprintf("已將 %s 踢出此桌", cmd.Target)})
		}
	})
}

func mapKickErrorNotice(err error) string {
	switch {
	case errors.Is(err, table.ErrCannotKickSelf):
		return "抱歉, 自己不能踢自己"
	case errors.Is(err, table.ErrNotSeated):
		return "此桌沒有這個人"
	case errors.Is(err, table.ErrNotHost):
		return "此命令只有桌長可用"
	default:
		return "踢出玩家失敗"
	}
}

func (l *Lobby) handleNote(ctx context.Context, sessionID string, cmd NoteCommand) error {
	var (
		opErr    error
		hostTbl  *table.Table
		username string
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		slot.note = cmd.Text
		username = slot.username
		if slot.position == PositionHost {
			if entry, exists := l.tablesByID[slot.tableID]; exists {
				hostTbl = entry.tbl
			}
		}
		if cmd.Text == "" {
			l.deliver(slot, NoticeEvent{Text: "已清除牌桌附註"})
			return
		}
		l.deliver(slot, NoticeEvent{Text: "牌桌附註已設定為：" + cmd.Text})
	}); err != nil {
		return err
	}
	if opErr != nil || hostTbl == nil {
		return opErr
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	defer cancel()
	if err := hostTbl.SetNote(opCtx, username, cmd.Text); err != nil && !errors.Is(err, table.ErrTableClosed) {
		l.logger.DebugContext(opCtx, "table set note failed", "username", username, "err", err)
	}
	return nil
}

func (l *Lobby) handleMute(ctx context.Context, sessionID string, cmd MuteCommand) error {
	entry, actor, ok, err := l.requireHostTable(ctx, sessionID)
	if err != nil || !ok {
		return err
	}
	if cmd.Mode == ToggleUnknown {
		return l.sendNotice(ctx, sessionID, "用法：/mute [on|off]", true)
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	defer cancel()
	if cmd.Mode == ToggleStatus {
		sum, sumErr := entry.tbl.Summary(opCtx)
		if sumErr != nil {
			return l.sendNotice(ctx, sessionID, "無法取得牌桌靜音狀態", true)
		}
		if sum.Muted {
			return l.sendNotice(ctx, sessionID, "目前牌桌靜音狀態：已開啟", false)
		}
		return l.sendNotice(ctx, sessionID, "目前牌桌靜音狀態：已關閉", false)
	}

	muted := cmd.Mode == ToggleOn
	if err := entry.tbl.SetMuted(opCtx, actor, muted); err != nil {
		return l.sendNotice(ctx, sessionID, "更新牌桌靜音設定失敗", true)
	}
	if muted {
		return l.sendNotice(ctx, sessionID, "已開啟牌桌靜音（停用同桌聊天與 AI 幹話）", false)
	}
	return l.sendNotice(ctx, sessionID, "已關閉牌桌靜音", false)
}

func (l *Lobby) handleAddBot(ctx context.Context, sessionID string) error {
	entry, actor, ok, err := l.requireHostTable(ctx, sessionID)
	if err != nil || !ok {
		return err
	}
	if l.botFactory == nil {
		return l.sendNotice(ctx, sessionID, AINotConfiguredMessage, true)
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	seatSum, addErr := entry.tbl.AddBot(opCtx, actor)
	cancel()
	if addErr != nil {
		switch {
		case errors.Is(addErr, table.ErrBotFactoryNotConfigured), errors.Is(addErr, ErrAINotConfigured):
			return l.sendNotice(ctx, sessionID, AINotConfiguredMessage, true)
		case errors.Is(addErr, table.ErrTableFull), errors.Is(addErr, table.ErrNotOpen):
			return l.sendNotice(ctx, sessionID, "牌桌已滿或對局進行中，無法加入 AI", true)
		default:
			return l.sendNotice(ctx, sessionID, "目前無可用 AI 機器人，請稍後再試", true)
		}
	}
	return l.sendNotice(ctx, sessionID, fmt.Sprintf("已召喚 AI 玩家 %s 入座第 %d 號位", seatSum.Username, seatSum.Seat), false)
}

func (l *Lobby) handleRemoveBot(ctx context.Context, sessionID string, cmd RemoveBotCommand) error {
	entry, actor, ok, err := l.requireHostTable(ctx, sessionID)
	if err != nil || !ok {
		return err
	}
	if !cmd.Seat.Valid() {
		return l.sendNotice(ctx, sessionID, "用法：/delbot <座位編號 1-4>", true)
	}

	opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
	remErr := entry.tbl.RemoveBot(opCtx, actor, cmd.Seat)
	cancel()
	if remErr != nil {
		switch {
		case errors.Is(remErr, table.ErrNotBot):
			return l.sendNotice(ctx, sessionID, "該座位不是 AI 機器人", true)
		case errors.Is(remErr, table.ErrNotSeated):
			return l.sendNotice(ctx, sessionID, "該座位目前沒有玩家", true)
		default:
			return l.sendNotice(ctx, sessionID, "移除 AI 失敗", true)
		}
	}
	return l.sendNotice(ctx, sessionID, fmt.Sprintf("已移除第 %d 號位之 AI 機器人", cmd.Seat), false)
}

func (l *Lobby) requireHostTable(ctx context.Context, sessionID string) (entry *tableEntry, actor string, ok bool, err error) {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, exists := l.sessionsByID[sessionID]
		if !exists {
			opErr = ErrSessionNotFound
			return
		}
		if slot.position != PositionHost || slot.tableID == "" {
			l.deliver(slot, NoticeEvent{Text: "此命令只有桌長可用", IsError: true})
			return
		}
		e, found := l.tablesByID[slot.tableID]
		if !found {
			l.deliver(slot, NoticeEvent{Text: "目前不在有效牌桌內", IsError: true})
			return
		}
		entry = e
		actor = slot.username
		ok = true
	}); err != nil {
		return nil, "", false, err
	}
	return entry, actor, ok, opErr
}
