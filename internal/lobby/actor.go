package lobby

import (
	"cmp"
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type sessionSlot struct {
	id        string
	username  string
	lower     string
	account   AccountInfo
	note      string
	position  Position
	tableID   string
	hostLower string
	seat      rules.Seat
	events    chan Event
	closeOnce sync.Once
	slow      bool
}

func (s *sessionSlot) closeEvents() {
	s.closeOnce.Do(func() {
		close(s.events)
	})
}

type tableEntry struct {
	id           string
	hostUsername string
	hostLower    string
	tbl          *table.Table
}

type detachCleanup struct {
	tbl      *table.Table
	username string
	isHost   bool
}

// Lobby is a per-node Single-Owner Actor coordinating authenticated sessions,
// table registry lifecycle, slash commands, and RBAC moderation.
type Lobby struct {
	nodeName       string
	bootID         string
	maxOnline      int
	eventBuffer    int
	storeTimeout   time.Duration
	tableOpTimeout time.Duration
	accounts       AccountStore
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

	// Single-owner actor state (mutated strictly inside run goroutine).
	sessionsByID   map[string]*sessionSlot
	sessionsByUser map[string]*sessionSlot
	tablesByID     map[string]*tableEntry
	tablesByHost   map[string]*tableEntry
	nextSessionSeq uint64
	nextTableSeq   uint64

	cmdCh         chan func(context.Context)
	cancel        context.CancelFunc
	stopping      chan struct{}
	done          chan struct{}
	tableWatchers sync.WaitGroup
}

// NewLobby validates dependencies and options, starts the dedicated Single-Owner Lobby Actor
// goroutine, and returns the live Lobby handle.
func NewLobby(ctx context.Context, accounts AccountStore, opts ...Option) (*Lobby, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context must not be nil: %w", ErrInvalidConfig)
	}
	if accounts == nil {
		return nil, fmt.Errorf("account store must not be nil: %w", ErrInvalidConfig)
	}
	cfg, err := applyOptions(opts...)
	if err != nil {
		return nil, err
	}
	if cfg.rngFactory == nil {
		cfg.rngFactory = defaultCryptoSeededRNG
	}

	actorCtx, cancel := context.WithCancel(ctx)
	l := &Lobby{
		nodeName:       cfg.nodeName,
		bootID:         strings.ToLower(crand.Text()[:8]),
		maxOnline:      cfg.maxOnline,
		eventBuffer:    cfg.eventBuffer,
		storeTimeout:   cfg.storeTimeout,
		tableOpTimeout: cfg.tableOpTimeout,
		accounts:       accounts,
		handSettler:    cfg.handSettler,
		botFactory:     cfg.botFactory,
		botRelief:      cfg.botRelief,
		blockChecker:   cfg.blockChecker,
		tableOpts:      slices.Clone(cfg.tableOpts),
		shutdownFn:     cfg.shutdownFn,
		clock:          cfg.clock,
		rngFactory:     cfg.rngFactory,
		metrics:        cfg.metrics,
		logger:         cfg.logger,
		sessionsByID:   make(map[string]*sessionSlot),
		sessionsByUser: make(map[string]*sessionSlot),
		tablesByID:     make(map[string]*tableEntry),
		tablesByHost:   make(map[string]*tableEntry),
		cmdCh:          make(chan func(context.Context)),
		cancel:         cancel,
		stopping:       make(chan struct{}),
		done:           make(chan struct{}),
	}

	go l.run(actorCtx)
	return l, nil
}

// NodeName returns the immutable human-readable node identifier.
func (l *Lobby) NodeName() string { return l.nodeName }

// Done returns a channel that closes after the Lobby Actor, all sessions, and all managed tables stop.
func (l *Lobby) Done() <-chan struct{} { return l.done }

// Close gracefully disconnects all sessions, closes all tables, and blocks until the Lobby exits.
// Close is safe to call multiple times concurrently.
func (l *Lobby) Close() {
	l.cancel()
	<-l.done
}

