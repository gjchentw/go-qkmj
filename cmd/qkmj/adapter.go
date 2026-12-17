package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/store"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// storeAdapter bridges *store.Store to the consumer-side ports defined in internal/lobby and internal/table
// so core business layers never import internal/store directly.
type storeAdapter struct {
	st *store.Store
}

var (
	_ lobby.AccountStore     = (*storeAdapter)(nil)
	_ table.HandSettler      = (*storeAdapter)(nil)
	_ table.BotReliefGranter = (*storeAdapter)(nil)
	_ table.BlockChecker     = (*storeAdapter)(nil)
)

func newStoreAdapter(st *store.Store) *storeAdapter {
	return &storeAdapter{st: st}
}

func toRulesVIPLevel(level int) rules.VIPLevel {
	if level < int(rules.VIPLevelGeneral) || level > int(rules.VIPLevelGold) {
		return rules.VIPLevelGeneral
	}
	return rules.VIPLevel(level)
}

func (a *storeAdapter) GetAccount(ctx context.Context, username string) (lobby.AccountInfo, error) {
	acc, err := a.st.GetAccount(ctx, username)
	if err != nil {
		return lobby.AccountInfo{}, mapStoreError(err)
	}
	return toLobbyAccount(acc), nil
}

func (a *storeAdapter) CreateAccount(ctx context.Context, username, password string) (lobby.AccountInfo, error) {
	acc, err := a.st.CreateAccount(ctx, username, password)
	if err != nil {
		return lobby.AccountInfo{}, mapStoreError(err)
	}
	return toLobbyAccount(acc), nil
}

func (a *storeAdapter) Authenticate(ctx context.Context, username, password, nodeName string) (lobby.AuthOutcome, error) {
	res, err := a.st.Authenticate(ctx, username, password, nodeName)
	if err != nil {
		return lobby.AuthOutcome{}, mapStoreError(err)
	}
	return lobby.AuthOutcome{
		Account:       toLobbyAccount(res.Account),
		ReliefGranted: res.ReliefGranted,
		ExpPenalty:    res.ExpPenalty,
		OldVIPLevel:   toRulesVIPLevel(res.OldVIPLevel),
		NewVIPLevel:   toRulesVIPLevel(res.NewVIPLevel),
	}, nil
}

func (a *storeAdapter) ChangePassword(ctx context.Context, username, oldPassword, newPassword string) error {
	return mapStoreError(a.st.ChangePassword(ctx, username, oldPassword, newPassword))
}

func (a *storeAdapter) GetAccountRank(ctx context.Context, username string) (lobby.AccountRank, error) {
	r, err := a.st.GetAccountRank(ctx, username)
	if err != nil {
		return lobby.AccountRank{}, mapStoreError(err)
	}
	return lobby.AccountRank{
		Qualified: r.Qualified,
		Rank:      r.Rank,
		Total:     r.Total,
	}, nil
}

func (a *storeAdapter) GetPreferences(ctx context.Context, username string) (lobby.UserPreferences, error) {
	p, err := a.st.GetPreferences(ctx, username)
	if err != nil {
		return lobby.UserPreferences{}, mapStoreError(err)
	}
	return toLobbyPrefs(p), nil
}

func (a *storeAdapter) SavePreferences(ctx context.Context, username string, prefs lobby.UserPreferences) error {
	return mapStoreError(a.st.SavePreferences(ctx, username, toStorePrefs(prefs)))
}

func (a *storeAdapter) BlockUser(ctx context.Context, username, targetUsername string) error {
	return mapStoreError(a.st.BlockUser(ctx, username, targetUsername))
}

func (a *storeAdapter) UnblockUser(ctx context.Context, username, targetUsername string) error {
	return mapStoreError(a.st.UnblockUser(ctx, username, targetUsername))
}

func (a *storeAdapter) IsBlocked(ctx context.Context, username, targetUsername string) (bool, error) {
	blocked, err := a.st.IsBlocked(ctx, username, targetUsername)
	if err != nil {
		return false, mapStoreError(err)
	}
	return blocked, nil
}

func (a *storeAdapter) ListBlockedUsers(ctx context.Context, username string) ([]string, error) {
	list, err := a.st.ListBlockedUsers(ctx, username)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return list, nil
}

func (a *storeAdapter) AssignRole(ctx context.Context, actorUsername, targetUsername string, role lobby.Role, reason string) error {
	return mapStoreError(a.st.AssignRole(ctx, actorUsername, targetUsername, toStoreRole(role), reason))
}

