package tui

import (
	"context"
	"errors"
	"io"
	"log/slog"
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

func TestOptionsAndEnumValidation(t *testing.T) {
	t.Parallel()

	client := newStubLobbyClient()

	if _, err := NewModel(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewModel(nil) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewModel(client, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewModel(nil opt) err = %v, want ErrInvalidConfig", err)
	}

	invalidOpts := []struct {
		name string
		opt  Option
	}{
		{"invalid color level", WithColorLevel(ColorLevelUnknown)},
		{"invalid glyph mode", WithGlyphMode(GlyphModeUnknown)},
		{"invalid size zero width", WithInitialSize(0, 24)},
		{"invalid size zero height", WithInitialSize(80, 0)},
		{"nil clock", WithClock(nil)},
		{"nil logger", WithLogger(nil)},
		{"non-positive timeout", WithOpTimeout(0)},
	}
	for _, tc := range invalidOpts {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewModel(client, tc.opt); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewModel(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}

	fixed := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	m, err := NewModel(
		client,
		WithVersion("v2.0"),
		WithColorLevel(ColorLevel256),
		WithNoColor(true),
		WithGlyphMode(GlyphModeASCII),
		WithInitialSize(100, 30),
		WithClock(func() time.Time { return fixed }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		WithOpTimeout(2*time.Second),
	)
	if err != nil {
		t.Fatalf("NewModel valid opts: %v", err)
	}
	if m.Init() != nil {
		t.Fatalf("Init() should return nil")
	}
	if m.colorLevel != ColorLevelNone || m.glyphMode != GlyphModeASCII {
		t.Fatalf("color=%v glyph=%v, want (none, ascii)", m.colorLevel, m.glyphMode)
	}

	// Verify enum Valid() and String() across all values.
	for _, cl := range []ColorLevel{ColorLevelUnknown, ColorLevelNone, ColorLevel16, ColorLevel256, ColorLevelTrueColor, ColorLevel(99)} {
		if cl.String() == "" {
			t.Fatalf("ColorLevel(%d).String() empty", cl)
		}
	}
	for _, gm := range []GlyphMode{GlyphModeUnknown, GlyphModeNarrow, GlyphModeWide, GlyphModeASCII, GlyphMode(99)} {
		if gm.String() == "" {
			t.Fatalf("GlyphMode(%d).String() empty", gm)
		}
	}
	if PhaseUnknown.Valid() || !PhaseLobby.Valid() || !PhasePlaying.Valid() {
		t.Fatalf("ShellPhase.Valid() mismatch")
	}
	if InputModeUnknown.Valid() || !InputModeTalk.Valid() || !InputModePrompt.Valid() {
		t.Fatalf("InputMode.Valid() mismatch")
	}
}

func TestModel_AuthErrorsRetriesAndPasswdCancel(t *testing.T) {
	t.Parallel()

	// Test formatAuthError mapping for all lobby sentinels.
	sentinels := []error{
		lobby.ErrInvalidUsername,
		lobby.ErrReservedUsername,
		lobby.ErrUsernameTaken,
		lobby.ErrInvalidPassword,
		lobby.ErrInvalidCredentials,
		lobby.ErrBotLoginForbidden,
		lobby.ErrServerFull,
		errors.New("other error"),
	}
	for _, err := range sentinels {
		if got := formatAuthError(err); got == "" {
			t.Fatalf("formatAuthError(%v) returned empty string", err)
		}
	}

	client := newStubLobbyClient()
	m, err := NewModel(client)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}

	// Unexpected LookupAccount error stays in PhaseWaitName.
	m.Update(lookupResultMsg{username: "bob", found: false, err: errors.New("db offline")})
	if m.Phase() != PhaseWaitName {
		t.Fatalf("expected PhaseWaitName after lookup error, got %v", m.Phase())
	}

	// New user flow: 'n' returns to PhaseWaitName; 'y' -> short password -> mismatch -> register error.
	m.Update(lookupResultMsg{username: "newbie", found: false, err: lobby.ErrAccountNotFound})
	if m.Phase() != PhaseWaitNewUser {
		t.Fatalf("expected PhaseWaitNewUser, got %v", m.Phase())
	}
	m.Update(tea.PasteMsg{Content: "n"})
	m.Update(keyCode(tea.KeyEnter))
	if m.Phase() != PhaseWaitName {
		t.Fatalf("expected PhaseWaitName after declining register, got %v", m.Phase())
	}

	m.Update(lookupResultMsg{username: "newbie", found: false, err: lobby.ErrAccountNotFound})
	m.Update(keyText("y"))
	m.Update(keyCode(tea.KeyEnter))
	if m.Phase() != PhaseWaitNewPassword {
		t.Fatalf("expected PhaseWaitNewPassword, got %v", m.Phase())
	}
	// Short password rejected.
	m.Update(tea.PasteMsg{Content: "short"})
	m.Update(keyCode(tea.KeyEnter))
	if m.Phase() != PhaseWaitNewPassword {
		t.Fatalf("expected PhaseWaitNewPassword after short password, got %v", m.Phase())
	}
	// Valid password then mismatched confirm resets to PhaseWaitNewPassword.
	m.Update(tea.PasteMsg{Content: "GoodPass123"})
	m.Update(keyCode(tea.KeyEnter))
	if m.Phase() != PhaseWaitConfirmPassword {
		t.Fatalf("expected PhaseWaitConfirmPassword, got %v", m.Phase())
	}
	m.Update(tea.PasteMsg{Content: "WrongConfirm"})
	m.Update(keyCode(tea.KeyEnter))
	if m.Phase() != PhaseWaitNewPassword {
		t.Fatalf("expected PhaseWaitNewPassword after mismatch, got %v", m.Phase())
	}
	// Register error prints message and returns to PhaseWaitName.
	m.Update(registerResultMsg{err: lobby.ErrUsernameTaken})
	if m.Phase() != PhaseWaitName {
		t.Fatalf("expected PhaseWaitName after register error, got %v", m.Phase())
	}

	// Banned account login error.
	m.Update(loginResultMsg{err: &lobby.AccountBannedError{Reason: "洗分"}})
	if m.Phase() != PhaseWaitName {
		t.Fatalf("expected PhaseWaitName after banned error, got %v", m.Phase())
	}

	// Duplicate kill declined -> tea.Quit.
	m.Update(loginResultMsg{err: lobby.ErrAlreadyOnline})
	if m.Phase() != PhaseWaitKillDup {
		t.Fatalf("expected PhaseWaitKillDup, got %v", m.Phase())
	}
	m.Update(keyText("n"))
	_, quitCmd := m.Update(keyCode(tea.KeyEnter))
	if quitCmd == nil {
		t.Fatalf("expected tea.Quit cmd when declining duplicate kill")
	}
	if _, isQuit := quitCmd().(tea.QuitMsg); !isQuit {
		t.Fatalf("expected tea.QuitMsg when declining duplicate kill")
	}

	// 3 consecutive wrong passwords -> tea.Quit.
	m.phase = PhaseWaitPassword
	m.passwordTries = 0
	for i := range 2 {
		_, cmd := m.Update(loginResultMsg{err: lobby.ErrInvalidCredentials})
		if cmd != nil {
			t.Fatalf("attempt %d should not quit yet", i+1)
		}
	}
	_, cmd3 := m.Update(loginResultMsg{err: lobby.ErrInvalidCredentials})
	if cmd3 == nil {
		t.Fatalf("expected tea.Quit on 3rd failed password")
	}
	if _, isQuit := cmd3().(tea.QuitMsg); !isQuit {
		t.Fatalf("expected tea.QuitMsg on 3rd failed password")
	}

	// /passwd sub-flow edge cases: Esc cancel, empty old password cancel, short new, mismatch, server error.
	m.phase = PhaseLobby
	m.inputMode = InputModeTalk
	m.startPasswdPrompt()
	if text, _, _ := m.activePromptDisplay(); !strings.Contains(text, "舊密碼") {
		t.Fatalf("unexpected old password prompt: %q", text)
	}
	// Cancel via Esc.
	m.Update(keyCode(tea.KeyEsc))
	if m.passwdStep != passwdStepNone || m.InputMode() != InputModeTalk {
		t.Fatalf("expected Esc to cancel passwd prompt, step=%v mode=%v", m.passwdStep, m.InputMode())
	}
	// Cancel via empty Enter on old password.
	m.startPasswdPrompt()
	m.Update(keyCode(tea.KeyEnter))
	if m.passwdStep != passwdStepNone {
		t.Fatalf("expected empty old password to cancel passwd")
	}
	// Short new password and mismatch confirm.
	m.startPasswdPrompt()
	m.Update(tea.PasteMsg{Content: "secret123"})
	m.Update(keyCode(tea.KeyEnter))
	if text, _, _ := m.activePromptDisplay(); !strings.Contains(text, "新密碼") {
		t.Fatalf("unexpected new password prompt: %q", text)
	}
	m.Update(tea.PasteMsg{Content: "123"})
	m.Update(keyCode(tea.KeyEnter))
	if m.passwdStep != passwdStepNew {
		t.Fatalf("expected short new password to stay at passwdStepNew")
	}
	m.Update(tea.PasteMsg{Content: "NewStrong99"})
	m.Update(keyCode(tea.KeyEnter))
	if text, _, _ := m.activePromptDisplay(); !strings.Contains(text, "再輸入一次") {
		t.Fatalf("unexpected confirm prompt: %q", text)
	}
	m.Update(tea.PasteMsg{Content: "Different99"})
	m.Update(keyCode(tea.KeyEnter))
	if m.passwdStep != passwdStepNew {
		t.Fatalf("expected mismatch confirm to reset to passwdStepNew")
	}
	m.Update(passwdResultMsg{err: lobby.ErrInvalidCredentials})
	if m.passwdStep != passwdStepNone || m.InputMode() != InputModeTalk {
		t.Fatalf("expected passwdResultMsg error to exit passwd prompt")
	}
}

func TestModel_LobbyEventsPagerWindowSizeAndTalkShortcuts(t *testing.T) {
	t.Parallel()

	client := newStubLobbyClient()
	m, err := NewModel(client)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.phase = PhaseLobby
	m.inputMode = InputModeTalk
	m.sessionID = "sess-1"
	m.username = "alice"

	// WindowSizeMsg too small hides cursor in View().
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	if v := m.View(); v.Cursor != nil {
		t.Fatalf("expected nil cursor on undersized 60x20 terminal")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if v := m.View(); v.Cursor == nil {
		t.Fatalf("expected hardware cursor on 100x30 terminal")
	}

	// Ctrl-L returns ClearScreen cmd.
	_, clearCmd := m.Update(keyCtrl('l'))
	if clearCmd == nil {
		t.Fatalf("expected ClearScreen cmd on Ctrl-L")
	}

	// All Lobby list and notification events format and append cleanly.
	lobbyEvents := []lobby.Event{
		lobby.NoticeEvent{Text: "hello notice", IsError: false},
		lobby.NoticeEvent{Text: "err notice", IsError: true},
		lobby.HelpEvent{Entries: []lobby.HelpEntry{{Command: "/help", Aliases: "/h", Description: "說明"}}},
		lobby.PlayerListEvent{Usernames: []string{"alice", "bob"}},
		lobby.TableListEvent{Tables: []lobby.TableListing{{HostUsername: "alice", SeatedCount: 2, Note: "hi", HasPassword: true}}},
		lobby.WhoEvent{HostUsername: "alice", Seats: []table.SeatSummary{{Seat: rules.Seat1, Username: "alice"}, {Seat: rules.Seat2, Username: "QKMJ0", IsBot: true}}},
		lobby.FindEvent{Target: "bob", Found: true, Online: true, HostUsername: "alice"},
		lobby.StatEvent{Account: lobby.AccountInfo{Username: "alice", Balance: 20000, LoginCount: 2, GamesPlayed: 1}, OnlineCount: 1},
		lobby.BlockListEvent{Blocked: []string{"troll"}},
		lobby.WhisperEvent{From: "alice", To: "bob", Message: "hi", SelfCopy: true},
		lobby.WhisperEvent{From: "bob", To: "alice", Message: "yo", SelfCopy: false},
		lobby.InviteEvent{From: "bob", HostUsername: "bob"},
		lobby.BroadcastEvent{From: "admin", Message: "maintenance"},
		lobby.TableDetachedEvent{Reason: "已離開牌桌"},
	}
	for _, ev := range lobbyEvents {
		m.Update(lobbyEventMsg{ev: ev})
	}
	// Overflow 400-line ring buffer cap.
	for range 410 {
		m.appendMessage("line", false, false)
	}
	if len(m.messages) != 400 {
		t.Fatalf("message ring cap = %d, want 400", len(m.messages))
	}

	// Talk shortcuts: paste, left, right, home, end, delete, backspace, ctrl+u, history prev/next, F2/F3/F4.
	m.Update(tea.PasteMsg{Content: "abc"})
	m.Update(keyCode(tea.KeyLeft))
	m.Update(keyCode(tea.KeyRight))
	m.Update(keyCode(tea.KeyHome))
	m.Update(keyCode(tea.KeyDelete))
	m.Update(keyCode(tea.KeyEnd))
	m.Update(keyCode(tea.KeyBackspace))
	if m.talkEditor.Value() != "b" {
		t.Fatalf("after edits talkEditor = %q, want %q", m.talkEditor.Value(), "b")
	}
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, cmd)
	m.Update(keyCode(tea.KeyUp))
	if m.talkEditor.Value() != "b" {
		t.Fatalf("HistoryPrev expected %q, got %q", "b", m.talkEditor.Value())
	}
	m.Update(keyCode(tea.KeyDown))
	m.Update(keyCtrl('u'))
	// Function keys F2, F3, F4.
	for _, fk := range []rune{tea.KeyF2, tea.KeyF3, tea.KeyF4} {
		_, fcmd := m.Update(keyCode(fk))
		pumpCmd(t, m, fcmd)
	}
	// Empty enter does nothing.
	if _, ecmd := m.Update(keyCode(tea.KeyEnter)); ecmd != nil {
		t.Fatalf("empty Enter in Talk mode should return nil cmd")
	}

	// ExecLine error & ActionResult error display messages.
	m.Update(execLineResultMsg{err: errors.New("boom")})
	m.Update(actionResultMsg{err: errors.New("bad move")})

	// Pager navigation across 2 pages.
	m.pagerLines = make([]string, LobbyMsgH+5)
	for i := range m.pagerLines {
		m.pagerLines[i] = "pager line"
	}
	canvas, _, _ := m.RenderCanvas()
	if !strings.Contains(canvas.PlainRow(23, FrameCols), "下一頁") {
		t.Fatalf("expected next-page prompt on pager page 0, got %q", canvas.PlainRow(23, FrameCols))
	}
	m.Update(keyText("x")) // ignored non-Enter
	if m.pagerPage != 0 {
		t.Fatalf("non-Enter should not advance pager")
	}
	m.Update(keyCode(tea.KeyEnter))
	if m.pagerPage != 1 {
		t.Fatalf("Enter should advance pager to page 1, got %d", m.pagerPage)
	}
	m.Update(keyCode(tea.KeyEnter))
	if len(m.pagerLines) != 0 || m.pagerPage != 0 {
		t.Fatalf("final Enter should close pager")
	}

	// DisconnectedEvent and lobbyEventMsg{closed: true} quit cleanly.
	_, discCmd := m.Update(lobbyEventMsg{ev: lobby.DisconnectedEvent{Message: "bye"}})
	if discCmd == nil {
		t.Fatalf("expected tea.Quit on DisconnectedEvent")
	}
	m.quitting = false
	_, closedCmd := m.Update(lobbyEventMsg{closed: true})
	if closedCmd == nil {
		t.Fatalf("expected tea.Quit on closed lobby channel")
	}

	// Ctrl-C calls Disconnect and returns disconnectDoneMsg -> tea.Quit.
	m.quitting = false
	m.sessionID = "sess-ctrlc"
	_, ctrlCCmd := m.Update(keyCtrl('c'))
	if ctrlCCmd == nil {
		t.Fatalf("expected disconnect cmd on Ctrl-C")
	}
	doneMsg := ctrlCCmd()
	if _, ok := doneMsg.(disconnectDoneMsg); !ok {
		t.Fatalf("expected disconnectDoneMsg, got %T", doneMsg)
	}
	_, finalQuit := m.Update(doneMsg)
	if finalQuit == nil {
		t.Fatalf("expected tea.Quit after disconnectDoneMsg")
	}
}

func TestModel_TableEventsPromptsSubChoicesAndAllSeatMelds(t *testing.T) {
	t.Parallel()

	client := newStubLobbyClient()
	fixed := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	m, err := NewModel(client, WithClock(func() time.Time { return fixed }))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}

	var submitted []rules.PlayerAction
	m.submitActionFn = func(_ context.Context, act rules.PlayerAction) error {
		submitted = append(submitted, act)
		return nil
	}

	m.phase = PhasePlaying
	m.inputMode = InputModePlay
	m.viewerSeat = rules.Seat1
	m.tableID = "t1"
	m.timerRunning = true

	// timerTickMsg reschedules in Playing, stops outside Playing.
	if _, cmd := m.Update(timerTickMsg{now: fixed}); cmd == nil {
		t.Fatalf("expected timerTickMsg to reschedule in PhasePlaying")
	}

	// Stale snapshot sequence is ignored; current sequence is applied and recovers prompts.
	m.snapshotSeq = 5
	m.Update(tableSnapshotMsg{tableID: "t1", seq: 4, view: table.PlayerView{Table: table.Summary{Note: "stale"}}})
	if m.tableSummary.Note == "stale" {
		t.Fatalf("stale snapshot seq 4 should be ignored when current seq is 5")
	}

	// Snapshot with SelfPromptDetail recovers InputModeAction automatically.
	selfDetail := rules.SelfDeclarePromptEvent{
		Seat:               rules.Seat1,
		CanSelfWin:         true,
		CanNineTerminals:   true,
		ConcealedKongTiles: []rules.Tile{rules.Wan1},
		AddedKongTiles:     []rules.Tile{rules.Suo5},
	}
	snap := &rules.HandSnapshot{
		RoundWind:         rules.WindEast,
		Dealer:            rules.Seat1,
		DealerStreak:      2,
		CurrentTurn:       rules.Seat1,
		TurnPhase:         rules.PhaseWaitSelfDeclare,
		DrawableRemaining: 40,
		Seats: map[rules.Seat]rules.SeatPublicView{
			rules.Seat1: {
				Seat:     rules.Seat1,
				SeatWind: rules.WindEast,
				Melds: []rules.PublicMeld{
					{Kind: rules.MeldChow, Tiles: []rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3}},
					{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon, rules.RedDragon}},
				},
			},
			rules.Seat2: {
				Seat:           rules.Seat2,
				SeatWind:       rules.WindSouth,
				ConcealedCount: 14, // 14%3 == 2 -> extra drawn slot!
				Melds: []rules.PublicMeld{
					{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Suo2, rules.Suo2, rules.Suo2}},
					{Kind: rules.MeldConcealedKong},
				},
			},
			rules.Seat3: {
				Seat:           rules.Seat3,
				SeatWind:       rules.WindWest,
				ConcealedCount: 14,
				Melds: []rules.PublicMeld{
					{Kind: rules.MeldConcealedKong},
				},
			},
			rules.Seat4: {
				Seat:           rules.Seat4,
				SeatWind:       rules.WindNorth,
				ConcealedCount: 14,
				Melds: []rules.PublicMeld{
					{Kind: rules.MeldAddedKong, Tiles: []rules.Tile{rules.NorthWind, rules.NorthWind, rules.NorthWind, rules.NorthWind}},
					{Kind: rules.MeldConcealedKong},
				},
			},
		},
		ThinkingTime: map[rules.Seat]time.Duration{
			rules.Seat1: 10 * time.Second,
		},
		Private: rules.PlayerPrivateView{
			Seat:             rules.Seat1,
			Concealed:        []rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3, rules.Suo4, rules.Suo5, rules.Suo6, rules.Tong2, rules.Tong3},
			LastDrawn:        rules.Tong3,
			SelfPromptDetail: &selfDetail,
		},
	}
	m.Update(tableSnapshotMsg{tableID: "t1", seq: 5, view: table.PlayerView{
		Table: table.Summary{
			State: table.StatePlaying,
			Seats: []table.SeatSummary{
				{Seat: rules.Seat1, Username: "alice", Balance: 20000},
				{Seat: rules.Seat2, Username: "QKMJ0", Balance: 20000, IsBot: true},
				{Seat: rules.Seat3, Username: "QKMJ1", Balance: 20000, IsBot: true},
				{Seat: rules.Seat4, Username: "QKMJ2", Balance: 20000, IsBot: true},
			},
		},
		Hand: snap,
	}})
	if m.InputMode() != InputModeAction || !m.actionOpts.CanKong || !m.actionOpts.CanNineTerminals {
		t.Fatalf("expected snapshot sync to activate self-declare prompt, mode=%v opts=%+v", m.InputMode(), m.actionOpts)
	}

	// Render with all 4 seats' melds (open + concealed kong) and verify 5聽 (col 74 row 13) / 6九 (col 61 row 16) cursors.
	m.actionOpts.Selected = 5
	c5, cx5, cy5 := m.RenderCanvas()
	if cx5 != 74 || cy5 != 13 {
		t.Fatalf("Selected=5 cursor = (%d,%d), want (74,13)", cx5, cy5)
	}
	if w := c5.RowWidth(16, FrameCols); w != FrameCols {
		t.Fatalf("row 16 width = %d, want %d", w, FrameCols)
	}
	m.actionOpts.Selected = 6
	_, cx6, cy6 := m.RenderCanvas()
	if cx6 != 61 || cy6 != 16 {
		t.Fatalf("Selected=6 cursor = (%d,%d), want (61,16)", cx6, cy6)
	}

	// Test multi-Kong picker: press '3' -> SubChoiceKong -> Right -> Left -> Esc -> '3' -> '2' (AddedKong).
	m.Update(keyText("3"))
	if m.InputMode() != InputModeChow || m.subChoice == nil || m.subChoice.Kind != SubChoiceKong {
		t.Fatalf("expected SubChoiceKong, mode=%v sc=%+v", m.InputMode(), m.subChoice)
	}
	m.Update(keyCode(tea.KeyRight))
	if m.subChoice.Selected != 1 {
		t.Fatalf("expected SubChoiceKong Selected=1, got %d", m.subChoice.Selected)
	}
	m.Update(keyCode(tea.KeyLeft))
	m.Update(keyCode(tea.KeyEsc))
	if m.InputMode() != InputModeAction {
		t.Fatalf("Esc from SubChoiceKong should return to InputModeAction, got %v", m.InputMode())
	}
	m.Update(keyText("3"))
	_, kongCmd := m.Update(keyText("2"))
	pumpCmd(t, m, kongCmd)
	if len(submitted) == 0 || submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclareAddedKong || submitted[len(submitted)-1].Tile != rules.Suo5 {
		t.Fatalf("expected SelfDeclareAddedKong(Suo5), got %+v", submitted)
	}

	// Pressing '5' in SelfDeclarePrompt submits SelfDeclarePass and enters ModePlay with pendingRiichi=true!
	m.activateSelfDeclarePrompt(selfDetail)
	_, riichiPassCmd := m.Update(keyText("5"))
	pumpCmd(t, m, riichiPassCmd)
	if submitted[len(submitted)-1].Kind != rules.ActionSelfDeclare || submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclarePass {
		t.Fatalf("pressing 5 in SelfDeclarePrompt submitted %+v, want SelfDeclarePass", submitted[len(submitted)-1])
	}
	if m.InputMode() != InputModePlay || m.playSub != PlaySubWaitThrow || !m.pendingRiichi {
		t.Fatalf("after pressing 5 in SelfDeclarePrompt: mode=%v playSub=%v pendingRiichi=%v", m.InputMode(), m.playSub, m.pendingRiichi)
	}
	// Discarding from hand while pendingRiichi=true attaches DeclareRiichi=true and clears pendingRiichi.
	_, discCmd := m.Update(keyCode(tea.KeyEnter))
	pumpCmd(t, m, discCmd)
	if last := submitted[len(submitted)-1]; last.Kind != rules.ActionDiscard || last.Tile != rules.Tong3 || !last.DeclareRiichi {
		t.Fatalf("discard after pendingRiichi = %+v, want ActionDiscard(Tong3, DeclareRiichi=true)", last)
	}
	if m.pendingRiichi {
		t.Fatal("pendingRiichi must clear after discard")
	}

	// Single Kong and NineTerminals submit directly.
	singleSelf := rules.SelfDeclarePromptEvent{
		Seat:             rules.Seat1,
		CanNineTerminals: true,
		AddedKongTiles:   []rules.Tile{rules.Wan1},
	}
	m.activateSelfDeclarePrompt(singleSelf)
	_, k1 := m.Update(keyText("3"))
	pumpCmd(t, m, k1)
	if submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclareAddedKong {
		t.Fatalf("expected direct SelfDeclareAddedKong")
	}
	m.activateSelfDeclarePrompt(singleSelf)
	_, nt := m.Update(keyText("6"))
	pumpCmd(t, m, nt)
	if submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclareNineTerminals {
		t.Fatalf("expected SelfDeclareNineTerminals")
	}
	m.activateSelfDeclarePrompt(selfDetail)
	_, sw := m.Update(keyText("4"))
	pumpCmd(t, m, sw)
	if submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclareSelfWin {
		t.Fatalf("expected SelfDeclareSelfWin")
	}
	m.activateSelfDeclarePrompt(selfDetail)
	_, sp := m.Update(keyText("0"))
	pumpCmd(t, m, sp)
	if submitted[len(submitted)-1].SelfDeclare != rules.SelfDeclarePass || m.playSub != PlaySubWaitThrow {
		t.Fatalf("expected SelfDeclarePass + PlaySubWaitThrow")
	}

	// Claim actions: single chow, pong, kong, win, pass.
	claimEv := rules.ClaimPromptEvent{
		Seat:    rules.Seat1,
		Options: []rules.ClaimKind{rules.ClaimChow, rules.ClaimPong, rules.ClaimKong, rules.ClaimWin},
		ChowOptions: []rules.ChowOption{
			{Tiles: [3]rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3}},
		},
	}
	for _, tc := range []struct {
		key  string
		want rules.ClaimKind
	}{
		{"1", rules.ClaimChow},
		{"2", rules.ClaimPong},
		{"3", rules.ClaimKong},
		{"4", rules.ClaimWin},
		{"0", rules.ClaimPass},
	} {
		m.activateClaimPrompt(claimEv)
		_, ccmd := m.Update(keyText(tc.key))
		pumpCmd(t, m, ccmd)
		if submitted[len(submitted)-1].Claim != tc.want {
			t.Fatalf("claim key %q submitted %v, want %v", tc.key, submitted[len(submitted)-1].Claim, tc.want)
		}
	}

	// Test PlaySubWaitDraw + Space draw, and uppercase quick discard 'A'.
	m.playSub = PlaySubWaitDraw
	m.inputMode = InputModePlay
	_, drawCmd := m.Update(keyCode(tea.KeySpace))
	pumpCmd(t, m, drawCmd)
	if submitted[len(submitted)-1].Kind != rules.ActionDraw {
		t.Fatalf("expected ActionDraw on Space")
	}
	m.playSub = PlaySubWaitThrow
	_, upperCmd := m.Update(keyText("A"))
	pumpCmd(t, m, upperCmd)
	if submitted[len(submitted)-1].Kind != rules.ActionDiscard {
		t.Fatalf("expected ActionDiscard on uppercase A")
	}

	// Revealed hands & Win overlay with SelfDraw + DealerExtraFan + active PromptText in Playing screen.
	snap.Revealed = map[rules.Seat]rules.SeatReveal{
		rules.Seat1: {Concealed: snap.Private.Concealed, Melds: snap.Seats[rules.Seat1].Melds},
		rules.Seat2: {Concealed: []rules.Tile{rules.Suo1, rules.Suo2}, Melds: []rules.PublicMeld{{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.Suo9}}}},
		rules.Seat3: {Concealed: []rules.Tile{rules.Wan1, rules.Wan2}, Melds: []rules.PublicMeld{{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.Wan9}}}},
		rules.Seat4: {Concealed: []rules.Tile{rules.Tong1, rules.Tong2}, Melds: []rules.PublicMeld{{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.Tong9}}}},
	}
	m.handleHandSettled(rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:       rules.Seat1,
			WinKind:      rules.WinSelfDraw,
			DealerStreak: 2,
			TotalFan:     7,
			Fans:         []rules.Fan{{Name: "門清自摸", Points: 3}, {Name: "莊家連二拉二", Points: 5}},
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 20000, Delta: 3000, After: 23000},
			rules.Seat2: {Before: 20000, Delta: -1000, After: 19000},
		},
	})
	winCanvas, _, _ := m.RenderCanvas()
	if !strings.Contains(winCanvas.PlainRow(5, FrameCols), "自摸") {
		t.Fatalf("expected 自摸 in self-draw win overlay, got %q", winCanvas.PlainRow(5, FrameCols))
	}

	// RenderTableCanvas with active /passwd PromptText.
	m.waitEnterPrompt = ""
	m.overlay = OverlayNone
	m.startPasswdPrompt()
	promptCanvas, _, cyP := m.RenderCanvas()
	if cyP != 23 || !strings.Contains(promptCanvas.PlainRow(23, FrameCols), "舊密碼") {
		t.Fatalf("expected passwd prompt on table row 23, cy=%d row=%q", cyP, promptCanvas.PlainRow(23, FrameCols))
	}
	m.cancelPasswdPrompt()

	// Table events: Chat, MutedChanged (true & false), NoteChanged, SettlementFailed, Rules MeldDeclared/MatchAborted, SeatLeft -> AtTable, Dissolved -> Lobby.
	tableEvents := []table.Event{
		table.ChatEvent{Username: "alice", Message: "gg"},
		table.MutedChangedEvent{ByUsername: "alice", Muted: true},
		table.MutedChangedEvent{ByUsername: "alice", Muted: false},
		table.NoteChangedEvent{Note: "new note"},
		table.SettlementFailedEvent{Err: errors.New("write err")},
		table.RulesEvent{Event: rules.MeldDeclaredEvent{Seat: rules.Seat1, Meld: rules.PublicMeld{Kind: rules.MeldPong}}},
		table.RulesEvent{Event: rules.MatchAbortedEvent{}},
		table.SeatLeftEvent{Username: "QKMJ2", SeatedCount: 3},
	}
	for _, tev := range tableEvents {
		m.Update(tableEventMsg{tableID: "t1", ev: tev})
	}
	if m.Phase() != PhaseAtTable || m.tableSummary.Note != "new note" {
		t.Fatalf("expected PhaseAtTable and updated note, phase=%v note=%q", m.Phase(), m.tableSummary.Note)
	}
	// timerTickMsg outside Playing clears timerRunning.
	m.Update(timerTickMsg{now: fixed})
	if m.timerRunning {
		t.Fatalf("expected timerRunning=false outside PhasePlaying")
	}

	m.Update(tableEventMsg{tableID: "t1", ev: table.DissolvedEvent{}})
	if m.Phase() != PhaseLobby {
		t.Fatalf("expected PhaseLobby after DissolvedEvent, got %v", m.Phase())
	}
	m.Update(tableEventMsg{tableID: "", closed: true})
}

