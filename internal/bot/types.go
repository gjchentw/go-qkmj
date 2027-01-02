package bot

import (
	"context"
	"fmt"
	"regexp"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

var optionKeyRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// DecisionKind classifies the non-trivial Mahjong decision requested from a DecisionPolicy.
// Zero is DecisionUnknown.
type DecisionKind uint8

const (
	DecisionUnknown DecisionKind = iota
	DecisionDiscard
	DecisionSelfDeclare
	DecisionClaim
	DecisionChowChoice
)

// Valid reports whether k is a defined DecisionKind.
func (k DecisionKind) Valid() bool {
	return k >= DecisionDiscard && k <= DecisionChowChoice
}

// String returns the canonical lowercase identifier for k.
func (k DecisionKind) String() string {
	switch k {
	case DecisionDiscard:
		return "discard"
	case DecisionSelfDeclare:
		return "self_declare"
	case DecisionClaim:
		return "claim"
	case DecisionChowChoice:
		return "chow_choice"
	case DecisionUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// BanterTriggerKind classifies public emotional milestones or human table chat
// that may prompt an AI bot to post short self-deprecating banter.
// Zero is BanterTriggerUnknown.
type BanterTriggerKind uint8

const (
	BanterTriggerUnknown BanterTriggerKind = iota
	BanterTriggerMatchStart
	BanterTriggerMeldStolen
	BanterTriggerOpponentRiichi
	BanterTriggerSelfRiichi
	BanterTriggerHandWon
	BanterTriggerHandDealtIn
	BanterTriggerHandLost
	BanterTriggerHandDraw
	BanterTriggerHumanChat
	BanterTriggerBotChat
	BanterTriggerSelfMeld
	BanterTriggerDrawSwing
)

// Valid reports whether k is a defined BanterTriggerKind.
func (k BanterTriggerKind) Valid() bool {
	return k >= BanterTriggerMatchStart && k <= BanterTriggerDrawSwing
}

// String returns the canonical lowercase identifier for k.
func (k BanterTriggerKind) String() string {
	switch k {
	case BanterTriggerMatchStart:
		return "match_start"
	case BanterTriggerMeldStolen:
		return "meld_stolen"
	case BanterTriggerOpponentRiichi:
		return "opponent_riichi"
	case BanterTriggerSelfRiichi:
		return "self_riichi"
	case BanterTriggerHandWon:
		return "hand_won"
	case BanterTriggerHandDealtIn:
		return "hand_dealt_in"
	case BanterTriggerHandLost:
		return "hand_lost"
	case BanterTriggerHandDraw:
		return "hand_draw"
	case BanterTriggerHumanChat:
		return "human_chat"
	case BanterTriggerBotChat:
		return "bot_chat"
	case BanterTriggerSelfMeld:
		return "self_meld"
	case BanterTriggerDrawSwing:
		return "draw_swing"
	case BanterTriggerUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// CandidateOption pairs a closed-set ASCII option key with its human-readable label,
// optional local feature hint, and exact rules.PlayerAction.
type CandidateOption struct {
	Key    string
	Label  string
	Hint   string
	Action rules.PlayerAction
}

// Validate checks that Key conforms to Decision API ASCII key rules and Action is structurally valid.
func (o CandidateOption) Validate() error {
	if !optionKeyRegex.MatchString(o.Key) {
		return fmt.Errorf("option key %q must match ^[A-Za-z0-9_-]{1,64}$: %w", o.Key, ErrInvalidConfig)
	}
	if err := o.Action.Validate(); err != nil {
		return fmt.Errorf("option %q action: %w", o.Key, err)
	}
	return nil
}

// DecisionRequest encapsulates the bot's legal perspective and closed-set candidate actions.
type DecisionRequest struct {
	Kind        DecisionKind
	Seat        rules.Seat
	TriggerTile rules.Tile
	State       BoardView
	Options     []CandidateOption
	PromptText  string
}

// BoardView is an immutable snapshot of everything a bot legitimately observes from its own seat.
type BoardView struct {
	Seat              rules.Seat
	RoundWind         rules.Wind
	SeatWind          rules.Wind
	Dealer            rules.Seat
	DealerStreak      int
	DrawableRemaining int
	Concealed         []rules.Tile
	LastDrawn         rules.Tile
	JustClaimedTile   rules.Tile
	OwnMelds          []rules.PublicMeld
	OwnFlowers        []rules.Tile
	SelfRiichi        bool
	PassedWin         bool
	OpponentRiichi    map[rules.Seat]bool
	PublicMelds       map[rules.Seat][]rules.PublicMeld
	PublicFlowers     map[rules.Seat][]rules.Tile
	River             []rules.DiscardRecord
	VisibleCounts     [rules.NonFlowerMax + 1]int
}

// BanterLine represents a single sanitized line inside the active table banter skit window,
// using only server-computed relative seat labels (never raw player usernames).
type BanterLine struct {
	SenderRole string
	IsSelf     bool
	Text       string
}

// BanterContext deliberately excludes concealed hand tiles, waiting tiles, and raw player usernames
// at the type level so table banter prompts can never leak hidden information or accept username injection.
type BanterContext struct {
	BotUsername        string
	Persona            Persona
	Trigger            BanterTriggerKind
	RoundWind          rules.Wind
	DealerStreak       int
	DrawableRemaining  int
	TotalFan           int
	TopFan             string
	WinHighlights      []string
	AllPayLoss         bool
	Mood               MoodSnapshot
	MoodHint           string
	EventSummary       string
	TableSnapshot      string
	RecentPublicEvents []string
	MatchStanding      string
	SenderRole         string
	HumanMessage       string
	SkitLines          []BanterLine
	RecentBanter       []BanterLine
	SeatedBots         []string
}

// Persona describes the static, friendly Taiwanese Mahjong table personality of a built-in bot.
type Persona struct {
	Username      string
	Title         string
	Background    string
	Personality   string
	SpeechStyle   string
	Examples      []string
	Talkativeness float64
}

// PersonaOverride carries optional field-level overrides for a built-in bot Persona.
// Nil fields preserve the corresponding built-in default value.
type PersonaOverride struct {
	Title         *string
	Background    *string
	Personality   *string
	SpeechStyle   *string
	Examples      *[]string
	Talkativeness *float64
}

// PersonaResolver resolves the active Persona for a bot username when a Bot is instantiated.
type PersonaResolver func(username string) Persona

// PersonaCatalog is an immutable, validated table of the 10 built-in bot personas (QKMJ0..QKMJ9)
// produced by MergePersonaOverrides.
type PersonaCatalog struct {
	byLower map[string]Persona
	ordered []Persona
}

// DecisionPolicy chooses one legal rules.PlayerAction from a closed-set DecisionRequest.
type DecisionPolicy interface {
	Decide(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error)
}

// BanterGenerator generates one optional short Traditional Chinese table chat line.
// Returning an empty string with nil error indicates the bot chose to stay silent.
type BanterGenerator interface {
	GenerateBanter(ctx context.Context, req BanterContext) (string, error)
}

// AccountLoader optionally refreshes built-in bot account balances without coupling internal/bot to internal/store.
type AccountLoader func(ctx context.Context) ([]table.PlayerIdentity, error)
