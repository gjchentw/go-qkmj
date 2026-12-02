package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type stubLobbyClient struct {
	mu              sync.Mutex
	nodeName        string
	accounts        map[string]string
	online          map[string]bool
	prefs           lobby.UserPreferences
	executedLines   []string
	disconnected    []string
	changedPassword bool
	eventsCh        chan lobby.Event
}

func newStubLobbyClient() *stubLobbyClient {
	return &stubLobbyClient{
		nodeName: "calm-otter",
		accounts: map[string]string{"alice": "secret123"},
		online:   make(map[string]bool),
		prefs: lobby.UserPreferences{
			DefaultNote:  "Welcome!",
			Beep:         lobby.BeepPrefs{Turn: true, Chat: true, Invite: true, Prompt: true},
			FunctionKeys: map[string]string{"F1": "/free", "F2": "/player"},
		},
		eventsCh: make(chan lobby.Event, 32),
	}
}

func (s *stubLobbyClient) NodeName() string { return s.nodeName }

func (s *stubLobbyClient) LookupAccount(_ context.Context, username string) (lobby.AccountInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.accounts[strings.ToLower(username)]; !ok {
		return lobby.AccountInfo{}, lobby.ErrAccountNotFound
	}
	return lobby.AccountInfo{Username: username, Balance: 20000}, nil
}

func (s *stubLobbyClient) Login(_ context.Context, username, password string, forceKick bool) (*lobby.ClientSession, lobby.AuthOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lower := strings.ToLower(username)
	want, ok := s.accounts[lower]
	if !ok {
		return nil, lobby.AuthOutcome{}, lobby.ErrAccountNotFound
	}
	if want != password {
		return nil, lobby.AuthOutcome{}, lobby.ErrInvalidCredentials
	}
	if s.online[lower] && !forceKick {
		return nil, lobby.AuthOutcome{}, lobby.ErrAlreadyOnline
	}
	s.online[lower] = true
	// Use a real lobby helper? We only need ClientSession via a real lobby or wait —
	// ClientSession has unexported constructor; let's verify Login via nil session in pure stub
	// OR return a real ClientSession from a lightweight lobby in integration tests!
	return nil, lobby.AuthOutcome{
		Account:     lobby.AccountInfo{Username: username, Balance: 20000, LoginCount: 1},
		Preferences: s.prefs,
	}, nil
}

func (s *stubLobbyClient) Register(_ context.Context, username, password string) (*lobby.ClientSession, lobby.AccountInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(password) < 8 {
		return nil, lobby.AccountInfo{}, lobby.ErrInvalidPassword
	}
	s.accounts[strings.ToLower(username)] = password
	return nil, lobby.AccountInfo{Username: username, Balance: 20000}, nil
}

func (s *stubLobbyClient) SessionPreferences(_ context.Context, _ string) (lobby.UserPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prefs, nil
}

func (s *stubLobbyClient) ChangePassword(_ context.Context, _, oldPassword, newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if oldPassword != "secret123" {
		return lobby.ErrInvalidCredentials
	}
	if len(newPassword) < 8 {
		return lobby.ErrInvalidPassword
	}
	s.accounts["alice"] = newPassword
	s.changedPassword = true
	return nil
}

func (s *stubLobbyClient) Disconnect(_ context.Context, sessionID string, _ lobby.DisconnectReason) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disconnected = append(s.disconnected, sessionID)
	return nil
}

func (s *stubLobbyClient) Summary(_ context.Context) (lobby.Summary, error) {
	return lobby.Summary{NodeName: s.nodeName, OnlineCount: 1}, nil
}

func (s *stubLobbyClient) ExecuteLine(_ context.Context, _, rawLine string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.executedLines = append(s.executedLines, rawLine)
	return nil
}

func keyText(text string) tea.KeyPressMsg {
	r := rune(0)
	for _, ch := range text {
		r = ch
		break
	}
	return tea.KeyPressMsg{Code: r, Text: text}
}

