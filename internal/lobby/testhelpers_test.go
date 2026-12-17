package lobby

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

type fakeAccountRecord struct {
	info        AccountInfo
	password    string
	bannedUntil *time.Time
	bannedWhy   string
	prefs       UserPreferences
}

type fakeAccountStore struct {
	mu       sync.Mutex
	nextID   int64
	accounts map[string]*fakeAccountRecord
	blocks   map[string]map[string]bool
	nowFn    func() time.Time
}

func newFakeAccountStore() *fakeAccountStore {
	return &fakeAccountStore{
		nextID:   1,
		accounts: make(map[string]*fakeAccountRecord),
		blocks:   make(map[string]map[string]bool),
		nowFn:    time.Now,
	}
}

func (f *fakeAccountStore) seedAccount(username, password string, roles ...Role) AccountInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(roles) == 0 {
		roles = []Role{RolePlayer}
	}
	lower := strings.ToLower(username)
	id := f.nextID
	f.nextID++
	info := AccountInfo{
		ID:        id,
		Username:  username,
		Balance:   20000,
		CreatedAt: f.nowFn().UTC(),
		Roles:     slices.Clone(roles),
	}
	f.accounts[lower] = &fakeAccountRecord{
		info:     info,
		password: password,
		prefs: UserPreferences{
			DefaultNote: "Welcome!",
			Beep:        BeepPrefs{Turn: true, Chat: true, Invite: true, Prompt: true},
		},
	}
	return cloneAccountInfo(info)
}

func (f *fakeAccountStore) setExp(username string, exp int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rec, ok := f.accounts[strings.ToLower(username)]; ok {
		rec.info.Exp = exp
	}
}

func (f *fakeAccountStore) setVIPLevel(username string, lv rules.VIPLevel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rec, ok := f.accounts[strings.ToLower(username)]; ok {
		rec.info.VIPLevel = lv
	}
}

func cloneAccountInfo(a AccountInfo) AccountInfo {
	cp := a
	cp.Roles = slices.Clone(a.Roles)
	if a.LastLoginAt != nil {
		ts := *a.LastLoginAt
		cp.LastLoginAt = &ts
	}
	return cp
}

func (f *fakeAccountStore) GetAccount(_ context.Context, username string) (AccountInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return AccountInfo{}, ErrAccountNotFound
	}
	return cloneAccountInfo(rec.info), nil
}

func (f *fakeAccountStore) CreateAccount(_ context.Context, username, password string) (AccountInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	trimmed := strings.TrimSpace(username)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t") {
		return AccountInfo{}, ErrInvalidUsername
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "qkmj") {
		return AccountInfo{}, ErrReservedUsername
	}
	if len(password) < 8 {
		return AccountInfo{}, ErrInvalidPassword
	}
	if _, exists := f.accounts[lower]; exists {
		return AccountInfo{}, ErrUsernameTaken
	}
	id := f.nextID
	f.nextID++
	info := AccountInfo{
		ID:        id,
		Username:  trimmed,
		Balance:   20000,
		CreatedAt: f.nowFn().UTC(),
		Roles:     []Role{RolePlayer},
	}
	f.accounts[lower] = &fakeAccountRecord{
		info:     info,
		password: password,
		prefs: UserPreferences{
			DefaultNote: "Welcome!",
			Beep:        BeepPrefs{Turn: true, Chat: true, Invite: true, Prompt: true},
		},
	}
	return cloneAccountInfo(info), nil
}

func (f *fakeAccountStore) Authenticate(_ context.Context, username, password, nodeName string) (AuthOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lower := strings.ToLower(strings.TrimSpace(username))
	if strings.HasPrefix(lower, "qkmj") {
		return AuthOutcome{}, ErrBotLoginForbidden
	}
	rec, ok := f.accounts[lower]
	if !ok {
		return AuthOutcome{}, ErrAccountNotFound
	}
	if rec.info.IsBot() {
		return AuthOutcome{}, ErrBotLoginForbidden
	}
	if rec.password != password {
		return AuthOutcome{}, ErrInvalidCredentials
	}
	now := f.nowFn().UTC()
	if rec.bannedUntil != nil && rec.bannedUntil.After(now) {
		var until *time.Time
		if rec.bannedUntil.Year() < 9000 {
			ts := *rec.bannedUntil
			until = &ts
		}
		return AuthOutcome{}, &AccountBannedError{Reason: rec.bannedWhy, Until: until}
	}
	relief := false
	if rec.info.Balance < 20000 && rec.info.GamesPlayed >= 16 {
		rec.info.Balance = 20000
		relief = true
	}
	rec.info.LoginCount++
	rec.info.LastLoginAt = &now
	rec.info.LastNodeName = nodeName
	return AuthOutcome{Account: cloneAccountInfo(rec.info), ReliefGranted: relief}, nil
}

func (f *fakeAccountStore) ChangePassword(_ context.Context, username, oldPassword, newPassword string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return ErrAccountNotFound
	}
	if rec.password != oldPassword {
		return ErrInvalidCredentials
	}
	if len(newPassword) < 8 {
		return ErrInvalidPassword
	}
	rec.password = newPassword
	return nil
}

