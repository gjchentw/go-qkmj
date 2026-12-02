package lobby

import (
	"context"
	"time"
)

// AccountStore is the consumer-side persistence port injected into Lobby by cmd/qkmj.
// Defining this interface in internal/lobby eliminates any compile-time dependency on internal/store.
type AccountStore interface {
	GetAccount(ctx context.Context, username string) (AccountInfo, error)
	CreateAccount(ctx context.Context, username, password string) (AccountInfo, error)
	Authenticate(ctx context.Context, username, password, nodeName string) (AuthOutcome, error)
	ChangePassword(ctx context.Context, username, oldPassword, newPassword string) error
	GetAccountRank(ctx context.Context, username string) (AccountRank, error)
	GetPreferences(ctx context.Context, username string) (UserPreferences, error)
	SavePreferences(ctx context.Context, username string, prefs UserPreferences) error
	BlockUser(ctx context.Context, username, targetUsername string) error
	UnblockUser(ctx context.Context, username, targetUsername string) error
	IsBlocked(ctx context.Context, username, targetUsername string) (bool, error)
	ListBlockedUsers(ctx context.Context, username string) ([]string, error)
	AssignRole(ctx context.Context, actorUsername, targetUsername string, role Role, reason string) error
	RevokeRole(ctx context.Context, actorUsername, targetUsername string, role Role, reason string) error
	BanAccount(ctx context.Context, actorUsername, targetUsername, reason string, until *time.Time) error
	UnbanAccount(ctx context.Context, actorUsername, targetUsername, reason string) error
}