func keyCode(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func keyCtrl(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl}
}

func pumpCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	for cmd != nil {
		msg := cmd()
		if msg == nil {
			return
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				if sub != nil {
					pumpCmd(t, m, sub)
				}
			}
			return
		}
		next, nextCmd := m.Update(msg)
		nextModel, ok := next.(*Model)
		if !ok {
			t.Fatalf("unexpected tea.Model type %T", next)
		}
		m = nextModel
		cmd = nextCmd
	}
}

func TestModel_LoginDuplicateKillPasswdAndFunctionKeys(t *testing.T) {
	t.Parallel()

	client := newStubLobbyClient()
	client.online["alice"] = true // Trigger WaitKillDup!

	m, err := NewModel(client, WithVersion("v1.0.0"))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	if m.Phase() != PhaseWaitName || m.InputMode() != InputModePrompt {
		t.Fatalf("initial state = (%v, %v), want (PhaseWaitName, InputModePrompt)", m.Phase(), m.InputMode())
	}

	// View defaults to MouseModeNone (preserving native terminal text copy).
	view := m.View()
	if view.MouseMode != tea.MouseModeNone || !view.AltScreen {
		t.Fatalf("view settings = (MouseMode=%v, AltScreen=%v), want (None, true)", view.MouseMode, view.AltScreen)
	}

	// Type "Alice" + Enter -> WaitPassword.
	for _, ch := range []string{"A", "l", "i", "c", "e"} {
		_, _ = m.Update(keyText(ch))
	}
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, cmd)
	if m.Phase() != PhaseWaitPassword {
		t.Fatalf("phase after name = %v, want PhaseWaitPassword", m.Phase())
	}

	// Type "secret123" -> masked in prompt answer -> Enter -> ErrAlreadyOnline -> PhaseWaitKillDup.
	for _, ch := range "secret123" {
		_, _ = m.Update(keyText(string(ch)))
	}
	if got := m.promptEditor.Masked(); got != "*********" {
		t.Fatalf("masked password = %q, want 9 stars", got)
	}
	_, cmd = m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, cmd)
	if m.Phase() != PhaseWaitKillDup {
		t.Fatalf("phase after duplicate login = %v, want PhaseWaitKillDup", m.Phase())
	}

	// Answer "y" -> forceKickDuplicate=true -> PhaseLobby!
	_, _ = m.Update(keyText("y"))
	_, cmd = m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, cmd)
	if m.Phase() != PhaseLobby || m.InputMode() != InputModeTalk {
		t.Fatalf("phase/mode after kill dup = (%v, %v), want (PhaseLobby, InputModeTalk)", m.Phase(), m.InputMode())
	}

	// TAB in Lobby must be a no-op.
	_, _ = m.Update(keyCode(tea.KeyTab))
	if m.InputMode() != InputModeTalk {
		t.Fatalf("TAB in lobby changed input mode to %v", m.InputMode())
	}

	// F1 runs /free from UserPreferences.FunctionKeys.
	_, cmd = m.Update(keyCode(tea.KeyF1))
	pumpCmd(t, m, cmd)
	if len(client.executedLines) == 0 || client.executedLines[0] != "/free" {
		t.Fatalf("expected F1 to execute /free, got %v", client.executedLines)
	}

	// PasswordPromptEvent triggers non-blocking /passwd flow (old -> new -> confirm).
	_, _ = m.Update(lobbyEventMsg{ev: lobby.PasswordPromptEvent{}})
	if m.InputMode() != InputModePrompt {
		t.Fatalf("expected InputModePrompt on PasswordPromptEvent, got %v", m.InputMode())
	}
	for _, step := range []string{"secret123", "newpass456", "newpass456"} {
		for _, ch := range step {
			_, _ = m.Update(keyText(string(ch)))
		}
		_, cmd = m.Update(keyCode(tea.KeyEnter))
		pumpCmd(t, m, cmd)
	}
	if !client.changedPassword || m.InputMode() != InputModeTalk {
		t.Fatalf("passwd flow failed: changed=%v mode=%v", client.changedPassword, m.InputMode())
	}
}

