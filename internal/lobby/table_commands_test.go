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

func TestLobby_VIPStakes_ServJoinBotExemptionAndFreshExp(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("IronHost", "password123", RolePlayer)
	st.setExp("IronHost", 10000)
	st.setVIPLevel("IronHost", rules.VIPLevelIron) // Lv2 鐵卡: cap 1000/500
	st.seedAccount("GeneralP", "password123", RolePlayer)
	st.setExp("GeneralP", 5000) // Exp meets Tin, but persisted VIPLevel is still General (balance not met)
	st.seedAccount("TinP", "password123", RolePlayer)
	st.setExp("TinP", 5000)
	st.setVIPLevel("TinP", rules.VIPLevelTin) // Lv1 錫卡: join cap 1000/500
	st.seedAccount("AdminP", "password123", RoleAdmin)

	botFactory := newStubBotFactory("QKMJ0")
	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("vip-node"),
		WithBotFactory(botFactory),
		WithRNGFactory(func() rand.Source { return rand.NewPCG(9, 10) }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	mustLogin := func(name string) *ClientSession {
		t.Helper()
		s, _, err := lb.Login(ctx, name, "password123", false)
		if err != nil {
			t.Fatalf("Login(%s): %v", name, err)
		}
		return s
	}
	iron := mustLogin("IronHost")
	gen := mustLogin("GeneralP")
	tin := mustLogin("TinP")
	adm := mustLogin("AdminP")

	// 1. General player (even with Exp=5000 but persisted VIPLevel=General) rejected for invalid/below-min/above-cap stakes.
	for _, cmd := range []string{"/serv bad/stakes", "/serv 400 200", "/serv 600/300"} {
		if err := lb.ExecuteLine(ctx, gen.ID(), cmd); err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		notice := expectEvent[NoticeEvent](t, gen.Events())
		if !notice.IsError {
			t.Fatalf("%s expected error notice, got %+v", cmd, notice)
		}
	}

	// 2. Iron VIP opens 1000/500 password table using slash syntax; verify summary, notice, /free, and /stat.
	if err := lb.ExecuteLine(ctx, iron.ID(), "/serv 1000/500 pw1"); err != nil {
		t.Fatalf("IronHost /serv: %v", err)
	}
	attached := expectEvent[TableAttachedEvent](t, iron.Events())
	if attached.Summary.Base != 1000 || attached.Summary.PerFan != 500 || !attached.Summary.HasPassword {
		t.Fatalf("Summary = %+v, want 1000/500 passworded", attached.Summary)
	}
	openNotice := expectEvent[NoticeEvent](t, iron.Events())
	if openNotice.IsError || !strings.Contains(openNotice.Text, "開桌: 底/台 1000/500") {
		t.Fatalf("open notice = %+v", openNotice)
	}

	if err := lb.ExecuteLine(ctx, gen.ID(), "/free"); err != nil {
		t.Fatalf("/free: %v", err)
	}
	tl := expectEvent[TableListEvent](t, gen.Events())
	if len(tl.Tables) != 1 || tl.Tables[0].Base != 1000 || tl.Tables[0].PerFan != 500 {
		t.Fatalf("/free listings = %+v, want Base=1000 PerFan=500", tl.Tables)
	}

	if err := lb.ExecuteLine(ctx, gen.ID(), "/stat IronHost"); err != nil {
		t.Fatalf("/stat IronHost: %v", err)
	}
	stat := expectEvent[StatEvent](t, gen.Events())
	if stat.Account.Exp != 10000 || stat.Account.VIPLevel != rules.VIPLevelIron || !stat.Online || stat.HostUsername != "IronHost" {
		t.Fatalf("StatEvent = %+v, want Exp=10000 VIPLevel=Iron Online=true HostUsername=IronHost", stat)
	}

	// 3. Persisted Level 0 player (even with Exp=5000) is denied from joining 1000/500 table.
	if err := lb.ExecuteLine(ctx, gen.ID(), "/join IronHost pw1"); err != nil {
		t.Fatalf("GeneralP /join: %v", err)
	}
	denyNotice := expectEvent[NoticeEvent](t, gen.Events())
	if !denyNotice.IsError || !strings.Contains(denyNotice.Text, "你的等級不夠") {
		t.Fatalf("GeneralP join notice = %+v, want level denied", denyNotice)
	}

	// 4. Level 1 Tin player CAN join 1000/500 (next tier Iron cap).
	if err := lb.ExecuteLine(ctx, tin.ID(), "/join IronHost pw1"); err != nil {
		t.Fatalf("TinP /join: %v", err)
	}
	tinAttached := expectEvent[TableAttachedEvent](t, tin.Events())
	if tinAttached.Summary.Base != 1000 || tinAttached.Summary.PerFan != 500 {
		t.Fatalf("TinP joined summary = %+v", tinAttached.Summary)
	}

	// 5. RoleAdmin (Exp=0) CAN join 1000/500, and host CAN summon /ai bot on 1000/500 table.
	if err := lb.ExecuteLine(ctx, adm.ID(), "/join IronHost pw1"); err != nil {
		t.Fatalf("AdminP /join: %v", err)
	}
	_ = expectEvent[TableAttachedEvent](t, adm.Events())

	if err := lb.ExecuteLine(ctx, iron.ID(), "/ai"); err != nil {
		t.Fatalf("IronHost /ai: %v", err)
	}
	aiNotice := expectEvent[NoticeEvent](t, iron.Events())
	if aiNotice.IsError {
		t.Fatalf("/ai on high-stakes table failed: %+v", aiNotice)
	}

	// 6. Fresh VIPLevel refresh without re-login: GeneralP promotes to Tin in store and immediately serves 600/300.
	st.setVIPLevel("GeneralP", rules.VIPLevelTin)
	if err := lb.ExecuteLine(ctx, gen.ID(), "/serv 600 300"); err != nil {
		t.Fatalf("GeneralP /serv 600 300 after level refresh: %v", err)
	}
	genAttached := expectEvent[TableAttachedEvent](t, gen.Events())
	if genAttached.Summary.Base != 600 || genAttached.Summary.PerFan != 300 {
		t.Fatalf("GeneralP fresh-level /serv summary = %+v, want 600/300", genAttached.Summary)
	}
	_ = expectEvent[NoticeEvent](t, gen.Events())
}

type stubLobbyBotReliefGranter struct {
	outcome table.BotReliefOutcome
}

func (g *stubLobbyBotReliefGranter) GrantBotRelief(_ context.Context, _ string) (table.BotReliefOutcome, error) {
	return g.outcome, nil
}

func TestLobby_WithBotReliefGranter_ForwardsToTable(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st := newFakeAccountStore()
	if _, err := NewLobby(ctx, st, WithBotReliefGranter(nil)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WithBotReliefGranter(nil) err = %v, want ErrInvalidConfig", err)
	}

	st.seedAccount("HostRelief", "pass1234", RolePlayer)
	granter := &stubLobbyBotReliefGranter{
		outcome: table.BotReliefOutcome{
			Username:      "QKMJ0",
			OldBalance:    -4000,
			NewBalance:    20000,
			ReliefGranted: true,
		},
	}
	lb, err := NewLobby(
		ctx,
		st,
		WithBotFactory(newStubBotFactory("QKMJ0")),
		WithBotReliefGranter(granter),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	host, _, err := lb.Login(ctx, "HostRelief", "pass1234", false)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := lb.ExecuteLine(ctx, host.ID(), "/serv"); err != nil {
		t.Fatalf("/serv: %v", err)
	}
	attached := expectEvent[TableAttachedEvent](t, host.Events())
	_ = expectEvent[NoticeEvent](t, host.Events())

	if err := lb.ExecuteLine(ctx, host.ID(), "/ai"); err != nil {
		t.Fatalf("/ai: %v", err)
	}
	_ = expectEvent[NoticeEvent](t, host.Events())

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-attached.PlayerSession.Events():
			if relief, ok := ev.(table.BotReliefEvent); ok {
				if relief.Username != "QKMJ0" || relief.NewBalance != 20000 {
					t.Fatalf("BotReliefEvent = %+v, want QKMJ0 20000", relief)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for forwarded table.BotReliefEvent")
		}
	}
}
