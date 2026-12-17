package table

import (
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// Event is a sealed strongly-typed event delivered by a Table Actor to seated Players.
type Event interface {
	tableEvent()
}

// RulesEvent wraps a perspective-filtered rules.Event delivered to an eligible participant.
type RulesEvent struct {
	Event rules.Event
}

func (RulesEvent) tableEvent() {}

// SeatJoinedEvent announces that a participant (human or AI) has been seated at the table.
type SeatJoinedEvent struct {
	Seat        rules.Seat
	Player      PlayerIdentity
	SeatedCount int
}

func (SeatJoinedEvent) tableEvent() {}

// SeatLeftEvent announces that a participant left or was removed from the table.
type SeatLeftEvent struct {
	Seat        rules.Seat
	Username    string
	IsBot       bool
	Reason      LeaveReason
	SeatedCount int
}

func (SeatLeftEvent) tableEvent() {}

// ChatEvent announces a public in-table chat message (when the table is not muted).
type ChatEvent struct {
	Seat     rules.Seat
	Username string
	IsBot    bool
	Message  string
	SentAt   time.Time
}

func (ChatEvent) tableEvent() {}

// MutedChangedEvent announces that the host toggled table-level chat mute.
type MutedChangedEvent struct {
	Muted      bool
	ByUsername string
}

func (MutedChangedEvent) tableEvent() {}

// NoteChangedEvent announces that the host updated the table note.
type NoteChangedEvent struct {
	Note string
}

func (NoteChangedEvent) tableEvent() {}

// DissolvedEvent announces that the table has been dissolved (terminal event before channel close).
type DissolvedEvent struct {
	Reason       LeaveReason
	HostUsername string
}

func (DissolvedEvent) tableEvent() {}

// SettlementFailedEvent announces that synchronous HandSettler.SettleHand failed and the match was
// safely aborted back to Open to prevent ledger divergence.
type SettlementFailedEvent struct {
	HandID string
	Err    error
}

func (SettlementFailedEvent) tableEvent() {}

// LevelUpEvent announces that a seated player crossed one or more VIP tier thresholds
// immediately after a hand settlement persisted.
type LevelUpEvent struct {
	Seat     rules.Seat
	Username string
	OldLevel rules.VIPLevel
	NewLevel rules.VIPLevel
	NewExp   int64
}

func (LevelUpEvent) tableEvent() {}

// BotReliefEvent announces that a seated AI bot received QKMJ 0.95p4 tiered bankruptcy relief.
type BotReliefEvent struct {
	Seat       rules.Seat
	Username   string
	OldBalance int
	NewBalance int
	ExpPenalty int64
	OldLevel   rules.VIPLevel
	NewLevel   rules.VIPLevel
}

func (BotReliefEvent) tableEvent() {}