func (a *storeAdapter) RevokeRole(ctx context.Context, actorUsername, targetUsername string, role lobby.Role, reason string) error {
	return mapStoreError(a.st.RevokeRole(ctx, actorUsername, targetUsername, toStoreRole(role), reason))
}

func (a *storeAdapter) BanAccount(ctx context.Context, actorUsername, targetUsername, reason string, until *time.Time) error {
	return mapStoreError(a.st.BanAccount(ctx, actorUsername, targetUsername, reason, until))
}

func (a *storeAdapter) UnbanAccount(ctx context.Context, actorUsername, targetUsername, reason string) error {
	return mapStoreError(a.st.UnbanAccount(ctx, actorUsername, targetUsername, reason))
}

func (a *storeAdapter) SettleHand(ctx context.Context, req table.SettlementRequest) (table.SettlementResult, error) {
	entries := make([]store.SettlementEntry, len(req.Entries))
	for i, e := range req.Entries {
		entries[i] = store.SettlementEntry{
			Username:       e.Username,
			Delta:          e.Delta,
			ExpDelta:       e.ExpDelta,
			IncrementGames: e.IncrementGames,
			SelfDrawWin:    e.SelfDrawWin,
			DiscardWin:     e.DiscardWin,
			DealIn:         e.DealIn,
			Draw:           e.Draw,
		}
	}
	res, err := a.st.SettleHand(ctx, store.HandSettlement{
		HandID:    req.HandID,
		NodeName:  req.NodeName,
		EndReason: req.EndReason,
		IsDraw:    req.IsDraw,
		Entries:   entries,
	})
	if err != nil {
		return table.SettlementResult{}, err
	}
	seats := make([]table.SettlementSeatOutcome, len(res.Seats))
	for i, s := range res.Seats {
		seats[i] = table.SettlementSeatOutcome{
			Username: s.Username,
			OldExp:   s.OldExp,
			NewExp:   s.NewExp,
			OldLevel: toRulesVIPLevel(s.OldLevel),
			NewLevel: toRulesVIPLevel(s.NewLevel),
		}
	}
	return table.SettlementResult{Seats: seats}, nil
}

func (a *storeAdapter) RecordAbandonedHand(ctx context.Context, username string) error {
	return a.st.RecordAbandonedHand(ctx, username)
}

func (a *storeAdapter) GrantBotRelief(ctx context.Context, username string) (table.BotReliefOutcome, error) {
	res, err := a.st.GrantBotRelief(ctx, username)
	if err != nil {
		return table.BotReliefOutcome{}, mapStoreError(err)
	}
	return table.BotReliefOutcome{
		Username:      res.Account.Username,
		OldBalance:    int(res.OldBalance),
		NewBalance:    int(res.Account.Balance),
		ExpPenalty:    res.ExpPenalty,
		OldLevel:      toRulesVIPLevel(res.OldVIPLevel),
		NewLevel:      toRulesVIPLevel(res.NewVIPLevel),
		ReliefGranted: res.ReliefGranted,
	}, nil
}

var storeToLobbyErrors = []struct {
	from error
	to   error
}{
	{store.ErrAccountNotFound, lobby.ErrAccountNotFound},
	{store.ErrUsernameTaken, lobby.ErrUsernameTaken},
	{store.ErrReservedUsername, lobby.ErrReservedUsername},
	{store.ErrInvalidUsername, lobby.ErrInvalidUsername},
	{store.ErrInvalidPassword, lobby.ErrInvalidPassword},
	{store.ErrInvalidCredentials, lobby.ErrInvalidCredentials},
	{store.ErrBotLoginForbidden, lobby.ErrBotLoginForbidden},
	{store.ErrAccountBanned, lobby.ErrAccountBanned},
	{store.ErrPermissionDenied, lobby.ErrPermissionDenied},
	{store.ErrInvalidRole, lobby.ErrInvalidRole},
	{store.ErrSelfBlock, lobby.ErrSelfBlock},
	{store.ErrBlockLimitReached, lobby.ErrBlockLimitReached},
	{store.ErrNotBlocked, lobby.ErrNotBlocked},
}

func mapStoreError(err error) error {
	if err == nil {
		return nil
	}
	if banned, ok := errors.AsType[*store.AccountBannedError](err); ok {
		var until *time.Time
		if banned.Until != nil {
			ts := *banned.Until
			until = &ts
		}
		return &lobby.AccountBannedError{
			Reason: banned.Reason,
			Until:  until,
		}
	}
	for _, mapping := range storeToLobbyErrors {
		if errors.Is(err, mapping.from) {
			return fmt.Errorf("%w (%s)", mapping.to, err.Error())
		}
	}
	return err
}

