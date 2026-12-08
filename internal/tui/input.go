package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
)

func (m *Model) handlePaste(content string) {
	if (m.overlay != OverlayNone && m.overlay != OverlayCycleStats) || m.waitEnterPrompt != "" || m.authBusy {
		return
	}
	if m.isPromptActive() {
		m.insertPromptText(content)
		return
	}
	if m.inputMode == InputModeTalk {
		m.talkEditor.Insert(content, m.currentInputWidth(), m.glyphMode)
	}
}

func (m *Model) handleKeyPress(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.Key()
	ks := msg.String()

	// 1. Global keys available in EVERY state (including prompts and WaitEnter overlays).
	if ks == "ctrl+c" {
		return m.quitGracefully()
	}
	if ks == "ctrl+l" {
		return tea.ClearScreen
	}

	// 2. Pager overlay.
	if len(m.pagerLines) > 0 {
		m.handlePagerKey(key)
		return nil
	}

	// 3. Hand-end "Press Enter to continue" sequence (Win -> Settle -> ActionReady; Draw -> ActionReady).
	if m.waitEnterPrompt != "" {
		return m.handleWaitEnterKey(key)
	}

	// 4. Active prompt (Login flow or /passwd flow).
	if m.isPromptActive() {
		return m.handlePromptKey(key, ks)
	}

	// 5. TAB switches between Talk and remembered Game mode ONLY in Playing screen.
	if key.Code == tea.KeyTab {
		m.toggleTabMode()
		return nil
	}

	// 6. Dispatch to the active single-focus input mode.
	switch m.inputMode {
	case InputModeTalk:
		return m.handleTalkKey(key, ks)
	case InputModePlay:
		return m.handlePlayKey(key)
	case InputModeAction:
		return m.handleActionKey(key)
	case InputModeChow:
		return m.handleSubChoiceKey(key)
	case InputModeContinue:
		return m.handleContinueKey(key)
	case InputModePrompt, InputModeUnknown:
		return nil
	default:
		return nil
	}
}

func (m *Model) handleContinueKey(key tea.Key) tea.Cmd {
	if m.cycleConfirmed {
		return nil
	}
	if key.Code != tea.KeyEnter && key.Code != tea.KeySpace && key.Text != " " {
		return nil
	}
	m.cycleConfirmed = true
	m.inputMode = InputModeTalk
	m.savedGameMode = InputModePlay
	return m.submitActionCmd(rules.PlayerAction{
		Seat: m.viewerSeat,
		Kind: rules.ActionReady,
	})
}

func (m *Model) handlePagerKey(key tea.Key) {
	if key.Code != tea.KeyEnter {
		return
	}
	nextStart := (m.pagerPage + 1) * LobbyMsgH
	if nextStart < len(m.pagerLines) {
		m.pagerPage++
		return
	}
	m.pagerLines = nil
	m.pagerPage = 0
}

func (m *Model) toggleTabMode() {
	if m.phase != PhasePlaying {
		return
	}
	if m.inputMode == InputModeTalk {
		m.inputMode = m.savedGameMode
		return
	}
	m.savedGameMode = m.inputMode
	m.inputMode = InputModeTalk
}

func (m *Model) quitGracefully() tea.Cmd {
	if m.quitting {
		return tea.Quit
	}
	m.quitting = true
	if m.sessionID == "" {
		return tea.Quit
	}
	sid := m.sessionID
	client := m.client
	timeout := m.opTimeout
	logger := m.logger
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := client.Disconnect(ctx, sid, lobby.DisconnectQuit); err != nil &&
			!errors.Is(err, lobby.ErrLobbyClosed) && !errors.Is(err, lobby.ErrSessionNotFound) && logger != nil {
			logger.Warn("disconnect on quit failed", "session_id", sid, "err", err)
		}
		return disconnectDoneMsg{}
	}
}

func (m *Model) handleWaitEnterKey(key tea.Key) tea.Cmd {
	if key.Code != tea.KeyEnter {
		return nil
	}
	if m.overlay == OverlayWin {
		m.overlay = OverlaySettle
		return nil
	}
	if m.overlay == OverlaySettle && m.cycleStats != nil {
		m.overlay = OverlayCycleStats
		m.waitEnterPrompt = ""
		m.cycleConfirmed = false
		m.inputMode = InputModeTalk
		m.savedGameMode = InputModeContinue
		return nil
	}
	m.overlay = OverlayNone
	m.waitEnterPrompt = ""
	m.appendMessage("已確認下一局，等待其他玩家...", false, true)
	return m.submitActionCmd(rules.PlayerAction{
		Seat: m.viewerSeat,
		Kind: rules.ActionReady,
	})
}

