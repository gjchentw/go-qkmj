package tui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type passwdStep uint8

const (
	passwdStepNone passwdStep = iota
	passwdStepOld
	passwdStepNew
	passwdStepConfirm
)

// Model implements charm.land/bubbletea/v2 tea.Model for a single QKMJ terminal session.
// It strictly communicates with Lobby and Table via typed Commands and perspective-filtered Events.
type Model struct {
	client        LobbyClient
	version       string
	colorLevel    ColorLevel
	colorOverride bool
	noColor       bool
	glyphMode     GlyphMode
	glyphOverride bool
	palette       Palette
	termWidth     int
	termHeight    int
	clock         func() time.Time
	logger        *slog.Logger
	opTimeout     time.Duration

	// Thread-safe session teardown state shared across Update, async auth cmds, and Close.
	sessionMu    sync.Mutex
	closed       bool
	disconnected bool
	closeReason  lobby.DisconnectReason
	closedCh     chan struct{}

	// Session state
	phase           ShellPhase
	inputMode       InputMode
	savedGameMode   InputMode
	playSub         PlaySubState
	overlay         OverlayKind
	quitting        bool
	session         *lobby.ClientSession
	sessionID       string
	username        string
	prefs           lobby.UserPreferences
	pendingUsername string
	pendingPassword string
	passwordTries   int
	authBusy        bool

	// Password change prompt sub-flow (/passwd)
	passwdStep       passwdStep
	passwdOld        string
	passwdNew        string
	savedModePrePass InputMode

	// Active table & hand state
	tableID           string
	hostUsername      string
	viewerSeat        rules.Seat
	tbl               *table.Table
	playerSess        *table.PlayerSession
	tableSummary      table.Summary
	snapshot          *rules.HandSnapshot
	snapshotSeq       uint64
	settled           *rules.HandSettledEvent
	cycleStats        *rules.RoundCycleCompletedEvent
	cycleConfirmed    bool
	pendingBotReliefs []table.BotReliefEvent
	lastDiscard       *LastDiscardDisplay
	selectedTileIdx   int
	actionOpts        ActionBarState
	pendingSelf       *rules.SelfDeclarePromptEvent
	pendingClaim      *rules.ClaimPromptEvent
	subChoice         *SubChoiceState
	turnStartedAt     time.Time
	turnSeat          rules.Seat
	liveTurnPhase     rules.TurnPhase
	liveTurnBase      time.Duration
	timerFrozen       bool
	timerRunning      bool
	selfRiichi        bool
	pendingRiichi     bool

	// UI buffers
	messages        []ChatLine
	talkEditor      *LineEditor
	promptEditor    *LineEditor
	waitEnterPrompt string
	pagerLines      []string
	pagerPage       int

	// Test hook to observe submitted rules actions without requiring a live Table Actor.
	submitActionFn func(ctx context.Context, action rules.PlayerAction) error
}

var _ tea.Model = (*Model)(nil)

const rightmostTileSlot = 99

// NewModel validates client and options and constructs a fresh Bubble Tea v2 Model starting at login.
func NewModel(client LobbyClient, opts ...Option) (*Model, error) {
	if client == nil {
		return nil, fmt.Errorf("lobby client must not be nil: %w", ErrInvalidConfig)
	}
	cfg, err := applyConfig(opts...)
	if err != nil {
		return nil, err
	}

	m := &Model{
		client:          client,
		version:         cfg.version,
		colorLevel:      cfg.colorLevel,
		colorOverride:   cfg.colorOverride,
		noColor:         cfg.noColor,
		glyphMode:       cfg.glyphMode,
		glyphOverride:   cfg.glyphOverride,
		palette:         NewPalette(cfg.colorLevel, lobby.TileColorPrefs{}),
		termWidth:       cfg.termWidth,
		termHeight:      cfg.termHeight,
		clock:           cfg.clock,
		logger:          cfg.logger,
		opTimeout:       cfg.opTimeout,
		closedCh:        make(chan struct{}),
		phase:           PhaseWaitName,
		inputMode:       InputModePrompt,
		savedGameMode:   InputModePlay,
		playSub:         PlaySubWait,
		selectedTileIdx: rightmostTileSlot,
		overlay:         OverlayNone,
		talkEditor:      NewLineEditor(DefaultMaxHistory),
		promptEditor:    NewLineEditor(10),
		prefs: lobby.UserPreferences{
			Beep: lobby.BeepPrefs{Turn: true, Chat: true, Invite: true, Prompt: true},
			FunctionKeys: map[string]string{
				"F1": "/free",
				"F2": "/player",
				"F3": "/table",
				"F4": "/stat",
			},
		},
	}
	for _, line := range FormatWelcomeBanner(cfg.version, client.NodeName()) {
		m.appendMessage(line, false, false)
	}
	if cfg.motdProvider != nil {
		if motdLines := cfg.motdProvider(); hasNonBlankLine(motdLines) {
			m.appendMessage("", false, false)
			for _, line := range motdLines {
				m.appendMessage(line, false, false)
			}
		}
	}
	return m, nil
}

func hasNonBlankLine(lines []string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		return strings.TrimSpace(line) != ""
	})
}