func TestModel_ActionWindowCloseResetsFocusWithoutStealingTalk(t *testing.T) {
	t.Parallel()

	claim := rules.ClaimPromptEvent{
		Seat:    rules.Seat1,
		Options: []rules.ClaimKind{rules.ClaimChow, rules.ClaimPong},
		ChowOptions: []rules.ChowOption{
			{Tiles: [3]rules.Tile{rules.Wan2, rules.Wan3, rules.Wan4}},
			{Tiles: [3]rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5}},
		},
	}

	closingEvents := []struct {
		name string
		ev   rules.Event
	}{
		{"opponent meld", rules.MeldDeclaredEvent{Seat: rules.Seat2, Meld: rules.PublicMeld{Kind: rules.MeldPong}}},
		{"hand settled", rules.HandSettledEvent{Reason: rules.HandEndExhausted}},
		{"match aborted", rules.MatchAbortedEvent{}},
		{"opponent public draw", rules.TileDrawnPublicEvent{Seat: rules.Seat2}},
	}

	for _, tc := range closingEvents {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := NewModel(newStubLobbyClient())
			if err != nil {
				t.Fatalf("NewModel: %v", err)
			}
			m.phase = PhasePlaying
			m.viewerSeat = rules.Seat1
			m.tableID = "t1"
			m.inputMode = InputModePlay

			// Activate claim prompt -> enters InputModeAction.
			m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: claim}})
			if m.InputMode() != InputModeAction || !m.actionOpts.Active {
				t.Fatalf("expected InputModeAction active, got mode=%v active=%v", m.InputMode(), m.actionOpts.Active)
			}

			// Window closes due to another player's action/settlement/draw.
			m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: tc.ev}})
			if m.InputMode() != InputModePlay {
				t.Fatalf("%s: InputMode = %v, want InputModePlay", tc.name, m.InputMode())
			}
			if m.savedGameMode != InputModePlay {
				t.Fatalf("%s: savedGameMode = %v, want InputModePlay", tc.name, m.savedGameMode)
			}
			if m.actionOpts.Active {
				t.Fatalf("%s: actionOpts.Active should be false", tc.name)
			}
			canvas, _, _ := m.RenderCanvas()
			for i := range 6 {
				if canvas.CellAt(13, 59+3*i).Style.Reverse {
					t.Fatalf("%s: lingering reverse highlight on action bar digit %d", tc.name, i)
				}
			}
		})
	}

	// While typing in ModeTalk, closing the claim window MUST NOT steal ModeTalk focus,
	// yet MUST reset savedGameMode so TAB returns to InputModePlay (not dead InputModeAction).
	m, err := NewModel(newStubLobbyClient())
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.phase = PhasePlaying
	m.viewerSeat = rules.Seat1
	m.tableID = "t1"
	m.inputMode = InputModeTalk
	m.talkEditor.SetValue("等等")

	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: claim}})
	if m.InputMode() != InputModeTalk || m.savedGameMode != InputModeAction {
		t.Fatalf("expected ModeTalk preserved with savedGameMode=Action, got (%v, %v)", m.InputMode(), m.savedGameMode)
	}
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.MeldDeclaredEvent{Seat: rules.Seat2, Meld: rules.PublicMeld{Kind: rules.MeldPong}}}})
	if m.InputMode() != InputModeTalk || m.talkEditor.Value() != "等等" {
		t.Fatalf("ModeTalk stolen or draft lost: mode=%v draft=%q", m.InputMode(), m.talkEditor.Value())
	}
	if m.savedGameMode != InputModePlay {
		t.Fatalf("savedGameMode = %v, want InputModePlay after opponent meld", m.savedGameMode)
	}
	m.Update(keyCode(tea.KeyTab))
	if m.InputMode() != InputModePlay {
		t.Fatalf("TAB after opponent meld should enter InputModePlay, got %v", m.InputMode())
	}

	// While in /passwd (InputModePrompt), closing the claim window MUST NOT steal ModePrompt.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: claim}})
	m.startPasswdPrompt()
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandSettledEvent{Reason: rules.HandEndExhausted}}})
	if m.InputMode() != InputModePrompt || m.savedGameMode != InputModePlay {
		t.Fatalf("ModePrompt stolen or savedGameMode stale: mode=%v saved=%v", m.InputMode(), m.savedGameMode)
	}
}