func (l *Lobby) run(ctx context.Context) {
	defer close(l.done)
	for {
		select {
		case <-ctx.Done():
			l.shutdownAll()
			return
		case fn := <-l.cmdCh:
			fn(ctx)
			l.flushSlowConsumers(ctx)
		}
	}
}

func (l *Lobby) shutdownAll() {
	close(l.stopping)

	for _, slot := range l.sessionsByID {
		l.deliverNonBlocking(slot, DisconnectedEvent{
			Reason:  DisconnectServerShutdown,
			Message: "伺服器正在關閉，連線已中斷",
		})
		slot.closeEvents()
	}
	clear(l.sessionsByID)
	clear(l.sessionsByUser)
	l.metrics.SetLobbyHumanSessionsActive(0)

	tables := make([]*table.Table, 0, len(l.tablesByID))
	for _, entry := range l.tablesByID {
		tables = append(tables, entry.tbl)
	}
	clear(l.tablesByID)
	clear(l.tablesByHost)

	for _, tbl := range tables {
		tbl.Close()
	}
	l.tableWatchers.Wait()
}

func (l *Lobby) do(ctx context.Context, fn func(actorCtx context.Context)) error {
	if ctx == nil {
		return fmt.Errorf("context must not be nil: %w", ErrInvalidConfig)
	}
	select {
	case <-l.stopping:
		return ErrLobbyClosed
	default:
	}

	doneCh := make(chan struct{})
	wrapped := func(actorCtx context.Context) {
		defer close(doneCh)
		fn(actorCtx)
	}

	select {
	case l.cmdCh <- wrapped:
	case <-l.stopping:
		return ErrLobbyClosed
	case <-ctx.Done():
		return ctx.Err()
	}

	select {
	case <-doneCh:
		return nil
	case <-l.stopping:
		return ErrLobbyClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LookupAccount checks whether username exists in AccountStore without mutating online state.
func (l *Lobby) LookupAccount(ctx context.Context, username string) (AccountInfo, error) {
	if err := l.ensureOpen(); err != nil {
		return AccountInfo{}, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	return l.accounts.GetAccount(storeCtx, username)
}

// Login authenticates credentials outside the Actor loop (avoiding Argon2id head-of-line blocking),
// hydrates default note preferences, and atomically registers the ClientSession in the Lobby Actor.
func (l *Lobby) Login(ctx context.Context, username, password string, forceKickDuplicate bool) (*ClientSession, AuthOutcome, error) {
	if err := l.ensureOpen(); err != nil {
		return nil, AuthOutcome{}, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	outcome, err := l.accounts.Authenticate(storeCtx, username, password, l.nodeName)
	cancel()
	if err != nil {
		return nil, AuthOutcome{}, err
	}

	prefs := l.loadPreferences(ctx, outcome.Account.Username)
	outcome.Preferences = prefs
	sess, err := l.registerSession(ctx, outcome.Account, strings.TrimSpace(prefs.DefaultNote), forceKickDuplicate)
	if err != nil {
		return nil, AuthOutcome{}, err
	}
	return sess, outcome, nil
}

// Register creates a new human account outside the Actor loop and immediately opens a ClientSession.
func (l *Lobby) Register(ctx context.Context, username, password string) (*ClientSession, AccountInfo, error) {
	if err := l.ensureOpen(); err != nil {
		return nil, AccountInfo{}, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	acc, err := l.accounts.CreateAccount(storeCtx, username, password)
	cancel()
	if err != nil {
		return nil, AccountInfo{}, err
	}

	prefs := l.loadPreferences(ctx, acc.Username)
	sess, err := l.registerSession(ctx, acc, strings.TrimSpace(prefs.DefaultNote), false)
	if err != nil {
		return nil, AccountInfo{}, err
	}
	return sess, acc, nil
}

// SessionPreferences returns the latest persisted UserPreferences for an active session.
func (l *Lobby) SessionPreferences(ctx context.Context, sessionID string) (UserPreferences, error) {
	if err := l.ensureOpen(); err != nil {
		return UserPreferences{}, err
	}
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return UserPreferences{}, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	return l.accounts.GetPreferences(storeCtx, username)
}

// ChangePassword verifies oldPassword and updates the account password for an active session.
func (l *Lobby) ChangePassword(ctx context.Context, sessionID, oldPassword, newPassword string) error {
	username, err := l.sessionUsername(ctx, sessionID)
	if err != nil {
		return err
	}
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	return l.accounts.ChangePassword(storeCtx, username, oldPassword, newPassword)
}

// Disconnect cleanly removes an active session, detaching or dissolving any table seat it held.
func (l *Lobby) Disconnect(ctx context.Context, sessionID string, reason DisconnectReason) error {
	if !reason.Valid() {
		reason = DisconnectClientClosed
	}
	var (
		cleanup *detachCleanup
		opErr   error
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		cleanup = l.removeSessionLocked(slot, reason, disconnectMessageFor(reason))
	}); err != nil {
		return err
	}
	l.runDetachCleanup(ctx, cleanup)
	return opErr
}

// Summary returns a point-in-time snapshot of the node name, online count, and active tables.
func (l *Lobby) Summary(ctx context.Context) (Summary, error) {
	var (
		onlineCount int
		entries     []*tableEntry
	)
	if err := l.do(ctx, func(context.Context) {
		onlineCount = len(l.sessionsByID)
		entries = make([]*tableEntry, 0, len(l.tablesByID))
		for _, e := range l.tablesByID {
			entries = append(entries, e)
		}
	}); err != nil {
		return Summary{}, err
	}

	listings := l.collectTableListings(ctx, entries, false)
	return Summary{
		NodeName:    l.nodeName,
		OnlineCount: onlineCount,
		TableCount:  len(listings),
		Tables:      listings,
	}, nil
}

// ExecuteLine parses a raw user input line and dispatches the resulting strongly typed Command.
func (l *Lobby) ExecuteLine(ctx context.Context, sessionID, rawLine string) error {
	cmd := ParseCommand(rawLine)
	return l.ExecuteCommand(ctx, sessionID, cmd)
}

// ExecuteCommand dispatches a strongly typed Command for an authenticated session.
func (l *Lobby) ExecuteCommand(ctx context.Context, sessionID string, cmd Command) error {
	if err := l.ensureOpen(); err != nil {
		return err
	}
	switch c := cmd.(type) {
	case EmptyCommand:
		return nil
	case InvalidCommand:
		return l.sendNotice(ctx, sessionID, c.Reason, true)
	case UnknownCommand:
		return l.sendNotice(ctx, sessionID, "沒有這個指令", true)
	case BroadcastCommand:
		return l.handleBroadcast(ctx, sessionID, c)
	default:
		return l.dispatchCommand(ctx, sessionID, cmd)
	}
}

func (l *Lobby) dispatchCommand(ctx context.Context, sessionID string, cmd Command) error {
	if err := l.dispatchTableOrQueryCommand(ctx, sessionID, cmd); !errors.Is(err, errUnhandledCommand) {
		return err
	}
	if err := l.dispatchCommOrModCommand(ctx, sessionID, cmd); !errors.Is(err, errUnhandledCommand) {
		return err
	}
	return l.sendNotice(ctx, sessionID, "沒有這個指令", true)
}

var errUnhandledCommand = errors.New("unhandled command")

func (l *Lobby) handleBroadcast(ctx context.Context, sessionID string, cmd BroadcastCommand) error {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		if !slot.account.HasPermission(PermServerAnnounce) {
			l.deliver(slot, NoticeEvent{Text: "權限不足，無法執行廣播", IsError: true})
			return
		}
		if cmd.Text == "" {
			l.deliver(slot, NoticeEvent{Text: "請輸入要廣播的訊息內容", IsError: true})
			return
		}
		ev := BroadcastEvent{From: slot.username, Message: cmd.Text}
		for _, target := range l.sessionsByID {
			l.deliver(target, ev)
		}
	}); err != nil {
		return err
	}
	return opErr
}

func (l *Lobby) registerSession(
	ctx context.Context,
	acc AccountInfo,
	defaultNote string,
	forceKickDuplicate bool,
) (*ClientSession, error) {
	lower := strings.ToLower(acc.Username)
	var (
		sess    *ClientSession
		cleanup *detachCleanup
		opErr   error
	)
	if err := l.do(ctx, func(context.Context) {
		existing, dup := l.sessionsByUser[lower]
		if dup && !forceKickDuplicate {
			opErr = ErrAlreadyOnline
			return
		}
		if !dup && len(l.sessionsByID) >= l.maxOnline {
			opErr = ErrServerFull
			return
		}
		if dup {
			cleanup = l.removeSessionLocked(existing, DisconnectDuplicateLogin, disconnectMessageFor(DisconnectDuplicateLogin))
		}
		l.nextSessionSeq++
		id := fmt.Sprintf("sess-%d", l.nextSessionSeq)
		ch := make(chan Event, l.eventBuffer)
		slot := &sessionSlot{
			id:       id,
			username: acc.Username,
			lower:    lower,
			account:  cloneAccountSnapshot(acc),
			note:     defaultNote,
			position: PositionIdle,
			events:   ch,
		}
		l.sessionsByID[id] = slot
		l.sessionsByUser[lower] = slot
		l.metrics.SetLobbyHumanSessionsActive(int64(len(l.sessionsByID)))
		sess = newClientSession(id, acc.Username, ch)
	}); err != nil {
		return nil, err
	}
	l.runDetachCleanup(ctx, cleanup)
	if opErr != nil {
		return nil, opErr
	}
	return sess, nil
}

func (l *Lobby) removeSessionLocked(slot *sessionSlot, reason DisconnectReason, msg string) *detachCleanup {
	delete(l.sessionsByID, slot.id)
	if cur, ok := l.sessionsByUser[slot.lower]; ok && cur.id == slot.id {
		delete(l.sessionsByUser, slot.lower)
	}
	l.metrics.SetLobbyHumanSessionsActive(int64(len(l.sessionsByID)))

	var cleanup *detachCleanup
	if slot.tableID != "" {
		if entry, ok := l.tablesByID[slot.tableID]; ok {
			cleanup = &detachCleanup{
				tbl:      entry.tbl,
				username: slot.username,
				isHost:   slot.position == PositionHost,
			}
		}
		slot.position = PositionIdle
		slot.tableID = ""
		slot.hostLower = ""
		slot.seat = rules.SeatUnknown
	}

	l.deliverNonBlocking(slot, DisconnectedEvent{Reason: reason, Message: msg})
	slot.closeEvents()
	return cleanup
}

func (l *Lobby) runDetachCleanup(ctx context.Context, cleanup *detachCleanup) {
	if cleanup == nil || cleanup.tbl == nil {
		return
	}
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.tableOpTimeout)
	defer cancel()
	if err := cleanup.tbl.Disconnect(opCtx, cleanup.username); err != nil && !errors.Is(err, table.ErrTableClosed) && !errors.Is(err, table.ErrNotSeated) {
		l.logger.WarnContext(opCtx, "table disconnect cleanup failed",
			"username", cleanup.username,
			"err", err,
		)
	}
}

func (l *Lobby) deliver(slot *sessionSlot, ev Event) {
	if slot == nil || slot.slow {
		return
	}
	select {
	case slot.events <- ev:
	default:
		slot.slow = true
	}
}

func (l *Lobby) deliverNonBlocking(slot *sessionSlot, ev Event) {
	if slot == nil {
		return
	}
	select {
	case slot.events <- ev:
	default:
	}
}

func (l *Lobby) flushSlowConsumers(ctx context.Context) {
	var cleanups []*detachCleanup
	for _, slot := range l.sessionsByID {
		if !slot.slow {
			continue
		}
		cleanup := l.removeSessionLocked(slot, DisconnectSlowConsumer, disconnectMessageFor(DisconnectSlowConsumer))
		if cleanup != nil {
			cleanups = append(cleanups, cleanup)
		}
	}
	cleanupCtx := context.WithoutCancel(ctx)
	for _, cleanup := range cleanups {
		l.tableWatchers.Go(func() {
			l.runDetachCleanup(cleanupCtx, cleanup)
		})
	}
}

func (l *Lobby) sendNotice(ctx context.Context, sessionID, text string, isErr bool) error {
	var opErr error
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		l.deliver(slot, NoticeEvent{Text: text, IsError: isErr})
	}); err != nil {
		return err
	}
	return opErr
}

