package bot

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

const (
	// DefaultBanterCooldown is the default minimum interval between banter messages from the same bot.
	DefaultBanterCooldown = 25 * time.Second
	// DefaultMaxBanterPerHand caps how many banter messages a single bot posts per hand.
	DefaultMaxBanterPerHand = 2
	// DefaultBanterProbability gates how often a non-bot-chat milestone triggers banter.
	DefaultBanterProbability = 0.45
	// DramaticWinBanterProbFloor is the minimum trigger probability for direct win stakeholders
	// when a hand features high fans (>= 2), concealed hand, or dramatic win situations.
	DramaticWinBanterProbFloor = 0.90
	// DefaultMaxBotChatChain caps consecutive AI chat messages in one AI-A => AI-B => AI-A skit.
	DefaultMaxBotChatChain = 3
	// DefaultBotReplyProbability gates how often the designated partner replies in a ping-pong skit.
	DefaultBotReplyProbability = 0.35
	// DefaultBotReplyDelay adds a natural human-like pause before an AI replies to another AI.
	DefaultBotReplyDelay = 1500 * time.Millisecond
	// DefaultActionSubmitTimeout bounds each SubmitAction / SendChat call back into Table Actor.
	DefaultActionSubmitTimeout = 3 * time.Second
	// DefaultThinkScale scales human-like thinking cooldowns (1.0 = ~3/4 human speed; 0 disables delays).
	DefaultThinkScale = 1.0
	// MaxThinkScale is the maximum multiplier accepted by WithThinkScale.
	MaxThinkScale = 3.0
	// DefaultBanterWaitTimeout caps how long a bot waits for its own in-flight banter before acting.
	DefaultBanterWaitTimeout = 4 * time.Second
	// DefaultPostBanterBeat adds a short natural beat after a bot's own chat lands before submitting its action.
	DefaultPostBanterBeat = 400 * time.Millisecond
)

type botConfig struct {
	persona             *Persona
	banter              BanterGenerator
	banterCooldown      time.Duration
	maxBanterPerHand    int
	banterProbability   float64
	maxBotChatChain     int
	botReplyProbability float64
	botReplyDelay       time.Duration
	thinkScale          float64
	banterWaitTimeout   time.Duration
	includeHints        bool
	actionTimeout       time.Duration
	clock               func() time.Time
	rng                 rand.Source
	logger              *slog.Logger
}

// Option configures a Bot instance with construction-time validation.
type Option func(*botConfig) error

// WithPersona overrides the Bot's table banter persona with a validated custom Persona.
func WithPersona(p Persona) Option {
	return func(c *botConfig) error {
		validated, err := ValidateCustomPersona(p)
		if err != nil {
			return fmt.Errorf("bot persona: %w", err)
		}
		c.persona = &validated
		return nil
	}
}

// WithBanterGenerator enables asynchronous LLM table banter for the bot.
func WithBanterGenerator(gen BanterGenerator) Option {
	return func(c *botConfig) error {
		c.banter = gen
		return nil
	}
}

