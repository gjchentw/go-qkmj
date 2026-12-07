package lobby

import (
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// Event is the sealed strongly typed output delivered over ClientSession.Events().
// Upper layers (internal/tui) consume these typed events without map[string]string payloads.
type Event interface {
	lobbyEvent()
}

// NoticeEvent delivers a single system notice or error prompt in Traditional Chinese.
type NoticeEvent struct {
	Text    string
	IsError bool
}

func (NoticeEvent) lobbyEvent() {}

// HelpEntry describes one user-visible command in /help output.
type HelpEntry struct {
	Command     string
	Aliases     string
	Description string
}

// HelpEvent delivers the ordered list of general user commands (never exposing admin commands).
type HelpEvent struct {
	Entries []HelpEntry
}

func (HelpEvent) lobbyEvent() {}

// PlayerListEvent delivers the sorted list of online players (/player) or idle players (/lurker).
type PlayerListEvent struct {
	Title       string
	Usernames   []string
	LurkersOnly bool
}

func (PlayerListEvent) lobbyEvent() {}

// TableListEvent delivers all tables (/table) or open tables with < 4 seats (/free).
type TableListEvent struct {
	FreeOnly bool
	Tables   []TableListing
}

func (TableListEvent) lobbyEvent() {}

// FindEvent reports the online/table/offline lookup result for /find <username>.
type FindEvent struct {
	Target       string
	Found        bool
	Online       bool
	HostUsername string
	LastLoginAt  *time.Time
}

func (FindEvent) lobbyEvent() {}

// StatEvent delivers a player's or built-in bot's account stats, global rank, and live presence (/stat).
type StatEvent struct {
	Account      AccountInfo
	Rank         AccountRank
	OnlineCount  int
	Online       bool
	HostUsername string
}

func (StatEvent) lobbyEvent() {}

// WhoEvent lists seated participants of a target table (/who).
type WhoEvent struct {
	HostUsername string
	Seats        []table.SeatSummary
}

func (WhoEvent) lobbyEvent() {}

// BlockListEvent lists canonical usernames blocked by the caller (/blocks).
type BlockListEvent struct {
	Blocked []string
}

func (BlockListEvent) lobbyEvent() {}

// WhisperEvent delivers a private message between players not sharing the same table (/msg).
type WhisperEvent struct {
	From     string
	To       string
	Message  string
	SelfCopy bool
}

func (WhisperEvent) lobbyEvent() {}

// InviteEvent notifies a player that someone invited them to join a table (/invite).
type InviteEvent struct {
	From         string
	HostUsername string
}

func (InviteEvent) lobbyEvent() {}

// BroadcastEvent delivers a server-wide announcement from an authorized moderator/admin (/broadcast).
type BroadcastEvent struct {
	From    string
	Message string
}

func (BroadcastEvent) lobbyEvent() {}

// TableAttachedEvent informs the client session that it is now seated at a Table and provides
// the table handle plus perspective-filtered PlayerSession for TUI gameplay rendering.
type TableAttachedEvent struct {
	TableID       string
	HostUsername  string
	Seat          rules.Seat
	Table         *table.Table
	PlayerSession *table.PlayerSession
	Summary       table.Summary
}

func (TableAttachedEvent) lobbyEvent() {}

// TableDetachedEvent informs the client session that it has returned to idle lobby state.
type TableDetachedEvent struct {
	TableID      string
	HostUsername string
	Reason       string
}

func (TableDetachedEvent) lobbyEvent() {}

// PasswordPromptEvent instructs the TUI shell to enter masked password-change input mode (/passwd).
type PasswordPromptEvent struct{}

func (PasswordPromptEvent) lobbyEvent() {}

// DisconnectedEvent is the terminal event emitted immediately before closing ClientSession.Events().
type DisconnectedEvent struct {
	Reason  DisconnectReason
	Message string
}

func (DisconnectedEvent) lobbyEvent() {}