func (m *Model) isPromptActive() bool {
	if m.passwdStep != passwdStepNone {
		return true
	}
	return m.phase >= PhaseWaitName && m.phase <= PhaseWaitKillDup
}

func (m *Model) handlePromptKey(key tea.Key, ks string) tea.Cmd {
	if m.authBusy {
		return nil
	}
	switch {
	case key.Code == tea.KeyEsc && m.passwdStep != passwdStepNone:
		m.cancelPasswdPrompt()
		return nil
	case key.Code == tea.KeyEnter:
		return m.submitPrompt()
	case key.Code == tea.KeyBackspace || ks == "ctrl+h":
		m.promptEditor.Backspace()
	case ks == "ctrl+u":
		m.promptEditor.Clear()
	case key.Text != "":
		m.insertPromptText(key.Text)
	}
	return nil
}

func (m *Model) cancelPasswdPrompt() {
	m.passwdStep = passwdStepNone
	m.passwdOld = ""
	m.passwdNew = ""
	m.promptEditor.Clear()
	m.inputMode = m.savedModePrePass
	if m.inputMode == InputModeUnknown || m.inputMode == InputModePrompt {
		m.inputMode = InputModeTalk
	}
	m.appendMessage("已取消修改密碼。", false, true)
}

func (m *Model) insertPromptText(s string) {
	maxRunes := 20
	if m.passwdStep != passwdStepNone || m.phase == PhaseWaitPassword || m.phase == PhaseWaitNewPassword || m.phase == PhaseWaitConfirmPassword {
		maxRunes = 64
	} else if m.phase == PhaseWaitNewUser || m.phase == PhaseWaitKillDup {
		maxRunes = 1
	}
	m.promptEditor.InsertRunesMax(s, maxRunes)
}

func (m *Model) submitPrompt() tea.Cmd {
	ans := strings.TrimSpace(m.promptEditor.Value())
	if m.passwdStep != passwdStepNone {
		return m.submitPasswdPrompt(ans)
	}
	return m.submitLoginPrompt(ans)
}

func (m *Model) submitLoginPrompt(ans string) tea.Cmd {
	switch m.phase {
	case PhaseWaitName:
		if ans == "" {
			return nil
		}
		m.authBusy = true
		client := m.client
		timeout := m.opTimeout
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			acc, err := client.LookupAccount(ctx, ans)
			if err == nil {
				return lookupResultMsg{username: acc.Username, found: true}
			}
			return lookupResultMsg{username: ans, found: false, err: err}
		}
	case PhaseWaitPassword:
		m.pendingPassword = ans
		m.authBusy = true
		return m.loginCmd(m.pendingUsername, ans, false)
	case PhaseWaitNewUser:
		m.promptEditor.Clear()
		if strings.EqualFold(ans, "y") {
			m.phase = PhaseWaitNewPassword
			return nil
		}
		m.phase = PhaseWaitName
		return nil
	case PhaseWaitNewPassword:
		m.promptEditor.Clear()
		if len(ans) < 8 {
			m.appendMessage("密碼長度至少須為 8 個字元，請重新設定。", true, false)
			return nil
		}
		m.pendingPassword = ans
		m.phase = PhaseWaitConfirmPassword
		return nil
	case PhaseWaitConfirmPassword:
		m.promptEditor.Clear()
		if ans != m.pendingPassword {
			m.appendMessage("兩次輸入的密碼不一致，請重新設定。", true, false)
			m.pendingPassword = ""
			m.phase = PhaseWaitNewPassword
			return nil
		}
		m.authBusy = true
		return m.registerCmd(m.pendingUsername, ans)
	case PhaseWaitKillDup:
		m.promptEditor.Clear()
		if strings.EqualFold(ans, "y") {
			m.authBusy = true
			return m.loginCmd(m.pendingUsername, m.pendingPassword, true)
		}
		m.appendMessage("已取消重複登入，連線結束。", false, true)
		return tea.Quit
	case PhaseLobby, PhaseAtTable, PhasePlaying, PhaseUnknown:
		return nil
	default:
		return nil
	}
}