type countingLogHandler struct {
	count int
}

func (*countingLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *countingLogHandler) Handle(context.Context, slog.Record) error {
	h.count++
	return nil
}
func (h *countingLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *countingLogHandler) WithGroup(string) slog.Handler      { return h }

func TestModel_SettlementFailed_FriendlyMessageAndStateCleanup(t *testing.T) {
	t.Parallel()

	const wantFriendly = "結算寫入失敗，本場已安全中止，請稍後再試"
	rawErr := errors.New("settle hand qkmj-node-1-tbl-2-1: duplicate hand settlement")
	claim := rules.ClaimPromptEvent{
		Seat:    rules.Seat1,
		Options: []rules.ClaimKind{rules.ClaimPong},
	}

	t.Run("clears overlay, prompts, timer, state and hides internal error without duplicate logging", func(t *testing.T) {
		t.Parallel()
		lh := &countingLogHandler{}
		m, err := NewModel(newStubLobbyClient(), WithLogger(slog.New(lh)))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.phase = PhasePlaying
		m.viewerSeat = rules.Seat1
		m.tableID = "t1"
		m.tableSummary.State = table.StatePlaying
		m.inputMode = InputModePlay
		m.timerRunning = true
		m.overlay = OverlayWin
		m.waitEnterPrompt = "按 Enter 繼續"

		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: claim}})
		if m.InputMode() != InputModeAction || !m.actionOpts.Active {
			t.Fatalf("expected active claim prompt, got mode=%v active=%v", m.InputMode(), m.actionOpts.Active)
		}

		m.Update(tableEventMsg{tableID: "t1", ev: table.SettlementFailedEvent{HandID: "h1", Err: rawErr}})

		if len(m.messages) == 0 {
			t.Fatal("expected friendly error message to be appended")
		}
		last := m.messages[len(m.messages)-1]
		if last.Text != wantFriendly || !last.IsError {
			t.Fatalf("last message = %+v, want {Text:%q IsError:true}", last, wantFriendly)
		}
		if strings.Contains(last.Text, "duplicate hand settlement") || strings.Contains(last.Text, "settle hand") {
			t.Fatalf("message leaked internal error details: %q", last.Text)
		}
		if m.overlay != OverlayNone || m.waitEnterPrompt != "" {
			t.Fatalf("overlay/waitEnterPrompt not cleared: overlay=%v prompt=%q", m.overlay, m.waitEnterPrompt)
		}
		if m.actionOpts.Active || m.InputMode() != InputModePlay || m.savedGameMode != InputModePlay {
			t.Fatalf("action prompts not reset: active=%v mode=%v saved=%v", m.actionOpts.Active, m.InputMode(), m.savedGameMode)
		}
		if m.timerRunning {
			t.Fatal("timerRunning must be false after SettlementFailedEvent")
		}
		if m.tableSummary.State != table.StateOpen {
			t.Fatalf("tableSummary.State = %v, want StateOpen", m.tableSummary.State)
		}
		if lh.count != 0 {
			t.Fatalf("TUI emitted %d log records on SettlementFailedEvent, want 0 (single handling rule)", lh.count)
		}
	})

	t.Run("preserves ModeTalk focus and draft while resetting savedGameMode and handles nil Err safely", func(t *testing.T) {
		t.Parallel()
		m, err := NewModel(newStubLobbyClient())
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.phase = PhasePlaying
		m.viewerSeat = rules.Seat1
		m.tableID = "t1"
		m.tableSummary.State = table.StatePlaying
		m.inputMode = InputModeTalk
		m.talkEditor.SetValue("打一半")
		m.timerRunning = true

		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: claim}})
		if m.InputMode() != InputModeTalk || m.savedGameMode != InputModeAction {
			t.Fatalf("expected ModeTalk with savedGameMode=Action, got (%v, %v)", m.InputMode(), m.savedGameMode)
		}

		m.Update(tableEventMsg{tableID: "t1", ev: table.SettlementFailedEvent{HandID: "h2", Err: nil}})

		if m.InputMode() != InputModeTalk || m.talkEditor.Value() != "打一半" {
			t.Fatalf("ModeTalk stolen or draft lost: mode=%v draft=%q", m.InputMode(), m.talkEditor.Value())
		}
		if m.savedGameMode != InputModePlay || m.actionOpts.Active || m.timerRunning || m.tableSummary.State != table.StateOpen {
			t.Fatalf("state not cleanly reset: saved=%v active=%v timer=%v state=%v",
				m.savedGameMode, m.actionOpts.Active, m.timerRunning, m.tableSummary.State)
		}
		last := m.messages[len(m.messages)-1]
		if last.Text != wantFriendly {
			t.Fatalf("last message = %q, want %q", last.Text, wantFriendly)
		}
	})
}