// WithBanterCooldown configures the minimum interval between two banter messages from the same bot.
func WithBanterCooldown(d time.Duration) Option {
	return func(c *botConfig) error {
		if d < 0 {
			return fmt.Errorf("banter cooldown %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.banterCooldown = d
		return nil
	}
}

// WithMaxBanterPerHand configures the maximum number of banter messages a bot may send per hand.
func WithMaxBanterPerHand(n int) Option {
	return func(c *botConfig) error {
		if n < 0 {
			return fmt.Errorf("max banter per hand %d must not be negative: %w", n, ErrInvalidConfig)
		}
		c.maxBanterPerHand = n
		return nil
	}
}

// WithBanterProbability sets the trigger probability in [0, 1] for eligible banter milestones.
func WithBanterProbability(p float64) Option {
	return func(c *botConfig) error {
		if p < 0 || p > 1 {
			return fmt.Errorf("banter probability %v must be within [0, 1]: %w", p, ErrInvalidConfig)
		}
		c.banterProbability = p
		return nil
	}
}

// WithMaxBotChatChain sets the hard maximum consecutive AI chat messages in one ping-pong skit
// (default 3 for AI-A => AI-B => AI-A; set 0 or 1 to disable AI-to-AI replies).
func WithMaxBotChatChain(n int) Option {
	return func(c *botConfig) error {
		if n < 0 {
			return fmt.Errorf("max bot chat chain %d must not be negative: %w", n, ErrInvalidConfig)
		}
		c.maxBotChatChain = n
		return nil
	}
}

// WithBotReplyProbability sets the probability in [0, 1] that the designated AI replies to another AI.
func WithBotReplyProbability(p float64) Option {
	return func(c *botConfig) error {
		if p < 0 || p > 1 {
			return fmt.Errorf("bot reply probability %v must be within [0, 1]: %w", p, ErrInvalidConfig)
		}
		c.botReplyProbability = p
		return nil
	}
}

// WithBotReplyDelay sets the natural pause waited before replying to another AI (0 in fast tests).
func WithBotReplyDelay(d time.Duration) Option {
	return func(c *botConfig) error {
		if d < 0 {
			return fmt.Errorf("bot reply delay %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.botReplyDelay = d
		return nil
	}
}

// WithBotIncludeHints overrides whether local 16-tile feature hints are populated in DecisionRequest.
func WithBotIncludeHints(include bool) Option {
	return func(c *botConfig) error {
		c.includeHints = include
		return nil
	}
}

// WithActionTimeout sets the timeout applied when submitting actions or chat back to a Table Actor.
func WithActionTimeout(d time.Duration) Option {
	return func(c *botConfig) error {
		if d <= 0 {
			return fmt.Errorf("action timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.actionTimeout = d
		return nil
	}
}

// WithBotClock overrides the clock used for banter cooldown checks (primarily for deterministic tests).
func WithBotClock(fn func() time.Time) Option {
	return func(c *botConfig) error {
		if fn == nil {
			return fmt.Errorf("clock must not be nil: %w", ErrInvalidConfig)
		}
		c.clock = fn
		return nil
	}
}

// WithBanterRNG injects a deterministic rand.Source for banter trigger probability rolls.
// Callers must pass a distinct non-shared rand.Source per Bot instance (rand.PCG is not concurrency-safe).
func WithBanterRNG(src rand.Source) Option {
	return func(c *botConfig) error {
		if src == nil {
			return fmt.Errorf("rng source must not be nil: %w", ErrInvalidConfig)
		}
		c.rng = src
		return nil
	}
}

// WithThinkScale sets the multiplier applied to human-like thinking cooldowns and post-banter beats.
// Valid range is [0, MaxThinkScale]; 0 disables all thinking and post-banter delays (ideal for fast tests).
func WithThinkScale(scale float64) Option {
	return func(c *botConfig) error {
		if math.IsNaN(scale) || math.IsInf(scale, 0) || scale < 0 || scale > MaxThinkScale {
			return fmt.Errorf("think scale %v must be within [0, %v]: %w", scale, MaxThinkScale, ErrInvalidConfig)
		}
		c.thinkScale = scale
		return nil
	}
}

// WithBanterWaitTimeout sets the maximum duration a bot waits for its own in-flight banter before acting.
// Set 0 to disable pre-action banter waiting; negative values return ErrInvalidConfig.
func WithBanterWaitTimeout(d time.Duration) Option {
	return func(c *botConfig) error {
		if d < 0 {
			return fmt.Errorf("banter wait timeout %v must not be negative: %w", d, ErrInvalidConfig)
		}
		c.banterWaitTimeout = d
		return nil
	}
}

// WithBotLogger injects a structured logger for operational diagnostics.
func WithBotLogger(logger *slog.Logger) Option {
	return func(c *botConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

type banterJob struct {
	handSeq         uint64
	isBotReply      bool
	bypassCooldown  bool
	bypassHandLimit bool
	probFloor       float64
	expectedStreak  int
	ctx             BanterContext
	done            chan struct{}
	finish          func()
	sent            *atomic.Bool
}

// Bot implements table.BotHandle using at most two bounded goroutines:
// a synchronous eventLoop for gameplay decisions and an isolated async banterLoop
// fed via a capacity-1 replace-latest channel with bounded pre-action alignment.
type Bot struct {
	identity            table.PlayerIdentity
	persona             Persona
	policy              DecisionPolicy
	banter              BanterGenerator
	banterCooldown      time.Duration
	maxBanterPerHand    int
	banterProbability   float64
	maxBotChatChain     int
	botReplyProbability float64
	botReplyDelay       time.Duration
	thinkScale          float64
	banterWaitTimeout   time.Duration
	includeHints        bool
	actionTimeout       time.Duration
	clock               func() time.Time
	rng                 rand.Source
	thinkRNG            *rand.Rand
	logger              *slog.Logger

	muted         atomic.Bool
	botChatStreak atomic.Int64
	banterRunning atomic.Bool
	banterCh      chan banterJob

	banterMu         sync.Mutex
	activeBanterDone chan struct{}
	activeBanterSent *atomic.Bool

	mu       sync.Mutex
	started  bool
	stopped  bool
	cancelFn context.CancelFunc
	wg       sync.WaitGroup
}

var _ table.BotHandle = (*Bot)(nil)

// NewBot validates identity, policy, and options and returns an idle Bot ready to be started by a Table.
func NewBot(identity table.PlayerIdentity, policy DecisionPolicy, opts ...Option) (*Bot, error) {
	if err := identity.Validate(); err != nil {
		return nil, fmt.Errorf("bot identity: %w: %w", err, ErrInvalidConfig)
	}
	if policy == nil {
		return nil, fmt.Errorf("decision policy must not be nil: %w", ErrInvalidConfig)
	}
	identity.IsBot = true

	nowSeed := uint64(time.Now().UnixNano())
	cfg := botConfig{
		banterCooldown:      DefaultBanterCooldown,
		maxBanterPerHand:    DefaultMaxBanterPerHand,
		banterProbability:   DefaultBanterProbability,
		maxBotChatChain:     DefaultMaxBotChatChain,
		botReplyProbability: DefaultBotReplyProbability,
		botReplyDelay:       DefaultBotReplyDelay,
		thinkScale:          DefaultThinkScale,
		banterWaitTimeout:   DefaultBanterWaitTimeout,
		includeHints:        true,
		actionTimeout:       DefaultActionSubmitTimeout,
		clock:               time.Now,
		rng:                 rand.NewPCG(nowSeed, 0x9e3779b97f4a7c15),
		logger:              slog.Default(),
	}
	if gc, ok := policy.(*GoogleClient); ok {
		cfg.includeHints = gc.IncludeHints()
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil bot option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}

	persona := PersonaFor(identity.Username)
	if cfg.persona != nil {
		p := clonePersona(*cfg.persona)
		if p.Username == "" {
			p.Username = identity.Username
		}
		validated, err := ValidateCustomPersona(p)
		if err != nil {
			return nil, fmt.Errorf("bot persona: %w", err)
		}
		persona = validated
	}

	//nolint:gosec // Non-cryptographic RNG dedicated to eventLoop thinking jitter; isolated from banterLoop RNG.
	thinkRNG := rand.New(rand.NewPCG(nowSeed^0x517cc1b727220a95, 0x9e3779b97f4a7c15))

	return &Bot{
		identity:            identity,
		persona:             persona,
		policy:              policy,
		banter:              cfg.banter,
		banterCooldown:      cfg.banterCooldown,
		maxBanterPerHand:    cfg.maxBanterPerHand,
		banterProbability:   cfg.banterProbability,
		maxBotChatChain:     cfg.maxBotChatChain,
		botReplyProbability: cfg.botReplyProbability,
		botReplyDelay:       cfg.botReplyDelay,
		thinkScale:          cfg.thinkScale,
		banterWaitTimeout:   cfg.banterWaitTimeout,
		includeHints:        cfg.includeHints,
		actionTimeout:       cfg.actionTimeout,
		clock:               cfg.clock,
		rng:                 cfg.rng,
		thinkRNG:            thinkRNG,
		logger:              cfg.logger,
		banterCh:            make(chan banterJob, 1),
	}, nil
}

// Identity returns the bot's immutable table.PlayerIdentity.
func (b *Bot) Identity() table.PlayerIdentity {
	return b.identity
}

// Start launches the bot's event loop and optional async banter worker.
// Calling Start on an already-started or already-stopped Bot is a no-op.
func (b *Bot) Start(player table.Player, submitter table.ActionSubmitter) {
	if player == nil || submitter == nil {
		return
	}
	b.mu.Lock()
	if b.started || b.stopped {
		b.mu.Unlock()
		return
	}
	defer b.mu.Unlock()
	runCtx, cancel := context.WithCancel(context.Background())
	b.started = true
	b.cancelFn = cancel

	// Register goroutines while holding mu so a concurrent Stop cannot observe
	// cancelFn and return from wg.Wait before these goroutines are tracked.
	chatSubmitter, canChat := submitter.(table.ChatSubmitter)
	if b.banter != nil && canChat && b.maxBanterPerHand > 0 {
		b.banterRunning.Store(true)
		b.wg.Go(func() {
			b.banterLoop(runCtx, chatSubmitter)
		})
	}
	b.wg.Go(func() {
		defer cancel()
		b.eventLoop(runCtx, player, submitter)
	})
}

// Stop cancels all bot goroutines and blocks until they have exited cleanly.
// Stop is idempotent and safe to call multiple times or before Start.
func (b *Bot) Stop() {
	b.mu.Lock()
	b.stopped = true
	cancel := b.cancelFn
	b.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	b.wg.Wait()
}

func (b *Bot) eventLoop(ctx context.Context, player table.Player, submitter table.ActionSubmitter) {
	tracker := NewStateTracker(player.Seat(), b.identity.Username)
	if sr, ok := submitter.(table.SummaryReader); ok {
		sumCtx, cancel := context.WithTimeout(ctx, b.actionTimeout)
		summary, err := sr.Summary(sumCtx)
		cancel()
		if err == nil {
			tracker.ApplySummary(summary)
			b.muted.Store(tracker.Muted())
		}
	}
	events := player.Events()

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			b.handleEvent(tracker, ev)

			// When a draw or turn-start sets awaitDisc, non-blockingly drain any immediately
			// buffered follow-up events (such as SelfDeclarePromptEvent emitted in the same rules step).
			if tracker.awaitDisc && tracker.selfPrompt == nil {
				b.drainImmediateEvents(events, tracker)
			}

			b.processPendingAction(ctx, tracker, submitter)
		}
	}
}

func (b *Bot) drainImmediateEvents(events <-chan table.Event, tracker *StateTracker) {
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			b.handleEvent(tracker, ev)
		default:
			return
		}
	}
}

func (b *Bot) handleEvent(tracker *StateTracker, ev table.Event) {
	tracker.Apply(ev)
	b.muted.Store(tracker.Muted())
	b.botChatStreak.Store(int64(tracker.BotChatStreak()))

	if !b.banterRunning.Load() || b.banter == nil || tracker.Muted() {
		return
	}
	if job, ok := b.buildBanterJob(tracker, ev); ok {
		b.enqueueBanter(job)
	}
}

func (b *Bot) processPendingAction(ctx context.Context, tracker *StateTracker, submitter table.ActionSubmitter) {
	for {
		if ctx.Err() != nil {
			return
		}
		turnStart := time.Now()
		action, consumed, ok := b.nextAction(ctx, tracker)
		if !ok {
			return
		}
		if !b.waitPacingAndBanter(ctx, action, turnStart) {
			return
		}
		if action.Kind == rules.ActionSelfDeclare && action.SelfDeclare == rules.SelfDeclareConcealedKong {
			tracker.RecordSelfConcealedKong(action.Tile)
		}

		subCtx, cancel := context.WithTimeout(ctx, b.actionTimeout)
		err := submitter.SubmitAction(subCtx, action)
		cancel()

		consumed()
		if err != nil {
			b.logger.DebugContext(ctx, "bot submit action rejected",
				"bot", b.identity.Username,
				"action_kind", action.Kind,
				"err", err,
			)
			return
		}

		// After SelfDeclarePass, rules transitions directly to PhaseWaitDiscard without emitting a new event.
		// When SelfRiichi is true, Table Actor auto-discards the drawn tile instead.
		if action.Kind == rules.ActionSelfDeclare && action.SelfDeclare == rules.SelfDeclarePass && !tracker.Snapshot().SelfRiichi {
			tracker.awaitDisc = true
			continue
		}
		return
	}
}

func (b *Bot) nextAction(ctx context.Context, tracker *StateTracker) (rules.PlayerAction, func(), bool) {
	switch {
	case tracker.awaitReady:
		return rules.PlayerAction{Seat: tracker.seat, Kind: rules.ActionReady},
			func() { tracker.awaitReady = false }, true
	case tracker.awaitDraw:
		return rules.PlayerAction{Seat: tracker.seat, Kind: rules.ActionDraw},
			func() { tracker.awaitDraw = false }, true
	case tracker.selfPrompt != nil:
		prompt := *tracker.selfPrompt
		clearFn := func() { tracker.selfPrompt = nil }
		if prompt.CanSelfWin {
			return rules.PlayerAction{
				Seat:        tracker.seat,
				Kind:        rules.ActionSelfDeclare,
				SelfDeclare: rules.SelfDeclareSelfWin,
			}, clearFn, true
		}
		req := BuildSelfDeclareRequest(tracker.Snapshot(), prompt, b.includeHints)
		act, err := b.decideWithFallback(ctx, req)
		if err != nil {
			clearFn()
			return rules.PlayerAction{}, clearFn, false
		}
		return act, clearFn, true
	case tracker.claimPrompt != nil:
		prompt := *tracker.claimPrompt
		clearFn := func() { tracker.claimPrompt = nil }
		if slices.Contains(prompt.Options, rules.ClaimWin) {
			return rules.PlayerAction{
				Seat:  tracker.seat,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimWin,
			}, clearFn, true
		}
		req := BuildClaimRequest(tracker.Snapshot(), prompt, b.includeHints)
		act, err := b.decideWithFallback(ctx, req)
		if err != nil {
			clearFn()
			return rules.PlayerAction{}, clearFn, false
		}
		return act, clearFn, true
	case tracker.chowPrompt != nil:
		prompt := *tracker.chowPrompt
		clearFn := func() { tracker.chowPrompt = nil }
		req := BuildChowChoiceRequest(tracker.Snapshot(), prompt, b.includeHints)
		act, err := b.decideWithFallback(ctx, req)
		if err != nil {
			clearFn()
			return rules.PlayerAction{}, clearFn, false
		}
		return act, clearFn, true
	case tracker.awaitDisc:
		clearFn := func() { tracker.awaitDisc = false }
		req := BuildDiscardRequest(tracker.Snapshot(), b.includeHints)
		act, err := b.decideWithFallback(ctx, req)
		if err != nil {
			clearFn()
			return rules.PlayerAction{}, clearFn, false
		}
		return act, clearFn, true
	default:
		return rules.PlayerAction{}, nil, false
	}
}

func (b *Bot) decideWithFallback(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error) {
	if len(req.Options) == 0 {
		return rules.PlayerAction{}, ErrEmptyOptions
	}
	if len(req.Options) == 1 {
		return req.Options[0].Action, nil
	}
	act, err := b.policy.Decide(ctx, req)
	if err == nil && act.Validate() == nil {
		return act, nil
	}
	return NewHeuristicPolicy().Decide(ctx, req)
}

func (b *Bot) buildBanterJob(tracker *StateTracker, ev table.Event) (banterJob, bool) {
	view := tracker.Snapshot()
	base := BanterContext{
		BotUsername:        b.identity.Username,
		Persona:            b.persona,
		RoundWind:          view.RoundWind,
		DealerStreak:       view.DealerStreak,
		DrawableRemaining:  view.DrawableRemaining,
		Mood:               tracker.MoodSnapshot(),
		TableSnapshot:      tracker.TablePublicSnapshot(),
		RecentPublicEvents: tracker.RecentPublicEvents(),
		MatchStanding:      tracker.MatchStandingSummary(),
		RecentBanter:       tracker.RecentBanter(),
		SeatedBots:         tracker.SeatedBotUsernames(),
	}

	switch e := ev.(type) {
	case table.ChatEvent:
		return b.buildChatBanterJob(tracker, base, e)
	case table.RulesEvent:
		return b.buildRulesBanterJob(tracker, base, e.Event)
	default:
		return banterJob{}, false
	}
}

func (b *Bot) buildChatBanterJob(tracker *StateTracker, base BanterContext, e table.ChatEvent) (banterJob, bool) {
	role := tracker.RelativeRole(e.Seat)
	if !e.IsBot {
		if !tracker.IsDesignatedHumanChatResponder(e.Message) {
			return banterJob{}, false
		}
		base.Trigger = BanterTriggerHumanChat
		base.SenderRole = role
		base.HumanMessage = e.Message
		base.EventSummary = role + "在聊天室搭話"
		return banterJob{
			handSeq:        tracker.HandSeq(),
			expectedStreak: 0,
			ctx:            base,
		}, true
	}

	bypassCooldown, ok := tracker.ShouldReplyToBotChat(e, b.maxBotChatChain)
	if !ok {
		return banterJob{}, false
	}
	base.Trigger = BanterTriggerBotChat
	base.SenderRole = role
	base.HumanMessage = tracker.LastHumanMessage()
	base.SkitLines = tracker.SkitLines()
	base.EventSummary = role + "剛在牌桌聊了一句"
	return banterJob{
		handSeq:        tracker.HandSeq(),
		isBotReply:     true,
		bypassCooldown: bypassCooldown,
		expectedStreak: tracker.BotChatStreak(),
		ctx:            base,
	}, true
}

func (b *Bot) buildRulesBanterJob(tracker *StateTracker, base BanterContext, ev rules.Event) (banterJob, bool) {
	selfSeat := tracker.seat
	handSeq := tracker.HandSeq()
	switch e := ev.(type) {
	case rules.MatchStartedEvent:
		base.Trigger = BanterTriggerMatchStart
		base.RoundWind = e.RoundWind
		base.DealerStreak = e.DealerStreak
		base.EventSummary = "新牌局正式開打"
		return banterJob{handSeq: handSeq, ctx: base}, true
	case rules.TileDrawnEvent:
		if e.Seat != selfSeat {
			return banterJob{}, false
		}
		switch tracker.lastDrawSwing() {
		case drawSwingPositive:
			base.Trigger = BanterTriggerDrawSwing
			base.EventSummary = "剛這幾輪進牌很順，自己手感明顯升溫"
			return banterJob{handSeq: handSeq, ctx: base}, true
		case drawSwingNegative:
			base.Trigger = BanterTriggerDrawSwing
			base.EventSummary = "連著幾輪進牌卡關，手感有些沉悶"
			return banterJob{handSeq: handSeq, ctx: base}, true
		case drawSwingNone:
			return banterJob{}, false
		default:
			return banterJob{}, false
		}
	case rules.RiichiDeclaredEvent:
		if e.Seat == selfSeat {
			base.Trigger = BanterTriggerSelfRiichi
		} else {
			base.Trigger = BanterTriggerOpponentRiichi
		}
		base.EventSummary = formatRiichiSummary(tracker.RelativeRole(e.Seat), e.Seat == selfSeat, e.IsTianTing)
		return banterJob{handSeq: handSeq, ctx: base}, true
	case rules.MeldDeclaredEvent:
		if e.Seat == selfSeat {
			base.Trigger = BanterTriggerSelfMeld
			base.EventSummary = formatPublicMeldSummary("自己", e.Meld, len(tracker.view.PublicMelds[selfSeat]))
			return banterJob{handSeq: handSeq, ctx: base}, true
		}
		base.Trigger = BanterTriggerMeldStolen
		base.EventSummary = formatPublicMeldSummary(tracker.RelativeRole(e.Seat), e.Meld, len(tracker.view.PublicMelds[e.Seat]))
		return banterJob{handSeq: handSeq, ctx: base}, true
	case rules.HandEndedEvent:
		return buildHandEndedBanter(tracker, base, e, handSeq)
	default:
		return banterJob{}, false
	}
}

func buildHandEndedBanter(tracker *StateTracker, base BanterContext, e rules.HandEndedEvent, handSeq uint64) (banterJob, bool) {
	if e.Reason.IsDraw() {
		base.Trigger = BanterTriggerHandDraw
		base.EventSummary = formatHandDrawSummary(e.Reason)
		return banterJob{handSeq: handSeq, ctx: base}, true
	}
	if e.Reason != rules.HandEndWin || e.Score == nil {
		return banterJob{}, false
	}

	switch {
	case e.Score.Winner == tracker.seat:
		base.Trigger = BanterTriggerHandWon
	case !e.Score.WinKind.IsAllPay() && e.Score.Payer == tracker.seat:
		base.Trigger = BanterTriggerHandDealtIn
	case e.Score.WinKind.IsAllPay() && e.Score.Winner != tracker.seat:
		if !tracker.IsDesignatedAllPayLoser(e.Score.Winner) {
			return banterJob{}, false
		}
		base.Trigger = BanterTriggerHandLost
		base.AllPayLoss = true
	default:
		return banterJob{}, false
	}

	base.TotalFan = e.Score.TotalFan
	topFan, highlights, dramatic := extractWinHighlights(e.Score, base.DealerStreak)
	base.TopFan = topFan
	base.WinHighlights = highlights
	base.EventSummary = formatHandWinSummary(tracker, e.Score)

	probFloor := 0.0
	if dramatic {
		probFloor = DramaticWinBanterProbFloor
	}
	return banterJob{
		handSeq:         handSeq,
		bypassCooldown:  true,
		bypassHandLimit: true,
		probFloor:       probFloor,
		ctx:             base,
	}, true
}

func formatHandDrawSummary(reason rules.HandEndReason) string {
	switch reason {
	case rules.HandEndExhausted:
		return "本局海底臭莊（流局）"
	case rules.HandEndFourWinds:
		return "本局四風連打臭莊（流局）"
	case rules.HandEndFourKongs:
		return "本局四槓散了臭莊（流局）"
	case rules.HandEndTripleRon:
		return "本局三家胡牌臭莊（流局）"
	case rules.HandEndNineTerminals:
		return "本局九種九牌臭莊（流局）"
	case rules.HandEndUnknown, rules.HandEndWin, rules.HandEndAborted:
		return "本局臭莊（流局）"
	default:
		return "本局臭莊（流局）"
	}
}

func formatHandWinSummary(tracker *StateTracker, score *rules.ScoreResult) string {
	tileStr := ""
	if score.WinTile.Valid() {
		tileStr = score.WinTile.String()
	}
	fanDetail := formatScoreFanDetail(score.TotalFan, score.Fans)
	winnerRole := tracker.RelativeRole(score.Winner)
	payerRole := ""
	if score.Payer.Valid() {
		payerRole = tracker.RelativeRole(score.Payer)
	}

	switch {
	case score.Winner == tracker.seat:
		return formatWinAction("自己", payerRole, score.WinKind, tileStr) + fanDetail
	case !score.WinKind.IsAllPay() && score.Payer == tracker.seat:
		switch score.WinKind {
		case rules.WinRobKong:
			return fmt.Sprintf("自己被%s搶槓胡%s", winnerRole, tileStr) + fanDetail
		case rules.WinSevenRobOne:
			return fmt.Sprintf("自己被%s七搶一胡牌", winnerRole) + fanDetail
		case rules.WinUnknown, rules.WinDiscard, rules.WinSelfDraw, rules.WinEightImmortals:
			return fmt.Sprintf("自己放槍%s給%s", tileStr, winnerRole) + fanDetail
		default:
			return fmt.Sprintf("自己放槍%s給%s", tileStr, winnerRole) + fanDetail
		}
	default:
		return formatWinAction(winnerRole, payerRole, score.WinKind, tileStr) + fanDetail
	}
}

func formatWinAction(winnerRole, payerRole string, kind rules.WinKind, tileStr string) string {
	switch kind {
	case rules.WinSelfDraw:
		return winnerRole + "自摸" + tileStr
	case rules.WinRobKong:
		if payerRole != "" {
			return fmt.Sprintf("%s搶槓胡%s的%s", winnerRole, payerRole, tileStr)
		}
		return winnerRole + "搶槓胡" + tileStr
	case rules.WinSevenRobOne:
		return winnerRole + "七搶一胡牌"
	case rules.WinEightImmortals:
		return winnerRole + "八仙過海胡牌"
	case rules.WinDiscard:
		if payerRole != "" && tileStr != "" {
			return fmt.Sprintf("%s胡%s放槍的%s", winnerRole, payerRole, tileStr)
		}
		if tileStr != "" {
			return winnerRole + "胡" + tileStr
		}
		return winnerRole + "胡牌"
	case rules.WinUnknown:
		return winnerRole + "胡牌"
	default:
		return winnerRole + "胡牌"
	}
}

func localizeFanName(f rules.Fan) string {
	if f.ID == rules.FanRiichi || f.Name == "立直" {
		return "聽牌"
	}
	return f.Name
}

// fanSortPriority ranks dramatic and signature pattern fans ahead of basic 1-fan bonuses on point ties.
func fanSortPriority(id rules.FanID) int {
	switch id {
	case rules.FanHeavenlyWin, rules.FanEarthlyWin, rules.FanHumanWin, rules.FanTianTing,
		rules.FanEightImmortals, rules.FanSevenRobOne,
		rules.FanLastTileSelfDraw, rules.FanLastTileDiscard,
		rules.FanKongFlowerWin, rules.FanRobKong,
		rules.FanConcealedSelfDraw, rules.FanConcealed:
		return 2
	case rules.FanDealer, rules.FanSelfDraw, rules.FanSeatFlower, rules.FanRiichi:
		return 0
	default:
		return 1
	}
}

func sortedFansByImportance(fans []rules.Fan) []rules.Fan {
	if len(fans) == 0 {
		return nil
	}
	out := slices.Clone(fans)
	slices.SortStableFunc(out, func(a, b rules.Fan) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		return cmp.Compare(fanSortPriority(b.ID), fanSortPriority(a.ID))
	})
	return out
}

func formatScoreFanDetail(totalFan int, fans []rules.Fan) string {
	const maxListedFans = 5
	sorted := sortedFansByImportance(fans)
	names := make([]string, 0, min(len(sorted), maxListedFans))
	for _, f := range sorted {
		name := localizeFanName(f)
		if name == "" {
			continue
		}
		names = append(names, name)
		if len(names) >= maxListedFans {
			break
		}
	}
	if len(names) == 0 {
		return fmt.Sprintf("（%d 台）", totalFan)
	}
	return fmt.Sprintf("（%d 台：%s）", totalFan, strings.Join(names, "、"))
}

// extractWinHighlights identifies the highest-point fan (>= 2), concealed hand tension,
// and dramatic win situations from a completed score result without mutating score.Fans.
func extractWinHighlights(score *rules.ScoreResult, dealerStreak int) (topFan string, highlights []string, dramatic bool) {
	const maxWinHighlights = 4
	if score == nil {
		return "", nil, false
	}

	sorted := sortedFansByImportance(score.Fans)
	if len(sorted) > 0 && sorted[0].Points >= 2 {
		if name := localizeFanName(sorted[0]); name != "" {
			topFan = fmt.Sprintf("%s（%d台）", name, sorted[0].Points)
			dramatic = true
		}
	}

	hasFan := make(map[rules.FanID]bool, len(score.Fans))
	for _, f := range score.Fans {
		hasFan[f.ID] = true
	}

	dramaticOrder := []struct {
		id    rules.FanID
		label string
	}{
		{rules.FanHeavenlyWin, "天胡"},
		{rules.FanEarthlyWin, "地胡"},
		{rules.FanHumanWin, "人胡"},
		{rules.FanTianTing, "天聽"},
		{rules.FanEightImmortals, "八仙過海"},
		{rules.FanSevenRobOne, "七搶一"},
		{rules.FanLastTileSelfDraw, "海底摸月（最後一張自摸）"},
		{rules.FanLastTileDiscard, "河底撈魚（最後一張放槍）"},
		{rules.FanKongFlowerWin, "槓上開花"},
		{rules.FanRobKong, "搶槓胡"},
		{rules.FanConcealedSelfDraw, "門清自摸（不求人一摸三）"},
		{rules.FanConcealed, "門清（不吃不碰藏牌偷胡）"},
	}

	highlights = make([]string, 0, maxWinHighlights)
	addHighlight := func(label string) {
		if label == "" || len(highlights) >= maxWinHighlights || slices.Contains(highlights, label) {
			return
		}
		highlights = append(highlights, label)
	}

	for _, item := range dramaticOrder {
		if hasFan[item.id] {
			dramatic = true
			addHighlight(item.label)
		}
	}

	switch {
	case score.TotalFan >= 8:
		dramatic = true
		addHighlight(fmt.Sprintf("超級大牌（%d台）", score.TotalFan))
	case score.TotalFan >= 5:
		dramatic = true
		addHighlight(fmt.Sprintf("大牌高台（%d台）", score.TotalFan))
	}

	if dealerStreak >= 2 {
		dramatic = true
		addHighlight(fmt.Sprintf("連莊高壓（連%d）", dealerStreak))
	}

	if len(highlights) == 0 {
		return topFan, nil, dramatic
	}
	return topFan, highlights, dramatic
}

func (b *Bot) enqueueBanter(job banterJob) {
	done := make(chan struct{})
	job.done = done
	job.finish = sync.OnceFunc(func() { close(done) })
	job.sent = &atomic.Bool{}

	b.banterMu.Lock()
	b.activeBanterDone = done
	b.activeBanterSent = job.sent
	b.banterMu.Unlock()

	select {
	case b.banterCh <- job:
	default:
		select {
		case dropped := <-b.banterCh:
			if dropped.finish != nil {
				dropped.finish()
			}
		default:
		}
		select {
		case b.banterCh <- job:
		default:
			job.finish()
		}
	}
}

type banterRateState struct {
	lastHandSeq   uint64
	handSentCount int
	lastSentAt    time.Time
}

func (b *Bot) banterLoop(ctx context.Context, chat table.ChatSubmitter) {
	//nolint:gosec // Non-cryptographic RNG for table banter trigger rolls and mood angles; source is injectable for deterministic tests.
	rng := rand.New(b.rng)
	var state banterRateState

	for {
		select {
		case <-ctx.Done():
			b.drainQueuedBanter()
			return
		case job := <-b.banterCh:
			b.processBanterJob(ctx, chat, rng, job, &state)
		}
	}
}

func (b *Bot) drainQueuedBanter() {
	for {
		select {
		case job := <-b.banterCh:
			if job.finish != nil {
				job.finish()
			}
		default:
			return
		}
	}
}

func (b *Bot) processBanterJob(
	ctx context.Context,
	chat table.ChatSubmitter,
	rng *rand.Rand,
	job banterJob,
	state *banterRateState,
) {
	if job.finish != nil {
		defer job.finish()
	}
	if !b.allowBanterJob(rng, job, state) {
		return
	}
	if job.isBotReply && !b.waitBotReplyDelay(ctx) {
		return
	}
	if b.isJobStale(job) {
		return
	}
	if job.ctx.MoodHint == "" {
		job.ctx.MoodHint = PickBanterMoodForContext(job.ctx, rng.Uint64())
	}

	line, err := b.banter.GenerateBanter(ctx, job.ctx)
	if err != nil {
		b.logger.DebugContext(ctx, "bot banter generation skipped",
			"bot", b.identity.Username,
			"trigger", job.ctx.Trigger.String(),
			"err", err,
		)
		return
	}
	line = SanitizeBanter(line)
	if line == "" || b.isJobStale(job) {
		return
	}

	sendCtx, cancel := context.WithTimeout(ctx, b.actionTimeout)
	sendErr := chat.SendChat(sendCtx, b.identity.Username, line)
	cancel()
	if sendErr != nil {
		b.logger.DebugContext(ctx, "bot send chat skipped",
			"bot", b.identity.Username,
			"err", sendErr,
		)
		return
	}
	if job.sent != nil {
		job.sent.Store(true)
	}
	state.handSentCount++
	state.lastSentAt = b.clock()
}

func (b *Bot) waitBotReplyDelay(ctx context.Context) bool {
	return sleepContext(ctx, b.botReplyDelay)
}

func (b *Bot) isJobStale(job banterJob) bool {
	if b.muted.Load() {
		return true
	}
	if job.isBotReply {
		cur := b.botChatStreak.Load()
		if cur != int64(job.expectedStreak) || cur >= int64(b.maxBotChatChain) {
			return true
		}
	}
	return false
}

func (b *Bot) allowBanterJob(rng *rand.Rand, job banterJob, state *banterRateState) bool {
	if b.isJobStale(job) {
		return false
	}
	if job.handSeq != state.lastHandSeq {
		state.lastHandSeq = job.handSeq
		state.handSentCount = 0
	}
	if !job.bypassHandLimit && state.handSentCount >= b.maxBanterPerHand {
		return false
	}
	now := b.clock()
	if !job.bypassCooldown && !state.lastSentAt.IsZero() && now.Sub(state.lastSentAt) < b.banterCooldown {
		return false
	}
	baseProb := b.banterProbability
	if job.isBotReply {
		baseProb = b.botReplyProbability
	}
	prob := effectiveBanterProbability(baseProb, job.ctx.Trigger, b.persona.Talkativeness)
	if prob <= 0 {
		return false
	}
	if job.probFloor > prob {
		prob = min(1.0, job.probFloor)
	}
	if prob < 1.0 && rng.Float64() > prob {
		return false
	}
	return true
}

func effectiveBanterProbability(baseProb float64, trigger BanterTriggerKind, talkativeness float64) float64 {
	if baseProb <= 0 {
		return 0
	}
	if baseProb >= 1 {
		return 1
	}
	if trigger == BanterTriggerHumanChat {
		return baseProb
	}
	if talkativeness <= 0 {
		talkativeness = 1.0
	}
	return min(1.0, max(0.0, baseProb*talkativeness))
}