func (m *Model) submitPasswdPrompt(ans string) tea.Cmd {
	m.promptEditor.Clear()
	switch m.passwdStep {
	case passwdStepOld:
		if ans == "" {
			m.passwdStep = passwdStepNone
			m.inputMode = m.savedModePrePass
			m.appendMessage("已取消修改密碼。", false, true)
			return nil
		}
		m.passwdOld = ans
		m.passwdStep = passwdStepNew
		return nil
	case passwdStepNew:
		if len(ans) < 8 {
			m.appendMessage("新密碼長度至少須為 8 個字元，請重新輸入。", true, false)
			return nil
		}
		m.passwdNew = ans
		m.passwdStep = passwdStepConfirm
		return nil
	case passwdStepConfirm:
		if ans != m.passwdNew {
			m.appendMessage("兩次輸入的新密碼不一致，請重新輸入新密碼。", true, false)
			m.passwdNew = ""
			m.passwdStep = passwdStepNew
			return nil
		}
		m.authBusy = true
		client := m.client
		sid := m.sessionID
		oldPw, newPw := m.passwdOld, m.passwdNew
		timeout := m.opTimeout
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			return passwdResultMsg{err: client.ChangePassword(ctx, sid, oldPw, newPw)}
		}
	case passwdStepNone:
		return nil
	default:
		return nil
	}
}

func (m *Model) loginCmd(username, password string, forceKick bool) tea.Cmd {
	client := m.client
	timeout := m.opTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		sess, outcome, err := client.Login(ctx, username, password, forceKick)
		if err != nil {
			return loginResultMsg{err: err}
		}
		online := 1
		if sum, sumErr := client.Summary(ctx); sumErr == nil {
			online = sum.OnlineCount
		}
		return loginResultMsg{session: sess, outcome: outcome, onlineCount: online}
	}
}

func (m *Model) registerCmd(username, password string) tea.Cmd {
	client := m.client
	timeout := m.opTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		sess, acc, err := client.Register(ctx, username, password)
		if err != nil {
			return registerResultMsg{err: err}
		}
		var prefs lobby.UserPreferences
		if sess != nil {
			if p, pErr := client.SessionPreferences(ctx, sess.ID()); pErr == nil {
				prefs = p
			}
		}
		online := 1
		if sum, sumErr := client.Summary(ctx); sumErr == nil {
			online = sum.OnlineCount
		}
		return registerResultMsg{session: sess, account: acc, prefs: prefs, onlineCount: online}
	}
}

func (m *Model) currentInputWidth() int {
	if m.phase == PhasePlaying {
		return TableInputW
	}
	return LobbyInputW
}

func (m *Model) handleTalkKey(key tea.Key, ks string) tea.Cmd {
	if fnKey, ok := functionKeyName(key.Code); ok {
		if cmdText := strings.TrimSpace(m.prefs.FunctionKeys[fnKey]); cmdText != "" {
			return m.executeLineCmd(cmdText)
		}
		return nil
	}
	if key.Code == tea.KeyEnter {
		line := strings.TrimSpace(m.talkEditor.Submit())
		if line == "" {
			return nil
		}
		return m.executeLineCmd(line)
	}
	m.applyTalkEditKey(key, ks)
	return nil
}

func (m *Model) applyTalkEditKey(key tea.Key, ks string) {
	if m.applyTalkNavKey(key, ks) {
		return
	}
	switch {
	case key.Code == tea.KeyBackspace || ks == "ctrl+h":
		m.talkEditor.Backspace()
	case ks == "ctrl+d" || key.Code == tea.KeyDelete:
		m.talkEditor.Delete()
	case ks == "ctrl+u":
		m.talkEditor.Clear()
	case key.Text != "":
		m.talkEditor.Insert(key.Text, m.currentInputWidth(), m.glyphMode)
	}
}

func (m *Model) applyTalkNavKey(key tea.Key, ks string) bool {
	switch {
	case key.Code == tea.KeyLeft:
		m.talkEditor.MoveLeft()
	case key.Code == tea.KeyRight:
		m.talkEditor.MoveRight()
	case ks == "ctrl+a" || key.Code == tea.KeyHome:
		m.talkEditor.Home()
	case ks == "ctrl+e" || key.Code == tea.KeyEnd:
		m.talkEditor.End()
	case key.Code == tea.KeyUp || ks == "ctrl+p":
		m.talkEditor.HistoryPrev()
	case key.Code == tea.KeyDown || ks == "ctrl+n":
		m.talkEditor.HistoryNext()
	default:
		return false
	}
	return true
}