func TestModel_LevelUpEvent_AppendsCelebrationNotice(t *testing.T) {
	t.Parallel()

	m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.phase = PhasePlaying
	m.viewerSeat = rules.Seat1
	m.tableID = "t1"
	m.tableSummary.State = table.StatePlaying

	m.Update(tableEventMsg{
		tableID: "t1",
		ev: table.LevelUpEvent{
			Seat:     rules.Seat1,
			Username: "Alice",
			OldLevel: rules.VIPLevelGeneral,
			NewLevel: rules.VIPLevelTin,
			NewExp:   5005,
		},
	})

	if len(m.messages) == 0 {
		t.Fatal("expected level-up message appended")
	}
	last := m.messages[len(m.messages)-1]
	if !last.IsHint || last.IsError || !strings.Contains(last.Text, "Alice") || !strings.Contains(last.Text, "錫卡") || !strings.Contains(last.Text, "600/300") {
		t.Fatalf("unexpected level-up message: %+v", last)
	}
}

func TestModel_BotReliefEvent_UpdatesBalanceAndAppendsNoticeWithoutStealingTalk(t *testing.T) {
	t.Parallel()

	m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.phase = PhasePlaying
	m.inputMode = InputModeTalk
	m.talkEditor.SetValue("等等")
	m.viewerSeat = rules.Seat1
	m.tableID = "t1"
	m.tableSummary = table.Summary{
		TableID: "t1",
		State:   table.StatePlaying,
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Alice", Balance: 25000},
			{Seat: rules.Seat2, Username: "QKMJ0", Balance: -3000, IsBot: true},
		},
	}

	m.Update(tableEventMsg{
		tableID: "t1",
		ev: table.BotReliefEvent{
			Seat:       rules.Seat2,
			Username:   "QKMJ0",
			OldBalance: -3000,
			NewBalance: 20000,
		},
	})

	if got := m.tableSummary.Seats[1].Balance; got != 20000 {
		t.Fatalf("QKMJ0 summary balance = %d, want 20000", got)
	}
	if m.inputMode != InputModeTalk || m.talkEditor.Value() != "等等" {
		t.Fatalf("BotReliefEvent stole ModeTalk focus/text: mode=%v text=%q", m.inputMode, m.talkEditor.Value())
	}
	if len(m.messages) == 0 {
		t.Fatal("expected bot relief notice appended")
	}
	last := m.messages[len(m.messages)-1]
	wantNotice := FormatBotReliefNotice(table.BotReliefEvent{
		Seat:       rules.Seat2,
		Username:   "QKMJ0",
		OldBalance: -3000,
		NewBalance: 20000,
	})
	if !last.IsHint || last.IsError || last.Text != wantNotice || !strings.Contains(last.Text, "QKMJ0") || !strings.Contains(last.Text, "20000") {
		t.Fatalf("unexpected bot relief notice: %+v (want %q)", last, wantNotice)
	}
}

func TestModel_RiichiEventsPassedWinNoticesAndLockedPlayInput(t *testing.T) {
	t.Parallel()

	stub := newStubLobbyClient()
	var submitted []rules.PlayerAction

	m, err := NewModel(stub, WithGlyphMode(GlyphModeNarrow))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.submitActionFn = func(_ context.Context, a rules.PlayerAction) error {
		submitted = append(submitted, a)
		return nil
	}
	m.phase = PhasePlaying
	m.viewerSeat = rules.Seat1
	m.tableID = "t1"
	m.inputMode = InputModePlay
	m.tableSummary = table.Summary{
		TableID: "t1",
		State:   table.StatePlaying,
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Alice"},
			{Seat: rules.Seat2, Username: "Bob"},
			{Seat: rules.Seat3, Username: "Carol"},
			{Seat: rules.Seat4, Username: "Dave"},
		},
	}
	m.snapshot = &rules.HandSnapshot{
		CurrentTurn: rules.Seat1,
		TurnPhase:   rules.PhaseWaitDiscard,
		Riichi:      map[rules.Seat]bool{},
		Seats:       map[rules.Seat]rules.SeatPublicView{},
		Private: rules.PlayerPrivateView{
			Seat:      rules.Seat1,
			Concealed: []rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3, rules.Wan4, rules.Wan5},
		},
	}

	// 1. Public Riichi & TianTing notices for opponents.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat3, IsTianTing: false}}})
	if msg := m.messages[len(m.messages)-1]; !strings.Contains(msg.Text, "Carol") || !strings.Contains(msg.Text, "宣告聽牌") {
		t.Fatalf("expected Carol 宣告聽牌 notice, got %+v", msg)
	}
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat2, IsTianTing: true}}})
	if msg := m.messages[len(m.messages)-1]; !strings.Contains(msg.Text, "Bob") || !strings.Contains(msg.Text, "宣告天聽") {
		t.Fatalf("expected Bob 宣告天聽 notice, got %+v", msg)
	}

	// 2. Non-Riichi private passed-win enter and clear notices.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.PassedWinChangedEvent{Seat: rules.Seat1, Passed: true}}})
	if msg := m.messages[len(m.messages)-1]; !strings.Contains(msg.Text, "過水") || strings.Contains(msg.Text, "相公") {
		t.Fatalf("expected non-Riichi 過水 notice, got %+v", msg)
	}
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.PassedWinChangedEvent{Seat: rules.Seat1, Passed: false}}})
	if msg := m.messages[len(m.messages)-1]; !strings.Contains(msg.Text, "解除") {
		t.Fatalf("expected passed-win cleared notice, got %+v", msg)
	}

	// 3. Self declares Riichi -> manual draw/discard locked, TAB still works, PassedWin becomes 相公.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat1, IsTianTing: false}}})
	m.snapshot.Riichi[rules.Seat1] = true
	if m.playSub != PlaySubWait {
		t.Fatalf("after self Riichi playSub = %v, want PlaySubWait", m.playSub)
	}
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.DrawPromptEvent{Seat: rules.Seat1}}})
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat1, Tile: rules.Suo5}}})
	if m.playSub != PlaySubWait {
		t.Fatalf("Riichi self must stay in PlaySubWait after DrawPrompt/TileDrawn, got %v", m.playSub)
	}

	// Snapshot sync during PhaseWaitDraw / PhaseWaitDiscard must also keep PlaySubWait when self is Riichi.
	m.snapshot.TurnPhase = rules.PhaseWaitDraw
	m.snapshot.Private.WaitingDraw = true
	m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
		Table: m.tableSummary,
		Hand:  m.snapshot,
	}})
	if m.playSub != PlaySubWait {
		t.Fatalf("tableSnapshotMsg(WaitDraw) while self Riichi set playSub=%v, want PlaySubWait", m.playSub)
	}

	// Manual keys in ModePlay submit NOTHING while self is Riichi.
	for _, k := range []tea.KeyPressMsg{keyCode(tea.KeyEnter), keyCode(tea.KeySpace), keyText("a"), keyText("A")} {
		if _, cmd := m.Update(k); cmd != nil {
			_ = cmd()
		}
	}
	if len(submitted) != 0 {
		t.Fatalf("expected 0 manual draw/discard actions while self Riichi, got %+v", submitted)
	}

	// TAB still switches cleanly to ModeTalk and back.
	m.Update(keyCode(tea.KeyTab))
	if m.InputMode() != InputModeTalk {
		t.Fatalf("TAB while self Riichi mode = %v, want InputModeTalk", m.InputMode())
	}
	m.Update(keyCode(tea.KeyTab))
	if m.InputMode() != InputModePlay {
		t.Fatalf("second TAB mode = %v, want InputModePlay", m.InputMode())
	}

	// Self-win prompt while Riichi still enters InputModeAction; declining submits SelfDeclarePass and stays PlaySubWait!
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.SelfDeclarePromptEvent{Seat: rules.Seat1, CanSelfWin: true}}})
	if m.InputMode() != InputModeAction || !m.actionOpts.CanWin {
		t.Fatalf("expected InputModeAction(CanWin) for Riichi self-win, got mode=%v opts=%+v", m.InputMode(), m.actionOpts)
	}
	_, passCmd := m.Update(keyText("0"))
	if passCmd == nil {
		t.Fatal("expected submit cmd for SelfDeclarePass")
	}
	_ = passCmd()
	if len(submitted) != 1 || submitted[0].SelfDeclare != rules.SelfDeclarePass {
		t.Fatalf("submitted = %+v, want [SelfDeclarePass]", submitted)
	}
	if m.playSub != PlaySubWait {
		t.Fatalf("after Riichi SelfDeclarePass playSub = %v, want PlaySubWait (table auto-discards)", m.playSub)
	}

	// Private PassedWinChangedEvent while self Riichi displays 相公 warning.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.PassedWinChangedEvent{Seat: rules.Seat1, Passed: true}}})
	if msg := m.messages[len(m.messages)-1]; !msg.IsError || !strings.Contains(msg.Text, "相公") {
		t.Fatalf("expected Riichi 相公 error notice, got %+v", msg)
	}
}