func (f *fakeAccountStore) GetAccountRank(_ context.Context, username string) (AccountRank, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return AccountRank{}, ErrAccountNotFound
	}
	if rec.info.GamesPlayed < 16 {
		return AccountRank{Qualified: false}, nil
	}
	var higher, total int64
	for _, other := range f.accounts {
		if other.info.GamesPlayed >= 16 {
			total++
			if other.info.Balance > rec.info.Balance {
				higher++
			}
		}
	}
	return AccountRank{Qualified: true, Rank: higher + 1, Total: total}, nil
}

func (f *fakeAccountStore) GetPreferences(_ context.Context, username string) (UserPreferences, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return UserPreferences{}, ErrAccountNotFound
	}
	return rec.prefs, nil
}

func (f *fakeAccountStore) SavePreferences(_ context.Context, username string, prefs UserPreferences) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.accounts[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		return ErrAccountNotFound
	}
	rec.prefs = prefs
	return nil
}

func (f *fakeAccountStore) BlockUser(_ context.Context, username, targetUsername string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ol := strings.ToLower(strings.TrimSpace(username))
	tl := strings.ToLower(strings.TrimSpace(targetUsername))
	if ol == tl {
		return ErrSelfBlock
	}
	if _, ok := f.accounts[ol]; !ok {
		return ErrAccountNotFound
	}
	if _, ok := f.accounts[tl]; !ok {
		return ErrAccountNotFound
	}
	if f.blocks[ol] == nil {
		f.blocks[ol] = make(map[string]bool)
	}
	f.blocks[ol][tl] = true
	return nil
}

func (f *fakeAccountStore) UnblockUser(_ context.Context, username, targetUsername string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	ol := strings.ToLower(strings.TrimSpace(username))
	tl := strings.ToLower(strings.TrimSpace(targetUsername))
	if _, ok := f.accounts[ol]; !ok {
		return ErrAccountNotFound
	}
	if _, ok := f.accounts[tl]; !ok {
		return ErrAccountNotFound
	}
	if !f.blocks[ol][tl] {
		return ErrNotBlocked
	}
	delete(f.blocks[ol], tl)
	return nil
}

func (f *fakeAccountStore) IsBlocked(_ context.Context, username, targetUsername string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ol := strings.ToLower(strings.TrimSpace(username))
	tl := strings.ToLower(strings.TrimSpace(targetUsername))
	return f.blocks[ol][tl], nil
}

func (f *fakeAccountStore) ListBlockedUsers(_ context.Context, username string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ol := strings.ToLower(strings.TrimSpace(username))
	if _, ok := f.accounts[ol]; !ok {
		return nil, ErrAccountNotFound
	}
	var out []string
	for tl := range f.blocks[ol] {
		if rec, ok := f.accounts[tl]; ok {
			out = append(out, rec.info.Username)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (f *fakeAccountStore) AssignRole(_ context.Context, actorUsername, targetUsername string, role Role, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	actor, ok := f.accounts[strings.ToLower(actorUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if !actor.info.HasPermission(PermRoleAssign) {
		return ErrPermissionDenied
	}
	if !role.Valid() || role == RoleBot {
		return ErrInvalidRole
	}
	target, ok := f.accounts[strings.ToLower(targetUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if target.info.IsBot() {
		return ErrInvalidRole
	}
	if !slices.Contains(target.info.Roles, role) {
		target.info.Roles = append(target.info.Roles, role)
	}
	return nil
}

func (f *fakeAccountStore) RevokeRole(_ context.Context, actorUsername, targetUsername string, role Role, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	actor, ok := f.accounts[strings.ToLower(actorUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if !actor.info.HasPermission(PermRoleAssign) {
		return ErrPermissionDenied
	}
	if !role.Valid() || role == RoleBot {
		return ErrInvalidRole
	}
	target, ok := f.accounts[strings.ToLower(targetUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	target.info.Roles = slices.DeleteFunc(target.info.Roles, func(r Role) bool { return r == role })
	return nil
}

func (f *fakeAccountStore) BanAccount(_ context.Context, actorUsername, targetUsername, reason string, until *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	actor, ok := f.accounts[strings.ToLower(actorUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if !actor.info.HasPermission(PermUserBan) {
		return ErrPermissionDenied
	}
	target, ok := f.accounts[strings.ToLower(targetUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if target.info.IsBot() {
		return ErrPermissionDenied
	}
	eff := time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	if until != nil {
		eff = until.UTC()
	}
	target.bannedUntil = &eff
	target.bannedWhy = reason
	return nil
}

func (f *fakeAccountStore) UnbanAccount(_ context.Context, actorUsername, targetUsername, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	actor, ok := f.accounts[strings.ToLower(actorUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	if !actor.info.HasPermission(PermUserBan) {
		return ErrPermissionDenied
	}
	target, ok := f.accounts[strings.ToLower(targetUsername)]
	if !ok {
		return ErrAccountNotFound
	}
	target.bannedUntil = nil
	target.bannedWhy = ""
	return nil
}

func expectEvent[T Event](t *testing.T, ch <-chan Event) T {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed before receiving %T", *new(T))
			}
			if typed, ok := ev.(T); ok {
				return typed
			}
		case <-deadline:
			t.Fatalf("timed out waiting for event %T", *new(T))
		}
	}
}

func drainEvents(ch <-chan Event) []Event {
	var out []Event
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
}

func assertChannelClosed(t *testing.T, ch <-chan Event) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for channel to close (remaining events drained: %d)", len(drainEvents(ch)))
		}
	}
}
