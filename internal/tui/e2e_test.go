package tui

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// memAccountStore is an in-memory lobby.AccountStore used strictly for internal/tui E2E tests
// without importing internal/store.
type memAccountStore struct {
	mu       sync.Mutex
	nextID   int64
	accounts map[string]*memAccount
}

type memAccount struct {
	info     lobby.AccountInfo
	password string
	prefs    lobby.UserPreferences
}

func newMemAccountStore() *memAccountStore {
	return &memAccountStore{
		nextID:   1,
		accounts: make(map[string]*memAccount),
	}
}

func (s *memAccountStore) GetAccount(_ context.Context, username string) (lobby.AccountInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.accounts[strings.ToLower(username)]
	if !ok {
		return lobby.AccountInfo{}, lobby.ErrAccountNotFound
	}
	return rec.info, nil
}

func (s *memAccountStore) CreateAccount(_ context.Context, username, password string) (lobby.AccountInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(password) < 8 {
		return lobby.AccountInfo{}, lobby.ErrInvalidPassword
	}
	lower := strings.ToLower(username)
	if _, exists := s.accounts[lower]; exists {
		return lobby.AccountInfo{}, lobby.ErrUsernameTaken
	}
	id := s.nextID
	s.nextID++
	info := lobby.AccountInfo{
		ID:        id,
		Username:  username,
		Balance:   20000,
		CreatedAt: time.Now().UTC(),
		Roles:     []lobby.Role{lobby.RolePlayer},
	}
	s.accounts[lower] = &memAccount{
		info:     info,
		password: password,
		prefs: lobby.UserPreferences{
			DefaultNote:  "Welcome!",
			Beep:         lobby.BeepPrefs{Turn: true, Chat: true, Invite: true, Prompt: true},
			FunctionKeys: map[string]string{"F1": "/free", "F2": "/player", "F3": "/table", "F4": "/stat"},
		},
	}
	return info, nil
}

func (s *memAccountStore) Authenticate(_ context.Context, username, password, nodeName string) (lobby.AuthOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.accounts[strings.ToLower(username)]
	if !ok {
		return lobby.AuthOutcome{}, lobby.ErrAccountNotFound
	}
	if rec.password != password {
		return lobby.AuthOutcome{}, lobby.ErrInvalidCredentials
	}
	rec.info.LoginCount++
	rec.info.LastNodeName = nodeName
	return lobby.AuthOutcome{Account: rec.info, Preferences: rec.prefs}, nil
}

func (s *memAccountStore) ChangePassword(_ context.Context, username, oldPw, newPw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.accounts[strings.ToLower(username)]
	if !ok {
		return lobby.ErrAccountNotFound
	}
	if rec.password != oldPw {
		return lobby.ErrInvalidCredentials
	}
	rec.password = newPw
	return nil
}

func (s *memAccountStore) GetAccountRank(_ context.Context, _ string) (lobby.AccountRank, error) {
	return lobby.AccountRank{}, nil
}

func (s *memAccountStore) GetPreferences(_ context.Context, username string) (lobby.UserPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.accounts[strings.ToLower(username)]
	if !ok {
		return lobby.UserPreferences{}, lobby.ErrAccountNotFound
	}
	return rec.prefs, nil
}

func (s *memAccountStore) SavePreferences(_ context.Context, username string, prefs lobby.UserPreferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.accounts[strings.ToLower(username)]
	if !ok {
		return lobby.ErrAccountNotFound
	}
	rec.prefs = prefs
	return nil
}

func (s *memAccountStore) BlockUser(_ context.Context, _, _ string) error         { return nil }
func (s *memAccountStore) UnblockUser(_ context.Context, _, _ string) error       { return nil }
func (s *memAccountStore) IsBlocked(_ context.Context, _, _ string) (bool, error) { return false, nil }

func (s *memAccountStore) ListBlockedUsers(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}

func (s *memAccountStore) AssignRole(_ context.Context, _, _ string, _ lobby.Role, _ string) error {
	return nil
}

func (s *memAccountStore) RevokeRole(_ context.Context, _, _ string, _ lobby.Role, _ string) error {
	return nil
}

func (s *memAccountStore) BanAccount(_ context.Context, _, _, _ string, _ *time.Time) error {
	return nil
}
func (s *memAccountStore) UnbanAccount(_ context.Context, _, _, _ string) error { return nil }

// simplePassBot is a lightweight deterministic table.BotHandle that always draws, discards its drawn
// tile, passes claims, and readies up for the next hand.
type simplePassBot struct {
	identity table.PlayerIdentity
	stopCh   chan struct{}
	doneCh   chan struct{}
	once     sync.Once
}

func (b *simplePassBot) Identity() table.PlayerIdentity { return b.identity }