func TestModel_FourRoundCycleStatsContinueModeAndCleanup(t *testing.T) {
	t.Parallel()

	if !InputModeContinue.Valid() {
		t.Fatal("InputModeContinue.Valid() = false, want true")
	}

	newCycleModel := func(t *testing.T) (*Model, *stubLobbyClient, *[]rules.PlayerAction) {
		t.Helper()
		stub := newStubLobbyClient()
		var submitted []rules.PlayerAction
		m, err := NewModel(stub, WithGlyphMode(GlyphModeNarrow))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.submitActionFn = func(_ context.Context, a rules.PlayerAction) error {
			submitted = append(submitted, a)
			return nil
		}
		m.phase = PhasePlaying
		m.viewerSeat = rules.Seat1
		m.tableID = "t1"
		m.sessionID = "s1"
		m.inputMode = InputModeTalk
		m.savedGameMode = InputModePlay
		m.tableSummary = table.Summary{
			TableID: "t1",
			State:   table.StatePlaying,
			Seats: []table.SeatSummary{
				{Seat: rules.Seat1, Username: "Alice"},
				{Seat: rules.Seat2, Username: "Bob"},
				{Seat: rules.Seat3, Username: "Carol"},
				{Seat: rules.Seat4, Username: "Dave"},
			},
		}
		return m, stub, &submitted
	}

	settledEv := rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat2,
			Payer:    rules.Seat4,
			WinKind:  rules.WinDiscard,
			TotalFan: 3,
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 10000, Delta: 0, After: 10000},
			rules.Seat2: {Before: 10000, Delta: 600, After: 10600},
			rules.Seat3: {Before: 10000, Delta: 0, After: 10000},
			rules.Seat4: {Before: 10000, Delta: -600, After: 9400},
		},
	}
	cycleEv := rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Elapsed:     5025 * time.Second,
		Stats: map[rules.Seat]rules.SeatCycleStats{
			rules.Seat1: {NetDelta: 1200, DealIns: 1, DiscardWins: 2, SelfDrawWins: 1},
			rules.Seat2: {NetDelta: -400, DealIns: 2, DiscardWins: 1, SelfDrawWins: 0},
			rules.Seat3: {NetDelta: 0, DealIns: 0, DiscardWins: 0, SelfDrawWins: 0},
			rules.Seat4: {NetDelta: -800, DealIns: 3, DiscardWins: 0, SelfDrawWins: 0},
		},
	}

	t.Run("full_flow_with_space_confirm_and_hand_started_cleanup", func(t *testing.T) {
		t.Parallel()
		m, stub, submitted := newCycleModel(t)
		m.talkEditor.Insert("辛苦了", TableInputW, GlyphModeNarrow)

		// Deliver HandSettledEvent then RoundCycleCompletedEvent (same order as rules engine).
		m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
			table.RulesEvent{Event: settledEv},
			table.RulesEvent{Event: cycleEv},
		}})
		if m.overlay != OverlayWin || m.waitEnterPrompt == "" {
			t.Fatalf("after settlement overlay=%v prompt=%q, want OverlayWin with waitEnterPrompt", m.overlay, m.waitEnterPrompt)
		}

		// 1st Enter: Win -> Settle.
		if _, cmd := m.Update(keyCode(tea.KeyEnter)); cmd != nil {
			_ = cmd()
		}
		if m.overlay != OverlaySettle || len(*submitted) != 0 {
			t.Fatalf("after 1st Enter overlay=%v submitted=%d, want OverlaySettle and 0 actions", m.overlay, len(*submitted))
		}

		// 2nd Enter: Settle -> OverlayCycleStats (Talk mode, savedGameMode=Continue, draft preserved, NO ActionReady).
		if _, cmd := m.Update(keyCode(tea.KeyEnter)); cmd != nil {
			_ = cmd()
		}
		if m.overlay != OverlayCycleStats || m.waitEnterPrompt != "" {
			t.Fatalf("after 2nd Enter overlay=%v prompt=%q, want OverlayCycleStats and empty prompt", m.overlay, m.waitEnterPrompt)
		}
		if m.InputMode() != InputModeTalk || m.savedGameMode != InputModeContinue {
			t.Fatalf("mode=(%v, saved=%v), want (InputModeTalk, InputModeContinue)", m.InputMode(), m.savedGameMode)
		}
		if m.talkEditor.Value() != "辛苦了" || len(*submitted) != 0 {
			t.Fatalf("draft=%q submitted=%d, want preserved draft and 0 actions", m.talkEditor.Value(), len(*submitted))
		}

		// Paste in Talk mode during OverlayCycleStats is allowed, then Enter sends chat (not ActionReady).
		m.Update(tea.PasteMsg{Content: "!"})
		if m.talkEditor.Value() != "辛苦了!" {
			t.Fatalf("paste during OverlayCycleStats draft = %q, want %q", m.talkEditor.Value(), "辛苦了!")
		}
		if _, cmd := m.Update(keyCode(tea.KeyEnter)); cmd != nil {
			_ = cmd()
		}
		if len(stub.executedLines) != 1 || stub.executedLines[0] != "辛苦了!" || len(*submitted) != 0 {
			t.Fatalf("executedLines=%v submitted=%d, want chat sent and no ActionReady", stub.executedLines, len(*submitted))
		}

		// Empty Enter in Talk mode does NOT confirm stats.
		if _, cmd := m.Update(keyCode(tea.KeyEnter)); cmd != nil {
			_ = cmd()
		}
		if len(*submitted) != 0 || m.overlay != OverlayCycleStats {
			t.Fatalf("empty Enter in Talk mode should not submit ActionReady")
		}

		// TAB enters InputModeContinue with cursor at (21, 16).
		m.Update(keyCode(tea.KeyTab))
		if m.InputMode() != InputModeContinue {
			t.Fatalf("after TAB mode = %v, want InputModeContinue", m.InputMode())
		}
		_, cx, cy := m.RenderCanvas()
		if cx != 21 || cy != 16 {
			t.Fatalf("Continue mode cursor = (%d,%d), want (21,16)", cx, cy)
		}

		// Unrelated keys and paste are ignored in InputModeContinue.
		for _, msg := range []tea.Msg{
			keyText("a"),
			keyCode(tea.KeyLeft),
			keyCode(tea.KeyRight),
			keyCode(tea.KeyEsc),
			tea.PasteMsg{Content: "ignored"},
		} {
			if _, cmd := m.Update(msg); cmd != nil {
				_ = cmd()
			}
		}
		if m.InputMode() != InputModeContinue || len(*submitted) != 0 || m.talkEditor.Value() != "" {
			t.Fatalf("unrelated keys mutated state: mode=%v submitted=%d draft=%q", m.InputMode(), len(*submitted), m.talkEditor.Value())
		}

		// Ctrl-L redraws while staying in InputModeContinue at (21, 16).
		_, redrawCmd := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
		if redrawCmd == nil || m.InputMode() != InputModeContinue {
			t.Fatalf("Ctrl-L should return ClearScreen cmd and keep InputModeContinue, mode=%v cmdNil=%v", m.InputMode(), redrawCmd == nil)
		}
		_, cx, cy = m.RenderCanvas()
		if cx != 21 || cy != 16 {
			t.Fatalf("after Ctrl-L cursor = (%d,%d), want (21,16)", cx, cy)
		}

		// TAB returns to InputModeTalk without confirming, then TAB returns to InputModeContinue.
		m.Update(keyCode(tea.KeyTab))
		if m.InputMode() != InputModeTalk || m.savedGameMode != InputModeContinue || len(*submitted) != 0 {
			t.Fatalf("TAB back to Talk failed: mode=%v saved=%v submitted=%d", m.InputMode(), m.savedGameMode, len(*submitted))
		}
		m.Update(keyCode(tea.KeyTab))
		if m.InputMode() != InputModeContinue {
			t.Fatalf("TAB back to Continue failed: mode=%v", m.InputMode())
		}

		// Space confirms -> submits ActionReady, shows 開始新的牌局..., switches to Talk with savedGameMode=Play.
		_, confirmCmd := m.Update(keyCode(tea.KeySpace))
		if confirmCmd == nil {
			t.Fatal("Space in InputModeContinue returned nil cmd, want ActionReady cmd")
		}
		_ = confirmCmd()
		if len(*submitted) != 1 || (*submitted)[0].Kind != rules.ActionReady || (*submitted)[0].Seat != rules.Seat1 {
			t.Fatalf("submitted = %+v, want [ActionReady for Seat1]", *submitted)
		}
		if m.overlay != OverlayCycleStats || m.InputMode() != InputModeTalk || m.savedGameMode != InputModePlay {
			t.Fatalf("post-confirm state = (overlay=%v, mode=%v, saved=%v), want (OverlayCycleStats, InputModeTalk, InputModePlay)",
				m.overlay, m.InputMode(), m.savedGameMode)
		}
		canvas, _, _ := m.RenderCanvas()
		if !strings.Contains(canvas.PlainRow(16, FrameCols), "開始新的牌局...") ||
			!strings.Contains(canvas.PlainRow(2, FrameCols), "以下是這四圈的統計資料") {
			t.Fatalf("post-confirm canvas missing expected content: row2=%q row16=%q",
				canvas.PlainRow(2, FrameCols), canvas.PlainRow(16, FrameCols))
		}

		// TAB after confirm switches to InputModePlay (never dead InputModeContinue).
		m.Update(keyCode(tea.KeyTab))
		if m.InputMode() != InputModePlay {
			t.Fatalf("TAB after confirm mode = %v, want InputModePlay", m.InputMode())
		}

		// HandStartedEvent clears OverlayCycleStats and cached cycleStats.
		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandStartedEvent{}}})
		if m.overlay != OverlayNone || m.cycleStats != nil || m.cycleConfirmed {
			t.Fatalf("HandStartedEvent did not clean up cycle stats: overlay=%v statsNil=%v confirmed=%v",
				m.overlay, m.cycleStats == nil, m.cycleConfirmed)
		}
	})

	t.Run("confirm_with_enter_key", func(t *testing.T) {
		t.Parallel()
		m, _, submitted := newCycleModel(t)
		m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
			table.RulesEvent{Event: settledEv},
			table.RulesEvent{Event: cycleEv},
		}})
		m.Update(keyCode(tea.KeyEnter)) // Win -> Settle
		m.Update(keyCode(tea.KeyEnter)) // Settle -> CycleStats
		m.Update(keyCode(tea.KeyTab))   // Talk -> Continue
		_, cmd := m.Update(keyCode(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter in InputModeContinue returned nil cmd")
		}
		_ = cmd()
		if len(*submitted) != 1 || (*submitted)[0].Kind != rules.ActionReady {
			t.Fatalf("submitted = %+v, want [ActionReady]", *submitted)
		}
		if !m.cycleConfirmed || m.InputMode() != InputModeTalk || m.savedGameMode != InputModePlay {
			t.Fatalf("post-Enter confirm state mismatch: confirmed=%v mode=%v saved=%v",
				m.cycleConfirmed, m.InputMode(), m.savedGameMode)
		}
	})

	t.Run("cleanup_on_abort_leave_settlement_fail_and_detach", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			ev   table.Event
		}{
			{name: "match_aborted", ev: table.RulesEvent{Event: rules.MatchAbortedEvent{}}},
			{name: "seat_left", ev: table.SeatLeftEvent{Seat: rules.Seat4, Username: "Dave", SeatedCount: 3}},
			{name: "settlement_failed", ev: table.SettlementFailedEvent{Err: errors.New("db write failed")}},
			{name: "dissolved", ev: table.DissolvedEvent{}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				m, _, _ := newCycleModel(t)
				m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
					table.RulesEvent{Event: settledEv},
					table.RulesEvent{Event: cycleEv},
				}})
				m.Update(keyCode(tea.KeyEnter)) // Win -> Settle
				m.Update(keyCode(tea.KeyEnter)) // Settle -> CycleStats
				m.Update(keyCode(tea.KeyTab))   // Talk -> Continue

				m.Update(tableEventMsg{tableID: "t1", ev: tc.ev})
				if m.overlay != OverlayNone || m.cycleStats != nil || m.cycleConfirmed {
					t.Fatalf("%s did not clean up cycle stats: overlay=%v statsNil=%v confirmed=%v",
						tc.name, m.overlay, m.cycleStats == nil, m.cycleConfirmed)
				}
				if m.InputMode() == InputModeContinue || m.savedGameMode == InputModeContinue {
					t.Fatalf("%s left stale InputModeContinue: mode=%v saved=%v",
						tc.name, m.InputMode(), m.savedGameMode)
				}
			})
		}
	})
}