func toLobbyRole(r store.Role) lobby.Role {
	switch r {
	case store.RolePlayer:
		return lobby.RolePlayer
	case store.RoleModerator:
		return lobby.RoleModerator
	case store.RoleAdmin:
		return lobby.RoleAdmin
	case store.RoleBot:
		return lobby.RoleBot
	case store.RoleUnknown:
		return lobby.RoleUnknown
	default:
		return lobby.RoleUnknown
	}
}

func toStoreRole(r lobby.Role) store.Role {
	switch r {
	case lobby.RolePlayer:
		return store.RolePlayer
	case lobby.RoleModerator:
		return store.RoleModerator
	case lobby.RoleAdmin:
		return store.RoleAdmin
	case lobby.RoleBot:
		return store.RoleBot
	case lobby.RoleUnknown:
		return store.RoleUnknown
	default:
		return store.RoleUnknown
	}
}

func toLobbyAccount(acc store.Account) lobby.AccountInfo {
	roles := make([]lobby.Role, len(acc.Roles))
	for i, r := range acc.Roles {
		roles[i] = toLobbyRole(r)
	}
	var lastLogin *time.Time
	if acc.LastLoginAt != nil {
		ts := *acc.LastLoginAt
		lastLogin = &ts
	}
	return lobby.AccountInfo{
		ID:             acc.ID,
		Username:       acc.Username,
		Balance:        acc.Balance,
		Exp:            acc.Exp,
		VIPLevel:       toRulesVIPLevel(acc.VIPLevel),
		GamesPlayed:    acc.GamesPlayed,
		SelfDrawWins:   acc.SelfDrawWins,
		DiscardWins:    acc.DiscardWins,
		DealIns:        acc.DealIns,
		Draws:          acc.Draws,
		AbandonedHands: acc.AbandonedHands,
		LoginCount:     acc.LoginCount,
		LastLoginAt:    lastLogin,
		LastNodeName:   acc.LastNodeName,
		CreatedAt:      acc.CreatedAt,
		Roles:          roles,
	}
}

func toLobbyPrefs(p store.UserPreferences) lobby.UserPreferences {
	return lobby.UserPreferences{
		DefaultNote: p.DefaultNote,
		Beep: lobby.BeepPrefs{
			Claim:  p.Beep.Claim,
			Turn:   p.Beep.Turn,
			Chat:   p.Beep.Chat,
			Invite: p.Beep.Invite,
			Prompt: p.Beep.Prompt,
		},
		TileColors: lobby.TileColorPrefs{
			Back:   p.TileColors.Back,
			Wan:    p.TileColors.Wan,
			Suo:    p.TileColors.Suo,
			Tong:   p.TileColors.Tong,
			Wind:   p.TileColors.Wind,
			Dragon: p.TileColors.Dragon,
		},
		Display: lobby.DisplayPrefs{
			ColorLevel:     p.Display.ColorLevel,
			AmbiguousWidth: p.Display.AmbiguousWidth,
			ASCIIBorders:   p.Display.ASCIIBorders,
		},
		FunctionKeys: maps.Clone(p.FunctionKeys),
	}
}

func toStorePrefs(p lobby.UserPreferences) store.UserPreferences {
	return store.UserPreferences{
		DefaultNote: p.DefaultNote,
		Beep: store.BeepPrefs{
			Claim:  p.Beep.Claim,
			Turn:   p.Beep.Turn,
			Chat:   p.Beep.Chat,
			Invite: p.Beep.Invite,
			Prompt: p.Beep.Prompt,
		},
		TileColors: store.TileColorPrefs{
			Back:   p.TileColors.Back,
			Wan:    p.TileColors.Wan,
			Suo:    p.TileColors.Suo,
			Tong:   p.TileColors.Tong,
			Wind:   p.TileColors.Wind,
			Dragon: p.TileColors.Dragon,
		},
		Display: store.DisplayPrefs{
			ColorLevel:     p.Display.ColorLevel,
			AmbiguousWidth: p.Display.AmbiguousWidth,
			ASCIIBorders:   p.Display.ASCIIBorders,
		},
		FunctionKeys: maps.Clone(p.FunctionKeys),
	}
}