// Close idempotently stops async event waiters, cancels in-flight auth RPCs,
// and disconnects any active Lobby session that has not already been disconnected.
func (m *Model) Close(ctx context.Context, reason lobby.DisconnectReason) error {
	if !reason.Valid() {
		reason = lobby.DisconnectClientClosed
	}
	m.sessionMu.Lock()
	if !m.closed {
		m.closed = true
		m.closeReason = reason
		close(m.closedCh)
	}
	sid := ""
	if m.sessionID != "" && !m.disconnected {
		m.disconnected = true
		sid = m.sessionID
	}
	m.sessionMu.Unlock()

	if sid == "" {
		return nil
	}
	return m.disconnectSession(ctx, sid, reason)
}

func (m *Model) disconnectSession(ctx context.Context, sid string, reason lobby.DisconnectReason) error {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.opTimeout)
		defer cancel()
	}
	if err := m.client.Disconnect(ctx, sid, reason); err != nil &&
		!errors.Is(err, lobby.ErrLobbyClosed) &&
		!errors.Is(err, lobby.ErrSessionNotFound) {
		return fmt.Errorf("disconnect lobby session %s: %w", sid, err)
	}
	return nil
}

func (m *Model) withCloseCancel(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	go func() {
		select {
		case <-m.closedCh:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func (m *Model) setSessionID(sid string) {
	m.sessionMu.Lock()
	m.sessionID = sid
	m.sessionMu.Unlock()
}

func (m *Model) markDisconnected() {
	m.sessionMu.Lock()
	m.disconnected = true
	m.sessionMu.Unlock()
}

func (m *Model) claimOrDisconnectSession(ctx context.Context, sess *lobby.ClientSession) bool {
	if sess == nil {
		return true
	}
	m.sessionMu.Lock()
	if m.closed {
		reason := m.closeReason
		m.sessionMu.Unlock()
		cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.opTimeout)
		defer cancel()
		if err := m.disconnectSession(cleanCtx, sess.ID(), reason); err != nil && m.logger != nil {
			m.logger.Warn("disconnect orphan session after close failed", "session_id", sess.ID(), "err", err)
		}
		return false
	}
	m.sessionID = sess.ID()
	m.sessionMu.Unlock()
	return true
}

// Phase returns the current top-level ShellPhase.
func (m *Model) Phase() ShellPhase { return m.phase }

// InputMode returns the currently focused single-focus InputMode.
func (m *Model) InputMode() InputMode { return m.inputMode }

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return nil }

// Update implements tea.Model, processing keyboard, paste, resize, timer, and async Lobby/Table messages.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = ev.Width
		m.termHeight = ev.Height
		return m, nil
	case tea.KeyPressMsg:
		cmd := m.handleKeyPress(ev)
		return m, cmd
	case tea.PasteMsg:
		m.handlePaste(ev.Content)
		return m, nil
	case timerTickMsg:
		if m.phase == PhasePlaying {
			return m, timerTickCmd(m.clock)
		}
		m.timerRunning = false
		return m, nil
	case disconnectDoneMsg:
		return m, tea.Quit
	default:
		cmd := m.handleAsyncMsg(msg)
		return m, cmd
	}
}

func (m *Model) handleAsyncMsg(msg tea.Msg) tea.Cmd {
	switch ev := msg.(type) {
	case lookupResultMsg:
		return m.handleLookupResult(ev)
	case loginResultMsg:
		return m.handleLoginResult(ev)
	case registerResultMsg:
		return m.handleRegisterResult(ev)
	case passwdResultMsg:
		return m.handlePasswdResult(ev)
	case execLineResultMsg:
		if ev.err != nil && !errors.Is(ev.err, lobby.ErrLobbyClosed) {
			m.appendMessage("執行指令失敗："+ev.err.Error(), true, false)
		}
		return nil
	case actionResultMsg:
		if ev.err != nil {
			m.appendMessage("操作失敗："+ev.err.Error(), true, false)
			return m.requestSnapshotCmd()
		}
		return nil
	case lobbyEventMsg:
		return m.handleLobbyEventMsg(ev)
	case tableEventMsg:
		return m.handleTableEventMsg(ev)
	case tableSnapshotMsg:
		return m.handleTableSnapshotMsg(ev)
	default:
		return nil
	}
}

// RenderCanvas builds the current 80x24 Canvas and logical cursor coordinates without ANSI output.
func (m *Model) RenderCanvas() (canvas *Canvas, cx, cy int) {
	promptText, promptAns, promptCur := m.activePromptDisplay()
	if m.phase == PhasePlaying {
		return RenderTableCanvas(TableRenderState{
			GlyphMode:       m.glyphMode,
			Palette:         m.palette,
			ViewerSeat:      m.viewerSeat,
			Summary:         m.tableSummary,
			Snapshot:        m.snapshot,
			Settled:         m.settled,
			CycleStats:      m.cycleStats,
			CycleConfirmed:  m.cycleConfirmed,
			InputMode:       m.inputMode,
			PlaySub:         m.playSub,
			Overlay:         m.overlay,
			SelectedTileIdx: m.selectedTileIdx,
			PendingRiichi:   m.pendingRiichi,
			ActionOptions:   m.actionOpts,
			SubChoice:       m.subChoice,
			LastDiscard:     m.lastDiscard,
			LiveThinking:    m.computeLiveThinking(),
			Messages:        m.messages,
			InputText:       m.talkEditor.Value(),
			InputCursor:     m.talkEditor.CursorDisplayOffset(m.glyphMode, false),
			PromptText:      promptText,
			PromptAnswer:    promptAns,
			PromptCursor:    promptCur,
			WaitEnterPrompt: m.waitEnterPrompt,
		})
	}

	return RenderLobbyCanvas(LobbyRenderState{
		GlyphMode:    m.glyphMode,
		Palette:      m.palette,
		NodeName:     m.client.NodeName(),
		Messages:     m.messages,
		InputText:    m.talkEditor.Value(),
		InputCursor:  m.talkEditor.CursorDisplayOffset(m.glyphMode, false),
		PromptText:   promptText,
		PromptAnswer: promptAns,
		PromptCursor: promptCur,
		PagerLines:   m.pagerLines,
		PagerPage:    m.pagerPage,
	})
}