func functionKeyName(code rune) (string, bool) {
	switch code {
	case tea.KeyF1:
		return "F1", true
	case tea.KeyF2:
		return "F2", true
	case tea.KeyF3:
		return "F3", true
	case tea.KeyF4:
		return "F4", true
	default:
		return "", false
	}
}

func (m *Model) executeLineCmd(line string) tea.Cmd {
	client := m.client
	sid := m.sessionID
	timeout := m.opTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return execLineResultMsg{err: client.ExecuteLine(ctx, sid, line)}
	}
}

func (m *Model) handlePlayKey(key tea.Key) tea.Cmd {
	if m.isSelfRiichi() {
		return nil
	}
	if m.playSub == PlaySubWaitDraw {
		return m.handleWaitDrawKey(key)
	}
	if m.playSub != PlaySubWaitThrow || m.snapshot == nil {
		return nil
	}

	tiles := m.selectableSelfTiles()
	if len(tiles) == 0 {
		return nil
	}
	if idx, ok := quickDiscardIndex(key, len(tiles)); ok {
		return m.discardAtIndex(tiles, idx)
	}

	switch {
	case key.Code == tea.KeyLeft || key.Text == ",":
		m.selectedTileIdx = (m.selectedTileIdx - 1 + len(tiles)) % len(tiles)
	case key.Code == tea.KeyRight || key.Text == ".":
		m.selectedTileIdx = (m.selectedTileIdx + 1) % len(tiles)
	case key.Code == tea.KeyEnter || key.Code == tea.KeySpace:
		idx := m.selectedTileIdx
		if idx < 0 || idx >= len(tiles) {
			idx = len(tiles) - 1
		}
		return m.discardAtIndex(tiles, idx)
	}
	return nil
}

func (m *Model) handleWaitDrawKey(key tea.Key) tea.Cmd {
	if key.Code != tea.KeyEnter && key.Code != tea.KeySpace {
		return nil
	}
	m.playSub = PlaySubWait
	return m.submitActionCmd(rules.PlayerAction{
		Seat: m.viewerSeat,
		Kind: rules.ActionDraw,
	})
}

func quickDiscardIndex(key tea.Key, tileCount int) (int, bool) {
	if len(key.Text) != 1 {
		return 0, false
	}
	ch := key.Text[0]
	var idx int
	switch {
	case ch >= 'a' && ch <= 'q':
		idx = int(ch - 'a')
	case ch >= 'A' && ch <= 'Q':
		idx = int(ch - 'A')
	default:
		return 0, false
	}
	return idx, idx >= 0 && idx < tileCount
}

func (m *Model) selectableSelfTiles() []rules.Tile {
	if m.snapshot == nil {
		return nil
	}
	hand, extra, hasExtra := splitSelfHand(m.snapshot.Private.Concealed, m.snapshot.Private.LastDrawn)
	if hasExtra {
		return append(hand, extra)
	}
	return hand
}

func (m *Model) discardAtIndex(tiles []rules.Tile, idx int) tea.Cmd {
	tile := tiles[idx]
	m.playSub = PlaySubWait
	m.selectedTileIdx = max(0, len(tiles)-2)
	return m.submitActionCmd(rules.PlayerAction{
		Seat: m.viewerSeat,
		Kind: rules.ActionDiscard,
		Tile: tile,
	})
}

func (m *Model) availableActionIndices() []int {
	if !m.actionOpts.Active {
		return nil
	}
	out := []int{0}
	if m.actionOpts.CanChow {
		out = append(out, 1)
	}
	if m.actionOpts.CanPong {
		out = append(out, 2)
	}
	if m.actionOpts.CanKong {
		out = append(out, 3)
	}
	if m.actionOpts.CanWin {
		out = append(out, 4)
	}
	if m.actionOpts.CanRiichi {
		out = append(out, 5)
	}
	if m.actionOpts.CanNineTerminals {
		out = append(out, 6)
	}
	return out
}

