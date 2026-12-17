package table

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/rules"
)

type seatSlot struct {
	seat     rules.Seat
	identity PlayerIdentity
	events   chan Event
	closed   bool
	slow     bool
	bot      BotHandle
}

func (s *seatSlot) closeEvents() {
	if s != nil && !s.closed {
		s.closed = true
		close(s.events)
	}
}

// Table is a Single-Owner Actor managing one 4-seat Mahjong table, its rules.MatchEngine,
// player sessions, host governance, thinking clock, and synchronous hand settlement.
type Table struct {
	id            string
	nodeName      string
	password      string
	base          int
	perFan        int
	eventBuffer   int
	settleTimeout time.Duration
	autoPlayDelay time.Duration
	rng           rand.Source
	matchOpts     []rules.MatchOption
	settler       HandSettler
	botFactory    BotFactory
	botRelief     BotReliefGranter
	blockChecker  BlockChecker
	clock         func() time.Time
	handIDGen     HandIDGenerator
	metrics       *metrics.Registry
	logger        *slog.Logger

	// Actor-owned mutable state (accessed exclusively by the single run goroutine).
	state               State
	note                string
	muted               bool
	hostUsername        string
	seats               [5]*seatSlot
	kickedUsers         map[string]struct{}
	match               *rules.MatchEngine
	handSeq             uint64
	handID              string
	turnStartedAt       time.Time
	cycleStartedAt      time.Time
	pendingSlowSeats    []rules.Seat
	autoPlayTimer       *time.Timer
	autoPlayCh          <-chan time.Time
	reportedTableActive bool
	reportedTableState  metrics.TableState
	reportedHumans      int64
	reportedBots        int64

	cmdCh    chan func(context.Context)
	cancel   context.CancelFunc
	stopping chan struct{}
	done     chan struct{}
	botWG    sync.WaitGroup
}

var (
	_ ActionSubmitter = (*Table)(nil)
	_ ChatSubmitter   = (*Table)(nil)
	_ SummaryReader   = (*Table)(nil)
)

// NewTable validates configuration, seats the human host at Seat1 in StateOpen,
// starts the dedicated Single-Owner Actor goroutine, and returns the Table and host PlayerSession.
func NewTable(
	ctx context.Context,
	id string,
	host PlayerIdentity,
	rng rand.Source,
	opts ...Option,
) (*Table, *PlayerSession, error) {
	if ctx == nil {
		return nil, nil, fmt.Errorf("context must not be nil: %w", ErrInvalidConfig)
	}
	cfg, err := applyOptions(id, host, rng, opts...)
	if err != nil {
		return nil, nil, err
	}
	match, err := rules.NewMatchEngine(cfg.rng, cfg.matchOpts...)
	if err != nil {
		return nil, nil, fmt.Errorf("init match engine: %w: %w", err, ErrInvalidConfig)
	}

	actorCtx, cancel := context.WithCancel(ctx)
	hostCh := make(chan Event, cfg.eventBuffer)
	hostSlot := &seatSlot{
		seat:     rules.Seat1,
		identity: cfg.host,
		events:   hostCh,
	}

	t := &Table{
		id:            cfg.tableID,
		nodeName:      cfg.nodeName,
		password:      cfg.password,
		base:          cfg.base,
		perFan:        cfg.perFan,
		eventBuffer:   cfg.eventBuffer,
		settleTimeout: cfg.settleTimeout,
		autoPlayDelay: cfg.autoPlayDelay,
		rng:           cfg.rng,
		matchOpts:     slices.Clone(cfg.matchOpts),
		settler:       cfg.settler,
		botFactory:    cfg.botFactory,
		botRelief:     cfg.botRelief,
		blockChecker:  cfg.blockChecker,
		clock:         cfg.clock,
		handIDGen:     cfg.handIDGen,
		metrics:       cfg.metrics,
		logger:        cfg.logger,
		state:         StateOpen,
		note:          cfg.note,
		muted:         cfg.muted,
		hostUsername:  cfg.host.Username,
		kickedUsers:   make(map[string]struct{}),
		match:         match,
		cmdCh:         make(chan func(context.Context)),
		cancel:        cancel,
		stopping:      make(chan struct{}),
		done:          make(chan struct{}),
	}
	t.seats[rules.Seat1] = hostSlot
	t.syncMetrics()

	go t.run(actorCtx)

	return t, newPlayerSession(rules.Seat1, cfg.host, hostCh), nil
}