func TestModel_OpeningCursorRightmostAndMeldClearsLastDiscard(t *testing.T) {
	t.Parallel()

	newDealerModel := func(t *testing.T) (*Model, *[]rules.PlayerAction, *rules.HandSnapshot) {
		t.Helper()
		var submitted []rules.PlayerAction
		m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.submitActionFn = func(_ context.Context, a rules.PlayerAction) error {
			submitted = append(submitted, a)
			return nil
		}
		summary := table.Summary{
			TableID: "t1",
			State:   table.StatePlaying,
			Seats: []table.SeatSummary{
				{Seat: rules.Seat1, Username: "Dealer"},
				{Seat: rules.Seat2, Username: "South"},
				{Seat: rules.Seat3, Username: "West"},
				{Seat: rules.Seat4, Username: "North"},
			},
		}
		m.phase = PhaseLobby
		m.inputMode = InputModeTalk
		m.attachTable(lobby.TableAttachedEvent{
			TableID:      "t1",
			HostUsername: "Dealer",
			Seat:         rules.Seat1,
			Summary:      summary,
		})
		// 16 sorted base tiles (Wan1..Wan9, Suo1..Suo7) + 17th drawn tile GreenDragon.
		concealed := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3, rules.Wan4, rules.Wan5, rules.Wan6, rules.Wan7, rules.Wan8, rules.Wan9,
			rules.Suo1, rules.Suo2, rules.Suo3, rules.Suo4, rules.Suo5, rules.Suo6, rules.Suo7,
			rules.GreenDragon,
		}
		snap := &rules.HandSnapshot{
			Dealer:      rules.Seat1,
			CurrentTurn: rules.Seat1,
			TurnPhase:   rules.PhaseWaitDiscard,
			Riichi:      map[rules.Seat]bool{},
			Seats: map[rules.Seat]rules.SeatPublicView{
				rules.Seat1: {Seat: rules.Seat1, SeatWind: rules.WindEast, ConcealedCount: 17},
				rules.Seat2: {Seat: rules.Seat2, SeatWind: rules.WindSouth, ConcealedCount: 16},
				rules.Seat3: {Seat: rules.Seat3, SeatWind: rules.WindWest, ConcealedCount: 16},
				rules.Seat4: {Seat: rules.Seat4, SeatWind: rules.WindNorth, ConcealedCount: 16},
			},
			Private: rules.PlayerPrivateView{
				Seat:      rules.Seat1,
				Concealed: concealed,
				LastDrawn: rules.GreenDragon,
			},
		}
		return m, &submitted, snap
	}

	t.Run("dealer_opening_without_flowers_defaults_cursor_to_Q_and_discards_drawn_tile", func(t *testing.T) {
		t.Parallel()
		m, submitted, snap := newDealerModel(t)

		// Opening deal with zero flowers: HandStartedEvent + snapshot, NO TileDrawnEvent.
		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandStartedEvent{
			Dealer: rules.Seat1,
		}}})
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		}})

		if m.playSub != PlaySubWaitThrow {
			t.Fatalf("playSub = %v, want PlaySubWaitThrow", m.playSub)
		}
		_, cx, cy := m.RenderCanvas()
		if cx != 45 || cy != 15 {
			t.Fatalf("opening dealer cursor = (%d,%d), want (45,15) [Q]", cx, cy)
		}

		_, cmd := m.Update(keyCode(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter on dealer opening returned nil cmd")
		}
		_ = cmd()
		if len(*submitted) != 1 || (*submitted)[0].Kind != rules.ActionDiscard || (*submitted)[0].Tile != rules.GreenDragon {
			t.Fatalf("submitted = %+v, want [ActionDiscard(GreenDragon)]", *submitted)
		}
	})

	t.Run("manual_cursor_move_preserved_across_background_snapshot_and_resets_next_hand", func(t *testing.T) {
		t.Parallel()
		m, submitted, snap := newDealerModel(t)

		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandStartedEvent{Dealer: rules.Seat1}}})
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		}})

		// Move left once from Q (idx 16, col 45) to P (idx 15, col 42).
		m.Update(keyCode(tea.KeyLeft))
		_, cx, cy := m.RenderCanvas()
		if cx != 42 || cy != 15 {
			t.Fatalf("after Left cursor = (%d,%d), want (42,15) [P]", cx, cy)
		}

		// Background snapshot arrives while still in PlaySubWaitThrow: must preserve P!
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		}})
		_, cx, cy = m.RenderCanvas()
		if cx != 42 || cy != 15 {
			t.Fatalf("after background snapshot cursor = (%d,%d), want preserved (42,15) [P]", cx, cy)
		}

		// Enter discards P (Suo7, sorted index 15), not GreenDragon (Q).
		_, cmd := m.Update(keyCode(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter after Left returned nil cmd")
		}
		_ = cmd()
		if len(*submitted) != 1 || (*submitted)[0].Tile != rules.Suo7 {
			t.Fatalf("submitted = %+v, want [ActionDiscard(Suo7)]", *submitted)
		}

		// Next hand starts (again no opening flowers): cursor must reset back to Q (45,15).
		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandStartedEvent{Dealer: rules.Seat1}}})
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		}})
		_, cx, cy = m.RenderCanvas()
		if cx != 45 || cy != 15 {
			t.Fatalf("next hand opening cursor = (%d,%d), want (45,15) [Q]", cx, cy)
		}
	})

	t.Run("self_declare_pass_enters_wait_throw_at_rightmost_Q", func(t *testing.T) {
		t.Parallel()
		m, submitted, snap := newDealerModel(t)
		snap.TurnPhase = rules.PhaseWaitSelfDeclare
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand:  snap,
		}})
		// Force stale left index prior to self-declare pass.
		m.selectedTileIdx = 2
		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.SelfDeclarePromptEvent{
			Seat:               rules.Seat1,
			ConcealedKongTiles: []rules.Tile{rules.Wan1},
		}}})

		_, cmd := m.Update(keyText("0"))
		if cmd == nil {
			t.Fatal("pressing 0 on SelfDeclarePrompt returned nil cmd")
		}
		_ = cmd()
		if len(*submitted) != 1 || (*submitted)[0].SelfDeclare != rules.SelfDeclarePass {
			t.Fatalf("submitted = %+v, want [SelfDeclarePass]", *submitted)
		}
		if m.playSub != PlaySubWaitThrow {
			t.Fatalf("playSub after pass = %v, want PlaySubWaitThrow", m.playSub)
		}
		_, cx, cy := m.RenderCanvas()
		if cx != 45 || cy != 15 {
			t.Fatalf("cursor after SelfDeclarePass = (%d,%d), want (45,15) [Q]", cx, cy)
		}
		// Pressing Left immediately (while selectedTileIdx is still rightmost sentinel) must step to P (42,15).
		m.Update(keyCode(tea.KeyLeft))
		_, cx, cy = m.RenderCanvas()
		if cx != 42 || cy != 15 {
			t.Fatalf("cursor after immediate Left post-SelfDeclarePass = (%d,%d), want (42,15) [P]", cx, cy)
		}
	})

	t.Run("meld_declared_clears_last_discard_subbox", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			ev   rules.MeldDeclaredEvent
		}{
			{
				name: "opponent_pong",
				ev: rules.MeldDeclaredEvent{
					Seat: rules.Seat3,
					Meld: rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Wan4, rules.Wan4, rules.Wan4}, FromSeat: rules.Seat4},
				},
			},
			{
				name: "self_chow",
				ev: rules.MeldDeclaredEvent{
					Seat: rules.Seat1,
					Meld: rules.PublicMeld{Kind: rules.MeldChow, Tiles: []rules.Tile{rules.Wan5, rules.Wan4, rules.Wan6}, FromSeat: rules.Seat4},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				m, _, snap := newDealerModel(t)
				snap.CurrentTurn = rules.Seat4
				m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
					Table: m.tableSummary,
					Hand:  snap,
				}})

				m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.DiscardedEvent{
					Seat: rules.Seat4,
					Tile: rules.Wan4,
				}}})
				if m.lastDiscard == nil {
					t.Fatal("expected lastDiscard set after DiscardedEvent")
				}
				cBefore, _, _ := m.RenderCanvas()
				rowBefore := cBefore.PlainRow(16, ScreenCols)
				if !strings.Contains(rowBefore, "上家打") {
					t.Fatalf("before meld row 16 = %q, want 上家打", rowBefore)
				}

				m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: tc.ev}})
				if m.lastDiscard != nil {
					t.Fatalf("after %s MeldDeclaredEvent lastDiscard = %+v, want nil", tc.name, m.lastDiscard)
				}
				cAfter, _, _ := m.RenderCanvas()
				rowAfter := cAfter.PlainRow(16, ScreenCols)
				if strings.Contains(rowAfter, "上家打") || strings.Contains(rowAfter, "打〔") {
					t.Fatalf("after %s MeldDeclaredEvent row 16 still contains discard box: %q", tc.name, rowAfter)
				}
			})
		}
	})
}

func TestModel_RiichiKey5Toggle_DiscardAttachedAndRejected(t *testing.T) {
	t.Parallel()

	newPlayingModel := func(t *testing.T) (*Model, *[]rules.PlayerAction) {
		t.Helper()
		var submitted []rules.PlayerAction
		m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.submitActionFn = func(_ context.Context, a rules.PlayerAction) error {
			submitted = append(submitted, a)
			return nil
		}
		m.phase = PhaseLobby
		m.inputMode = InputModeTalk
		m.attachTable(lobby.TableAttachedEvent{
			TableID:      "t1",
			HostUsername: "Alice",
			Seat:         rules.Seat1,
			Summary: table.Summary{
				TableID: "t1",
				State:   table.StatePlaying,
				Seats: []table.SeatSummary{
					{Seat: rules.Seat1, Username: "Alice"},
					{Seat: rules.Seat2, Username: "Bob"},
					{Seat: rules.Seat3, Username: "Carol"},
					{Seat: rules.Seat4, Username: "Dave"},
				},
			},
		})
		m.Update(tableSnapshotMsg{tableID: "t1", seq: m.snapshotSeq, view: table.PlayerView{
			Table: m.tableSummary,
			Hand: &rules.HandSnapshot{
				Dealer:      rules.Seat1,
				CurrentTurn: rules.Seat1,
				TurnPhase:   rules.PhaseWaitDiscard,
				Riichi:      map[rules.Seat]bool{},
				Seats: map[rules.Seat]rules.SeatPublicView{
					rules.Seat1: {Seat: rules.Seat1, SeatWind: rules.WindEast, ConcealedCount: 17},
					rules.Seat2: {Seat: rules.Seat2, SeatWind: rules.WindSouth, ConcealedCount: 16},
					rules.Seat3: {Seat: rules.Seat3, SeatWind: rules.WindWest, ConcealedCount: 16},
					rules.Seat4: {Seat: rules.Seat4, SeatWind: rules.WindNorth, ConcealedCount: 16},
				},
				Private: rules.PlayerPrivateView{
					Seat: rules.Seat1,
					Concealed: []rules.Tile{
						rules.Wan1, rules.Wan2, rules.Wan3, rules.Wan4, rules.Wan5, rules.Wan6, rules.Wan7, rules.Wan8, rules.Wan9,
						rules.Suo1, rules.Suo2, rules.Suo3, rules.Suo4, rules.Suo5, rules.Suo6, rules.Suo7,
						rules.GreenDragon,
					},
					LastDrawn: rules.GreenDragon,
				},
			},
		}})
		return m, &submitted
	}

	t.Run("key_5_toggles_pending_riichi_and_attaches_to_quick_letter_discard", func(t *testing.T) {
		t.Parallel()
		m, submitted := newPlayingModel(t)

		// Press 5 -> pendingRiichi=true, (14,74) reversed, cursor stays on Q (45,15).
		m.Update(keyText("5"))
		if !m.pendingRiichi {
			t.Fatal("pressing 5 in PlaySubWaitThrow must enable pendingRiichi")
		}
		c1, cx1, cy1 := m.RenderCanvas()
		if cx1 != 45 || cy1 != 15 {
			t.Fatalf("cursor after pressing 5 = (%d,%d), want (45,15)", cx1, cy1)
		}
		if !c1.CellAt(14, 74).Style.Reverse {
			t.Fatal("(14,74) 聽 must be reversed while pendingRiichi=true")
		}

		// Press 5 again -> cancels pendingRiichi.
		m.Update(keyText("5"))
		if m.pendingRiichi {
			t.Fatal("second 5 must cancel pendingRiichi")
		}
		c2, _, _ := m.RenderCanvas()
		if c2.CellAt(14, 74).Style.Reverse {
			t.Fatal("(14,74) 聽 must NOT be reversed after canceling pendingRiichi")
		}

		// Press 5 then press 'c' -> submits ActionDiscard(Wan3, DeclareRiichi=true) and clears pendingRiichi.
		m.Update(keyText("5"))
		_, cmd := m.Update(keyText("c"))
		if cmd == nil {
			t.Fatal("pressing c returned nil cmd")
		}
		_ = cmd()
		if len(*submitted) != 1 || (*submitted)[0].Kind != rules.ActionDiscard || (*submitted)[0].Tile != rules.Wan3 || !(*submitted)[0].DeclareRiichi {
			t.Fatalf("submitted = %+v, want [ActionDiscard(Wan3, DeclareRiichi=true)]", *submitted)
		}
		if m.pendingRiichi {
			t.Fatal("pendingRiichi must clear after submitting discard")
		}
	})

	t.Run("key_5_ignored_when_not_throwing_or_already_riichi_or_claim_window", func(t *testing.T) {
		t.Parallel()
		m, submitted := newPlayingModel(t)

		// PlaySubWaitDraw -> 5 ignored.
		m.playSub = PlaySubWaitDraw
		m.Update(keyText("5"))
		if m.pendingRiichi {
			t.Fatal("5 in PlaySubWaitDraw must be ignored")
		}

		// PlaySubWait -> 5 ignored.
		m.playSub = PlaySubWait
		m.Update(keyText("5"))
		if m.pendingRiichi {
			t.Fatal("5 in PlaySubWait must be ignored")
		}

		// ClaimPrompt (opponent discard) -> 5 ignored.
		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.ClaimPromptEvent{
			Seat:        rules.Seat1,
			WindowKind:  rules.ClaimWindowDiscard,
			TriggerSeat: rules.Seat3,
			TriggerTile: rules.Wan5,
			Options:     []rules.ClaimKind{rules.ClaimPong},
		}}})
		m.Update(keyText("5"))
		if m.pendingRiichi || len(*submitted) != 0 {
			t.Fatalf("5 during ClaimPrompt must be ignored: pending=%v submitted=%+v", m.pendingRiichi, *submitted)
		}

		// Already Riichi -> 5 ignored.
		m.clearActionPrompts()
		m.selfRiichi = true
		m.playSub = PlaySubWaitThrow
		m.Update(keyText("5"))
		if m.pendingRiichi {
			t.Fatal("5 when selfRiichi=true must be ignored")
		}
	})

	t.Run("riichi_rejected_event_clears_pending_and_shows_private_notice", func(t *testing.T) {
		t.Parallel()
		m, _ := newPlayingModel(t)
		m.pendingRiichi = true

		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.RiichiRejectedEvent{Seat: rules.Seat1}}})
		if m.pendingRiichi {
			t.Fatal("RiichiRejectedEvent must clear pendingRiichi")
		}
		if len(m.messages) == 0 {
			t.Fatal("expected rejection notice appended to messages")
		}
		last := m.messages[len(m.messages)-1]
		if !last.IsError || !strings.Contains(last.Text, "沒有聽牌") || !strings.Contains(last.Text, "無效") {
			t.Fatalf("unexpected RiichiRejectedEvent notice: %+v", last)
		}
	})
}

