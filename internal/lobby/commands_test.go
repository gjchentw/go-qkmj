package lobby

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/table"
)

func mustLogin(t *testing.T, lb *Lobby, username, password string) *ClientSession {
	t.Helper()
	sess, _, err := lb.Login(t.Context(), username, password, false)
	if err != nil {
		t.Fatalf("Login(%q): %v", username, err)
	}
	return sess
}

func mustExec(t *testing.T, lb *Lobby, sessionID, line string) {
	t.Helper()
	if err := lb.ExecuteLine(t.Context(), sessionID, line); err != nil {
		t.Fatalf("ExecuteLine(%q): %v", line, err)
	}
}

func TestLobby_QueryCommandsAndHelpHidesAdmin(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	st.seedAccount("Carol", "password123", RolePlayer)
	st.seedAccount("OfflineDave", "password123", RolePlayer)
	st.seedAccount("QKMJ0", "disabled-bot", RoleBot)

	// Mark OfflineDave with a past login timestamp and Alice with 20 games played for rank.
	past := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	st.mu.Lock()
	st.accounts["offlinedave"].info.LastLoginAt = &past
	st.accounts["alice"].info.GamesPlayed = 20
	st.accounts["alice"].info.Balance = 35000
	st.mu.Unlock()

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("lucid-fox"),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(10, 20) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	alice := mustLogin(t, lb, "Alice", "password123")
	bob := mustLogin(t, lb, "Bob", "password123")
	carol := mustLogin(t, lb, "Carol", "password123")

	// Alice opens table, Bob joins, Carol stays idle.
	mustExec(t, lb, alice.ID(), "/serv")
	_ = expectEvent[TableAttachedEvent](t, alice.Events())
	_ = expectEvent[NoticeEvent](t, alice.Events())
	mustExec(t, lb, bob.ID(), "/join Alice")
	_ = expectEvent[TableAttachedEvent](t, bob.Events())

	// /help MUST NOT expose admin commands.
	mustExec(t, lb, carol.ID(), "/h")
	helpEv := expectEvent[HelpEvent](t, carol.Events())
	if len(helpEv.Entries) == 0 {
		t.Fatal("expected non-empty HelpEvent entries")
	}
	for _, entry := range helpEv.Entries {
		lower := strings.ToLower(entry.Command)
		for _, forbidden := range []string{"/broadcast", "/kill", "/ban", "/unban", "/role", "/shutdown"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("HelpEvent leaked admin command %q: %+v", forbidden, entry)
			}
		}
	}

	// /player lists all 3 sorted.
	mustExec(t, lb, carol.ID(), "/list")
	pl := expectEvent[PlayerListEvent](t, carol.Events())
	if pl.LurkersOnly || !slices.Equal(pl.Usernames, []string{"Alice", "Bob", "Carol"}) {
		t.Fatalf("/list = %+v", pl)
	}

	// /lurker lists only Carol.
	mustExec(t, lb, carol.ID(), "/lurker")
	lk := expectEvent[PlayerListEvent](t, carol.Events())
	if !lk.LurkersOnly || !slices.Equal(lk.Usernames, []string{"Carol"}) {
		t.Fatalf("/lurker = %+v", lk)
	}

	// /table and /free both see Alice's open 2-seat table.
	mustExec(t, lb, carol.ID(), "/free")
	tl := expectEvent[TableListEvent](t, carol.Events())
	if !tl.FreeOnly || len(tl.Tables) != 1 || tl.Tables[0].HostUsername != "Alice" || tl.Tables[0].SeatedCount != 2 {
		t.Fatalf("/free = %+v", tl)
	}

	// /who without arg when idle -> prompt; /who Alice -> 2 seats; /who without arg when seated -> own table.
	mustExec(t, lb, carol.ID(), "/who")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "那一桌") {
		t.Fatalf("idle /who notice = %+v", n)
	}
	mustExec(t, lb, carol.ID(), "/who Alice")
	who := expectEvent[WhoEvent](t, carol.Events())
	if who.HostUsername != "Alice" || len(who.Seats) != 2 {
		t.Fatalf("/who Alice = %+v", who)
	}
	mustExec(t, lb, bob.ID(), "/w")
	whoSelf := expectEvent[WhoEvent](t, bob.Events())
	if whoSelf.HostUsername != "Alice" || len(whoSelf.Seats) != 2 {
		t.Fatalf("seated /w = %+v", whoSelf)
	}
	mustExec(t, lb, carol.ID(), "/who Ghost")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "找不到此桌") {
		t.Fatalf("/who Ghost notice = %+v", n)
	}

	// /find: seated, idle, offline, missing, empty.
	mustExec(t, lb, carol.ID(), "/find")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "找誰") {
		t.Fatalf("empty /find notice = %+v", n)
	}
	mustExec(t, lb, carol.ID(), "/find Bob")
	if f := expectEvent[FindEvent](t, carol.Events()); !f.Found || !f.Online || f.HostUsername != "Alice" {
		t.Fatalf("/find Bob = %+v", f)
	}
	mustExec(t, lb, carol.ID(), "/find OfflineDave")
	if f := expectEvent[FindEvent](t, carol.Events()); !f.Found || f.Online || f.LastLoginAt == nil || !f.LastLoginAt.Equal(past) {
		t.Fatalf("/find OfflineDave = %+v", f)
	}
	mustExec(t, lb, carol.ID(), "/find Ghost")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "沒有 Ghost 這個人") {
		t.Fatalf("/find Ghost notice = %+v", n)
	}

	// /stat self, /stat QKMJ0 (bot), /stat Ghost.
	mustExec(t, lb, alice.ID(), "/stat")
	if s := expectEvent[StatEvent](t, alice.Events()); s.Account.Username != "Alice" || !s.Rank.Qualified || s.Rank.Rank != 1 || s.OnlineCount != 3 {
		t.Fatalf("/stat self = %+v", s)
	}
	mustExec(t, lb, carol.ID(), "/stat QKMJ0")
	if s := expectEvent[StatEvent](t, carol.Events()); s.Account.Username != "QKMJ0" || !s.Account.IsBot() {
		t.Fatalf("/stat QKMJ0 = %+v", s)
	}
	mustExec(t, lb, carol.ID(), "/stat Ghost")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "找不到這個人") {
		t.Fatalf("/stat Ghost notice = %+v", n)
	}
}