func TestModel_FiveInputModesTabMemoryTypingNoStealAnd95p3SubChoice(t *testing.T) {
	t.Parallel()

	client := newStubLobbyClient()
	m, err := NewModel(client)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}

	// Capture submitted rules actions via injected hook.
	var submitted []rules.PlayerAction
	m.submitActionFn = func(_ context.Context, act rules.PlayerAction) error {
		submitted = append(submitted, act)
		return nil
	}

	// Transition directly into Playing state with a realistic HandSnapshot.
	state := sampleTableRenderState()
	m.phase = PhasePlaying
	m.viewerSeat = rules.Seat2
	m.tableSummary = state.Summary
	m.snapshot = state.Snapshot
	m.inputMode = InputModePlay
	m.savedGameMode = InputModePlay
	m.playSub = PlaySubWaitThrow
	m.selectedTileIdx = 16 // Q (GreenDragon)

	// 1. Shift+C immediately discards 3rd tile (Wan3)!
	_, cmd := m.Update(keyText("C"))
	pumpCmd(t, m, cmd)
	if len(submitted) != 1 || submitted[0].Kind != rules.ActionDiscard || submitted[0].Tile != rules.Wan3 {
		t.Fatalf("Shift+C submitted = %+v, want ActionDiscard Wan3", submitted)
	}

	// 2. Typing in ModeTalk MUST NOT lose focus when a ClaimPromptEvent arrives!
	m.inputMode = InputModeTalk
	m.savedGameMode = InputModePlay
	m.talkEditor.Insert("等等", TableInputW, GlyphModeNarrow)
	_, _ = m.Update(tableEventMsg{ev: table.RulesEvent{Event: rules.ClaimPromptEvent{
		Seat:        rules.Seat2,
		TriggerSeat: rules.Seat1,
		TriggerTile: rules.Wan4,
		Options:     []rules.ClaimKind{rules.ClaimChow, rules.ClaimPong},
		ChowOptions: []rules.ChowOption{
			{Tiles: [3]rules.Tile{rules.Wan2, rules.Wan3, rules.Wan4}},
			{Tiles: [3]rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5}},
		},
	}}})
	if m.InputMode() != InputModeTalk || m.talkEditor.Value() != "等等" {
		t.Fatalf("ClaimPrompt stole focus from ModeTalk! mode=%v draft=%q", m.InputMode(), m.talkEditor.Value())
	}

	// Pressing TAB restores remembered ModeAction with both Chow & Pong intact!
	_, _ = m.Update(keyCode(tea.KeyTab))
	if m.InputMode() != InputModeAction || !m.actionOpts.CanChow || !m.actionOpts.CanPong {
		t.Fatalf("TAB did not switch to ModeAction: mode=%v opts=%+v", m.InputMode(), m.actionOpts)
	}

	// Pressing '1' (Chow) with 2 chow options enters ModeChow; pressing '3' chooses 345!
	_, _ = m.Update(keyText("1"))
	if m.InputMode() != InputModeChow || m.subChoice == nil || m.subChoice.Kind != SubChoiceChow {
		t.Fatalf("expected ModeChow after pressing 1 with 2 options, got mode=%v sc=%+v", m.InputMode(), m.subChoice)
	}
	_, cmd = m.Update(keyText("3"))
	pumpCmd(t, m, cmd)
	if len(submitted) != 2 || submitted[1].Kind != rules.ActionClaim || submitted[1].Claim != rules.ClaimChow || submitted[1].Chow.Tiles != [3]rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5} {
		t.Fatalf("chow '3' submitted = %+v", submitted)
	}

	// 3. 95p3+ SelfDeclarePrompt with CanRiichi (2 discard choices) + 2 Kong tiles + CanNineTerminals.
	m.inputMode = InputModePlay
	_, _ = m.Update(tableEventMsg{ev: table.RulesEvent{Event: rules.SelfDeclarePromptEvent{
		Seat:               rules.Seat2,
		CanSelfWin:         true,
		ConcealedKongTiles: []rules.Tile{rules.Wan1, rules.RedDragon},
		CanRiichi:          true,
		RiichiDiscardTiles: []rules.Tile{rules.Wan5, rules.Suo2},
		CanNineTerminals:   true,
	}}})
	if m.InputMode() != InputModeAction || !m.actionOpts.CanRiichi || !m.actionOpts.CanNineTerminals {
		t.Fatalf("expected ModeAction with 95p3+ options, got mode=%v opts=%+v", m.InputMode(), m.actionOpts)
	}
	// Press '3' (Kong) with 2 tiles -> enters ModeChow(SubChoiceKong) -> press '2' selects RedDragon!
	_, _ = m.Update(keyText("3"))
	if m.InputMode() != InputModeChow || m.subChoice == nil || m.subChoice.Kind != SubChoiceKong {
		t.Fatalf("expected SubChoiceKong, got mode=%v sc=%+v", m.InputMode(), m.subChoice)
	}
	_, cmd = m.Update(keyText("2"))
	pumpCmd(t, m, cmd)
	if len(submitted) != 3 || submitted[2].Kind != rules.ActionSelfDeclare || submitted[2].SelfDeclare != rules.SelfDeclareConcealedKong || submitted[2].Tile != rules.RedDragon {
		t.Fatalf("multi-kong '2' submitted = %+v", submitted)
	}

	// 4. Win -> Space ignored -> Enter -> Settle -> Enter -> ActionReady!
	_, _ = m.Update(tableEventMsg{ev: table.RulesEvent{Event: rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score:  &rules.ScoreResult{Winner: rules.Seat2, WinKind: rules.WinSelfDraw, TotalFan: 4},
	}}})
	if m.overlay != OverlayWin {
		t.Fatalf("expected OverlayWin, got %v", m.overlay)
	}
	_, _ = m.Update(keyCode(tea.KeySpace))
	if m.overlay != OverlayWin {
		t.Fatal("Space must be ignored during WaitEnter Win overlay")
	}
	_, _ = m.Update(keyCode(tea.KeyEnter))
	if m.overlay != OverlaySettle {
		t.Fatalf("expected OverlaySettle after first Enter, got %v", m.overlay)
	}
	_, cmd = m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, cmd)
	if len(submitted) != 4 || submitted[3].Kind != rules.ActionReady {
		t.Fatalf("expected ActionReady after second Enter, got %+v", submitted)
	}

	// 5. Ctrl-L returns ClearScreen cmd; Ctrl-C cleanly quits.
	_, clearCmd := m.Update(keyCtrl('l'))
	if clearCmd == nil {
		t.Fatal("expected Ctrl-L to return ClearScreen cmd")
	}
	_, quitCmd := m.Update(keyCtrl('c'))
	if quitCmd == nil {
		t.Fatal("expected Ctrl-C to return quit cmd")
	}
}

func TestNewModel_ValidationErrors(t *testing.T) {
	t.Parallel()

	if _, err := NewModel(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewModel(nil) = %v, want ErrInvalidConfig", err)
	}
	client := newStubLobbyClient()
	for _, opt := range []Option{
		nil,
		WithColorLevel(ColorLevelUnknown),
		WithGlyphMode(GlyphModeUnknown),
		WithInitialSize(0, 24),
		WithClock(nil),
		WithLogger(nil),
		WithOpTimeout(0),
	} {
		if _, err := NewModel(client, opt); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("NewModel invalid option err = %v, want ErrInvalidConfig", err)
		}
	}
}