// ID returns the immutable table identifier.
func (t *Table) ID() string { return t.id }

// Stakes returns the immutable base and per-fan stakes configured for this table.
func (t *Table) Stakes() (base, perFan int) { return t.base, t.perFan }

// Done returns a channel that closes after the actor goroutine and all table-managed bots have stopped.
func (t *Table) Done() <-chan struct{} { return t.done }

// Close gracefully dissolves the table, stops all managed bots, and waits for the actor goroutine to exit.
// Close is safe to call multiple times concurrently.
func (t *Table) Close() {
	t.cancel()
	<-t.done
}

func (t *Table) run(ctx context.Context) {
	var botsToRelease []BotHandle
	defer func() {
		t.stopAutoPlayTimer()
		// Stage 1: Unblock any concurrent callers trying to submit commands.
		close(t.stopping)
		// Stage 2: Close every seated player's event channel (sender-side single owner).
		for _, s := range rules.AllSeats {
			if slot := t.seats[s]; slot != nil {
				if slot.bot != nil {
					botsToRelease = append(botsToRelease, slot.bot)
					slot.bot = nil
				}
				slot.closeEvents()
				t.seats[s] = nil
			}
		}
		t.state = StateDissolved
		t.syncMetrics()
		// Stage 3: Stop and release all remaining bots without holding the actor loop.
		for _, bot := range botsToRelease {
			t.stopAndReleaseBot(bot)
		}
		// Wait for any asynchronously detached bots to complete shutdown.
		t.botWG.Wait()
		t.cancel()
		// Stage 4: Signal complete shutdown to Close() and Done() waiters.
		close(t.done)
	}()

	for {
		select {
		case <-ctx.Done():
			t.dissolveInternal(LeaveReasonTableClosed)
			return
		case <-t.autoPlayCh:
			t.autoPlayTimer = nil
			t.autoPlayCh = nil
			t.stepAutoPlay(ctx)
			if t.state != StateDissolved {
				t.flushSlowConsumers(ctx)
			}
			t.syncMetrics()
			if t.state == StateDissolved {
				return
			}
		case fn := <-t.cmdCh:
			fn(ctx)
			if t.state != StateDissolved {
				t.flushSlowConsumers(ctx)
			}
			t.syncMetrics()
			if t.state == StateDissolved {
				return
			}
		}
	}
}

func toMetricsTableState(s State) metrics.TableState {
	switch s {
	case StateOpen:
		return metrics.TableStateOpen
	case StatePlaying:
		return metrics.TableStatePlaying
	case StateDissolved, StateUnknown:
		return metrics.TableStateOther
	default:
		return metrics.TableStateOther
	}
}

func (t *Table) syncMetrics() {
	if t.metrics == nil {
		return
	}
	active := t.state != StateDissolved
	curState := toMetricsTableState(t.state)

	switch {
	case !t.reportedTableActive && active:
		t.metrics.AddTablesActive(curState, 1)
		t.reportedTableActive = true
		t.reportedTableState = curState
	case t.reportedTableActive && !active:
		t.metrics.AddTablesActive(t.reportedTableState, -1)
		t.reportedTableActive = false
	case t.reportedTableActive && t.reportedTableState != curState:
		t.metrics.AddTablesActive(t.reportedTableState, -1)
		t.metrics.AddTablesActive(curState, 1)
		t.reportedTableState = curState
	}

	var humans, bots int64
	for _, s := range rules.AllSeats {
		slot := t.seats[s]
		if slot == nil {
			continue
		}
		if slot.identity.IsBot {
			bots++
		} else {
			humans++
		}
	}
	if delta := humans - t.reportedHumans; delta != 0 {
		t.metrics.AddTableSeatsOccupied(metrics.SeatKindHuman, delta)
		t.reportedHumans = humans
	}
	if delta := bots - t.reportedBots; delta != 0 {
		t.metrics.AddTableSeatsOccupied(metrics.SeatKindBot, delta)
		t.reportedBots = bots
	}
}

