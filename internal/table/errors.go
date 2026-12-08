package table

import "errors"

// Sentinel errors returned by Table operations.
var (
	ErrInvalidConfig           = errors.New("invalid table configuration")
	ErrTableClosed             = errors.New("table is closed or dissolved")
	ErrTableFull               = errors.New("table is full")
	ErrAlreadySeated           = errors.New("player is already seated at this table")
	ErrNotSeated               = errors.New("player is not seated at this table")
	ErrNotHost                 = errors.New("only table host may perform this action")
	ErrCannotKickSelf          = errors.New("host cannot kick self")
	ErrKickedFromTable         = errors.New("player was kicked from this table and cannot rejoin")
	ErrInvalidPassword         = errors.New("invalid table password")
	ErrBlockedByTableMember    = errors.New("blocked by personal blocklist with a seated player")
	ErrTableMuted              = errors.New("table chat is currently muted")
	ErrEmptyChat               = errors.New("chat message must not be empty")
	ErrNotOpen                 = errors.New("operation only allowed while table is open")
	ErrNotPlaying              = errors.New("operation only allowed while table is playing")
	ErrBotFactoryNotConfigured = errors.New("bot factory is not configured")
	ErrDuplicateBot            = errors.New("bot account is already seated at this table")
	ErrNotBot                  = errors.New("target seat is not occupied by a bot")
	ErrInvalidSeat             = errors.New("invalid seat")
	ErrRiichiAutoPlay          = errors.New("riichi seat is controlled by system auto-play")
)