// View implements tea.Model, rendering the 80x24 Canvas with explicit AltScreen, Cursor, and MouseModeNone.
func (m *Model) View() tea.View {
	canvas, cx, cy := m.RenderCanvas()
	content, ox, oy := canvas.Render(m.colorLevel, m.termWidth, m.termHeight)
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeNone
	v.WindowTitle = "go-qkmj [" + m.client.NodeName() + "]"
	if m.termWidth >= ScreenCols && m.termHeight >= ScreenRows {
		v.Cursor = tea.NewCursor(ox+cx, oy+cy)
	}
	return v
}

func (m *Model) activePromptDisplay() (text, answer string, cursor int) {
	if m.passwdStep != passwdStepNone {
		switch m.passwdStep {
		case passwdStepOld:
			text = "請輸入舊密碼："
		case passwdStepNew:
			text = "請輸入新密碼："
		case passwdStepConfirm:
			text = "請再輸入一次新密碼："
		case passwdStepNone:
		}
		return text, m.promptEditor.Masked(), m.promptEditor.CursorDisplayOffset(m.glyphMode, true)
	}
	switch m.phase {
	case PhaseWaitName:
		return "請輸入你的名字：", m.promptEditor.Value(), m.promptEditor.CursorDisplayOffset(m.glyphMode, false)
	case PhaseWaitPassword:
		return "請輸入你的密碼：", m.promptEditor.Masked(), m.promptEditor.CursorDisplayOffset(m.glyphMode, true)
	case PhaseWaitNewUser:
		return "查無此帳號，是否註冊新帳號？(y/n)：", m.promptEditor.Value(), m.promptEditor.CursorDisplayOffset(m.glyphMode, false)
	case PhaseWaitNewPassword:
		return "請設定密碼（至少 8 碼）：", m.promptEditor.Masked(), m.promptEditor.CursorDisplayOffset(m.glyphMode, true)
	case PhaseWaitConfirmPassword:
		return "請再確認密碼：", m.promptEditor.Masked(), m.promptEditor.CursorDisplayOffset(m.glyphMode, true)
	case PhaseWaitKillDup:
		return "此帳號已在線上，是否踢除舊連線？(y/n)：", m.promptEditor.Value(), m.promptEditor.CursorDisplayOffset(m.glyphMode, false)
	case PhaseLobby, PhaseAtTable, PhasePlaying, PhaseUnknown:
		return "", "", 0
	default:
		return "", "", 0
	}
}

func (m *Model) appendMessage(text string, isErr, isHint bool) {
	m.messages = append(m.messages, ChatLine{Text: text, IsError: isErr, IsHint: isHint})
	const maxStoredMessages = 400
	if len(m.messages) > maxStoredMessages {
		m.messages = m.messages[len(m.messages)-maxStoredMessages:]
	}
}

func (m *Model) clearMessages() {
	m.messages = nil
}

func (m *Model) applyPreferences(prefs lobby.UserPreferences) {
	m.prefs = prefs
	if len(m.prefs.FunctionKeys) == 0 {
		m.prefs.FunctionKeys = map[string]string{
			"F1": "/free",
			"F2": "/player",
			"F3": "/table",
			"F4": "/stat",
		}
	} else {
		m.prefs.FunctionKeys = maps.Clone(prefs.FunctionKeys)
	}
	if !m.colorOverride {
		m.colorLevel = ResolveColorLevel(prefs.Display.ColorLevel, m.noColor)
	}
	if !m.glyphOverride {
		m.glyphMode = ResolveGlyphMode(prefs.Display)
	}
	m.palette = NewPalette(m.colorLevel, prefs.TileColors)
}

func (m *Model) handleLookupResult(msg lookupResultMsg) tea.Cmd {
	m.authBusy = false
	m.promptEditor.Clear()
	if msg.found {
		m.pendingUsername = msg.username
		m.phase = PhaseWaitPassword
		return nil
	}
	if msg.err != nil && !errors.Is(msg.err, lobby.ErrAccountNotFound) {
		m.appendMessage("查詢帳號失敗："+msg.err.Error(), true, false)
		m.phase = PhaseWaitName
		return nil
	}
	m.pendingUsername = msg.username
	m.phase = PhaseWaitNewUser
	return nil
}