func TestLobby_ChatAntiCollusionBlocksBeepPasswdAndQuit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	st.seedAccount("Carol", "password123", RolePlayer)

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("warm-heron"),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(5, 6) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	alice := mustLogin(t, lb, "Alice", "password123")
	bob := mustLogin(t, lb, "Bob", "password123")
	carol := mustLogin(t, lb, "Carol", "password123")

	// 1. Plain text while idle does NOT broadcast and hints user.
	mustExec(t, lb, carol.ID(), "有人在嗎")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "/msg") {
		t.Fatalf("idle chat notice = %+v", n)
	}
	if len(drainEvents(alice.Events())) != 0 || len(drainEvents(bob.Events())) != 0 {
		t.Fatal("idle plain text must not broadcast to other online sessions")
	}

	// 2. Alice & Bob share a table -> plain text & same-table /msg BOTH go publicly to Table.SendChat!
	mustExec(t, lb, alice.ID(), "/serv")
	_ = expectEvent[TableAttachedEvent](t, alice.Events())
	_ = expectEvent[NoticeEvent](t, alice.Events())
	mustExec(t, lb, bob.ID(), "/join Alice")
	attachedBob := expectEvent[TableAttachedEvent](t, bob.Events())

	mustExec(t, lb, alice.ID(), "早安各位")
	assertTableChatReceived(t, attachedBob.PlayerSession.Events(), "Alice", "早安各位")

	// Same-table /msg MUST be redirected to public table chat (anti-collusion), zero WhisperEvent!
	mustExec(t, lb, alice.ID(), "/msg Bob 我聽三萬")
	assertTableChatReceived(t, attachedBob.PlayerSession.Events(), "Alice", "我聽三萬")
	for _, ev := range drainEvents(bob.Events()) {
		if _, isWhisper := ev.(WhisperEvent); isWhisper {
			t.Fatalf("same-table /msg must NEVER emit private WhisperEvent: %+v", ev)
		}
	}

	// 3. Cross-table /msg and /invite work before block, and are blocked after /block.
	mustExec(t, lb, alice.ID(), "/msg Carol 來打牌嗎")
	if w := expectEvent[WhisperEvent](t, alice.Events()); !w.SelfCopy || w.To != "Carol" || w.Message != "來打牌嗎" {
		t.Fatalf("sender whisper = %+v", w)
	}
	if w := expectEvent[WhisperEvent](t, carol.Events()); w.SelfCopy || w.From != "Alice" || w.Message != "來打牌嗎" {
		t.Fatalf("receiver whisper = %+v", w)
	}

	mustExec(t, lb, alice.ID(), "/invite Carol")
	if inv := expectEvent[InviteEvent](t, carol.Events()); inv.From != "Alice" || inv.HostUsername != "Alice" {
		t.Fatalf("invite event = %+v", inv)
	}
	_ = expectEvent[NoticeEvent](t, alice.Events())

	// Idle Carol cannot /invite.
	mustExec(t, lb, carol.ID(), "/invite Alice")
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError {
		t.Fatalf("idle /invite expected error notice, got %+v", n)
	}

	// Carol blocks Alice -> /blocks lists Alice, and Alice's /msg & /invite to Carol are rejected!
	mustExec(t, lb, carol.ID(), "/block Alice")
	_ = expectEvent[NoticeEvent](t, carol.Events())
	mustExec(t, lb, carol.ID(), "/blocks")
	if bl := expectEvent[BlockListEvent](t, carol.Events()); !slices.Equal(bl.Blocked, []string{"Alice"}) {
		t.Fatalf("/blocks = %+v", bl)
	}

	mustExec(t, lb, alice.ID(), "/msg Carol 還看得到嗎")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, "黑名單") {
		t.Fatalf("blocked /msg notice = %+v", n)
	}
	mustExec(t, lb, alice.ID(), "/invite Carol")
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, "黑名單") {
		t.Fatalf("blocked /invite notice = %+v", n)
	}
	if len(drainEvents(carol.Events())) != 0 {
		t.Fatal("blocked recipient must not receive whisper or invite")
	}

	// Unblock restores normal state.
	mustExec(t, lb, carol.ID(), "/unblock Alice")
	_ = expectEvent[NoticeEvent](t, carol.Events())

	// 4. /beep off & status, /passwd prompt, /quit disconnect.
	mustExec(t, lb, carol.ID(), "/beep off")
	_ = expectEvent[NoticeEvent](t, carol.Events())
	mustExec(t, lb, carol.ID(), "/beep")
	if n := expectEvent[NoticeEvent](t, carol.Events()); n.IsError || !strings.Contains(n.Text, "關閉") {
		t.Fatalf("/beep status after off = %+v", n)
	}

	mustExec(t, lb, carol.ID(), "/passwd")
	_ = expectEvent[PasswordPromptEvent](t, carol.Events())

	mustExec(t, lb, carol.ID(), "/exit")
	if d := expectEvent[DisconnectedEvent](t, carol.Events()); d.Reason != DisconnectQuit {
		t.Fatalf("/exit disconnect = %+v", d)
	}
	assertChannelClosed(t, carol.Events())
}

func assertTableChatReceived(t *testing.T, ch <-chan table.Event, wantUser, wantMsg string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ce, ok := ev.(table.ChatEvent); ok && ce.Username == wantUser && ce.Message == wantMsg {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for table ChatEvent{Username:%q, Message:%q}", wantUser, wantMsg)
		}
	}
}
