package table

import (
	"context"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// SettlementEntry captures one seat's balance, EXP, and lifetime stat delta for a settled hand.
type SettlementEntry struct {
	Username       string
	Delta          int64
	ExpDelta       int64
	IncrementGames bool
	SelfDrawWin    bool
	DiscardWin     bool
	DealIn         bool
	Draw           bool
}

// SettlementSeatOutcome reports one seat's cumulative EXP and VIP level before and after atomic settlement.
type SettlementSeatOutcome struct {
	Username string
	OldExp   int64
	NewExp   int64
	OldLevel rules.VIPLevel
	NewLevel rules.VIPLevel
}

// SettlementResult carries per-seat EXP and VIP level transitions returned by HandSettler.SettleHand.
type SettlementResult struct {
	Seats []SettlementSeatOutcome
}

// SettlementRequest is the consumer-side payload sent to HandSettler.SettleHand.
type SettlementRequest struct {
	HandID    string
	NodeName  string
	EndReason string
	IsDraw    bool
	Entries   []SettlementEntry
}

// HandSettler is the consumer-side persistence port for atomic hand settlement and abandonment tracking.
type HandSettler interface {
	SettleHand(ctx context.Context, req SettlementRequest) (SettlementResult, error)
	RecordAbandonedHand(ctx context.Context, username string) error
}

// ActionSubmitter is the narrow public command interface supplied to AI bots so bots interact
// strictly through the same rules action channel as human players.
type ActionSubmitter interface {
	SubmitAction(ctx context.Context, action rules.PlayerAction) error
}

// ChatSubmitter is the narrow public chat interface optionally used by AI bots to post
// public in-table banter subject to table mute governance.
type ChatSubmitter interface {
	SendChat(ctx context.Context, username, message string) error
}

// SummaryReader is the narrow read-only summary interface optionally used by AI bots
// on startup to synchronize already-seated participants without replaying historical join events.
type SummaryReader interface {
	Summary(ctx context.Context) (Summary, error)
}

// BotHandle represents a single acquired AI bot participant lifecycle managed by a table.
type BotHandle interface {
	Identity() PlayerIdentity
	Start(player Player, submitter ActionSubmitter)
	Stop()
}

// BotFactory is the consumer-side port used to acquire and release AI bot participants
// from the node's built-in bot pool without duplicating seated accounts.
type BotFactory interface {
	AcquireBot(ctx context.Context, tableID string, excludeUsernames []string) (BotHandle, error)
	ReleaseBot(bot BotHandle)
}

// BlockChecker is the optional consumer-side port used to enforce personal blocklists on join.
type BlockChecker interface {
	IsBlocked(ctx context.Context, blockerUsername, blockedUsername string) (bool, error)
}

// BotReliefOutcome reports the result of an atomic AI bot relief check.
type BotReliefOutcome struct {
	Username      string
	OldBalance    int
	NewBalance    int
	ExpPenalty    int64
	OldLevel      rules.VIPLevel
	NewLevel      rules.VIPLevel
	ReliefGranted bool
}

// BotReliefGranter is the optional consumer-side port used to grant QKMJ 95p3+ bankruptcy relief
// to built-in AI bot accounts when summoned or after completing a full 4-round cycle.
type BotReliefGranter interface {
	GrantBotRelief(ctx context.Context, username string) (BotReliefOutcome, error)
}