type closeTestLobbyClient struct {
	*stubLobbyClient
	loginFn      func(ctx context.Context, username, password string, forceKick bool) (*lobby.ClientSession, lobby.AuthOutcome, error)
	disconnectFn func(ctx context.Context, sessionID string, reason lobby.DisconnectReason) error
}

func (c *closeTestLobbyClient) Login(ctx context.Context, username, password string, forceKick bool) (*lobby.ClientSession, lobby.AuthOutcome, error) {
	if c.loginFn != nil {
		return c.loginFn(ctx, username, password, forceKick)
	}
	return c.stubLobbyClient.Login(ctx, username, password, forceKick)
}

func (c *closeTestLobbyClient) Disconnect(ctx context.Context, sessionID string, reason lobby.DisconnectReason) error {
	if c.disconnectFn != nil {
		return c.disconnectFn(ctx, sessionID, reason)
	}
	return c.stubLobbyClient.Disconnect(ctx, sessionID, reason)
}

func TestModel_Close_LifecycleAndRaceProtection(t *testing.T) {
	t.Parallel()

	t.Run("idempotent_close_and_error_classification", func(t *testing.T) {
		t.Parallel()

		var (
			mu        sync.Mutex
			calls     []lobby.DisconnectReason
			lobbyEvCh = make(chan lobby.Event, 2)
			tableEvCh = make(chan table.Event, 2)
		)
		client := &closeTestLobbyClient{
			stubLobbyClient: newStubLobbyClient(),
			disconnectFn: func(_ context.Context, sid string, reason lobby.DisconnectReason) error {
				mu.Lock()
				defer mu.Unlock()
				if sid != "sess-close-1" {
					return errors.New("unexpected sid: " + sid)
				}
				calls = append(calls, reason)
				return nil
			},
		}
		m, err := NewModel(client)
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.setSessionID("sess-close-1")

		// Start both event waiters on unclosed channels to verify Close unblocks them cleanly.
		lobbyWaitDone := make(chan tea.Msg, 1)
		tableWaitDone := make(chan tea.Msg, 1)
		go func() { lobbyWaitDone <- waitLobbyEventCmd(lobbyEvCh, m.closedCh)() }()
		go func() { tableWaitDone <- waitTableEventCmd("t1", tableEvCh, m.closedCh)() }()

		if err := m.Close(t.Context(), lobby.DisconnectClientClosed); err != nil {
			t.Fatalf("first Close() = %v, want nil", err)
		}
		if err := m.Close(t.Context(), lobby.DisconnectClientClosed); err != nil {
			t.Fatalf("second Close() = %v, want nil", err)
		}

		select {
		case msg := <-lobbyWaitDone:
			if le, ok := msg.(lobbyEventMsg); !ok || !le.closed {
				t.Fatalf("lobby waiter msg = %#v, want closed lobbyEventMsg", msg)
			}
		case <-time.After(time.Second):
			t.Fatal("waitLobbyEventCmd leaked after Model.Close")
		}
		select {
		case msg := <-tableWaitDone:
			if te, ok := msg.(tableEventMsg); !ok || !te.closed {
				t.Fatalf("table waiter msg = %#v, want closed tableEventMsg", msg)
			}
		case <-time.After(time.Second):
			t.Fatal("waitTableEventCmd leaked after Model.Close")
		}

		mu.Lock()
		gotCalls := slices.Clone(calls)
		mu.Unlock()
		if len(gotCalls) != 1 || gotCalls[0] != lobby.DisconnectClientClosed {
			t.Fatalf("disconnect calls = %v, want [DisconnectClientClosed]", gotCalls)
		}

		// Unexpected Disconnect error must be wrapped and returned to caller.
		boom := errors.New("boom")
		mErr, err := NewModel(&closeTestLobbyClient{
			stubLobbyClient: newStubLobbyClient(),
			disconnectFn: func(context.Context, string, lobby.DisconnectReason) error {
				return boom
			},
		})
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		mErr.setSessionID("sess-err")
		if gotErr := mErr.Close(t.Context(), lobby.DisconnectClientClosed); !errors.Is(gotErr, boom) {
			t.Fatalf("Close() err = %v, want wrapped boom", gotErr)
		}

		// ErrSessionNotFound / ErrLobbyClosed are treated as idempotent nil.
		for _, benign := range []error{lobby.ErrSessionNotFound, lobby.ErrLobbyClosed} {
			mBenign, err := NewModel(&closeTestLobbyClient{
				stubLobbyClient: newStubLobbyClient(),
				disconnectFn: func(context.Context, string, lobby.DisconnectReason) error {
					return benign
				},
			})
			if err != nil {
				t.Fatalf("NewModel: %v", err)
			}
			mBenign.setSessionID("sess-b")
			if gotErr := mBenign.Close(t.Context(), lobby.DisconnectClientClosed); gotErr != nil {
				t.Fatalf("Close() with %v = %v, want nil", benign, gotErr)
			}
		}
	})

	t.Run("ctrl_c_and_disconnected_event_prevent_duplicate_disconnect", func(t *testing.T) {
		t.Parallel()

		var (
			mu    sync.Mutex
			calls []lobby.DisconnectReason
		)
		client := &closeTestLobbyClient{
			stubLobbyClient: newStubLobbyClient(),
			disconnectFn: func(_ context.Context, _ string, reason lobby.DisconnectReason) error {
				mu.Lock()
				calls = append(calls, reason)
				mu.Unlock()
				return nil
			},
		}
		m, err := NewModel(client)
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.setSessionID("sess-ctrlc")

		_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'c', Mod: tea.ModCtrl}))
		if cmd == nil {
			t.Fatal("ctrl+c returned nil cmd")
		}
		_ = cmd()
		if err := m.Close(t.Context(), lobby.DisconnectClientClosed); err != nil {
			t.Fatalf("Close after ctrl+c = %v, want nil", err)
		}
		mu.Lock()
		gotCalls := slices.Clone(calls)
		mu.Unlock()
		if len(gotCalls) != 1 || gotCalls[0] != lobby.DisconnectQuit {
			t.Fatalf("disconnect calls = %v, want single [DisconnectQuit]", gotCalls)
		}

		// Server-initiated DisconnectedEvent marks session already disconnected.
		var serverDiscCalls int
		m2, err := NewModel(&closeTestLobbyClient{
			stubLobbyClient: newStubLobbyClient(),
			disconnectFn: func(context.Context, string, lobby.DisconnectReason) error {
				serverDiscCalls++
				return nil
			},
		})
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m2.setSessionID("sess-ev")
		m2.Update(lobbyEventMsg{ev: lobby.DisconnectedEvent{Reason: lobby.DisconnectQuit, Message: "bye"}})
		if err := m2.Close(t.Context(), lobby.DisconnectClientClosed); err != nil {
			t.Fatalf("Close after DisconnectedEvent = %v, want nil", err)
		}
		if serverDiscCalls != 0 {
			t.Fatalf("Close after DisconnectedEvent invoked Disconnect %d times, want 0", serverDiscCalls)
		}
	})

	t.Run("login_in_flight_race_disconnects_orphan_session", func(t *testing.T) {
		t.Parallel()

		acctStore := newMemAccountStore()
		if _, err := acctStore.CreateAccount(t.Context(), "eve", "password123"); err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
		realLobby, err := lobby.NewLobby(t.Context(), acctStore, lobby.WithNodeName("race-node"))
		if err != nil {
			t.Fatalf("NewLobby: %v", err)
		}
		t.Cleanup(realLobby.Close)

		loginStarted := make(chan struct{})
		releaseLogin := make(chan struct{})
		orphanDisc := make(chan lobby.DisconnectReason, 1)

		client := &closeTestLobbyClient{
			stubLobbyClient: newStubLobbyClient(),
			loginFn: func(ctx context.Context, username, password string, forceKick bool) (*lobby.ClientSession, lobby.AuthOutcome, error) {
				close(loginStarted)
				<-releaseLogin
				// Simulate server completing login right as client closed (ignoring caller ctx cancellation).
				return realLobby.Login(context.WithoutCancel(ctx), username, password, forceKick)
			},
			disconnectFn: func(ctx context.Context, sid string, reason lobby.DisconnectReason) error {
				err := realLobby.Disconnect(ctx, sid, reason)
				orphanDisc <- reason
				return err
			},
		}
		m, err := NewModel(client)
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}

		cmd := m.loginCmd("eve", "password123", false)
		cmdDone := make(chan tea.Msg, 1)
		go func() { cmdDone <- cmd() }()

		<-loginStarted
		if err := m.Close(t.Context(), lobby.DisconnectClientClosed); err != nil {
			t.Fatalf("Close during login: %v", err)
		}
		close(releaseLogin)
		<-cmdDone

		select {
		case reason := <-orphanDisc:
			if reason != lobby.DisconnectClientClosed {
				t.Fatalf("orphan disconnect reason = %v, want DisconnectClientClosed", reason)
			}
		case <-time.After(time.Second):
			t.Fatal("expected orphan session created during Close to be disconnected immediately")
		}

		sum, err := realLobby.Summary(t.Context())
		if err != nil {
			t.Fatalf("realLobby.Summary: %v", err)
		}
		if sum.OnlineCount != 0 {
			t.Fatalf("realLobby OnlineCount = %d, want 0 (no orphan session)", sum.OnlineCount)
		}
	})
}

func assertRightPanelBalances(t *testing.T, m *Model, want [4]string) {
	t.Helper()
	canvas, _, _ := m.RenderCanvas()
	for idx, w := range want {
		balRow := 5 + 2*idx
		got := strings.TrimSpace(canvasColText(canvas, balRow, 64, 73))
		if got != w {
			t.Errorf("seat %d row %d right-panel balance = %q, want %q", idx+1, balRow, got, w)
		}
	}
}

func TestModel_SettledBalanceDisplay_RapidEnterWithoutSnapshot(t *testing.T) {
	t.Parallel()

	m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	var submitted []rules.PlayerAction
	m.submitActionFn = func(_ context.Context, a rules.PlayerAction) error {
		submitted = append(submitted, a)
		return nil
	}
	m.phase = PhasePlaying
	m.tableID = "t1"
	m.viewerSeat = rules.Seat1
	m.tableSummary = table.Summary{
		TableID: "t1",
		State:   table.StatePlaying,
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Alice", Balance: 20000},
			{Seat: rules.Seat2, Username: "Bob", Balance: 21500},
			{Seat: rules.Seat3, Username: "Carol", Balance: 19000},
			{Seat: rules.Seat4, Username: "Dave", Balance: 19500},
		},
	}

	settledEv := rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat2,
			Payer:    rules.Seat4,
			WinKind:  rules.WinDiscard,
			WinTile:  rules.Wan5,
			TotalFan: 3,
			Fans:     []rules.Fan{{Name: "門清", Points: 1}},
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 20000, Delta: 0, After: 20000},
			rules.Seat2: {Before: 21500, Delta: 2300, After: 23800},
			rules.Seat3: {Before: 19000, Delta: 0, After: 19000},
			rules.Seat4: {Before: 19500, Delta: -2300, After: 17200},
		},
	}

	// Deliver HandSettledEvent WITHOUT delivering any async tableSnapshotMsg.
	m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: settledEv}})
	if m.overlay != OverlayWin {
		t.Fatalf("overlay = %v, want OverlayWin", m.overlay)
	}
	assertRightPanelBalances(t, m, [4]string{"20000", "21500", "19000", "19500"})

	// 1st Enter: OverlayWin -> OverlaySettle; right panel still displays pre-settlement balances.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.overlay != OverlaySettle {
		t.Fatalf("overlay after 1st Enter = %v, want OverlaySettle", m.overlay)
	}
	assertRightPanelBalances(t, m, [4]string{"20000", "21500", "19000", "19500"})

	// 2nd Enter: OverlaySettle -> OverlayNone; right panel immediately flips to After even without snapshotMsg.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.overlay != OverlayNone {
		t.Fatalf("overlay after 2nd Enter = %v, want OverlayNone", m.overlay)
	}
	if cmd != nil {
		_ = cmd()
	}
	if len(submitted) != 1 || submitted[0].Kind != rules.ActionReady {
		t.Fatalf("submitted actions = %+v, want [ActionReady]", submitted)
	}
	assertRightPanelBalances(t, m, [4]string{"20000", "23800", "19000", "17200"})
}