func (l *Lobby) sessionUsername(ctx context.Context, sessionID string) (string, error) {
	var (
		username string
		opErr    error
	)
	if err := l.do(ctx, func(context.Context) {
		slot, ok := l.sessionsByID[sessionID]
		if !ok {
			opErr = ErrSessionNotFound
			return
		}
		username = slot.username
	}); err != nil {
		return "", err
	}
	return username, opErr
}

func (l *Lobby) loadPreferences(ctx context.Context, username string) UserPreferences {
	storeCtx, cancel := context.WithTimeout(ctx, l.storeTimeout)
	defer cancel()
	prefs, err := l.accounts.GetPreferences(storeCtx, username)
	if err != nil {
		return UserPreferences{}
	}
	return prefs
}

func (l *Lobby) collectTableListings(ctx context.Context, entries []*tableEntry, freeOnly bool) []TableListing {
	out := make([]TableListing, 0, len(entries))
	for _, entry := range entries {
		opCtx, cancel := context.WithTimeout(ctx, l.tableOpTimeout)
		sum, err := entry.tbl.Summary(opCtx)
		cancel()
		if err != nil {
			continue
		}
		if freeOnly && (sum.State != table.StateOpen || len(sum.Seats) >= table.MaxSeats) {
			continue
		}
		out = append(out, TableListing{
			TableID:      entry.id,
			HostUsername: entry.hostUsername,
			Note:         sum.Note,
			Base:         sum.Base,
			PerFan:       sum.PerFan,
			State:        sum.State,
			SeatedCount:  len(sum.Seats),
			MaxSeats:     table.MaxSeats,
			HasPassword:  sum.HasPassword,
			Muted:        sum.Muted,
		})
	}
	slices.SortFunc(out, func(a, b TableListing) int {
		return cmp.Compare(strings.ToLower(a.HostUsername), strings.ToLower(b.HostUsername))
	})
	return out
}