func (b *simplePassBot) Start(p table.Player, sub table.ActionSubmitter) {
	go func() {
		defer close(b.doneCh)
		var hand []rules.Tile
		for {
			select {
			case <-b.stopCh:
				return
			case ev, ok := <-p.Events():
				if !ok {
					return
				}
				re, isRules := ev.(table.RulesEvent)
				if !isRules {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				switch r := re.Event.(type) {
				case rules.HandDealtEvent:
					hand = slices.Clone(r.Tiles)
					if len(hand)%3 == 2 {
						tile := hand[len(hand)-1]
						if submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionDiscard, Tile: tile}) {
							hand = hand[:len(hand)-1]
						}
					}
				case rules.DrawPromptEvent:
					if r.Seat == p.Seat() {
						submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionDraw})
					}
				case rules.TileDrawnEvent:
					if r.Seat == p.Seat() {
						hand = append(hand, r.Tile)
						if submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionDiscard, Tile: r.Tile}) {
							if idx := slices.Index(hand, r.Tile); idx >= 0 {
								hand = slices.Delete(hand, idx, idx+1)
							}
						}
					}
				case rules.SelfDeclarePromptEvent:
					if r.Seat == p.Seat() {
						if r.CanSelfWin {
							submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionSelfDeclare, SelfDeclare: rules.SelfDeclareSelfWin})
						} else if submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionSelfDeclare, SelfDeclare: rules.SelfDeclarePass}) && len(hand) > 0 {
							tile := hand[len(hand)-1]
							if submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionDiscard, Tile: tile}) {
								hand = hand[:len(hand)-1]
							}
						}
					}
				case rules.ClaimPromptEvent:
					if r.Seat == p.Seat() {
						submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionClaim, Claim: rules.ClaimPass})
					}
				case rules.WaitReadyEvent:
					submitBotAction(ctx, sub, rules.PlayerAction{Seat: p.Seat(), Kind: rules.ActionReady})
				}
				cancel()
			}
		}
	}()
}

func submitBotAction(ctx context.Context, sub table.ActionSubmitter, act rules.PlayerAction) bool {
	return sub.SubmitAction(ctx, act) == nil
}

func (b *simplePassBot) Stop() {
	b.once.Do(func() { close(b.stopCh) })
	<-b.doneCh
}

type simpleBotFactory struct {
	mu  sync.Mutex
	seq int
}

func (f *simpleBotFactory) AcquireBot(_ context.Context, _ string, _ []string) (table.BotHandle, error) {
	f.mu.Lock()
	idx := f.seq
	f.seq++
	f.mu.Unlock()
	return &simplePassBot{
		identity: table.PlayerIdentity{Username: fmt.Sprintf("QKMJ%d", idx%10), Balance: 20000, IsBot: true},
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}, nil
}

func (*simpleBotFactory) ReleaseBot(_ table.BotHandle) {}

// runAsyncDriver simulates the Bubble Tea runtime loop in-process without needing a TTY.
type testDriver struct {
	t      *testing.T
	model  *Model
	msgCh  chan tea.Msg
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newTestDriver(t *testing.T, m *Model) *testDriver {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	d := &testDriver{
		t:      t,
		model:  m,
		msgCh:  make(chan tea.Msg, 256),
		cancel: cancel,
	}
	t.Cleanup(func() {
		cancel()
		d.wg.Wait()
	})
	_ = ctx
	return d
}

func (d *testDriver) spawnCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	d.wg.Go(func() {
		msg := cmd()
		if msg == nil {
			return
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				d.spawnCmd(sub)
			}
			return
		}
		select {
		case d.msgCh <- msg:
		case <-d.t.Context().Done():
		}
	})
}

func (d *testDriver) send(msg tea.Msg) {
	next, cmd := d.model.Update(msg)
	nextModel, ok := next.(*Model)
	if !ok {
		d.t.Fatalf("unexpected tea.Model type %T", next)
	}
	d.model = nextModel
	d.spawnCmd(cmd)
}

func (d *testDriver) typeAndEnter(text string) {
	for _, r := range text {
		d.send(keyText(string(r)))
	}
	d.send(keyCode(tea.KeyEnter))
}

func (d *testDriver) drainUntil(timeout time.Duration, cond func() bool) bool {
	deadline := time.After(timeout)
	for {
		if cond() {
			return true
		}
		select {
		case msg := <-d.msgCh:
			if _, isQuit := msg.(tea.QuitMsg); isQuit {
				return cond()
			}
			d.send(msg)
		case <-deadline:
			return cond()
		}
	}
}