func messageIndex(msgs []ChatLine, substr string) int {
	for i, line := range msgs {
		if strings.Contains(line.Text, substr) {
			return i
		}
	}
	return -1
}

func TestModel_PostCycleBotReliefDeferredUntilLeaveSettle(t *testing.T) {
	t.Parallel()

	newCycleModel := func(t *testing.T) *Model {
		t.Helper()
		m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
		if err != nil {
			t.Fatalf("NewModel: %v", err)
		}
		m.phase = PhasePlaying
		m.tableID = "t1"
		m.viewerSeat = rules.Seat1
		m.tableSummary = table.Summary{
			TableID: "t1",
			State:   table.StatePlaying,
			Seats: []table.SeatSummary{
				{Seat: rules.Seat1, Username: "Alice", Balance: 25000},
				{Seat: rules.Seat2, Username: "QKMJ0", Balance: 1000, IsBot: true},
				{Seat: rules.Seat3, Username: "QKMJ1", Balance: 500, IsBot: true},
				{Seat: rules.Seat4, Username: "QKMJ2", Balance: 22000, IsBot: true},
			},
		}
		return m
	}

	settledEv := rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat1,
			WinKind:  rules.WinSelfDraw,
			WinTile:  rules.Wan1,
			TotalFan: 5,
			Fans:     []rules.Fan{{Name: "自摸", Points: 1}},
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 25000, Delta: 9000, After: 34000},
			rules.Seat2: {Before: 1000, Delta: -3000, After: -2000},
			rules.Seat3: {Before: 500, Delta: -3000, After: -2500},
			rules.Seat4: {Before: 22000, Delta: -3000, After: 19000},
		},
	}
	cycleEv := rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Elapsed:     600 * time.Second,
		Stats: map[rules.Seat]rules.SeatCycleStats{
			rules.Seat1: {NetDelta: 9000, SelfDrawWins: 1},
			rules.Seat2: {NetDelta: -3000},
			rules.Seat3: {NetDelta: -3000},
			rules.Seat4: {NetDelta: -3000},
		},
	}
	relief0 := table.BotReliefEvent{Seat: rules.Seat2, Username: "QKMJ0", OldBalance: -2000, NewBalance: 20000}
	relief1 := table.BotReliefEvent{Seat: rules.Seat3, Username: "QKMJ1", OldBalance: -2500, NewBalance: 20000}
	notice0 := FormatBotReliefNotice(relief0)
	notice1 := FormatBotReliefNotice(relief1)

	t.Run("deferred_during_win_and_settle_then_revealed_on_cycle_stats", func(t *testing.T) {
		t.Parallel()
		m := newCycleModel(t)

		m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
			table.RulesEvent{Event: settledEv},
			table.RulesEvent{Event: cycleEv},
			relief0,
			relief1,
		}})

		if m.overlay != OverlayWin {
			t.Fatalf("overlay = %v, want OverlayWin", m.overlay)
		}
		assertRightPanelBalances(t, m, [4]string{"25000", "1000", "500", "22000"})
		if idx := messageIndex(m.messages, notice0); idx != -1 {
			t.Fatalf("relief notice0 must not appear during OverlayWin, found at %d", idx)
		}
		if idx := messageIndex(m.messages, notice1); idx != -1 {
			t.Fatalf("relief notice1 must not appear during OverlayWin, found at %d", idx)
		}

		// 1st Enter: OverlayWin -> OverlaySettle; balances stay Before and notices stay deferred.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.overlay != OverlaySettle {
			t.Fatalf("overlay after 1st Enter = %v, want OverlaySettle", m.overlay)
		}
		assertRightPanelBalances(t, m, [4]string{"25000", "1000", "500", "22000"})
		if messageIndex(m.messages, notice0) != -1 || messageIndex(m.messages, notice1) != -1 {
			t.Fatalf("relief notices must stay deferred during OverlaySettle: %+v", m.messages)
		}

		// 2nd Enter: OverlaySettle -> OverlayCycleStats; balances flip (bots -> 20000) and notices flush in order.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.overlay != OverlayCycleStats {
			t.Fatalf("overlay after 2nd Enter = %v, want OverlayCycleStats", m.overlay)
		}
		assertRightPanelBalances(t, m, [4]string{"34000", "20000", "20000", "19000"})
		idx0 := messageIndex(m.messages, notice0)
		idx1 := messageIndex(m.messages, notice1)
		if idx0 == -1 || idx1 == -1 || idx0 >= idx1 {
			t.Fatalf("expected relief notices flushed in order (idx0=%d, idx1=%d) in %+v", idx0, idx1, m.messages)
		}
	})

	t.Run("hand_started_flushes_any_pending_relief_notices", func(t *testing.T) {
		t.Parallel()
		m := newCycleModel(t)

		m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
			table.RulesEvent{Event: settledEv},
			relief0,
		}})
		if messageIndex(m.messages, notice0) != -1 {
			t.Fatalf("relief notice0 must be deferred while in OverlayWin")
		}

		m.Update(tableEventMsg{tableID: "t1", ev: table.RulesEvent{Event: rules.HandStartedEvent{}}})
		if m.overlay != OverlayNone {
			t.Fatalf("overlay after HandStartedEvent = %v, want OverlayNone", m.overlay)
		}
		if messageIndex(m.messages, notice0) == -1 {
			t.Fatalf("expected HandStartedEvent to flush pending relief notice0, got %+v", m.messages)
		}
		assertRightPanelBalances(t, m, [4]string{"34000", "20000", "-2500", "19000"})
	})

	t.Run("draw_overlay_enter_flushes_pending_relief_before_ready_message", func(t *testing.T) {
		t.Parallel()
		m := newCycleModel(t)
		m.submitActionFn = func(_ context.Context, _ rules.PlayerAction) error { return nil }

		m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
			table.RulesEvent{Event: rules.HandSettledEvent{Reason: rules.HandEndExhausted}},
			relief0,
		}})
		if m.overlay != OverlayDraw || messageIndex(m.messages, notice0) != -1 {
			t.Fatalf("expected OverlayDraw with deferred relief notice")
		}

		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		idxNotice := messageIndex(m.messages, notice0)
		idxReady := messageIndex(m.messages, "已確認下一局")
		if idxNotice == -1 || idxReady == -1 || idxNotice >= idxReady {
			t.Fatalf("expected relief notice (%d) flushed before ready notice (%d)", idxNotice, idxReady)
		}
	})

	t.Run("non_overlay_playing_preserves_immediate_relief_without_stealing_talk", func(t *testing.T) {
		t.Parallel()
		m := newCycleModel(t)
		m.overlay = OverlayNone
		m.inputMode = InputModeTalk
		m.talkEditor.SetValue("等等")

		m.Update(tableEventMsg{tableID: "t1", ev: relief0})
		if m.inputMode != InputModeTalk || m.talkEditor.Value() != "等等" {
			t.Fatalf("ModeTalk stolen: mode=%v draft=%q", m.inputMode, m.talkEditor.Value())
		}
		if messageIndex(m.messages, notice0) == -1 {
			t.Fatalf("expected immediate relief notice outside settlement overlay")
		}
		assertRightPanelBalances(t, m, [4]string{"25000", "20000", "500", "22000"})
	})
}

func TestModel_DeferredBotReliefClearedOnAbortLeaveFailureAndDissolve(t *testing.T) {
	t.Parallel()

	settledEv := rules.HandSettledEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:  rules.Seat1,
			WinKind: rules.WinSelfDraw,
			WinTile: rules.Wan1,
		},
		Balances: map[rules.Seat]rules.SeatBalanceChange{
			rules.Seat1: {Before: 25000, Delta: 3000, After: 28000},
			rules.Seat2: {Before: 1000, Delta: -3000, After: -2000},
		},
	}
	relief := table.BotReliefEvent{Seat: rules.Seat2, Username: "QKMJ0", OldBalance: -2000, NewBalance: 20000}
	notice := FormatBotReliefNotice(relief)

	cases := []struct {
		name  string
		event table.Event
	}{
		{
			name:  "seat_left_returns_to_at_table",
			event: table.SeatLeftEvent{Username: "Bob", SeatedCount: 3},
		},
		{
			name:  "match_aborted",
			event: table.RulesEvent{Event: rules.MatchAbortedEvent{}},
		},
		{
			name:  "settlement_failed",
			event: table.SettlementFailedEvent{HandID: "h1"},
		},
		{
			name:  "dissolved",
			event: table.DissolvedEvent{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := NewModel(newStubLobbyClient(), WithGlyphMode(GlyphModeNarrow))
			if err != nil {
				t.Fatalf("NewModel: %v", err)
			}
			m.phase = PhasePlaying
			m.tableID = "t1"
			m.viewerSeat = rules.Seat1
			m.tableSummary = table.Summary{
				TableID: "t1",
				State:   table.StatePlaying,
				Seats: []table.SeatSummary{
					{Seat: rules.Seat1, Username: "Alice", Balance: 25000},
					{Seat: rules.Seat2, Username: "QKMJ0", Balance: 1000, IsBot: true},
				},
			}

			m.Update(tableEventMsg{tableID: "t1", events: []table.Event{
				table.RulesEvent{Event: settledEv},
				relief,
			}})
			if len(m.pendingBotReliefs) != 1 || m.settled == nil {
				t.Fatalf("setup failed: pendingBotReliefs=%d settled=%v", len(m.pendingBotReliefs), m.settled)
			}

			m.Update(tableEventMsg{tableID: "t1", ev: tc.event})
			if len(m.pendingBotReliefs) != 0 {
				t.Fatalf("pendingBotReliefs = %d, want 0 after %s", len(m.pendingBotReliefs), tc.name)
			}
			if m.settled != nil {
				t.Fatalf("settled must be nil after %s", tc.name)
			}
			if messageIndex(m.messages, notice) != -1 {
				t.Fatalf("stale relief notice must not be flushed after %s", tc.name)
			}
		})
	}
}

func TestModel_UsernameMax10CharsAndFullDisplay(t *testing.T) {
	t.Parallel()

	m, err := NewModel(newStubLobbyClient(), WithInitialSize(80, 24))
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	m.Update(tea.PasteMsg{Content: "AbCdEfGhIj12"})
	if got := m.promptEditor.Value(); got != "AbCdEfGhIj" {
		t.Fatalf("PhaseWaitName pasted value = %q, want %q", got, "AbCdEfGhIj")
	}

	if got := formatAuthError(lobby.ErrInvalidUsername); got != "帳號名稱格式不合法（限 1–10 位英數字）" {
		t.Fatalf("formatAuthError(ErrInvalidUsername) = %q, want 1-10 limit message", got)
	}

	// Verify 10-character username renders completely in both right-panel player list and cycle stats.
	const maxID = "TenCharID1"
	state := sampleTableRenderState()
	state.Summary.Seats[0].Username = maxID

	canvas, _, _ := RenderTableCanvas(state)
	if rendered, _, _ := canvas.Render(ColorLevelNone, -1, -1); !strings.Contains(rendered, maxID) {
		t.Fatalf("RenderTableCanvas output missing full 10-char username %q", maxID)
	}

	state.Overlay = OverlayCycleStats
	state.InputMode = InputModeContinue
	state.CycleStats = &rules.RoundCycleCompletedEvent{
		CycleNumber: 1,
		Stats: map[rules.Seat]rules.SeatCycleStats{
			rules.Seat1: {NetDelta: 1000},
		},
	}
	canvasStats, _, _ := RenderTableCanvas(state)
	if rendered, _, _ := canvasStats.Render(ColorLevelNone, -1, -1); !strings.Contains(rendered, maxID) {
		t.Fatalf("RenderTableCanvas (cycle stats) missing full 10-char username %q", maxID)
	}
}
