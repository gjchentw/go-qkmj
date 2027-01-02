package bot

import (
	"context"
	crand "crypto/rand"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gjchentw/go-qkmj/internal/table"
)

// DefaultMaxBots is the default maximum number of concurrent AI bots allowed across a node (QKMJ0..QKMJ9).
const DefaultMaxBots = 10

type poolConfig struct {
	accountLoader   AccountLoader
	personaResolver PersonaResolver
	botOpts         []Option
	rng             rand.Source
	maxActive       int
	logger          *slog.Logger
}

// PoolOption configures a bot Pool with construction-time validation.
type PoolOption func(*poolConfig) error

// WithAccountLoader injects an optional balance refresh callback invoked on AcquireBot
// (outside the pool mutex) without coupling internal/bot to internal/store.
func WithAccountLoader(loader AccountLoader) PoolOption {
	return func(c *poolConfig) error {
		c.accountLoader = loader
		return nil
	}
}

// WithPersonaResolver injects a dynamic persona lookup invoked on every AcquireBot
// (outside the pool mutex) so external persona overrides take effect without restarting.
func WithPersonaResolver(resolver PersonaResolver) PoolOption {
	return func(c *poolConfig) error {
		if resolver == nil {
			return fmt.Errorf("persona resolver must not be nil: %w", ErrInvalidConfig)
		}
		c.personaResolver = resolver
		return nil
	}
}

// WithPoolBotOptions appends Bot Option values applied to every Bot spawned by the Pool.
func WithPoolBotOptions(opts ...Option) PoolOption {
	return func(c *poolConfig) error {
		for _, opt := range opts {
			if opt == nil {
				return fmt.Errorf("nil bot option in pool: %w", ErrInvalidConfig)
			}
			c.botOpts = append(c.botOpts, opt)
		}
		return nil
	}
}

// WithPoolRNG injects a rand.Source used to uniformly pick among unoccupied AI bot accounts.
func WithPoolRNG(src rand.Source) PoolOption {
	return func(c *poolConfig) error {
		if src == nil {
			return fmt.Errorf("pool rng source must not be nil: %w", ErrInvalidConfig)
		}
		c.rng = src
		return nil
	}
}

// WithMaxActiveBots caps how many AI bots may be simultaneously checked out of the pool
// while preserving random selection across all configured bot accounts.
func WithMaxActiveBots(limit int) PoolOption {
	return func(c *poolConfig) error {
		if limit <= 0 {
			return fmt.Errorf("max active bots %d must be positive: %w", limit, ErrInvalidConfig)
		}
		c.maxActive = limit
		return nil
	}
}