func (m *Model) handleLoginResult(msg loginResultMsg) tea.Cmd {
	m.authBusy = false
	m.promptEditor.Clear()
	if msg.err != nil {
		if errors.Is(msg.err, lobby.ErrAlreadyOnline) {
			m.phase = PhaseWaitKillDup
			return nil
		}
		if banned, ok := errors.AsType[*lobby.AccountBannedError](msg.err); ok {
			m.appendMessage("帳號已被封鎖："+banned.Reason, true, false)
			m.phase = PhaseWaitName
			return nil
		}
		m.passwordTries++
		m.appendMessage("密碼錯誤或無法登入，請重新確認。", true, false)
		if m.passwordTries >= 3 {
			m.appendMessage("密碼連續錯誤 3 次，連線結束。", true, false)
			return tea.Quit
		}
		m.phase = PhaseWaitName
		return nil
	}

	m.passwordTries = 0
	m.pendingPassword = ""
	m.session = msg.session
	if msg.session != nil {
		m.setSessionID(msg.session.ID())
		m.username = msg.session.Username()
	} else {
		m.username = msg.outcome.Account.Username
	}
	m.applyPreferences(msg.outcome.Preferences)
	m.phase = PhaseLobby
	m.inputMode = InputModeTalk

	gs := GlyphSetFor(m.glyphMode)
	for _, line := range FormatLoginGreeting(msg.outcome.Account, msg.onlineCount, msg.outcome.ReliefGranted, gs) {
		m.appendMessage(line, false, false)
	}
	if m.session != nil {
		return waitLobbyEventCmd(m.session.Events(), m.closedCh)
	}
	return nil
}

func (m *Model) handleRegisterResult(msg registerResultMsg) tea.Cmd {
	m.authBusy = false
	m.promptEditor.Clear()
	m.pendingPassword = ""
	if msg.err != nil {
		m.appendMessage("註冊失敗："+formatAuthError(msg.err), true, false)
		m.phase = PhaseWaitName
		return nil
	}
	m.session = msg.session
	if msg.session != nil {
		m.setSessionID(msg.session.ID())
		m.username = msg.session.Username()
	} else {
		m.username = msg.account.Username
	}
	m.applyPreferences(msg.prefs)
	m.phase = PhaseLobby
	m.inputMode = InputModeTalk

	gs := GlyphSetFor(m.glyphMode)
	for _, line := range FormatLoginGreeting(msg.account, msg.onlineCount, false, gs) {
		m.appendMessage(line, false, false)
	}
	if m.session != nil {
		return waitLobbyEventCmd(m.session.Events(), m.closedCh)
	}
	return nil
}

func (m *Model) handlePasswdResult(msg passwdResultMsg) tea.Cmd {
	m.authBusy = false
	m.passwdStep = passwdStepNone
	m.passwdOld = ""
	m.passwdNew = ""
	m.promptEditor.Clear()
	m.inputMode = m.savedModePrePass
	if m.inputMode == InputModeUnknown || m.inputMode == InputModePrompt {
		m.inputMode = InputModeTalk
	}
	if msg.err != nil {
		m.appendMessage("修改密碼失敗："+formatAuthError(msg.err), true, false)
		return nil
	}
	m.appendMessage("密碼已成功更新！", false, true)
	return nil
}

func formatAuthError(err error) string {
	switch {
	case errors.Is(err, lobby.ErrInvalidUsername):
		return "帳號名稱格式不合法（限 1–20 位英數字）"
	case errors.Is(err, lobby.ErrReservedUsername):
		return "此帳號前綴為系統保留名稱"
	case errors.Is(err, lobby.ErrUsernameTaken):
		return "此帳號名稱已被註冊"
	case errors.Is(err, lobby.ErrInvalidPassword):
		return "密碼長度至少須為 8 個字元"
	case errors.Is(err, lobby.ErrInvalidCredentials):
		return "帳號或密碼不正確"
	case errors.Is(err, lobby.ErrBotLoginForbidden):
		return "內建 AI 帳號禁止人工登入"
	case errors.Is(err, lobby.ErrServerFull):
		return "伺服器在線人數已達上限"
	default:
		return err.Error()
	}
}

func (m *Model) handleLobbyEventMsg(msg lobbyEventMsg) tea.Cmd {
	if msg.closed {
		m.session = nil
		if !m.quitting {
			m.quitting = true
			return tea.Quit
		}
		return nil
	}

	var cmds []tea.Cmd
	if m.session != nil {
		cmds = append(cmds, waitLobbyEventCmd(m.session.Events(), m.closedCh))
	}
	if extra := m.applyLobbyEvent(msg.ev); extra != nil {
		cmds = append(cmds, extra)
	}
	return tea.Batch(cmds...)
}

func (m *Model) appendLines(lines []string) {
	for _, ln := range lines {
		m.appendMessage(ln, false, false)
	}
}

func formatLobbyListEvent(ev lobby.Event, gs GlyphSet) ([]string, bool) {
	switch e := ev.(type) {
	case lobby.HelpEvent:
		return FormatHelpLines(e.Entries), true
	case lobby.PlayerListEvent:
		return FormatPlayerListLines(e), true
	case lobby.TableListEvent:
		return FormatTableListLines(e), true
	case lobby.WhoEvent:
		return FormatWhoLines(e), true
	case lobby.FindEvent:
		return FormatFindLines(e, gs), true
	case lobby.StatEvent:
		return FormatStatLines(e, gs), true
	case lobby.BlockListEvent:
		return FormatBlockListLines(e, gs), true
	default:
		return nil, false
	}
}