func (m *Model) handleActionKey(key tea.Key) tea.Cmd {
	avail := m.availableActionIndices()
	if len(avail) == 0 {
		return nil
	}
	// Direct digit 0..6.
	if len(key.Text) == 1 && key.Text[0] >= '0' && key.Text[0] <= '6' {
		choice := int(key.Text[0] - '0')
		if slices.Contains(avail, choice) {
			return m.executeActionChoice(choice)
		}
		return nil
	}
	switch {
	case key.Code == tea.KeyLeft || key.Text == ",":
		m.actionOpts.Selected = cycleOption(avail, m.actionOpts.Selected, -1)
	case key.Code == tea.KeyRight || key.Text == ".":
		m.actionOpts.Selected = cycleOption(avail, m.actionOpts.Selected, 1)
	case key.Code == tea.KeyEnter || key.Code == tea.KeySpace:
		if slices.Contains(avail, m.actionOpts.Selected) {
			return m.executeActionChoice(m.actionOpts.Selected)
		}
	}
	return nil
}

func cycleOption(avail []int, current, delta int) int {
	pos := 0
	for i, v := range avail {
		if v == current {
			pos = i
			break
		}
	}
	pos = (pos + delta + len(avail)) % len(avail)
	return avail[pos]
}

func (m *Model) executeActionChoice(choice int) tea.Cmd {
	if m.pendingSelf != nil {
		return m.executeSelfDeclareChoice(choice)
	}
	if m.pendingClaim != nil {
		return m.executeClaimChoice(choice)
	}
	return nil
}

func (m *Model) executeSelfDeclareChoice(choice int) tea.Cmd {
	p := *m.pendingSelf
	switch choice {
	case 0:
		m.finishActionMode()
		if m.isSelfRiichi() {
			m.playSub = PlaySubWait
		} else {
			m.playSub = PlaySubWaitThrow
		}
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclarePass,
		})
	case 3:
		return m.startOrSubmitKong(p)
	case 4:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareSelfWin,
		})
	case 5:
		return m.startOrSubmitRiichi(p)
	case 6:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareNineTerminals,
		})
	default:
		return nil
	}
}

func (m *Model) startOrSubmitKong(p rules.SelfDeclarePromptEvent) tea.Cmd {
	total := len(p.ConcealedKongTiles) + len(p.AddedKongTiles)
	if total == 0 {
		return nil
	}
	tiles := make([]rules.Tile, 0, total)
	isAdded := make([]bool, 0, total)
	labels := make([]string, 0, total)
	for _, t := range p.ConcealedKongTiles {
		tiles = append(tiles, t)
		isAdded = append(isAdded, false)
		labels = append(labels, fmt.Sprintf("%d%s", len(tiles), t.String()))
	}
	for _, t := range p.AddedKongTiles {
		tiles = append(tiles, t)
		isAdded = append(isAdded, true)
		labels = append(labels, fmt.Sprintf("%d%s", len(tiles), t.String()))
	}
	if len(tiles) == 1 {
		m.finishActionMode()
		kind := rules.SelfDeclareConcealedKong
		if isAdded[0] {
			kind = rules.SelfDeclareAddedKong
		}
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: kind,
			Tile:        tiles[0],
		})
	}
	m.subChoice = &SubChoiceState{
		Kind:     SubChoiceKong,
		Labels:   labels,
		Tiles:    tiles,
		IsAdded:  isAdded,
		Selected: 0,
	}
	m.inputMode = InputModeChow
	m.savedGameMode = InputModeChow
	return nil
}

func (m *Model) startOrSubmitRiichi(p rules.SelfDeclarePromptEvent) tea.Cmd {
	if len(p.RiichiDiscardTiles) == 0 {
		return nil
	}
	if len(p.RiichiDiscardTiles) == 1 {
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareRiichi,
			Tile:        p.RiichiDiscardTiles[0],
		})
	}
	labels := make([]string, len(p.RiichiDiscardTiles))
	for i, t := range p.RiichiDiscardTiles {
		labels[i] = fmt.Sprintf("%d%s", i+1, t.String())
	}
	m.subChoice = &SubChoiceState{
		Kind:     SubChoiceRiichi,
		Labels:   labels,
		Tiles:    append([]rules.Tile(nil), p.RiichiDiscardTiles...),
		Selected: 0,
	}
	m.inputMode = InputModeChow
	m.savedGameMode = InputModeChow
	return nil
}