// WithPoolLogger injects a structured logger for pool diagnostics.
func WithPoolLogger(logger *slog.Logger) PoolOption {
	return func(c *poolConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// Pool manages the bounded pool of built-in QKMJ0..QKMJ9 AI bot accounts
// and implements table.BotFactory without ever duplicating seated accounts.
type Pool struct {
	policy          DecisionPolicy
	accountLoader   AccountLoader
	personaResolver PersonaResolver
	botOpts         []Option
	maxActive       int
	logger          *slog.Logger

	mu       sync.Mutex
	accounts []table.PlayerIdentity
	inUse    map[string]bool
	rng      *rand.Rand
}

var _ table.BotFactory = (*Pool)(nil)

// NewPool validates bot accounts and decision policy and returns a ready table.BotFactory.
func NewPool(accounts []table.PlayerIdentity, policy DecisionPolicy, opts ...PoolOption) (*Pool, error) {
	if len(accounts) == 0 {
		return nil, fmt.Errorf("bot pool requires at least one account: %w", ErrInvalidConfig)
	}
	if policy == nil {
		return nil, fmt.Errorf("decision policy must not be nil: %w", ErrInvalidConfig)
	}

	cfg := poolConfig{
		logger: slog.Default(),
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil pool option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}

	seen := make(map[string]bool, len(accounts))
	cleaned := make([]table.PlayerIdentity, 0, len(accounts))
	for _, acc := range accounts {
		if err := acc.Validate(); err != nil {
			return nil, fmt.Errorf("pool account: %w: %w", err, ErrInvalidConfig)
		}
		acc.Username = strings.TrimSpace(acc.Username)
		acc.IsBot = true
		lower := strings.ToLower(acc.Username)
		if seen[lower] {
			return nil, fmt.Errorf("duplicate bot account %q: %w", acc.Username, ErrInvalidConfig)
		}
		seen[lower] = true
		cleaned = append(cleaned, acc)
	}

	maxActive := cfg.maxActive
	if maxActive == 0 {
		maxActive = len(cleaned)
	} else if maxActive > len(cleaned) {
		return nil, fmt.Errorf("max active bots %d exceeds pool size %d: %w", maxActive, len(cleaned), ErrInvalidConfig)
	}

	rngSrc := cfg.rng
	if rngSrc == nil {
		rngSrc = defaultCryptoSeededPoolRNG()
	}

	return &Pool{
		policy:          policy,
		accountLoader:   cfg.accountLoader,
		personaResolver: cfg.personaResolver,
		botOpts:         slices.Clone(cfg.botOpts),
		maxActive:       maxActive,
		logger:          cfg.logger,
		accounts:        cleaned,
		inUse:           make(map[string]bool, len(cleaned)),
		//nolint:gosec // Non-cryptographic RNG for random free bot selection; seeded via crypto/rand by default and injectable for tests.
		rng: rand.New(rngSrc),
	}, nil
}

func defaultCryptoSeededPoolRNG() rand.Source {
	var seed [32]byte
	if _, err := crand.Read(seed[:]); err != nil {
		now := uint64(time.Now().UnixNano())
		return rand.NewPCG(now, now^0x9e3779b97f4a7c15)
	}
	return rand.NewChaCha8(seed)
}

// NewGooglePool constructs a single shared GoogleClient (requiring a non-empty GEMINI_API_KEY)
// and wires it as DecisionPolicy (and BanterGenerator when ChatEnabled() is true) for a Pool
// of built-in bot accounts.
func NewGooglePool(
	apiKey string,
	accounts []table.PlayerIdentity,
	googleOpts []GoogleOption,
	poolOpts ...PoolOption,
) (*Pool, *GoogleClient, error) {
	client, err := NewGoogleClient(apiKey, googleOpts...)
	if err != nil {
		return nil, nil, err
	}
	mergedPoolOpts := make([]PoolOption, 0, 1+len(poolOpts))
	if client.ChatEnabled() {
		mergedPoolOpts = append(mergedPoolOpts, WithPoolBotOptions(WithBanterGenerator(client)))
	}
	mergedPoolOpts = append(mergedPoolOpts, poolOpts...)

	pool, err := NewPool(accounts, client, mergedPoolOpts...)
	if err != nil {
		return nil, nil, err
	}
	return pool, client, nil
}

// AcquireBot reserves a random unoccupied, non-excluded AI bot account and returns a fresh Bot handle.
func (p *Pool) AcquireBot(ctx context.Context, _ string, excludeUsernames []string) (table.BotHandle, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// Refresh balances outside the mutex so I/O never blocks concurrent pool operations.
	refreshed := p.loadRefreshedBalances(ctx)
	excluded := buildExclusionSet(excludeUsernames)

	chosen, chosenKey, ok := p.reserveAccount(refreshed, excluded)
	if !ok {
		return nil, ErrNoAvailableBot
	}

	botOpts := p.botOpts
	if p.personaResolver != nil {
		botOpts = make([]Option, len(p.botOpts), len(p.botOpts)+1)
		copy(botOpts, p.botOpts)
		botOpts = append(botOpts, WithPersona(p.personaResolver(chosen.Username)))
	}

	botHandle, err := NewBot(chosen, p.policy, botOpts...)
	if err != nil {
		p.mu.Lock()
		delete(p.inUse, chosenKey)
		p.mu.Unlock()
		return nil, err
	}
	return botHandle, nil
}

func (p *Pool) loadRefreshedBalances(ctx context.Context) map[string]int {
	if p.accountLoader == nil {
		return nil
	}
	latest, err := p.accountLoader(ctx)
	if err != nil {
		p.logger.WarnContext(ctx, "refresh bot account balances failed, using cached values", "err", err)
		return nil
	}
	refreshed := make(map[string]int, len(latest))
	for _, acc := range latest {
		refreshed[strings.ToLower(strings.TrimSpace(acc.Username))] = acc.Balance
	}
	return refreshed
}

func buildExclusionSet(usernames []string) map[string]bool {
	excluded := make(map[string]bool, len(usernames))
	for _, u := range usernames {
		if trimmed := strings.ToLower(strings.TrimSpace(u)); trimmed != "" {
			excluded[trimmed] = true
		}
	}
	return excluded
}

func (p *Pool) reserveAccount(refreshed map[string]int, excluded map[string]bool) (chosen table.PlayerIdentity, key string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.inUse) >= p.maxActive {
		return table.PlayerIdentity{}, "", false
	}
	if refreshed != nil {
		for i := range p.accounts {
			if bal, exists := refreshed[strings.ToLower(p.accounts[i].Username)]; exists {
				p.accounts[i].Balance = bal
			}
		}
	}
	candidates := make([]table.PlayerIdentity, 0, len(p.accounts))
	for _, acc := range p.accounts {
		lower := strings.ToLower(acc.Username)
		if p.inUse[lower] || excluded[lower] {
			continue
		}
		candidates = append(candidates, acc)
	}
	if len(candidates) == 0 {
		return table.PlayerIdentity{}, "", false
	}
	chosen = candidates[p.rng.IntN(len(candidates))]
	key = strings.ToLower(chosen.Username)
	p.inUse[key] = true
	return chosen, key, true
}

// ReleaseBot stops the bot defensively (outside the mutex) and returns its account to the pool.
func (p *Pool) ReleaseBot(handle table.BotHandle) {
	if handle == nil {
		return
	}
	handle.Stop()
	lower := strings.ToLower(strings.TrimSpace(handle.Identity().Username))
	if lower == "" {
		return
	}
	p.mu.Lock()
	delete(p.inUse, lower)
	p.mu.Unlock()
}

// InUseCount returns the number of AI bot accounts currently checked out of the pool.
func (p *Pool) InUseCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.inUse)
}

// MaxActive returns the configured maximum number of AI bot accounts allowed to be simultaneously checked out.
func (p *Pool) MaxActive() int {
	return p.maxActive
}