func (m *Model) applyLobbyEvent(ev lobby.Event) tea.Cmd {
	gs := GlyphSetFor(m.glyphMode)
	if lines, ok := formatLobbyListEvent(ev, gs); ok {
		m.appendLines(lines)
		return nil
	}
	switch e := ev.(type) {
	case lobby.NoticeEvent:
		m.appendMessage(e.Text, e.IsError, !e.IsError)
	case lobby.WhisperEvent:
		if e.SelfCopy {
			m.appendMessage(fmt.Sprintf("-> *%s* %s", e.To, e.Message), false, true)
		} else {
			m.appendMessage(fmt.Sprintf("*%s* %s", e.From, e.Message), false, true)
		}
	case lobby.InviteEvent:
		m.appendMessage(fmt.Sprintf("%s%s 邀請您加入 %s 的牌桌（輸入 /join %s）", gs.Bullet, e.From, e.HostUsername, e.HostUsername), false, true)
	case lobby.BroadcastEvent:
		m.appendMessage(fmt.Sprintf("[系統廣播 %s] %s", e.From, e.Message), false, true)
	case lobby.PasswordPromptEvent:
		m.startPasswdPrompt()
	case lobby.TableAttachedEvent:
		return m.attachTable(e)
	case lobby.TableDetachedEvent:
		m.detachTable(e.Reason)
	case lobby.DisconnectedEvent:
		m.markDisconnected()
		m.appendMessage(e.Message, true, false)
		m.quitting = true
		return tea.Quit
	}
	return nil
}

func (m *Model) startPasswdPrompt() {
	m.savedModePrePass = m.inputMode
	m.passwdStep = passwdStepOld
	m.passwdOld = ""
	m.passwdNew = ""
	m.promptEditor.Clear()
	m.inputMode = InputModePrompt
}

func (m *Model) attachTable(e lobby.TableAttachedEvent) tea.Cmd {
	m.tableID = e.TableID
	m.hostUsername = e.HostUsername
	m.viewerSeat = e.Seat
	m.tbl = e.Table
	m.playerSess = e.PlayerSession
	m.tableSummary = e.Summary
	m.snapshot = nil
	m.settled = nil
	m.clearCycleStats()
	m.lastDiscard = nil
	m.pendingRiichi = false
	m.overlay = OverlayNone
	m.waitEnterPrompt = ""
	m.clearActionPrompts()
	m.resetTileSelectionToRightmost()

	if e.Summary.State == table.StatePlaying || len(e.Summary.Seats) == table.MaxSeats {
		m.enterPlayingScreen()
	} else {
		m.phase = PhaseAtTable
		m.inputMode = InputModeTalk
	}

	var cmds []tea.Cmd
	if m.playerSess != nil {
		cmds = append(cmds, waitTableEventCmd(e.TableID, m.playerSess.Events(), m.closedCh))
	}
	if snapCmd := m.requestSnapshotCmd(); snapCmd != nil {
		cmds = append(cmds, snapCmd)
	}
	if m.phase == PhasePlaying && !m.timerRunning {
		m.timerRunning = true
		cmds = append(cmds, timerTickCmd(m.clock))
	}
	return tea.Batch(cmds...)
}

func (m *Model) requestSnapshotCmd() tea.Cmd {
	if m.tbl == nil || !m.viewerSeat.Valid() {
		return nil
	}
	m.snapshotSeq++
	return refreshSnapshotCmd(m.tbl, m.tableID, m.viewerSeat, m.snapshotSeq, m.opTimeout)
}

func (m *Model) enterPlayingScreen() {
	entering := m.phase != PhasePlaying
	if entering {
		m.clearMessages()
	}
	m.phase = PhasePlaying
	if m.inputMode != InputModePrompt && (entering && m.talkEditor.Len() == 0 || m.inputMode != InputModeTalk) {
		m.inputMode = InputModePlay
	}
	m.savedGameMode = InputModePlay
	m.playSub = PlaySubWait
}

func (m *Model) detachTable(reason string) {
	m.tbl = nil
	m.playerSess = nil
	m.tableID = ""
	m.hostUsername = ""
	m.viewerSeat = rules.SeatUnknown
	m.snapshot = nil
	m.snapshotSeq++
	m.clearSettlementState()
	m.lastDiscard = nil
	m.selfRiichi = false
	m.pendingRiichi = false
	m.clearActionPrompts()
	m.resetLiveTimer()

	m.phase = PhaseLobby
	m.inputMode = InputModeTalk
	m.savedGameMode = InputModePlay
	m.clearMessages()
	m.talkEditor.Clear()
	if reason != "" {
		m.appendMessage(reason, false, true)
	}
}

func (m *Model) handleTableSnapshotMsg(msg tableSnapshotMsg) tea.Cmd {
	if msg.tableID != m.tableID || msg.err != nil {
		return nil
	}
	if msg.seq != 0 && msg.seq != m.snapshotSeq {
		return nil
	}
	m.tableSummary = msg.view.Table
	m.snapshot = msg.view.Hand
	if msg.view.Table.State == table.StatePlaying && m.phase != PhasePlaying {
		m.enterPlayingScreen()
	}
	if m.snapshot != nil {
		m.syncFromSnapshot(m.snapshot)
	}
	return nil
}

func (m *Model) resetTileSelectionToRightmost() {
	m.selectedTileIdx = rightmostTileSlot
}

