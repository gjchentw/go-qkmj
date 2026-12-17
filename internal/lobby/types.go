package lobby

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// Lobby defaults aligned with architecture limits and QKMJ operational needs.
const (
	DefaultNodeName       = "qkmj-node"
	DefaultMaxOnline      = 1000
	DefaultEventBuffer    = 64
	DefaultStoreTimeout   = 3 * time.Second
	DefaultTableOpTimeout = 3 * time.Second
)

// Role identifies a strongly typed RBAC role held by an account.
type Role uint8

const (
	RoleUnknown Role = iota
	RolePlayer
	RoleModerator
	RoleAdmin
	RoleBot
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool {
	return r >= RolePlayer && r <= RoleBot
}

// String returns the canonical lowercase role identifier.
func (r Role) String() string {
	switch r {
	case RolePlayer:
		return "player"
	case RoleModerator:
		return "moderator"
	case RoleAdmin:
		return "admin"
	case RoleBot:
		return "bot"
	case RoleUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// ParseRole parses a role identifier into a Role enum.
func ParseRole(raw string) (Role, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "player":
		return RolePlayer, nil
	case "moderator":
		return RoleModerator, nil
	case "admin":
		return RoleAdmin, nil
	case "bot":
		return RoleBot, nil
	default:
		return RoleUnknown, fmt.Errorf("role %q: %w", raw, ErrInvalidRole)
	}
}

// Permission identifies a strongly typed RBAC capability checked via AccountInfo.HasPermission.
type Permission uint8

const (
	PermUnknown Permission = iota
	PermTablePlay
	PermUserKick
	PermUserBan
	PermServerAnnounce
	PermRoleAssign
)

// Valid reports whether p is a known permission.
func (p Permission) Valid() bool {
	return p >= PermTablePlay && p <= PermRoleAssign
}

// String returns the canonical permission identifier.
func (p Permission) String() string {
	switch p {
	case PermTablePlay:
		return "table:play"
	case PermUserKick:
		return "user:kick"
	case PermUserBan:
		return "user:ban"
	case PermServerAnnounce:
		return "server:announce"
	case PermRoleAssign:
		return "role:assign"
	case PermUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

func roleHasPermission(r Role, p Permission) bool {
	switch r {
	case RolePlayer, RoleBot:
		return p == PermTablePlay
	case RoleModerator:
		switch p {
		case PermTablePlay, PermUserKick, PermUserBan, PermServerAnnounce:
			return true
		case PermUnknown, PermRoleAssign:
			return false
		default:
			return false
		}
	case RoleAdmin:
		return p.Valid()
	case RoleUnknown:
		return false
	default:
		return false
	}
}

// Position identifies a logged-in player's current placement within the node lobby.
type Position uint8

const (
	PositionUnknown Position = iota
	PositionIdle
	PositionHost
	PositionMember
)

// Valid reports whether p is a valid Position.
func (p Position) Valid() bool {
	return p >= PositionIdle && p <= PositionMember
}

// String returns a human-readable identifier for p.
func (p Position) String() string {
	switch p {
	case PositionIdle:
		return "idle"
	case PositionHost:
		return "host"
	case PositionMember:
		return "member"
	case PositionUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// DisconnectReason explains why a ClientSession was terminated by the Lobby.
type DisconnectReason uint8

const (
	DisconnectUnknown DisconnectReason = iota
	DisconnectQuit
	DisconnectClientClosed
	DisconnectDuplicateLogin
	DisconnectKicked
	DisconnectBanned
	DisconnectSlowConsumer
	DisconnectServerShutdown
)

// Valid reports whether r is a valid DisconnectReason.
func (r DisconnectReason) Valid() bool {
	return r >= DisconnectQuit && r <= DisconnectServerShutdown
}

// String returns the canonical identifier for r.
func (r DisconnectReason) String() string {
	switch r {
	case DisconnectQuit:
		return "quit"
	case DisconnectClientClosed:
		return "client_closed"
	case DisconnectDuplicateLogin:
		return "duplicate_login"
	case DisconnectKicked:
		return "kicked"
	case DisconnectBanned:
		return "banned"
	case DisconnectSlowConsumer:
		return "slow_consumer"
	case DisconnectServerShutdown:
		return "server_shutdown"
	case DisconnectUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// ToggleMode represents tri-state command toggles (status query, enable, disable).
type ToggleMode uint8

const (
	ToggleUnknown ToggleMode = iota
	ToggleStatus
	ToggleOn
	ToggleOff
)

// Valid reports whether m is a valid ToggleMode.
func (m ToggleMode) Valid() bool {
	return m >= ToggleStatus && m <= ToggleOff
}

// String returns the canonical identifier for m.
func (m ToggleMode) String() string {
	switch m {
	case ToggleStatus:
		return "status"
	case ToggleOn:
		return "on"
	case ToggleOff:
		return "off"
	case ToggleUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// AccountInfo is the lobby's public-safe snapshot of a player or built-in bot account.
type AccountInfo struct {
	ID             int64
	Username       string
	Balance        int64
	Exp            int64
	VIPLevel       rules.VIPLevel
	GamesPlayed    int64
	SelfDrawWins   int64
	DiscardWins    int64
	DealIns        int64
	Draws          int64
	AbandonedHands int64
	LoginCount     int64
	LastLoginAt    *time.Time
	LastNodeName   string
	CreatedAt      time.Time
	Roles          []Role
}

// HasRole reports whether the account holds role r.
func (a AccountInfo) HasRole(r Role) bool {
	return slices.Contains(a.Roles, r)
}

// HasPermission reports whether any role on the account grants permission p.
func (a AccountInfo) HasPermission(p Permission) bool {
	if !p.Valid() {
		return false
	}
	for _, r := range a.Roles {
		if roleHasPermission(r, p) {
			return true
		}
	}
	return false
}

// IsBot reports whether the account is a built-in AI bot account.
func (a AccountInfo) IsBot() bool {
	return a.HasRole(RoleBot)
}

// AccountRank captures global balance rank among accounts with >= 16 played games.
type AccountRank struct {
	Qualified bool
	Rank      int64
	Total     int64
}

// AuthOutcome combines an authenticated account with QKMJ 0.95p4 login relief details and persisted preferences.
type AuthOutcome struct {
	Account       AccountInfo
	ReliefGranted bool
	ExpPenalty    int64
	OldVIPLevel   rules.VIPLevel
	NewVIPLevel   rules.VIPLevel
	Preferences   UserPreferences
}

// BeepPrefs stores per-event sound alert toggles.
type BeepPrefs struct {
	Claim  bool
	Turn   bool
	Chat   bool
	Invite bool
	Prompt bool
}

// TileColorPrefs stores per-suit/category color overrides.
type TileColorPrefs struct {
	Back   string
	Wan    string
	Suo    string
	Tong   string
	Wind   string
	Dragon string
}

// DisplayPrefs stores terminal rendering settings.
type DisplayPrefs struct {
	ColorLevel     string
	AmbiguousWidth string
	ASCIIBorders   bool
}

// UserPreferences stores server-persisted user preferences.
type UserPreferences struct {
	DefaultNote  string
	Beep         BeepPrefs
	TileColors   TileColorPrefs
	Display      DisplayPrefs
	FunctionKeys map[string]string
}

// TableListing summarizes an active table in the node's lobby registry.
type TableListing struct {
	TableID      string
	HostUsername string
	Note         string
	Base         int
	PerFan       int
	State        table.State
	SeatedCount  int
	MaxSeats     int
	HasPassword  bool
	Muted        bool
}

// Summary is a point-in-time snapshot of the node's Lobby Actor.
type Summary struct {
	NodeName    string
	OnlineCount int
	TableCount  int
	Tables      []TableListing
}

// ClientSession is the read-only handle returned to an authenticated caller (TUI / adapter).
type ClientSession struct {
	id       string
	username string
	events   <-chan Event
}

func newClientSession(id, username string, events <-chan Event) *ClientSession {
	return &ClientSession{
		id:       id,
		username: username,
		events:   events,
	}
}

// ID returns the unique immutable session identifier.
func (s *ClientSession) ID() string { return s.id }

// Username returns the authenticated account's canonical username.
func (s *ClientSession) Username() string { return s.username }

// Events returns the bounded read-only stream of strongly typed lobby events for this session.
func (s *ClientSession) Events() <-chan Event { return s.events }

type lobbyConfig struct {
	nodeName       string
	maxOnline      int
	eventBuffer    int
	storeTimeout   time.Duration
	tableOpTimeout time.Duration
	handSettler    table.HandSettler
	botFactory     table.BotFactory
	botRelief      table.BotReliefGranter
	blockChecker   table.BlockChecker
	tableOpts      []table.Option
	shutdownFn     func()
	clock          func() time.Time
	rngFactory     func() rand.Source
	metrics        *metrics.Registry
	logger         *slog.Logger
}

// Option configures a Lobby instance with construction-time validation.
type Option func(*lobbyConfig) error

// WithNodeName sets the human-readable node name displayed in lobby summaries and passed to tables.
func WithNodeName(name string) Option {
	return func(c *lobbyConfig) error {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return fmt.Errorf("node name must not be empty: %w", ErrInvalidConfig)
		}
		c.nodeName = trimmed
		return nil
	}
}

// WithMaxOnline configures the maximum concurrent authenticated sessions allowed on this node.
func WithMaxOnline(n int) Option {
	return func(c *lobbyConfig) error {
		if n <= 0 {
			return fmt.Errorf("max online %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.maxOnline = n
		return nil
	}
}

// WithEventBuffer sets the bounded per-session lobby event channel capacity.
func WithEventBuffer(n int) Option {
	return func(c *lobbyConfig) error {
		if n <= 0 {
			return fmt.Errorf("event buffer %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.eventBuffer = n
		return nil
	}
}

// WithStoreTimeout sets the per-call timeout applied to AccountStore calls.
func WithStoreTimeout(d time.Duration) Option {
	return func(c *lobbyConfig) error {
		if d <= 0 {
			return fmt.Errorf("store timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.storeTimeout = d
		return nil
	}
}

// WithTableOpTimeout sets the per-call timeout applied to Table Actor commands invoked by Lobby.
func WithTableOpTimeout(d time.Duration) Option {
	return func(c *lobbyConfig) error {
		if d <= 0 {
			return fmt.Errorf("table op timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.tableOpTimeout = d
		return nil
	}
}

// WithHandSettler injects the persistence port forwarded to every created Table.
func WithHandSettler(settler table.HandSettler) Option {
	return func(c *lobbyConfig) error {
		c.handSettler = settler
		return nil
	}
}

// WithBotFactory injects the optional AI bot pool forwarded to every created Table.
func WithBotFactory(factory table.BotFactory) Option {
	return func(c *lobbyConfig) error {
		c.botFactory = factory
		return nil
	}
}

// WithBotReliefGranter injects the optional AI bot relief port forwarded to every created Table.
func WithBotReliefGranter(granter table.BotReliefGranter) Option {
	return func(c *lobbyConfig) error {
		if granter == nil {
			return fmt.Errorf("bot relief granter must not be nil: %w", ErrInvalidConfig)
		}
		c.botRelief = granter
		return nil
	}
}

// WithBlockChecker injects the optional personal blocklist port forwarded to every created Table.
func WithBlockChecker(checker table.BlockChecker) Option {
	return func(c *lobbyConfig) error {
		c.blockChecker = checker
		return nil
	}
}

// WithTableOptions appends extra table.Option values forwarded when creating each new Table.
func WithTableOptions(opts ...table.Option) Option {
	return func(c *lobbyConfig) error {
		c.tableOpts = append(c.tableOpts, opts...)
		return nil
	}
}

// WithShutdownFunc registers the callback invoked when an admin executes /shutdown.
func WithShutdownFunc(fn func()) Option {
	return func(c *lobbyConfig) error {
		c.shutdownFn = fn
		return nil
	}
}

// WithClock injects a deterministic clock function for tests and timestamps.
func WithClock(clock func() time.Time) Option {
	return func(c *lobbyConfig) error {
		if clock == nil {
			return fmt.Errorf("clock must not be nil: %w", ErrInvalidConfig)
		}
		c.clock = clock
		return nil
	}
}

// WithRNGFactory injects a per-table rand.Source constructor for deterministic table shuffling.
func WithRNGFactory(fn func() rand.Source) Option {
	return func(c *lobbyConfig) error {
		if fn == nil {
			return fmt.Errorf("rng factory must not be nil: %w", ErrInvalidConfig)
		}
		c.rngFactory = fn
		return nil
	}
}

// WithMetrics injects an optional Prometheus metrics registry (nil disables recording).
func WithMetrics(reg *metrics.Registry) Option {
	return func(c *lobbyConfig) error {
		c.metrics = reg
		return nil
	}
}

// WithLogger injects a structured logger for operational diagnostics.
func WithLogger(logger *slog.Logger) Option {
	return func(c *lobbyConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

func applyOptions(opts ...Option) (lobbyConfig, error) {
	cfg := lobbyConfig{
		nodeName:       DefaultNodeName,
		maxOnline:      DefaultMaxOnline,
		eventBuffer:    DefaultEventBuffer,
		storeTimeout:   DefaultStoreTimeout,
		tableOpTimeout: DefaultTableOpTimeout,
		clock:          time.Now,
		logger:         slog.Default(),
	}
	for _, opt := range opts {
		if opt == nil {
			return lobbyConfig{}, fmt.Errorf("nil lobby option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return lobbyConfig{}, err
		}
	}
	return cfg, nil
}
