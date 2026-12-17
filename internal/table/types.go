package table

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"
	"uuid"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/rules"
)

const (
	// DefaultEventBuffer is the default bounded event queue capacity per seated Player.
	DefaultEventBuffer = 64
	// DefaultSettleTimeout is the default timeout for synchronous external calls (settlement, abandonment, blocklist).
	DefaultSettleTimeout = 5 * time.Second
	// DefaultAutoPlayDelay is the default per-step visual pacing delay for system auto-play of Riichi seats.
	DefaultAutoPlayDelay = 250 * time.Millisecond
	// MaxSeats is the fixed seat count for a Taiwan 16-tile Mahjong table.
	MaxSeats = 4
)

// State identifies the lifecycle state of a Table Actor. Zero is StateUnknown.
type State uint8

const (
	StateUnknown State = iota
	StateOpen
	StatePlaying
	StateDissolved
)

// Valid reports whether s is a defined State.
func (s State) Valid() bool {
	return s >= StateOpen && s <= StateDissolved
}

// String returns the canonical lowercase name of s.
func (s State) String() string {
	switch s {
	case StateOpen:
		return "open"
	case StatePlaying:
		return "playing"
	case StateDissolved:
		return "dissolved"
	case StateUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// LeaveReason classifies why a player left or was removed from a table. Zero is LeaveReasonUnknown.
type LeaveReason uint8

const (
	LeaveReasonUnknown LeaveReason = iota
	LeaveReasonVoluntary
	LeaveReasonKicked
	LeaveReasonDisconnected
	LeaveReasonSlowConsumer
	LeaveReasonHostLeft
	LeaveReasonTableClosed
)

// Valid reports whether r is a defined LeaveReason.
func (r LeaveReason) Valid() bool {
	return r >= LeaveReasonVoluntary && r <= LeaveReasonTableClosed
}

// String returns the canonical lowercase name of r.
func (r LeaveReason) String() string {
	switch r {
	case LeaveReasonVoluntary:
		return "voluntary"
	case LeaveReasonKicked:
		return "kicked"
	case LeaveReasonDisconnected:
		return "disconnected"
	case LeaveReasonSlowConsumer:
		return "slow_consumer"
	case LeaveReasonHostLeft:
		return "host_left"
	case LeaveReasonTableClosed:
		return "table_closed"
	case LeaveReasonUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// CountsAsAbandon reports whether leaving mid-hand for reason r counts as an abandoned hand
// for a human player. Host kicks, host-dissolved departures, and server closures never count.
func (r LeaveReason) CountsAsAbandon() bool {
	switch r {
	case LeaveReasonVoluntary, LeaveReasonDisconnected, LeaveReasonSlowConsumer:
		return true
	case LeaveReasonUnknown, LeaveReasonKicked, LeaveReasonHostLeft, LeaveReasonTableClosed:
		return false
	default:
		return false
	}
}

// PlayerIdentity describes a seated participant's immutable identity and starting balance.
type PlayerIdentity struct {
	Username string
	Balance  int
	IsBot    bool
}

// Validate checks that PlayerIdentity has a non-empty trimmed username.
func (p PlayerIdentity) Validate() error {
	if strings.TrimSpace(p.Username) == "" {
		return fmt.Errorf("username must not be empty: %w", ErrInvalidConfig)
	}
	return nil
}

// Player is the unified perspective-filtered participant interface shared symmetrically
// by the human host, human members, and AI bots.
type Player interface {
	Seat() rules.Seat
	Identity() PlayerIdentity
	Events() <-chan Event
}

// PlayerSession is the concrete Player handle returned to a seated participant (human or bot).
// Its event channel is owned and closed exclusively by the Table Actor.
type PlayerSession struct {
	seat     rules.Seat
	identity PlayerIdentity
	events   <-chan Event
}

var _ Player = (*PlayerSession)(nil)

func newPlayerSession(seat rules.Seat, identity PlayerIdentity, events <-chan Event) *PlayerSession {
	return &PlayerSession{
		seat:     seat,
		identity: identity,
		events:   events,
	}
}

// Seat returns the participant's assigned seat (Seat1..Seat4).
func (p *PlayerSession) Seat() rules.Seat { return p.seat }

// Identity returns a copy of the participant's identity metadata.
func (p *PlayerSession) Identity() PlayerIdentity { return p.identity }

// Events returns the bounded receive-only event stream for this participant.
func (p *PlayerSession) Events() <-chan Event { return p.events }

// SeatSummary describes a publicly visible seat occupant in Summary.
type SeatSummary struct {
	Seat     rules.Seat
	Username string
	Balance  int
	IsHost   bool
	IsBot    bool
}

// Summary is the publicly visible table listing and header metadata.
// It exposes HasPassword as a boolean and never reveals the password value.
type Summary struct {
	TableID      string
	NodeName     string
	HostUsername string
	Note         string
	Base         int
	PerFan       int
	Muted        bool
	HasPassword  bool
	State        State
	Seats        []SeatSummary
}

// PlayerView is a visibility-safe snapshot of the table and optional active hand
// projected strictly from ViewerSeat's perspective.
type PlayerView struct {
	Table      Summary
	ViewerSeat rules.Seat
	Hand       *rules.HandSnapshot
}

// HandIDGenerator produces the unique settlement HandID for a given tableID and 1-based hand sequence.
type HandIDGenerator func(tableID string, handSeq uint64) string

func defaultHandIDGenerator(tableID string, handSeq uint64) string {
	return fmt.Sprintf("%s-%d-%s", tableID, handSeq, uuid.NewV7())
}

type tableConfig struct {
	tableID       string
	nodeName      string
	host          PlayerIdentity
	rng           rand.Source
	note          string
	base          int
	perFan        int
	muted         bool
	password      string
	settler       HandSettler
	botFactory    BotFactory
	botRelief     BotReliefGranter
	metrics       *metrics.Registry
	blockChecker  BlockChecker
	clock         func() time.Time
	handIDGen     HandIDGenerator
	logger        *slog.Logger
	eventBuffer   int
	settleTimeout time.Duration
	autoPlayDelay time.Duration
	matchOpts     []rules.MatchOption
}

// Option configures optional Table Actor behavior with construction-time validation.
type Option func(*tableConfig) error

// WithNodeName sets the node name stamped on HandSettlement audit records.
func WithNodeName(name string) Option {
	return func(c *tableConfig) error {
		c.nodeName = strings.TrimSpace(name)
		return nil
	}
}

// WithNote sets the initial public table note shown in lobby listings.
func WithNote(note string) Option {
	return func(c *tableConfig) error {
		c.note = strings.TrimSpace(note)
		return nil
	}
}

// WithStakes sets the table's base and per-fan stakes (must be at least 500/200).
func WithStakes(base, perFan int) Option {
	return func(c *tableConfig) error {
		if base < rules.MinTableBase || perFan < rules.MinTablePerFan {
			return fmt.Errorf("stakes %d/%d below minimum %d/%d: %w",
				base, perFan, rules.MinTableBase, rules.MinTablePerFan, ErrInvalidConfig)
		}
		c.base = base
		c.perFan = perFan
		return nil
	}
}

// WithMuted configures whether table-level chat mute is enabled at table creation.
func WithMuted(muted bool) Option {
	return func(c *tableConfig) error {
		c.muted = muted
		return nil
	}
}

// WithPassword sets an optional private table password required for human joins.
func WithPassword(password string) Option {
	return func(c *tableConfig) error {
		c.password = password
		return nil
	}
}

// WithHandSettler injects the semantic persistence port for hand settlement and abandonment recording.
func WithHandSettler(settler HandSettler) Option {
	return func(c *tableConfig) error {
		c.settler = settler
		return nil
	}
}

// WithBotFactory injects the factory used when the host adds or removes AI bots.
func WithBotFactory(factory BotFactory) Option {
	return func(c *tableConfig) error {
		c.botFactory = factory
		return nil
	}
}

// WithBotReliefGranter injects the optional persistence port used to grant AI bot bankruptcy relief.
func WithBotReliefGranter(granter BotReliefGranter) Option {
	return func(c *tableConfig) error {
		if granter == nil {
			return fmt.Errorf("bot relief granter must not be nil: %w", ErrInvalidConfig)
		}
		c.botRelief = granter
		return nil
	}
}

// WithBlockChecker injects the optional personal blocklist port checked when humans join.
func WithBlockChecker(checker BlockChecker) Option {
	return func(c *tableConfig) error {
		c.blockChecker = checker
		return nil
	}
}

// WithClock overrides the clock used for thinking time and chat timestamps.
func WithClock(fn func() time.Time) Option {
	return func(c *tableConfig) error {
		if fn == nil {
			return fmt.Errorf("clock must not be nil: %w", ErrInvalidConfig)
		}
		c.clock = fn
		return nil
	}
}

// WithHandIDGenerator overrides the per-hand unique HandID generator (default uses UUIDv7).
func WithHandIDGenerator(fn HandIDGenerator) Option {
	return func(c *tableConfig) error {
		if fn == nil {
			return fmt.Errorf("hand id generator must not be nil: %w", ErrInvalidConfig)
		}
		c.handIDGen = fn
		return nil
	}
}

// WithMetrics injects an optional Prometheus metrics registry (nil disables recording).
func WithMetrics(reg *metrics.Registry) Option {
	return func(c *tableConfig) error {
		c.metrics = reg
		return nil
	}
}

// WithLogger overrides the structured logger used by the Table Actor (default is slog.Default()).
func WithLogger(logger *slog.Logger) Option {
	return func(c *tableConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// WithEventBuffer sets the bounded per-player event queue capacity.
func WithEventBuffer(size int) Option {
	return func(c *tableConfig) error {
		if size <= 0 {
			return fmt.Errorf("event buffer size %d must be positive: %w", size, ErrInvalidConfig)
		}
		c.eventBuffer = size
		return nil
	}
}

// WithSettleTimeout sets the timeout applied to external port calls (settlement, abandonment, blocklist).
func WithSettleTimeout(d time.Duration) Option {
	return func(c *tableConfig) error {
		if d <= 0 {
			return fmt.Errorf("settle timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.settleTimeout = d
		return nil
	}
}

// WithAutoPlayDelay sets the per-step visual pacing delay for system auto-play of Riichi seats.
// Passing 0 executes consecutive auto-play steps synchronously (useful for deterministic tests).
func WithAutoPlayDelay(d time.Duration) Option {
	return func(c *tableConfig) error {
		if d < 0 {
			return fmt.Errorf("auto-play delay %v must be non-negative: %w", d, ErrInvalidConfig)
		}
		c.autoPlayDelay = d
		return nil
	}
}

// WithMatchOptions forwards optional MatchOption values (e.g. stakes or deterministic test walls)
// to the underlying rules.MatchEngine.
func WithMatchOptions(opts ...rules.MatchOption) Option {
	return func(c *tableConfig) error {
		c.matchOpts = append(c.matchOpts, opts...)
		return nil
	}
}

func applyOptions(id string, host PlayerIdentity, rng rand.Source, opts ...Option) (tableConfig, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return tableConfig{}, fmt.Errorf("table id must not be empty: %w", ErrInvalidConfig)
	}
	if err := host.Validate(); err != nil {
		return tableConfig{}, fmt.Errorf("host: %w", err)
	}
	if host.IsBot {
		return tableConfig{}, fmt.Errorf("table host must be a human player: %w", ErrInvalidConfig)
	}

	cfg := tableConfig{
		tableID:       id,
		nodeName:      "local",
		host:          PlayerIdentity{Username: strings.TrimSpace(host.Username), Balance: host.Balance, IsBot: false},
		rng:           rng,
		base:          rules.MinTableBase,
		perFan:        rules.MinTablePerFan,
		clock:         time.Now,
		handIDGen:     defaultHandIDGenerator,
		logger:        slog.Default(),
		eventBuffer:   DefaultEventBuffer,
		settleTimeout: DefaultSettleTimeout,
		autoPlayDelay: DefaultAutoPlayDelay,
	}
	for _, opt := range opts {
		if opt == nil {
			return tableConfig{}, fmt.Errorf("nil table option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return tableConfig{}, err
		}
	}
	cfg.matchOpts = append([]rules.MatchOption{rules.WithStakes(cfg.base, cfg.perFan)}, cfg.matchOpts...)
	return cfg, nil
}