func (l *Lobby) ensureOpen() error {
	select {
	case <-l.stopping:
		return ErrLobbyClosed
	default:
		return nil
	}
}

func cloneAccountSnapshot(a AccountInfo) AccountInfo {
	cp := a
	cp.Roles = slices.Clone(a.Roles)
	if a.LastLoginAt != nil {
		ts := *a.LastLoginAt
		cp.LastLoginAt = &ts
	}
	return cp
}

func disconnectMessageFor(reason DisconnectReason) string {
	switch reason {
	case DisconnectQuit:
		return "已離開大廳，感謝遊玩"
	case DisconnectClientClosed:
		return "連線已關閉"
	case DisconnectDuplicateLogin:
		return "您的帳號已在其他連線重複登入，此連線已中斷"
	case DisconnectKicked:
		return "您已被管理員強制中斷連線"
	case DisconnectBanned:
		return "您的帳號已被封鎖，連線已中斷"
	case DisconnectSlowConsumer:
		return "連線回應過慢，系統已自動中斷連線"
	case DisconnectServerShutdown:
		return "伺服器正在關閉，連線已中斷"
	case DisconnectUnknown:
		return "連線已中斷"
	default:
		return "連線已中斷"
	}
}

func defaultCryptoSeededRNG() rand.Source {
	var seed [16]byte
	if _, err := crand.Read(seed[:]); err != nil {
		now := uint64(time.Now().UnixNano())
		return rand.NewPCG(now, now^0x9e3779b97f4a7c15)
	}
	return rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:]))
}