func (t *Table) stopAndReleaseBot(bot BotHandle) {
	if bot == nil {
		return
	}
	bot.Stop()
	if t.botFactory != nil {
		t.botFactory.ReleaseBot(bot)
	}
}

func (t *Table) do(ctx context.Context, fn func(actorCtx context.Context)) error {
	if ctx == nil {
		return fmt.Errorf("context must not be nil: %w", ErrInvalidConfig)
	}
	done := make(chan struct{})
	wrapped := func(actorCtx context.Context) {
		defer close(done)
		fn(actorCtx)
		t.syncMetrics()
	}

	select {
	case <-t.stopping:
		return ErrTableClosed
	case <-ctx.Done():
		return ctx.Err()
	case t.cmdCh <- wrapped:
	}

	select {
	case <-done:
		return nil
	case <-t.stopping:
		select {
		case <-done:
			return nil
		default:
			return ErrTableClosed
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Summary returns a publicly safe snapshot of the table's metadata and seated players.
func (t *Table) Summary(ctx context.Context) (Summary, error) {
	var out Summary
	if err := t.do(ctx, func(context.Context) {
		out = t.buildSummary()
	}); err != nil {
		return Summary{}, err
	}
	return out, nil
}

// Join seats a human player into the lowest available seat (Seat2 -> Seat3 -> Seat4).
// Reaching 4 seated players automatically starts the match.
func (t *Table) Join(ctx context.Context, player PlayerIdentity, password string) (*PlayerSession, error) {
	if err := player.Validate(); err != nil {
		return nil, err
	}
	if player.IsBot {
		return nil, fmt.Errorf("bots must be added via AddBot: %w", ErrInvalidConfig)
	}
	player.Username = strings.TrimSpace(player.Username)

	var (
		sess  *PlayerSession
		opErr error
	)
	if err := t.do(ctx, func(actorCtx context.Context) {
		sess, opErr = t.handleJoin(ctx, actorCtx, player, password)
	}); err != nil {
		return nil, err
	}
	return sess, opErr
}

// Leave voluntarily removes a seated player from the table.
// If the host leaves, the table immediately dissolves.
func (t *Table) Leave(ctx context.Context, username string) error {
	return t.removeByUsername(ctx, username, LeaveReasonVoluntary)
}

// Disconnect removes a seated player whose connection dropped unexpectedly.
// If the host disconnects, the table immediately dissolves.
func (t *Table) Disconnect(ctx context.Context, username string) error {
	return t.removeByUsername(ctx, username, LeaveReasonDisconnected)
}

// Kick removes a seated member (human or bot) by username. Only the host may kick,
// and the host cannot kick themselves. Kicked humans cannot rejoin this table until it dissolves;
// kicked bots are released without being added to the rejoin ban list.
func (t *Table) Kick(ctx context.Context, actorUsername, targetUsername string) error {
	targetUsername = strings.TrimSpace(targetUsername)
	if targetUsername == "" {
		return ErrNotSeated
	}
	var (
		detachedBot BotHandle
		opErr       error
	)
	if err := t.do(ctx, func(actorCtx context.Context) {
		if !t.isHost(actorUsername) {
			opErr = ErrNotHost
			return
		}
		targetSeat := t.findSeatByUsername(targetUsername)
		if !targetSeat.Valid() {
			opErr = ErrNotSeated
			return
		}
		if targetSeat == rules.Seat1 {
			opErr = ErrCannotKickSelf
			return
		}
		if slot := t.seats[targetSeat]; slot != nil && !slot.identity.IsBot {
			t.kickedUsers[strings.ToLower(slot.identity.Username)] = struct{}{}
		}
		detachedBot = t.handleRemoveSeat(actorCtx, targetSeat, LeaveReasonKicked)
	}); err != nil {
		return err
	}
	t.stopAndReleaseBot(detachedBot)
	return opErr
}

// SendChat broadcasts a public in-table chat message if the sender is seated and the table is not muted.
func (t *Table) SendChat(ctx context.Context, username, message string) error {
	message = strings.TrimSpace(message)
	var opErr error
	if err := t.do(ctx, func(context.Context) {
		seat := t.findSeatByUsername(username)
		if !seat.Valid() {
			opErr = ErrNotSeated
			return
		}
		if t.muted {
			opErr = ErrTableMuted
			return
		}
		if message == "" {
			opErr = ErrEmptyChat
			return
		}
		t.broadcastEvent(ChatEvent{
			Seat:     seat,
			Username: t.seats[seat].identity.Username,
			IsBot:    t.seats[seat].identity.IsBot,
			Message:  message,
			SentAt:   t.clock(),
		})
	}); err != nil {
		return err
	}
	return opErr
}

// SetMuted toggles table-level chat mute. Only the table host may invoke this operation.
func (t *Table) SetMuted(ctx context.Context, actorUsername string, muted bool) error {
	var opErr error
	if err := t.do(ctx, func(context.Context) {
		if !t.isHost(actorUsername) {
			opErr = ErrNotHost
			return
		}
		t.muted = muted
		t.broadcastEvent(MutedChangedEvent{
			Muted:      muted,
			ByUsername: t.hostUsername,
		})
	}); err != nil {
		return err
	}
	return opErr
}

// SetNote updates the public table note. Only the table host may invoke this operation.
func (t *Table) SetNote(ctx context.Context, actorUsername, note string) error {
	note = strings.TrimSpace(note)
	var opErr error
	if err := t.do(ctx, func(context.Context) {
		if !t.isHost(actorUsername) {
			opErr = ErrNotHost
			return
		}
		t.note = note
		t.broadcastEvent(NoteChangedEvent{Note: note})
	}); err != nil {
		return err
	}
	return opErr
}

// AddBot acquires a free AI bot from BotFactory and seats it into the lowest open seat.
// Only the host may add a bot while the table is in StateOpen.
func (t *Table) AddBot(ctx context.Context, actorUsername string) (SeatSummary, error) {
	if t.botFactory == nil {
		return SeatSummary{}, ErrBotFactoryNotConfigured
	}

	var (
		summary SeatSummary
		bot     BotHandle
		sess    *PlayerSession
		opErr   error
	)
	if err := t.do(ctx, func(actorCtx context.Context) {
		summary, bot, sess, opErr = t.handleAddBot(ctx, actorCtx, actorUsername)
	}); err != nil {
		return SeatSummary{}, err
	}
	if opErr != nil {
		return SeatSummary{}, opErr
	}
	// Start the bot goroutine outside the actor loop so it can safely submit actions back immediately.
	bot.Start(sess, t)
	return summary, nil
}

// RemoveBot removes a seated AI bot by seat number and releases it through BotFactory.
// Only the host may invoke RemoveBot.
func (t *Table) RemoveBot(ctx context.Context, actorUsername string, seat rules.Seat) error {
	if !seat.Valid() {
		return ErrInvalidSeat
	}
	var (
		detachedBot BotHandle
		opErr       error
	)
	if err := t.do(ctx, func(actorCtx context.Context) {
		if !t.isHost(actorUsername) {
			opErr = ErrNotHost
			return
		}
		slot := t.seats[seat]
		if slot == nil {
			opErr = ErrNotSeated
			return
		}
		if !slot.identity.IsBot {
			opErr = ErrNotBot
			return
		}
		detachedBot = t.handleRemoveSeat(actorCtx, seat, LeaveReasonKicked)
	}); err != nil {
		return err
	}
	t.stopAndReleaseBot(detachedBot)
	return opErr
}

// SubmitAction submits a strongly-typed rules.PlayerAction to the active match.
func (t *Table) SubmitAction(ctx context.Context, action rules.PlayerAction) error {
	var opErr error
	if err := t.do(ctx, func(actorCtx context.Context) {
		opErr = t.handleSubmitAction(actorCtx, action)
	}); err != nil {
		return err
	}
	return opErr
}

func (t *Table) removeByUsername(ctx context.Context, username string, reason LeaveReason) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return ErrNotSeated
	}
	var (
		detachedBot BotHandle
		opErr       error
	)
	if err := t.do(ctx, func(actorCtx context.Context) {
		seat := t.findSeatByUsername(username)
		if !seat.Valid() {
			opErr = ErrNotSeated
			return
		}
		detachedBot = t.handleRemoveSeat(actorCtx, seat, reason)
	}); err != nil {
		return err
	}
	t.stopAndReleaseBot(detachedBot)
	return opErr
}

func (t *Table) handleJoin(reqCtx, actorCtx context.Context, player PlayerIdentity, password string) (*PlayerSession, error) {
	if t.state == StateDissolved {
		return nil, ErrTableClosed
	}
	lower := strings.ToLower(player.Username)
	if _, kicked := t.kickedUsers[lower]; kicked {
		return nil, ErrKickedFromTable
	}
	if t.password != "" && subtle.ConstantTimeCompare([]byte(password), []byte(t.password)) != 1 {
		return nil, ErrInvalidPassword
	}
	if t.findSeatByUsername(player.Username).Valid() {
		return nil, ErrAlreadySeated
	}
	seat := t.lowestOpenSeat()
	if !seat.Valid() {
		return nil, ErrTableFull
	}
	if err := t.checkPersonalBlocks(reqCtx, player.Username); err != nil {
		return nil, err
	}

	ch := make(chan Event, t.eventBuffer)
	t.seats[seat] = &seatSlot{
		seat:     seat,
		identity: player,
		events:   ch,
	}
	sess := newPlayerSession(seat, player, ch)

	t.broadcastEvent(SeatJoinedEvent{
		Seat:        seat,
		Player:      player,
		SeatedCount: t.seatedCount(),
	})

	if t.seatedCount() == MaxSeats {
		if err := t.startMatchLocked(actorCtx); err != nil {
			t.seats[seat].closeEvents()
			t.seats[seat] = nil
			return nil, err
		}
	}

	return sess, nil
}

func (t *Table) handleAddBot(reqCtx, actorCtx context.Context, actorUsername string) (SeatSummary, BotHandle, *PlayerSession, error) {
	if !t.isHost(actorUsername) {
		return SeatSummary{}, nil, nil, ErrNotHost
	}
	if t.state != StateOpen {
		return SeatSummary{}, nil, nil, ErrNotOpen
	}
	seat := t.lowestOpenSeat()
	if !seat.Valid() {
		return SeatSummary{}, nil, nil, ErrTableFull
	}

	exclude := make([]string, 0, MaxSeats)
	for _, s := range rules.AllSeats {
		if slot := t.seats[s]; slot != nil {
			exclude = append(exclude, slot.identity.Username)
		}
	}

	acqCtx, cancel := context.WithTimeout(reqCtx, t.settleTimeout)
	defer cancel()
	bot, err := t.botFactory.AcquireBot(acqCtx, t.id, exclude)
	if err != nil {
		return SeatSummary{}, nil, nil, fmt.Errorf("acquire bot: %w", err)
	}
	if bot == nil {
		return SeatSummary{}, nil, nil, fmt.Errorf("bot factory returned nil handle: %w", ErrInvalidConfig)
	}

	id := bot.Identity()
	id.Username = strings.TrimSpace(id.Username)
	id.IsBot = true
	if err := id.Validate(); err != nil {
		t.botFactory.ReleaseBot(bot)
		return SeatSummary{}, nil, nil, fmt.Errorf("invalid bot identity: %w", err)
	}
	if t.findSeatByUsername(id.Username).Valid() {
		t.botFactory.ReleaseBot(bot)
		return SeatSummary{}, nil, nil, ErrDuplicateBot
	}

	reliefOutcome, reliefGranted := t.tryGrantBotRelief(actorCtx, id.Username)
	if reliefGranted {
		id.Balance = reliefOutcome.NewBalance
	}

	ch := make(chan Event, t.eventBuffer)
	t.seats[seat] = &seatSlot{
		seat:     seat,
		identity: id,
		events:   ch,
		bot:      bot,
	}
	sess := newPlayerSession(seat, id, ch)

	t.broadcastEvent(SeatJoinedEvent{
		Seat:        seat,
		Player:      id,
		SeatedCount: t.seatedCount(),
	})
	if reliefGranted {
		t.broadcastEvent(BotReliefEvent{
			Seat:       seat,
			Username:   id.Username,
			OldBalance: reliefOutcome.OldBalance,
			NewBalance: reliefOutcome.NewBalance,
			ExpPenalty: reliefOutcome.ExpPenalty,
			OldLevel:   reliefOutcome.OldLevel,
			NewLevel:   reliefOutcome.NewLevel,
		})
	}

	if t.seatedCount() == MaxSeats {
		if err := t.startMatchLocked(actorCtx); err != nil {
			t.seats[seat].closeEvents()
			t.seats[seat] = nil
			t.botFactory.ReleaseBot(bot)
			return SeatSummary{}, nil, nil, err
		}
	}

	return SeatSummary{
		Seat:     seat,
		Username: id.Username,
		Balance:  id.Balance,
		IsHost:   false,
		IsBot:    true,
	}, bot, sess, nil
}

func (t *Table) checkPersonalBlocks(ctx context.Context, joiner string) error {
	if t.blockChecker == nil {
		return nil
	}
	checkCtx, cancel := context.WithTimeout(ctx, t.settleTimeout)
	defer cancel()

	for _, s := range rules.AllSeats {
		slot := t.seats[s]
		if slot == nil || slot.identity.IsBot {
			continue
		}
		seatedUser := slot.identity.Username
		blocked, err := t.blockChecker.IsBlocked(checkCtx, seatedUser, joiner)
		if err != nil {
			return fmt.Errorf("check blocklist (%s -> %s): %w", seatedUser, joiner, err)
		}
		if blocked {
			return ErrBlockedByTableMember
		}
		reverseBlocked, err := t.blockChecker.IsBlocked(checkCtx, joiner, seatedUser)
		if err != nil {
			return fmt.Errorf("check blocklist (%s -> %s): %w", joiner, seatedUser, err)
		}
		if reverseBlocked {
			return ErrBlockedByTableMember
		}
	}
	return nil
}

const maxSyncAutoPlaySteps = 512

func (t *Table) handleSubmitAction(actorCtx context.Context, action rules.PlayerAction) error {
	if t.state != StatePlaying {
		return ErrNotPlaying
	}
	if (action.Kind == rules.ActionDraw || action.Kind == rules.ActionDiscard) && t.isRiichiSeat(action.Seat) {
		return ErrRiichiAutoPlay
	}
	elapsed := max(time.Duration(0), t.clock().Sub(t.turnStartedAt))
	events, err := t.match.Apply(action, elapsed)
	if err != nil {
		return err
	}
	t.turnStartedAt = t.clock()
	t.processMatchEvents(actorCtx, events)
	t.reconcileAutoPlay(actorCtx)
	return nil
}

func (t *Table) stopAutoPlayTimer() {
	if t.autoPlayTimer != nil {
		t.autoPlayTimer.Stop()
		t.autoPlayTimer = nil
		t.autoPlayCh = nil
	}
}

func (t *Table) isRiichiSeat(seat rules.Seat) bool {
	if t.state != StatePlaying || t.match == nil || !seat.Valid() {
		return false
	}
	snap, ok := t.match.HandSnapshotFor(seat)
	return ok && snap.Riichi[seat]
}

func (t *Table) nextAutoPlayAction() (rules.PlayerAction, bool) {
	if t.state != StatePlaying || t.match == nil || t.match.Phase() != rules.MatchPhaseInHand {
		return rules.PlayerAction{}, false
	}
	snap, ok := t.match.HandSnapshotFor(rules.Seat1)
	if !ok || !snap.CurrentTurn.Valid() || !snap.Riichi[snap.CurrentTurn] {
		return rules.PlayerAction{}, false
	}
	active := snap.CurrentTurn
	switch snap.TurnPhase {
	case rules.PhaseWaitDraw:
		return rules.PlayerAction{Seat: active, Kind: rules.ActionDraw}, true
	case rules.PhaseWaitDiscard:
		activeSnap, ok := t.match.HandSnapshotFor(active)
		if !ok || !activeSnap.Private.LastDrawn.Valid() {
			return rules.PlayerAction{}, false
		}
		return rules.PlayerAction{
			Seat: active,
			Kind: rules.ActionDiscard,
			Tile: activeSnap.Private.LastDrawn,
		}, true
	case rules.PhaseUnknown, rules.PhaseNotStarted, rules.PhaseWaitSelfDeclare, rules.PhaseWaitClaims, rules.PhaseWaitChowChoice, rules.PhaseHandEnded:
		return rules.PlayerAction{}, false
	default:
		return rules.PlayerAction{}, false
	}
}

func (t *Table) reconcileAutoPlay(actorCtx context.Context) {
	t.stopAutoPlayTimer()
	if t.autoPlayDelay == 0 {
		for range maxSyncAutoPlaySteps {
			action, ok := t.nextAutoPlayAction()
			if !ok {
				return
			}
			if !t.applyAutoPlayAction(actorCtx, action) {
				return
			}
		}
		return
	}
	if _, ok := t.nextAutoPlayAction(); ok {
		t.autoPlayTimer = time.NewTimer(t.autoPlayDelay)
		t.autoPlayCh = t.autoPlayTimer.C
	}
}

func (t *Table) stepAutoPlay(actorCtx context.Context) {
	action, ok := t.nextAutoPlayAction()
	if !ok {
		return
	}
	if !t.applyAutoPlayAction(actorCtx, action) {
		return
	}
	t.reconcileAutoPlay(actorCtx)
}

func (t *Table) applyAutoPlayAction(actorCtx context.Context, action rules.PlayerAction) bool {
	events, err := t.match.Apply(action, 0)
	if err != nil {
		t.log().DebugContext(actorCtx, "riichi auto-play action skipped",
			"table_id", t.id,
			"seat", action.Seat,
			"action_kind", action.Kind,
			"err", err,
		)
		return false
	}
	t.turnStartedAt = t.clock()
	t.processMatchEvents(actorCtx, events)
	return t.state == StatePlaying
}

func (t *Table) handleRemoveSeat(actorCtx context.Context, seat rules.Seat, reason LeaveReason) BotHandle {
	slot := t.seats[seat]
	if slot == nil {
		return nil
	}
	t.stopAutoPlayTimer()

	wasPlaying := t.state == StatePlaying
	if wasPlaying && t.match != nil && t.match.Phase() == rules.MatchPhaseInHand {
		if abortEvents, err := t.match.PlayerLeft(seat); err == nil {
			t.routeRulesEvents(abortEvents)
			t.maybeRecordAbandon(actorCtx, slot, reason, abortEvents)
		}
	}

	// Host departure in any state dissolves the entire table.
	if seat == rules.Seat1 {
		t.dissolveInternal(LeaveReasonHostLeft)
		return nil
	}

	leftUsername := slot.identity.Username
	leftIsBot := slot.identity.IsBot
	bot := slot.bot
	slot.bot = nil

	t.seats[seat] = nil
	if wasPlaying {
		t.state = StateOpen
		t.cycleStartedAt = time.Time{}
	}

	leftEv := SeatLeftEvent{
		Seat:        seat,
		Username:    leftUsername,
		IsBot:       leftIsBot,
		Reason:      reason,
		SeatedCount: t.seatedCount(),
	}
	if reason != LeaveReasonSlowConsumer {
		t.deliverToSlot(slot, leftEv)
	}
	slot.closeEvents()
	t.broadcastEvent(leftEv)

	return bot
}

func (t *Table) startMatchLocked(actorCtx context.Context) error {
	balances := make(map[rules.Seat]int, MaxSeats)
	for _, s := range rules.AllSeats {
		balances[s] = t.seats[s].identity.Balance
	}
	events, err := t.match.StartMatch(balances)
	if err != nil {
		return fmt.Errorf("start match: %w", err)
	}
	t.state = StatePlaying
	t.advanceHand()
	now := t.clock()
	t.turnStartedAt = now
	t.cycleStartedAt = now
	t.processMatchEvents(actorCtx, events)
	t.reconcileAutoPlay(actorCtx)
	return nil
}

func (t *Table) dissolveInternal(reason LeaveReason) {
	if t.state == StateDissolved {
		return
	}
	t.stopAutoPlayTimer()
	t.cycleStartedAt = time.Time{}
	t.state = StateDissolved
	t.broadcastEvent(DissolvedEvent{
		Reason:       reason,
		HostUsername: t.hostUsername,
	})
}

func (t *Table) buildSummary() Summary {
	seats := make([]SeatSummary, 0, MaxSeats)
	for _, s := range rules.AllSeats {
		slot := t.seats[s]
		if slot == nil {
			continue
		}
		seats = append(seats, SeatSummary{
			Seat:     s,
			Username: slot.identity.Username,
			Balance:  slot.identity.Balance,
			IsHost:   s == rules.Seat1,
			IsBot:    slot.identity.IsBot,
		})
	}
	return Summary{
		TableID:      t.id,
		NodeName:     t.nodeName,
		HostUsername: t.hostUsername,
		Note:         t.note,
		Base:         t.base,
		PerFan:       t.perFan,
		Muted:        t.muted,
		HasPassword:  t.password != "",
		State:        t.state,
		Seats:        seats,
	}
}

func (t *Table) isHost(username string) bool {
	return t.seats[rules.Seat1] != nil &&
		strings.EqualFold(strings.TrimSpace(username), t.seats[rules.Seat1].identity.Username)
}

func (t *Table) lowestOpenSeat() rules.Seat {
	for _, s := range rules.AllSeats {
		if t.seats[s] == nil {
			return s
		}
	}
	return rules.SeatUnknown
}

func (t *Table) seatedCount() int {
	n := 0
	for _, s := range rules.AllSeats {
		if t.seats[s] != nil {
			n++
		}
	}
	return n
}

func (t *Table) findSeatByUsername(username string) rules.Seat {
	username = strings.TrimSpace(username)
	if username == "" {
		return rules.SeatUnknown
	}
	for _, s := range rules.AllSeats {
		if slot := t.seats[s]; slot != nil && strings.EqualFold(slot.identity.Username, username) {
			return s
		}
	}
	return rules.SeatUnknown
}
