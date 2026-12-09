package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

// LobbyClient is the narrow consumer-side port used by internal/tui to communicate with Lobby
// strictly via strongly typed commands and perspective-filtered events.
type LobbyClient interface {
	NodeName() string
	LookupAccount(ctx context.Context, username string) (lobby.AccountInfo, error)
	Login(ctx context.Context, username, password string, forceKickDuplicate bool) (*lobby.ClientSession, lobby.AuthOutcome, error)
	Register(ctx context.Context, username, password string) (*lobby.ClientSession, lobby.AccountInfo, error)
	SessionPreferences(ctx context.Context, sessionID string) (lobby.UserPreferences, error)
	ChangePassword(ctx context.Context, sessionID, oldPassword, newPassword string) error
	Disconnect(ctx context.Context, sessionID string, reason lobby.DisconnectReason) error
	Summary(ctx context.Context) (lobby.Summary, error)
	ExecuteLine(ctx context.Context, sessionID, rawLine string) error
}

var _ LobbyClient = (*lobby.Lobby)(nil)

type lookupResultMsg struct {
	username string
	found    bool
	err      error
}

type loginResultMsg struct {
	session     *lobby.ClientSession
	outcome     lobby.AuthOutcome
	onlineCount int
	err         error
}

type registerResultMsg struct {
	session     *lobby.ClientSession
	account     lobby.AccountInfo
	prefs       lobby.UserPreferences
	onlineCount int
	err         error
}

type passwdResultMsg struct {
	err error
}

type execLineResultMsg struct {
	err error
}

type actionResultMsg struct {
	err error
}

type lobbyEventMsg struct {
	ev     lobby.Event
	closed bool
}

type tableEventMsg struct {
	tableID string
	ev      table.Event
	events  []table.Event
	closed  bool
}

type tableSnapshotMsg struct {
	tableID string
	seq     uint64
	view    table.PlayerView
	err     error
}

type timerTickMsg struct {
	now time.Time
}

type disconnectDoneMsg struct{}

func waitLobbyEventCmd(ch <-chan lobby.Event, done <-chan struct{}) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case <-done:
			return lobbyEventMsg{closed: true}
		case ev, ok := <-ch:
			if !ok {
				return lobbyEventMsg{closed: true}
			}
			return lobbyEventMsg{ev: ev}
		}
	}
}

func waitTableEventCmd(tableID string, ch <-chan table.Event, done <-chan struct{}) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		var first table.Event
		select {
		case <-done:
			return tableEventMsg{tableID: tableID, closed: true}
		case ev, ok := <-ch:
			if !ok {
				return tableEventMsg{tableID: tableID, closed: true}
			}
			first = ev
		}
		batch := make([]table.Event, 1, 16)
		batch[0] = first
		for len(batch) < 64 {
			select {
			case <-done:
				return tableEventMsg{tableID: tableID, events: batch, closed: true}
			case next, open := <-ch:
				if !open {
					return tableEventMsg{tableID: tableID, events: batch, closed: true}
				}
				batch = append(batch, next)
			default:
				return tableEventMsg{tableID: tableID, events: batch}
			}
		}
		return tableEventMsg{tableID: tableID, events: batch}
	}
}

func refreshSnapshotCmd(tbl *table.Table, tableID string, seat rules.Seat, seq uint64, timeout time.Duration) tea.Cmd {
	if tbl == nil || !seat.Valid() {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		view, err := tbl.SnapshotFor(ctx, seat)
		return tableSnapshotMsg{tableID: tableID, seq: seq, view: view, err: err}
	}
}

func timerTickCmd(clock func() time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		if clock != nil {
			return timerTickMsg{now: clock()}
		}
		return timerTickMsg{now: t}
	})
}