func (m *Model) syncSelectedTileIdx(snap *rules.HandSnapshot, wasWaitThrow bool) {
	hand, _, hasExtra := splitSelfHand(snap.Private.Concealed, snap.Private.LastDrawn)
	total := len(hand)
	if hasExtra {
		total++
	}
	if total == 0 {
		return
	}
	if (!wasWaitThrow && m.playSub == PlaySubWaitThrow) || m.selectedTileIdx < 0 || m.selectedTileIdx >= total {
		m.selectedTileIdx = total - 1
	}
}

func (m *Model) syncFromSnapshot(snap *rules.HandSnapshot) {
	m.syncLiveTimerFromSnapshot(snap)
	wasWaitThrow := m.playSub == PlaySubWaitThrow
	m.selfRiichi = snap.Riichi[m.viewerSeat]
	if m.overlay == OverlayNone {
		m.syncPromptsFromSnapshot(snap)
	}
	if m.selfRiichi {
		m.playSub = PlaySubWait
	} else {
		switch {
		case snap.Private.WaitingDraw:
			m.playSub = PlaySubWaitDraw
		case snap.CurrentTurn == m.viewerSeat && snap.TurnPhase == rules.PhaseWaitDiscard:
			m.playSub = PlaySubWaitThrow
		case snap.TurnPhase != rules.PhaseWaitSelfDeclare:
			m.playSub = PlaySubWait
		}
	}
	if m.playSub != PlaySubWaitThrow {
		m.pendingRiichi = false
	}
	m.syncSelectedTileIdx(snap, wasWaitThrow)
}

func (m *Model) isSelfRiichi() bool {
	return m.selfRiichi || (m.snapshot != nil && m.snapshot.Riichi[m.viewerSeat])
}

func (m *Model) syncPromptsFromSnapshot(snap *rules.HandSnapshot) {
	switch {
	case snap.Private.SelfPromptDetail != nil && m.pendingSelf == nil:
		m.activateSelfDeclarePrompt(*snap.Private.SelfPromptDetail)
	case snap.Private.ClaimPromptDetail != nil && m.pendingClaim == nil:
		m.activateClaimPrompt(*snap.Private.ClaimPromptDetail)
	case snap.Private.ChowPromptDetail != nil && m.subChoice == nil:
		m.activateChowChoice(snap.Private.ChowPromptDetail.Choices)
	}
}