func TestTUI_EndToEndFullHandThroughRealLobbyAndTable(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st := newMemAccountStore()
	lb, err := lobby.NewLobby(
		ctx,
		st,
		lobby.WithNodeName("swift-crane"),
		lobby.WithBotFactory(&simpleBotFactory{}),
		lobby.WithRNGFactory(func() rand.Source { return rand.NewPCG(42, 99) }),
		lobby.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	m, err := NewModel(lb, WithVersion("v1.0.0-e2e"))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	drv := newTestDriver(t, m)

	// 1. Complete interactive registration flow: name -> 'y' -> password -> confirm.
	drv.typeAndEnter("Alice")
	if !drv.drainUntil(2*time.Second, func() bool { return drv.model.Phase() == PhaseWaitNewUser }) {
		t.Fatalf("expected PhaseWaitNewUser, got %v", drv.model.Phase())
	}
	drv.typeAndEnter("y")
	drv.typeAndEnter("StrongPass123")
	drv.typeAndEnter("StrongPass123")
	if !drv.drainUntil(2*time.Second, func() bool { return drv.model.Phase() == PhaseLobby }) {
		t.Fatalf("expected PhaseLobby after register, got %v", drv.model.Phase())
	}

	// 2. Open table (/serv) and summon 3 bots (/ai x 3) -> transitions automatically to PhasePlaying!
	drv.typeAndEnter("/serv")
	if !drv.drainUntil(2*time.Second, func() bool { return drv.model.Phase() == PhaseAtTable }) {
		t.Fatalf("expected PhaseAtTable after /serv, got %v", drv.model.Phase())
	}
	for range 3 {
		drv.typeAndEnter("/ai")
	}
	if !drv.drainUntil(3*time.Second, func() bool { return drv.model.Phase() == PhasePlaying && drv.model.snapshot != nil }) {
		t.Fatalf("expected PhasePlaying with live snapshot, got phase=%v snap=%v", drv.model.Phase(), drv.model.snapshot)
	}

	// 3. Play an entire real hand via keyboard events until OverlayWin or OverlayDraw!
	steps := 0
	for steps < 400 && drv.model.overlay == OverlayNone {
		steps++
		// Wait until human has something actionable or hand settles.
		ok := drv.drainUntil(2*time.Second, func() bool {
			return drv.model.overlay != OverlayNone ||
				drv.model.inputMode == InputModeAction ||
				drv.model.inputMode == InputModeChow ||
				(drv.model.inputMode == InputModePlay && (drv.model.playSub == PlaySubWaitDraw || drv.model.playSub == PlaySubWaitThrow))
		})
		if !ok {
			t.Fatalf("timed out waiting for turn/settlement at step %d (phase=%v mode=%v playSub=%v msgs=%v)", steps, drv.model.Phase(), drv.model.inputMode, drv.model.playSub, drv.model.messages)
		}
		if drv.model.overlay != OverlayNone {
			break
		}

		// Assert 80x24 canvas width invariant mid-hand!
		canvas, _, _ := drv.model.RenderCanvas()
		for r := range ScreenRows {
			if w := canvas.RowWidth(r, FrameCols); w != FrameCols {
				t.Fatalf("step %d row %d width = %d, want %d", steps, r, w, FrameCols)
			}
		}

		switch drv.model.inputMode {
		case InputModeAction:
			if drv.model.actionOpts.CanWin {
				drv.send(keyText("4"))
			} else {
				drv.send(keyText("0"))
			}
		case InputModeChow:
			drv.send(keyCode(tea.KeyEnter))
		case InputModePlay:
			// Enter draws (WaitDraw) or discards rightmost selected tile (WaitThrow)!
			drv.send(keyCode(tea.KeyEnter))
		case InputModeUnknown, InputModeTalk, InputModeContinue, InputModePrompt:
			// Handled by drainUntil loop; nothing actionable in this tick.
		}
	}

	if drv.model.overlay != OverlayWin && drv.model.overlay != OverlayDraw {
		t.Fatalf("hand did not settle within %d steps (overlay=%v)", steps, drv.model.overlay)
	}

	// 4. Advance through WaitEnter overlay(s) to start Hand 2!
	if drv.model.overlay == OverlayWin {
		drv.send(keyCode(tea.KeyEnter))
		if drv.model.overlay != OverlaySettle {
			t.Fatalf("expected OverlaySettle after Enter on Win, got %v", drv.model.overlay)
		}
	}
	drv.send(keyCode(tea.KeyEnter))
	if !drv.drainUntil(3*time.Second, func() bool {
		return drv.model.overlay == OverlayNone && drv.model.snapshot != nil && drv.model.settled == nil
	}) {
		t.Fatalf("expected Hand 2 to start cleanly after all seats ready (overlay=%v settled=%v)", drv.model.overlay, drv.model.settled)
	}
}