func (m *Model) executeClaimChoice(choice int) tea.Cmd {
	p := *m.pendingClaim
	switch choice {
	case 0:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{Seat: m.viewerSeat, Kind: rules.ActionClaim, Claim: rules.ClaimPass})
	case 1:
		if len(p.ChowOptions) > 1 {
			m.activateChowChoice(p.ChowOptions)
			return nil
		}
		var chow rules.ChowOption
		if len(p.ChowOptions) == 1 {
			chow = p.ChowOptions[0]
		}
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{Seat: m.viewerSeat, Kind: rules.ActionClaim, Claim: rules.ClaimChow, Chow: chow})
	case 2:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{Seat: m.viewerSeat, Kind: rules.ActionClaim, Claim: rules.ClaimPong})
	case 3:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{Seat: m.viewerSeat, Kind: rules.ActionClaim, Claim: rules.ClaimKong})
	case 4:
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{Seat: m.viewerSeat, Kind: rules.ActionClaim, Claim: rules.ClaimWin})
	default:
		return nil
	}
}

func (m *Model) handleSubChoiceKey(key tea.Key) tea.Cmd {
	sc := m.subChoice
	if sc == nil || len(sc.Labels) == 0 {
		m.inputMode = InputModePlay
		return nil
	}
	if key.Code == tea.KeyEsc {
		m.cancelSubChoice()
		return nil
	}
	if len(key.Text) == 1 && key.Text[0] >= '1' && key.Text[0] <= '9' {
		if idx, ok := matchSubChoiceDigit(sc, int(key.Text[0]-'0')); ok {
			return m.confirmSubChoice(idx)
		}
		return nil
	}
	if key.Code == tea.KeyEnter || key.Code == tea.KeySpace {
		return m.confirmSubChoice(sc.Selected)
	}
	navigateSubChoice(sc, key)
	return nil
}

// navigateSubChoice applies non-wrapping left/right navigation per qkmj-ux/input-controls.
func navigateSubChoice(sc *SubChoiceState, key tea.Key) {
	switch {
	case key.Code == tea.KeyLeft || key.Text == ",":
		if sc.Selected > 0 {
			sc.Selected--
		}
	case key.Code == tea.KeyRight || key.Text == ".":
		if sc.Selected+1 < len(sc.Labels) {
			sc.Selected++
		}
	}
}

func (m *Model) cancelSubChoice() {
	m.subChoice = nil
	if m.actionOpts.Active {
		m.inputMode = InputModeAction
		m.savedGameMode = InputModeAction
		return
	}
	m.inputMode = InputModePlay
}

func matchSubChoiceDigit(sc *SubChoiceState, digit int) (int, bool) {
	if sc.Kind == SubChoiceChow {
		for i, ch := range sc.Chows {
			if ch.Tiles[0].Rank() == digit {
				return i, true
			}
		}
		return 0, false
	}
	if digit >= 1 && digit <= len(sc.Tiles) {
		return digit - 1, true
	}
	return 0, false
}

func (m *Model) confirmSubChoice(idx int) tea.Cmd {
	sc := m.subChoice
	if sc == nil || idx < 0 || idx >= len(sc.Labels) {
		return nil
	}
	switch sc.Kind {
	case SubChoiceChow:
		chow := sc.Chows[idx]
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:  m.viewerSeat,
			Kind:  rules.ActionClaim,
			Claim: rules.ClaimChow,
			Chow:  chow,
		})
	case SubChoiceKong:
		tile := sc.Tiles[idx]
		kind := rules.SelfDeclareConcealedKong
		if idx < len(sc.IsAdded) && sc.IsAdded[idx] {
			kind = rules.SelfDeclareAddedKong
		}
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: kind,
			Tile:        tile,
		})
	case SubChoiceRiichi:
		tile := sc.Tiles[idx]
		m.finishActionMode()
		return m.submitActionCmd(rules.PlayerAction{
			Seat:        m.viewerSeat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareRiichi,
			Tile:        tile,
		})
	case SubChoiceNone:
		return nil
	default:
		return nil
	}
}

func (m *Model) finishActionMode() {
	m.clearActionPrompts()
	m.lastDiscard = nil
	m.inputMode = InputModePlay
	m.savedGameMode = InputModePlay
}

func (m *Model) submitActionCmd(action rules.PlayerAction) tea.Cmd {
	m.snapshotSeq++
	if m.submitActionFn != nil {
		fn := m.submitActionFn
		timeout := m.opTimeout
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			return actionResultMsg{err: fn(ctx, action)}
		}
	}
	if m.tbl == nil {
		return nil
	}
	tbl := m.tbl
	timeout := m.opTimeout
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		return actionResultMsg{err: tbl.SubmitAction(ctx, action)}
	}
}
