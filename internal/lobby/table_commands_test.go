package lobby

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

type stubBot struct {
	id table.PlayerIdentity
}

func (s *stubBot) Identity() table.PlayerIdentity            { return s.id }
func (s *stubBot) Start(table.Player, table.ActionSubmitter) {}
func (s *stubBot) Stop()                                     {}

type stubBotFactory struct {
	mu    sync.Mutex
	names []string
	inUse map[string]bool
}

func newStubBotFactory(names ...string) *stubBotFactory {
	return &stubBotFactory{names: names, inUse: make(map[string]bool)}
}

func (f *stubBotFactory) AcquireBot(_ context.Context, _ string, exclude []string) (table.BotHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ex := make(map[string]bool, len(exclude))
	for _, n := range exclude {
		ex[strings.ToLower(n)] = true
	}
	for _, n := range f.names {
		low := strings.ToLower(n)
		if !f.inUse[low] && !ex[low] {
			f.inUse[low] = true
			return &stubBot{id: table.PlayerIdentity{Username: n, Balance: 20000, IsBot: true}}, nil
		}
	}
	return nil, errors.New("no available bots")
}

func (f *stubBotFactory) ReleaseBot(bot table.BotHandle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.inUse, strings.ToLower(bot.Identity().Username))
}

func TestLobby_TableLifecyclePasswordKickMuteNoteAndAutoReap(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	st.seedAccount("Carol", "password123", RolePlayer)
	if err := st.BlockUser(ctx, "Alice", "Carol"); err != nil {
		t.Fatalf("BlockUser: %v", err)
	}

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("keen-badger"),
		WithBlockChecker(st),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(1, 2) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	alice, _, err := lb.Login(ctx, "Alice", "password123", false)
	if err != nil {
		t.Fatalf("login Alice: %v", err)
	}
	bob, _, err := lb.Login(ctx, "Bob", "password123", false)
	if err != nil {
		t.Fatalf("login Bob: %v", err)
	}
	carol, _, err := lb.Login(ctx, "Carol", "password123", false)
	if err != nil {
		t.Fatalf("login Carol: %v", err)
	}

	// Pre-table /note persists into opened table.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/note 三缺一"); err != nil {
		t.Fatalf("/note: %v", err)
	}
	_ = expectEvent[NoticeEvent](t, alice.Events())

	// Open password-protected table with /open alias.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/open pass123"); err != nil {
		t.Fatalf("/open: %v", err)
	}
	attachedAlice := expectEvent[TableAttachedEvent](t, alice.Events())
	if attachedAlice.Seat != rules.Seat1 || attachedAlice.Summary.Note != "三缺一" || !attachedAlice.Summary.HasPassword {
		t.Fatalf("unexpected attachedAlice: %+v", attachedAlice)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError || !strings.Contains(n.Text, "已建立新桌") {
		t.Fatalf("open welcome notice = %+v", n)
	}

	// Already hosted -> second /serv rejected.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
		t.Fatalf("second /serv: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, "請先離開此桌") {
		t.Fatalf("second /serv notice = %+v", n)
	}

	// Bob joins with wrong password -> rejected, remains idle, seat count stays 1.
	if err := lb.ExecuteLine(ctx, bob.ID(), "/join Alice wrong"); err != nil {
		t.Fatalf("wrong password /join: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError {
		t.Fatalf("expected error notice for wrong password, got %+v", n)
	}
	if sum, err := lb.Summary(ctx); err != nil || len(sum.Tables) != 1 || sum.Tables[0].SeatedCount != 1 {
		t.Fatalf("table count after failed join = %+v, err=%v", sum, err)
	}

	// Carol blocked by Alice -> rejected by BlockChecker.
	if err := lb.ExecuteLine(ctx, carol.ID(), "/join Alice pass123"); err != nil {
		t.Fatalf("blocked /join: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, carol.Events()); !n.IsError || !strings.Contains(n.Text, "黑名單") {
		t.Fatalf("blocked /join notice = %+v", n)
	}

	// Bob joins with correct password -> Seat2!
	if err := lb.ExecuteLine(ctx, bob.ID(), "/j Alice pass123"); err != nil {
		t.Fatalf("valid /j: %v", err)
	}
	attachedBob := expectEvent[TableAttachedEvent](t, bob.Events())
	if attachedBob.Seat != rules.Seat2 || attachedBob.HostUsername != "Alice" {
		t.Fatalf("unexpected attachedBob: %+v", attachedBob)
	}

	// Non-host Bob cannot /kick, /mute, /ai, /delbot.
	for _, cmd := range []string{"/kick Alice", "/mute on", "/ai", "/delbot 2"} {
		if err := lb.ExecuteLine(ctx, bob.ID(), cmd); err != nil {
			t.Fatalf("bob %s: %v", cmd, err)
		}
		if n := expectEvent[NoticeEvent](t, bob.Events()); !n.IsError || !strings.Contains(n.Text, "只有桌長") {
			t.Fatalf("non-host %s notice = %+v", cmd, n)
		}
	}

	// Host Alice updates /note and toggles /mute on & status.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/note 快樂打牌"); err != nil {
		t.Fatalf("host /note: %v", err)
	}
	_ = expectEvent[NoticeEvent](t, alice.Events())
	if err := lb.ExecuteLine(ctx, alice.ID(), "/mute on"); err != nil {
		t.Fatalf("host /mute on: %v", err)
	}
	_ = expectEvent[NoticeEvent](t, alice.Events())
	if sum, err := lb.Summary(ctx); err != nil || !sum.Tables[0].Muted || sum.Tables[0].Note != "快樂打牌" {
		t.Fatalf("table summary after note/mute = %+v, err=%v", sum, err)
	}

	// Unconfigured AI -> /ai returns AINotConfiguredMessage ("目前未配置 AI 功能").
	if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
		t.Fatalf("host /ai without factory: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, AINotConfiguredMessage) {
		t.Fatalf("unconfigured /ai notice = %+v, want %q", n, AINotConfiguredMessage)
	}

	// Host cannot kick self; host kicks Bob -> Bob receives TableDetachedEvent.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/kick Alice"); err != nil {
		t.Fatalf("self /kick: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); !n.IsError || !strings.Contains(n.Text, "自己") {
		t.Fatalf("self /kick notice = %+v", n)
	}
	if err := lb.ExecuteLine(ctx, alice.ID(), "/kick Bob"); err != nil {
		t.Fatalf("/kick Bob: %v", err)
	}
	detachedBob := expectEvent[TableDetachedEvent](t, bob.Events())
	if detachedBob.TableID != attachedAlice.TableID {
		t.Fatalf("detachedBob = %+v", detachedBob)
	}

	// Host disconnects -> table dissolves and is auto-reaped from Lobby registry!
	if err := lb.Disconnect(ctx, alice.ID(), DisconnectClientClosed); err != nil {
		t.Fatalf("Disconnect(alice): %v", err)
	}

	// Poll briefly for async watcher reap.
	deadline := time.Now().Add(2 * time.Second)
	for {
		sum, err := lb.Summary(ctx)
		if err == nil && sum.TableCount == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for dissolved table to be reaped: %+v", sum)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLobby_BotCommandsAndHostLeaveDissolvesForMembers(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	botPool := newStubBotFactory("QKMJ0", "QKMJ1", "QKMJ2")

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("swift-crane"),
		WithBotFactory(botPool),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(3, 4) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	alice, _, err := lb.Login(ctx, "Alice", "password123", false)
	if err != nil {
		t.Fatalf("login Alice: %v", err)
	}
	bob, _, err := lb.Login(ctx, "Bob", "password123", false)
	if err != nil {
		t.Fatalf("login Bob: %v", err)
	}

	if err := lb.ExecuteLine(ctx, alice.ID(), "/serv"); err != nil {
		t.Fatalf("/serv: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, alice.Events())
	_ = expectEvent[NoticeEvent](t, alice.Events())
	if err := lb.ExecuteLine(ctx, bob.ID(), "/join Alice"); err != nil {
		t.Fatalf("/join Alice: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, bob.Events())

	// Host summons AI at Seat3 via /ai, then removes it via /delbot 3.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/ai"); err != nil {
		t.Fatalf("/ai: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError || !strings.Contains(n.Text, "QKMJ0") {
		t.Fatalf("/ai notice = %+v", n)
	}
	if err := lb.ExecuteLine(ctx, alice.ID(), "/delbot 3"); err != nil {
		t.Fatalf("/delbot 3: %v", err)
	}
	if n := expectEvent[NoticeEvent](t, alice.Events()); n.IsError {
		t.Fatalf("/delbot 3 notice = %+v", n)
	}

	// Host leaves -> Bob receives TableDetachedEvent and table vanishes; Alice gets exactly one TableDetachedEvent.
	if err := lb.ExecuteLine(ctx, alice.ID(), "/leave"); err != nil {
		t.Fatalf("host /leave: %v", err)
	}
	_ = expectEvent[TableDetachedEvent](t, alice.Events())
	_ = expectEvent[TableDetachedEvent](t, bob.Events())

	// Verify no duplicate TableDetachedEvent arrives after watcher finishes.
	time.Sleep(40 * time.Millisecond)
	for _, ev := range drainEvents(alice.Events()) {
		if _, dup := ev.(TableDetachedEvent); dup {
			t.Fatalf("unexpected duplicate TableDetachedEvent for host: %+v", ev)
		}
	}

	// Both Alice and Bob are now idle and Bob can immediately open a new table!
	if err := lb.ExecuteLine(ctx, bob.ID(), "/serv"); err != nil {
		t.Fatalf("bob /serv after host dissolved: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, bob.Events())
}

func TestLobby_TableID_BootScopedUniqueAcrossSameNodeName(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	openFirstTable := func(lb *Lobby, username string) string {
		sess, _, err := lb.Login(ctx, username, "password123", false)
		if err != nil {
			t.Fatalf("login %s: %v", username, err)
		}
		if err := lb.ExecuteLine(ctx, sess.ID(), "/serv"); err != nil {
			t.Fatalf("/serv %s: %v", username, err)
		}
		attached := expectEvent[TableAttachedEvent](t, sess.Events())
		return attached.TableID
	}

	newNodeLobby := func() *Lobby {
		st := newFakeAccountStore()
		st.seedAccount("Alice", "password123", RolePlayer)
		st.seedAccount("Bob", "password123", RolePlayer)
		lb, err := NewLobby(
			ctx,
			st,
			WithNodeName("qkmj-node-1"),
			WithRNGFactory(func() rand.Source { return rand.NewPCG(1, 2) }),
			WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		)
		if err != nil {
			t.Fatalf("NewLobby: %v", err)
		}
		return lb
	}

	lb1 := newNodeLobby()
	defer lb1.Close()
	lb2 := newNodeLobby()
	defer lb2.Close()

	id1a := openFirstTable(lb1, "Alice")
	id1b := openFirstTable(lb1, "Bob")
	id2a := openFirstTable(lb2, "Alice")

	if id1a == id2a {
		t.Fatalf("two lobbies with same NodeName produced identical TableID: %q", id1a)
	}

	extractBootID := func(tableID, wantSeq string) string {
		rest, ok := strings.CutPrefix(tableID, "qkmj-node-1-")
		if !ok {
			t.Fatalf("TableID %q missing node prefix", tableID)
		}
		bootID, ok := strings.CutSuffix(rest, "-tbl-"+wantSeq)
		if !ok {
			t.Fatalf("TableID %q missing -tbl-%s suffix", tableID, wantSeq)
		}
		if len(bootID) != 8 {
			t.Fatalf("TableID %q bootID %q length = %d, want 8", tableID, bootID, len(bootID))
		}
		for _, r := range bootID {
			if (r < 'a' || r > 'z') && (r < '2' || r > '7') {
				t.Fatalf("TableID %q bootID %q contains non-lowercase-base32 char %q", tableID, bootID, r)
			}
		}
		return bootID
	}

	boot1a := extractBootID(id1a, "1")
	boot1b := extractBootID(id1b, "2")
	boot2a := extractBootID(id2a, "1")
	if boot1a != boot1b {
		t.Fatalf("same lobby changed bootID across tables: %q vs %q", boot1a, boot1b)
	}
	if boot1a == boot2a {
		t.Fatalf("distinct lobbies collided on bootID: %q", boot1a)
	}
}
