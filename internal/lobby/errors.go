package lobby

import (
	"errors"
	"fmt"
	"time"
)

// AINotConfiguredMessage is the user-facing Traditional Chinese notice emitted when AI bots
// are requested on a node without a configured BotFactory.
const AINotConfiguredMessage = "目前未配置 AI 功能"

// Sentinel errors returned by Lobby operations and consumer-side AccountStore adapters.
var (
	ErrInvalidConfig      = errors.New("invalid lobby configuration")
	ErrLobbyClosed        = errors.New("lobby is closed")
	ErrServerFull         = errors.New("server online capacity reached")
	ErrAlreadyOnline      = errors.New("account is already online")
	ErrSessionNotFound    = errors.New("session not found")
	ErrAccountNotFound    = errors.New("account not found")
	ErrUsernameTaken      = errors.New("username already taken")
	ErrReservedUsername   = errors.New("username prefix is reserved")
	ErrInvalidUsername    = errors.New("invalid username")
	ErrInvalidPassword    = errors.New("invalid password")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrBotLoginForbidden  = errors.New("bot account login forbidden")
	ErrAccountBanned      = errors.New("account is banned")
	ErrPermissionDenied   = errors.New("permission denied")
	ErrInvalidRole        = errors.New("invalid role")
	ErrSelfBlock          = errors.New("cannot block self")
	ErrBlockLimitReached  = errors.New("block list limit reached")
	ErrNotBlocked         = errors.New("target user is not blocked")
	ErrBlocked            = errors.New("blocked by personal blocklist")
	ErrAINotConfigured    = errors.New("ai bot factory is not configured")
)

// AccountBannedError conveys ban reason and optional expiry while matching ErrAccountBanned via errors.Is.
type AccountBannedError struct {
	Reason string
	Until  *time.Time
}

// Error implements the error interface.
func (e *AccountBannedError) Error() string {
	if e.Until != nil {
		return fmt.Sprintf("account banned until %s: %s", e.Until.UTC().Format(time.RFC3339), e.Reason)
	}
	return "account permanently banned: " + e.Reason
}

// Unwrap allows errors.Is(err, ErrAccountBanned) to match.
func (*AccountBannedError) Unwrap() error {
	return ErrAccountBanned
}