func (m *Model) handleTableEventMsg(msg tableEventMsg) tea.Cmd {
	if msg.tableID != m.tableID && msg.tableID != "" {
		return nil
	}

	var cmds []tea.Cmd
	needSnapshot := false
	applyOne := func(ev table.Event) {
		if ev == nil {
			return
		}
		needSnap, extra := m.applyTableEvent(ev)
		if needSnap {
			needSnapshot = true
		}
		if extra != nil {
			cmds = append(cmds, extra)
		}
	}
	applyOne(msg.ev)
	for _, ev := range msg.events {
		applyOne(ev)
	}

	if msg.closed {
		m.playerSess = nil
	} else if m.playerSess != nil {
		cmds = append(cmds, waitTableEventCmd(m.tableID, m.playerSess.Events(), m.closedCh))
	}
	if needSnapshot {
		if snapCmd := m.requestSnapshotCmd(); snapCmd != nil {
			cmds = append(cmds, snapCmd)
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) applyTableEvent(ev table.Event) (needSnapshot bool, cmd tea.Cmd) {
	switch e := ev.(type) {
	case table.SeatJoinedEvent:
		m.appendMessage(fmt.Sprintf("%s 加入此桌（目前 %d/4 人）", e.Player.Username, e.SeatedCount), false, true)
		if e.SeatedCount == table.MaxSeats {
			m.enterPlayingScreen()
		}
		return true, nil
	case table.SeatLeftEvent:
		m.applySeatLeft(e)
		return true, nil
	case table.ChatEvent:
		m.appendMessage(fmt.Sprintf("<%s> %s", e.Username, e.Message), false, false)
	case table.MutedChangedEvent:
		if e.Muted {
			m.appendMessage(e.ByUsername+" 已開啟牌桌靜音", false, true)
		} else {
			m.appendMessage(e.ByUsername+" 已關閉牌桌靜音", false, true)
		}
	case table.NoteChangedEvent:
		m.tableSummary.Note = e.Note
	case table.DissolvedEvent:
		m.detachTable("牌桌已解散，已返回大廳")
	case table.SettlementFailedEvent:
		m.pendingRiichi = false
		m.clearSettlementState()
		m.clearActionPrompts()
		m.resetLiveTimer()
		m.timerRunning = false
		m.tableSummary.State = table.StateOpen
		m.appendMessage("結算寫入失敗，本場已安全中止，請稍後再試", true, false)
	case table.LevelUpEvent:
		gs := GlyphSetFor(m.glyphMode)
		for _, line := range FormatLevelUpLines(e, gs) {
			m.appendMessage(line, false, true)
		}
	case table.BotReliefEvent:
		m.applyBotRelief(e)
		return true, nil
	case table.RulesEvent:
		return true, m.applyRulesEvent(e.Event)
	}
	return false, nil
}

func (m *Model) applySeatLeft(e table.SeatLeftEvent) {
	wasPlaying := m.phase == PhasePlaying
	if wasPlaying && e.SeatedCount < table.MaxSeats {
		m.phase = PhaseAtTable
		m.inputMode = InputModeTalk
		m.savedGameMode = InputModePlay
		m.selfRiichi = false
		m.pendingRiichi = false
		m.clearSettlementState()
		m.clearActionPrompts()
		m.resetLiveTimer()
		m.clearMessages()
		m.talkEditor.Clear()
	}
	m.appendMessage(fmt.Sprintf("%s 離開此桌，目前人數剩下 %d 人", e.Username, e.SeatedCount), false, true)
}

func (m *Model) applyBotRelief(e table.BotReliefEvent) {
	for i := range m.tableSummary.Seats {
		if m.tableSummary.Seats[i].Seat == e.Seat || strings.EqualFold(m.tableSummary.Seats[i].Username, e.Username) {
			m.tableSummary.Seats[i].Balance = e.NewBalance
		}
	}
	if isPreSettlementOverlay(m.overlay) {
		m.pendingBotReliefs = append(m.pendingBotReliefs, e)
		return
	}
	m.appendMessage(FormatBotReliefNotice(e), false, true)
}

func (m *Model) flushPendingBotReliefNotices() {
	if len(m.pendingBotReliefs) == 0 {
		return
	}
	for _, ev := range m.pendingBotReliefs {
		m.appendMessage(FormatBotReliefNotice(ev), false, true)
	}
	m.pendingBotReliefs = nil
}

func (m *Model) clearSettlementState() {
	m.settled = nil
	m.pendingBotReliefs = nil
	m.clearCycleStats()
	m.overlay = OverlayNone
	m.waitEnterPrompt = ""
}

func (m *Model) applyRulesEvent(ev rules.Event) tea.Cmd {
	var timerCmd tea.Cmd
	if m.phase == PhasePlaying && !m.timerRunning {
		m.timerRunning = true
		timerCmd = timerTickCmd(m.clock)
	}

	if !m.applyRulesLifecycleEvent(ev) {
		m.applyRulesTurnEvent(ev)
	}
	return timerCmd
}

func (m *Model) applyRulesLifecycleEvent(ev rules.Event) bool {
	switch e := ev.(type) {
	case rules.MatchStartedEvent:
		m.enterPlayingScreen()
	case rules.HandStartedEvent:
		m.flushPendingBotReliefNotices()
		m.clearSettlementState()
		m.lastDiscard = nil
		m.selfRiichi = false
		m.pendingRiichi = false
		m.clearActionPrompts()
		m.resetLiveTimer()
		m.playSub = PlaySubWait
		m.resetTileSelectionToRightmost()
		if m.inputMode != InputModeTalk && m.inputMode != InputModePrompt {
			m.inputMode = InputModePlay
		}
		m.savedGameMode = InputModePlay
	case rules.HandSettledEvent:
		m.handleHandSettled(e)
	case rules.RoundCycleCompletedEvent:
		cp := e
		cp.Stats = maps.Clone(e.Stats)
		m.cycleStats = &cp
		m.cycleConfirmed = false
	case rules.MatchAbortedEvent:
		m.selfRiichi = false
		m.pendingRiichi = false
		m.clearSettlementState()
		m.clearActionPrompts()
		m.resetLiveTimer()
	default:
		return false
	}
	return true
}

func (m *Model) applyRulesTurnEvent(ev rules.Event) {
	if m.applyRulesPromptEvent(ev) {
		return
	}
	switch e := ev.(type) {
	case rules.TurnChangedEvent:
		m.handleTurnChangedTimer(e)
	case rules.DrawPromptEvent:
		m.handleDrawPrompt(e)
	case rules.TileDrawnEvent:
		m.handleTileDrawn(e)
	case rules.TileDrawnPublicEvent:
		m.lastDiscard = nil
		m.clearActionPrompts()
	case rules.DiscardedEvent:
		m.lastDiscard = &LastDiscardDisplay{Seat: e.Seat, Tile: e.Tile}
		m.freezeLiveTimerOnDiscard(e)
		if e.Seat == m.viewerSeat {
			m.pendingRiichi = false
			m.playSub = PlaySubWait
			m.resetTileSelectionToRightmost()
		}
	case rules.MeldDeclaredEvent:
		m.lastDiscard = nil
		m.clearActionPrompts()
		if e.Seat == m.viewerSeat && !e.Meld.Kind.IsKong() {
			m.playSub = PlaySubWaitThrow
			m.resetTileSelectionToRightmost()
			m.setGameModeWithoutStealingTalk(InputModePlay)
		}
	case rules.RiichiDeclaredEvent:
		m.handleRiichiDeclared(e)
	case rules.RiichiRejectedEvent:
		m.handleRiichiRejected(e)
	case rules.PassedWinChangedEvent:
		m.handlePassedWinChanged(e)
	}
}

func (m *Model) handleDrawPrompt(e rules.DrawPromptEvent) {
	if e.Seat == m.viewerSeat && !m.isSelfRiichi() {
		m.playSub = PlaySubWaitDraw
		m.setGameModeWithoutStealingTalk(InputModePlay)
	}
}

func (m *Model) handleTileDrawn(e rules.TileDrawnEvent) {
	if e.Seat != m.viewerSeat {
		return
	}
	m.lastDiscard = nil
	if m.isSelfRiichi() {
		m.playSub = PlaySubWait
		return
	}
	m.playSub = PlaySubWaitThrow
	m.resetTileSelectionToRightmost() // clamped to rightmost new-tile slot on snapshot sync
}

func (m *Model) handleRiichiDeclared(e rules.RiichiDeclaredEvent) {
	label := "聽牌"
	if e.IsTianTing {
		label = "天聽"
	}
	m.appendMessage(fmt.Sprintf("%s 宣告%s！", seatUsername(m.tableSummary, e.Seat), label), false, true)
	if e.Seat == m.viewerSeat {
		m.selfRiichi = true
		m.pendingRiichi = false
		m.playSub = PlaySubWait
		m.clearActionPrompts()
	}
}

func (m *Model) handleRiichiRejected(e rules.RiichiRejectedEvent) {
	if e.Seat != m.viewerSeat {
		return
	}
	m.pendingRiichi = false
	m.appendMessage("你目前沒有聽牌，聽牌宣告無效。", true, false)
}

func (m *Model) handlePassedWinChanged(e rules.PassedWinChangedEvent) {
	if e.Seat != m.viewerSeat {
		return
	}
	switch {
	case e.Passed && m.isSelfRiichi():
		m.appendMessage("你放棄胡牌，已成為相公，本局無法再胡牌。", true, false)
	case e.Passed:
		m.appendMessage("你已放棄胡牌，進入過水狀態（下次摸牌前無法胡牌）。", false, true)
	default:
		m.appendMessage("過水狀態已解除，可以胡牌了。", false, true)
	}
}

func (m *Model) applyRulesPromptEvent(ev rules.Event) bool {
	switch e := ev.(type) {
	case rules.SelfDeclarePromptEvent:
		if e.Seat == m.viewerSeat {
			m.activateSelfDeclarePrompt(e)
		}
	case rules.ClaimPromptEvent:
		if e.Seat == m.viewerSeat {
			m.activateClaimPrompt(e)
		}
	case rules.ChowChoicePromptEvent:
		if e.Seat == m.viewerSeat {
			m.activateChowChoice(e.Choices)
		}
	default:
		return false
	}
	return true
}

func (m *Model) setGameModeWithoutStealingTalk(next InputMode) {
	m.savedGameMode = next
	if m.inputMode != InputModeTalk && m.inputMode != InputModePrompt {
		m.inputMode = next
	}
}

func (m *Model) clearActionPrompts() {
	m.actionOpts = ActionBarState{}
	m.pendingSelf = nil
	m.pendingClaim = nil
	m.subChoice = nil
	if m.inputMode == InputModeAction || m.inputMode == InputModeChow {
		m.inputMode = InputModePlay
	}
	if m.savedGameMode == InputModeAction || m.savedGameMode == InputModeChow {
		m.savedGameMode = InputModePlay
	}
}

func (m *Model) activateSelfDeclarePrompt(e rules.SelfDeclarePromptEvent) {
	cp := e
	m.pendingSelf = &cp
	m.pendingClaim = nil
	m.subChoice = nil
	m.actionOpts = ActionBarState{
		Active:           true,
		CanKong:          len(e.ConcealedKongTiles) > 0 || len(e.AddedKongTiles) > 0,
		CanWin:           e.CanSelfWin,
		CanNineTerminals: e.CanNineTerminals,
		Selected:         0,
	}
	m.setGameModeWithoutStealingTalk(InputModeAction)
}

func (m *Model) activateClaimPrompt(e rules.ClaimPromptEvent) {
	cp := e
	m.pendingClaim = &cp
	m.pendingSelf = nil
	m.subChoice = nil
	m.actionOpts = ActionBarState{
		Active:   true,
		CanChow:  slices.Contains(e.Options, rules.ClaimChow),
		CanPong:  slices.Contains(e.Options, rules.ClaimPong),
		CanKong:  slices.Contains(e.Options, rules.ClaimKong),
		CanWin:   slices.Contains(e.Options, rules.ClaimWin),
		Selected: 0,
	}
	m.setGameModeWithoutStealingTalk(InputModeAction)
}

func (m *Model) activateChowChoice(choices []rules.ChowOption) {
	labels := make([]string, len(choices))
	for i, ch := range choices {
		labels[i] = fmt.Sprintf("%d%d%d", ch.Tiles[0].Rank(), ch.Tiles[1].Rank(), ch.Tiles[2].Rank())
	}
	m.subChoice = &SubChoiceState{
		Kind:     SubChoiceChow,
		Labels:   labels,
		Chows:    slices.Clone(choices),
		Selected: 0,
	}
	m.setGameModeWithoutStealingTalk(InputModeChow)
}

func (m *Model) clearCycleStats() {
	m.cycleStats = nil
	m.cycleConfirmed = false
	if m.inputMode == InputModeContinue {
		m.inputMode = InputModePlay
	}
	if m.savedGameMode == InputModeContinue {
		m.savedGameMode = InputModePlay
	}
}

func (m *Model) handleHandSettled(e rules.HandSettledEvent) {
	m.settled = new(e)
	for i := range m.tableSummary.Seats {
		if change, ok := e.Balances[m.tableSummary.Seats[i].Seat]; ok {
			m.tableSummary.Seats[i].Balance = change.After
		}
	}
	m.pendingRiichi = false
	m.pendingBotReliefs = nil
	m.cycleStats = nil
	m.cycleConfirmed = false
	m.clearActionPrompts()
	m.playSub = PlaySubWait
	m.waitEnterPrompt = "請按 <ENTER> 繼續......"
	if e.Reason == rules.HandEndWin && e.Score != nil {
		m.overlay = OverlayWin
		return
	}
	m.overlay = OverlayDraw
}
