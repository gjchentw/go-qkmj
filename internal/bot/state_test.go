package bot

import (
	"slices"
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestStateTracker_HandLifecycleAndTileAccounting(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")

	// Track seats and mute state.
	st.Apply(table.SeatJoinedEvent{
		Seat:   rules.Seat1,
		Player: table.PlayerIdentity{Username: "alice", Balance: 20000, IsBot: false},
	})
	st.Apply(table.SeatJoinedEvent{
		Seat:   rules.Seat2,
		Player: table.PlayerIdentity{Username: "QKMJ0", Balance: 20000, IsBot: true},
	})
	st.Apply(table.SeatJoinedEvent{
		Seat:   rules.Seat3,
		Player: table.PlayerIdentity{Username: "QKMJ1", Balance: 20000, IsBot: true},
	})
	if !st.IsBotUsername("QKMJ1") {
		t.Fatal("expected QKMJ1 to be recognized as bot")
	}
	if st.IsBotUsername("alice") {
		t.Fatal("expected alice not to be recognized as bot")
	}
	if st.IsBotUsername("qkmj_unseated_prefix") {
		t.Fatal("expected IsBotUsername not to guess by qkmj prefix")
	}

	lateBot := NewStateTracker(rules.Seat4, "QKMJ2")
	lateBot.ApplySummary(table.Summary{
		Muted: true,
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "alice", IsBot: false},
			{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true},
			{Seat: rules.Seat3, Username: "QKMJ1", IsBot: true},
			{Seat: rules.Seat4, Username: "QKMJ2", IsBot: true},
		},
	})
	if !lateBot.Muted() {
		t.Fatal("expected ApplySummary to sync Muted=true")
	}
	if got := lateBot.SeatedBotUsernames(); !slices.Equal(got, []string{"QKMJ0", "QKMJ1", "QKMJ2"}) {
		t.Fatalf("lateBot SeatedBotUsernames() = %v, want [QKMJ0 QKMJ1 QKMJ2]", got)
	}

	st.Apply(table.MutedChangedEvent{Muted: true, ByUsername: "alice"})
	if !st.Muted() {
		t.Fatal("expected muted to be true")
	}
	st.Apply(table.MutedChangedEvent{Muted: false, ByUsername: "alice"})
	if st.Muted() {
		t.Fatal("expected muted to be false")
	}

	// Start hand & deal 16 tiles to Seat2.
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{
		RoundWind:    rules.WindEast,
		Dealer:       rules.Seat1,
		DealerStreak: 1,
		SeatWinds: map[rules.Seat]rules.Wind{
			rules.Seat1: rules.WindEast,
			rules.Seat2: rules.WindSouth,
			rules.Seat3: rules.WindWest,
			rules.Seat4: rules.WindNorth,
		},
	}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtPublicEvent{
		DrawableRemaining: 63,
	}})

	dealt := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan5, rules.Wan5,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong4, rules.Tong5, rules.Tong6,
		rules.EastWind, rules.EastWind,
		rules.RedDragon, rules.RedDragon, rules.RedDragon,
	}
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat2, Tiles: dealt}})

	view := st.Snapshot()
	if view.RoundWind != rules.WindEast || view.SeatWind != rules.WindSouth || view.Dealer != rules.Seat1 || view.DealerStreak != 1 {
		t.Fatalf("unexpected hand header: %+v", view)
	}
	if view.DrawableRemaining != 63 {
		t.Fatalf("DrawableRemaining = %d, want 63", view.DrawableRemaining)
	}
	if len(view.Concealed) != 16 {
		t.Fatalf("len(Concealed) = %d, want 16", len(view.Concealed))
	}
	if view.VisibleCounts[rules.RedDragon] != 3 {
		t.Fatalf("VisibleCounts[RedDragon] = %d, want 3", view.VisibleCounts[rules.RedDragon])
	}

	// Draw flower (must NOT enter Concealed) then supplement non-flower tile.
	st.Apply(table.RulesEvent{Event: rules.TileDrawnPublicEvent{Seat: rules.Seat2, DrawableRemaining: 62}})
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.FlowerSpring}})
	st.Apply(table.RulesEvent{Event: rules.FlowerExposedEvent{Seat: rules.Seat2, Flower: rules.FlowerSpring, DrawableRemaining: 62}})
	st.Apply(table.RulesEvent{Event: rules.TileDrawnPublicEvent{Seat: rules.Seat2, DrawableRemaining: 61, IsSupplement: true}})
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.WhiteDragon, IsSupplement: true}})

	view = st.Snapshot()
	if len(view.Concealed) != 17 {
		t.Fatalf("after flower + supplement len(Concealed) = %d, want 17", len(view.Concealed))
	}
	if view.LastDrawn != rules.WhiteDragon {
		t.Fatalf("LastDrawn = %v, want WhiteDragon", view.LastDrawn)
	}
	if len(view.OwnFlowers) != 1 || view.OwnFlowers[0] != rules.FlowerSpring {
		t.Fatalf("OwnFlowers = %v, want [FlowerSpring]", view.OwnFlowers)
	}

	// Self discard WhiteDragon.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.WhiteDragon}})
	view = st.Snapshot()
	if len(view.Concealed) != 16 {
		t.Fatalf("after discard len(Concealed) = %d, want 16", len(view.Concealed))
	}
	if view.VisibleCounts[rules.WhiteDragon] != 1 {
		t.Fatalf("VisibleCounts[WhiteDragon] = %d, want 1", view.VisibleCounts[rules.WhiteDragon])
	}
	if len(view.River) != 1 || view.River[0].Tile != rules.WhiteDragon {
		t.Fatalf("River = %+v, want [Seat2 WhiteDragon]", view.River)
	}
}

func TestStateTracker_MeldsConcealedKongAddedKongAndOpponentVisibility(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{
		RoundWind: rules.WindEast,
		Dealer:    rules.Seat1,
		SeatWinds: map[rules.Seat]rules.Wind{
			rules.Seat1: rules.WindEast,
			rules.Seat2: rules.WindSouth,
			rules.Seat3: rules.WindWest,
			rules.Seat4: rules.WindNorth,
		},
	}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{
		Seat: rules.Seat2,
		Tiles: []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Suo5, rules.Suo5,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong4, rules.Tong5, rules.Tong6,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
		},
	}})

	// Opponent Seat1 discards Suo5, Seat2 claims Pong -> removes 2 Suo5 from Concealed, pops River.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Suo5}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat2,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldPong,
			Tiles:    []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5},
			FromSeat: rules.Seat1,
		},
		RemovedFromRiver: true,
	}})

	view := st.Snapshot()
	if len(view.River) != 0 {
		t.Fatalf("expected claimed tile popped from river, got %+v", view.River)
	}
	if len(view.OwnMelds) != 1 || view.OwnMelds[0].Kind != rules.MeldPong {
		t.Fatalf("OwnMelds = %+v, want 1 pong", view.OwnMelds)
	}
	if view.VisibleCounts[rules.Suo5] != 3 {
		t.Fatalf("VisibleCounts[Suo5] = %d, want 3", view.VisibleCounts[rules.Suo5])
	}
	if slices.Contains(view.Concealed, rules.Suo5) {
		t.Fatalf("expected Suo5 removed from concealed, got %v", view.Concealed)
	}

	// Seat2 draws 4th Suo5 and declares AddedKong -> upgrades Pong to AddedKong (still 1 meld).
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Suo5}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat2,
		Meld: rules.PublicMeld{
			Kind:  rules.MeldAddedKong,
			Tiles: []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5, rules.Suo5},
		},
	}})
	view = st.Snapshot()
	if len(view.OwnMelds) != 1 || view.OwnMelds[0].Kind != rules.MeldAddedKong {
		t.Fatalf("expected Pong upgraded to AddedKong, got %+v", view.OwnMelds)
	}
	if view.VisibleCounts[rules.Suo5] != 4 {
		t.Fatalf("VisibleCounts[Suo5] = %d, want 4", view.VisibleCounts[rules.Suo5])
	}

	// Seat2 declares ConcealedKong on Wan1: public MeldDeclaredEvent masks Tiles,
	// so RecordSelfConcealedKong records the face before/alongside the masked event.
	st.RecordSelfConcealedKong(rules.Wan1)
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat2,
		Meld: rules.PublicMeld{Kind: rules.MeldConcealedKong},
	}})
	view = st.Snapshot()
	if len(view.OwnMelds) != 2 || view.OwnMelds[1].Kind != rules.MeldConcealedKong {
		t.Fatalf("expected 2nd meld ConcealedKong, got %+v", view.OwnMelds)
	}
	if slices.Contains(view.Concealed, rules.Wan1) {
		t.Fatalf("expected all 4 Wan1 removed from concealed, got %v", view.Concealed)
	}

	// Opponent Seat3 discards Wan9, Opponent Seat4 claims Pong -> VisibleCounts[Wan9] = 3.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat3, Tile: rules.Wan9}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat4,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldPong,
			Tiles:    []rules.Tile{rules.Wan9, rules.Wan9, rules.Wan9},
			FromSeat: rules.Seat3,
		},
		RemovedFromRiver: true,
	}})
	view = st.Snapshot()
	if view.VisibleCounts[rules.Wan9] != 3 {
		t.Fatalf("VisibleCounts[Wan9] = %d, want 3", view.VisibleCounts[rules.Wan9])
	}

	// Opponent Riichi & self PassedWin tracking.
	st.Apply(table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat3}})
	st.Apply(table.RulesEvent{Event: rules.PassedWinChangedEvent{Seat: rules.Seat2, Passed: true}})
	view = st.Snapshot()
	if !view.OpponentRiichi[rules.Seat3] {
		t.Fatal("expected Seat3 opponent riichi to be recorded")
	}
	if !view.PassedWin {
		t.Fatal("expected self PassedWin to be true")
	}
}

func TestStateTracker_SeatLeaveAbortAndPingPongProtocol(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat1, Player: table.PlayerIdentity{Username: "alice", IsBot: false}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat3, Player: table.PlayerIdentity{Username: "QKMJ1", IsBot: true}})

	// Self riichi and ready clearing.
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	st.Apply(table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat2}})
	if !st.Snapshot().SelfRiichi {
		t.Fatal("expected SelfRiichi=true")
	}
	// While SelfRiichi is active, Table Actor owns auto-play; tracker MUST NOT arm awaitDraw or awaitDisc.
	st.Apply(table.RulesEvent{Event: rules.TurnChangedEvent{Seat: rules.Seat2, WaitingForDraw: true}})
	st.Apply(table.RulesEvent{Event: rules.DrawPromptEvent{Seat: rules.Seat2}})
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Wan5}})
	if st.awaitDraw || st.awaitDisc {
		t.Fatalf("SelfRiichi must suppress awaitDraw/awaitDisc, got awaitDraw=%v awaitDisc=%v", st.awaitDraw, st.awaitDisc)
	}
	st.Apply(table.RulesEvent{Event: rules.WaitReadyEvent{}})
	if !st.awaitReady {
		t.Fatal("expected awaitReady=true after WaitReadyEvent")
	}
	st.Apply(table.RulesEvent{Event: rules.PlayerReadyEvent{Seat: rules.Seat2}})
	if st.awaitReady {
		t.Fatal("expected awaitReady=false after own PlayerReadyEvent")
	}

	// MatchAbortedEvent resets hand state.
	st.Apply(table.RulesEvent{Event: rules.MatchAbortedEvent{}})
	if st.Snapshot().SelfRiichi {
		t.Fatal("expected MatchAbortedEvent to reset SelfRiichi")
	}

	// NextSeatedBotSeat edge cases.
	if got := st.NextSeatedBotSeat(rules.SeatUnknown); got != rules.SeatUnknown {
		t.Fatalf("NextSeatedBotSeat(unknown) = %v, want SeatUnknown", got)
	}
	if got := st.NextSeatedBotSeat(rules.Seat2); got != rules.Seat3 {
		t.Fatalf("NextSeatedBotSeat(Seat2) = %v, want Seat3", got)
	}

	// Ping-pong skit alternation for maxChain > 3 (tests lines 1, 2, 3, 4 and skit window cap).
	origin := NewStateTracker(rules.Seat2, "QKMJ0")
	partner := NewStateTracker(rules.Seat3, "QKMJ1")
	for _, tr := range []*StateTracker{origin, partner} {
		tr.Apply(table.SeatJoinedEvent{Seat: rules.Seat2, Player: table.PlayerIdentity{Username: "QKMJ0", IsBot: true}})
		tr.Apply(table.SeatJoinedEvent{Seat: rules.Seat3, Player: table.PlayerIdentity{Username: "QKMJ1", IsBot: true}})
	}

	line1 := table.ChatEvent{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true, Message: "第一句"}
	origin.Apply(line1)
	partner.Apply(line1)
	if _, ok := partner.ShouldReplyToBotChat(line1, 1); ok {
		t.Fatal("maxChain=1 must disallow reply")
	}
	if _, ok := origin.ShouldReplyToBotChat(line1, 5); ok {
		t.Fatal("origin must not reply to its own chat")
	}
	if bypass, ok := partner.ShouldReplyToBotChat(line1, 5); !ok || bypass {
		t.Fatalf("partner line1 reply = (%v, %v), want (false, true)", bypass, ok)
	}

	line2 := table.ChatEvent{Seat: rules.Seat3, Username: "QKMJ1", IsBot: true, Message: "第二句"}
	origin.Apply(line2)
	partner.Apply(line2)
	if bypass, ok := origin.ShouldReplyToBotChat(line2, 5); !ok || !bypass {
		t.Fatalf("origin line2 reply = (%v, %v), want (true, true)", bypass, ok)
	}

	line3 := table.ChatEvent{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true, Message: "第三句"}
	origin.Apply(line3)
	partner.Apply(line3)
	if bypass, ok := partner.ShouldReplyToBotChat(line3, 5); !ok || bypass {
		t.Fatalf("partner line3 reply (maxChain=5) = (%v, %v), want (false, true)", bypass, ok)
	}

	line4 := table.ChatEvent{Seat: rules.Seat3, Username: "QKMJ1", IsBot: true, Message: "第四句"}
	origin.Apply(line4)
	partner.Apply(line4)
	if bypass, ok := origin.ShouldReplyToBotChat(line4, 5); !ok || !bypass {
		t.Fatalf("origin line4 reply (maxChain=5) = (%v, %v), want (true, true)", bypass, ok)
	}
	if len(origin.SkitLines()) > maxSkitWindowLines {
		t.Fatalf("SkitLines len = %d exceeds cap %d", len(origin.SkitLines()), maxSkitWindowLines)
	}

	// SeatLeftEvent removes QKMJ1 from seated bots.
	st.Apply(table.SeatLeftEvent{Seat: rules.Seat3})
	if st.IsBotUsername("QKMJ1") {
		t.Fatal("expected QKMJ1 removed after SeatLeftEvent")
	}
	if got := st.NextSeatedBotSeat(rules.Seat2); got != rules.SeatUnknown {
		t.Fatalf("NextSeatedBotSeat with no other bot = %v, want SeatUnknown", got)
	}
	if st.IsBotUsername("   ") {
		t.Fatal("blank username must not be treated as bot")
	}
}

func TestStateTracker_PublicTimelineTableSnapshotAndConcealedKongMasking(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat1, Player: table.PlayerIdentity{Username: "alice_secret", IsBot: false}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat2, Player: table.PlayerIdentity{Username: "QKMJ0", IsBot: true}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat3, Player: table.PlayerIdentity{Username: "QKMJ1", IsBot: true}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat4, Player: table.PlayerIdentity{Username: "QKMJ2", IsBot: true}})
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})

	// Flower burst on Seat1 (3 flowers): should coalesce into a single Seat1 flower entry (>= 2 flowers).
	st.Apply(table.RulesEvent{Event: rules.FlowerExposedEvent{Seat: rules.Seat1, Flower: rules.FlowerSpring, DrawableRemaining: 63}})
	st.Apply(table.RulesEvent{Event: rules.FlowerExposedEvent{Seat: rules.Seat1, Flower: rules.FlowerSummer, DrawableRemaining: 62}})
	st.Apply(table.RulesEvent{Event: rules.FlowerExposedEvent{Seat: rules.Seat1, Flower: rules.FlowerAutumn, DrawableRemaining: 61}})
	if flowerEvents := st.RecentPublicEvents(); len(flowerEvents) != 1 || flowerEvents[0] != "莊家（上家）補花（累計 3 花）" {
		t.Fatalf("coalesced flower events = %v, want [莊家（上家）補花（累計 3 花）]", flowerEvents)
	}

	// Opponent Seat1 Pong RedDragon, then Chow Wan2-3-4 (2 melds total).
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat1,
		Meld: rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon}},
	}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat1,
		Meld: rules.PublicMeld{Kind: rules.MeldChow, Tiles: []rules.Tile{rules.Wan2, rules.Wan3, rules.Wan4}},
	}})

	// Self ConcealedKong (even if tiles are populated or recorded via RecordSelfConcealedKong):
	// public timeline MUST NEVER reveal the tile face (e.g. 白板).
	st.RecordSelfConcealedKong(rules.WhiteDragon)
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat2,
		Meld: rules.PublicMeld{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.WhiteDragon, rules.WhiteDragon, rules.WhiteDragon, rules.WhiteDragon}},
	}})
	if ckEvents := strings.Join(st.RecentPublicEvents(), "\n"); !strings.Contains(ckEvents, "暗槓") || strings.Contains(ckEvents, "白板") {
		t.Fatalf("RecentPublicEvents concealed kong masking failed:\n%s", ckEvents)
	}

	// Opponent Seat3 AddedKong & Seat4 TianTing Riichi + extra melds to verify 3-event cap.
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat3,
		Meld: rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5}},
	}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat3,
		Meld: rules.PublicMeld{Kind: rules.MeldAddedKong, Tiles: []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5, rules.Suo5}},
	}})
	st.Apply(table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat4, IsTianTing: true}})

	// Add 8 discards so River pace is 第 3 輪.
	for range 8 {
		st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat3, Tile: rules.Tong1}})
	}

	events := st.RecentPublicEvents()
	if len(events) != 3 {
		t.Fatalf("len(RecentPublicEvents()) = %d, want 3; events=%v", len(events), events)
	}
	joined := strings.Join(events, "\n")
	if strings.Contains(joined, "白板") || strings.Contains(joined, "alice_secret") {
		t.Fatalf("RecentPublicEvents leaked concealed kong face or username:\n%s", joined)
	}
	if nonTaiwanMahjongExpr.MatchString(joined) {
		t.Fatalf("RecentPublicEvents contained non-Taiwanese Mahjong term:\n%s", joined)
	}
	for _, want := range []string{"碰了五索", "加槓五索", "對家", "宣告天聽"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("RecentPublicEvents missing %q:\n%s", want, joined)
		}
	}

	// TablePublicSnapshot summarizes turn pace, multi-meld, multi-flower, and riichi with relative roles only.
	snap := st.TablePublicSnapshot()
	if strings.Contains(snap, "alice_secret") || strings.Contains(snap, "白板") {
		t.Fatalf("TablePublicSnapshot leaked username or concealed face: %q", snap)
	}
	if nonTaiwanMahjongExpr.MatchString(snap) {
		t.Fatalf("TablePublicSnapshot contained non-Taiwanese Mahjong term: %q", snap)
	}
	for _, want := range []string{"第 3 輪", "莊家（上家）已吃碰槓 2 組", "莊家（上家）3 花", "對家聽牌中"} {
		if !strings.Contains(snap, want) {
			t.Fatalf("TablePublicSnapshot missing %q: %q", want, snap)
		}
	}

	// HandStartedEvent clears current-hand timeline.
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat2}})
	if got := st.RecentPublicEvents(); len(got) != 0 {
		t.Fatalf("expected HandStartedEvent to clear RecentPublicEvents, got %v", got)
	}
}

func TestStateTracker_MatchStandingAndRecentAIMemoryLifecycle(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat1, Player: table.PlayerIdentity{Username: "human_alice", IsBot: false}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat2, Player: table.PlayerIdentity{Username: "QKMJ0", IsBot: true}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat3, Player: table.PlayerIdentity{Username: "QKMJ1", IsBot: true}})
	st.Apply(table.SeatJoinedEvent{Seat: rules.Seat4, Player: table.PlayerIdentity{Username: "QKMJ2", IsBot: true}})

	st.Apply(table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	if got := st.MatchStandingSummary(); got != "" {
		t.Fatalf("expected empty MatchStandingSummary before any hand completes, got %q", got)
	}

	// Hand 1: Seat4 (對家) wins off Seat2 (self) discard.
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat4,
			WinKind:  rules.WinDiscard,
			WinTile:  rules.Wan5,
			Payer:    rules.Seat2,
			TotalFan: 3,
			Deltas:   map[rules.Seat]int{rules.Seat4: 800, rules.Seat2: -800},
		},
	}})

	// AI chat lines + human chat (human chat MUST NOT enter RecentBanter).
	st.Apply(table.ChatEvent{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true, Message: "這張放得太痛了"})
	st.Apply(table.ChatEvent{Seat: rules.Seat1, Username: "human_alice", IsBot: false, Message: "哈哈抓到了"})
	st.Apply(table.ChatEvent{Seat: rules.Seat3, Username: "QKMJ1", IsBot: true, Message: "對家這把節奏超快"})

	// Hand 2: Seat4 wins again off Seat2 discard (win streak 2, self deal-in streak 2).
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat2}})
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat4,
			WinKind:  rules.WinDiscard,
			WinTile:  rules.RedDragon,
			Payer:    rules.Seat2,
			TotalFan: 5,
			Deltas:   map[rules.Seat]int{rules.Seat4: 1200, rules.Seat2: -1200},
		},
	}})

	standing := st.MatchStandingSummary()
	if strings.Contains(standing, "human_alice") {
		t.Fatalf("MatchStandingSummary leaked human username: %q", standing)
	}
	for _, want := range []string{"本將已打 2 局", "對家連胡 2 把", "自己連放 2 槍", "領先：對家（+2000）", "落後：自己（-2000，放槍 2 次）"} {
		if !strings.Contains(standing, want) {
			t.Fatalf("MatchStandingSummary missing %q: %q", want, standing)
		}
	}

	// RecentBanter persists across hands & human chat, caps at 4, and excludes human messages.
	for i := range 6 {
		st.Apply(table.ChatEvent{
			Seat:     rules.Seat4,
			Username: "QKMJ2",
			IsBot:    true,
			Message:  []string{"第3句", "第4句", "第5句", "第6句", "第7句", "第8句"}[i],
		})
	}
	mem := st.RecentBanter()
	if len(mem) != 4 {
		t.Fatalf("len(RecentBanter()) = %d, want 4; mem=%+v", len(mem), mem)
	}
	for _, line := range mem {
		if strings.Contains(line.Text, "哈哈抓到了") {
			t.Fatalf("human chat must never enter RecentBanter: %+v", mem)
		}
	}
	if mem[0].Text != "第5句" || mem[3].Text != "第8句" {
		t.Fatalf("RecentBanter ring window = [%q..%q], want [第5句..第8句]", mem[0].Text, mem[3].Text)
	}

	// Draw interrupts win streak, and MatchStartedEvent resets both match standing and AI memory.
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{Reason: rules.HandEndExhausted}})
	if strings.Contains(st.MatchStandingSummary(), "連胡") {
		t.Fatalf("expected draw to reset win streak: %q", st.MatchStandingSummary())
	}
	st.Apply(table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	if st.MatchStandingSummary() != "" || len(st.RecentBanter()) != 0 {
		t.Fatalf("expected MatchStartedEvent to reset standing and AI memory, got standing=%q mem=%v", st.MatchStandingSummary(), st.RecentBanter())
	}
}

func TestStateTracker_JustClaimedTileLifecycle(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ1")
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{
		RoundWind: rules.WindEast,
		Dealer:    rules.Seat1,
	}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{
		Seat: rules.Seat2,
		Tiles: []rules.Tile{
			rules.Wan3, rules.Wan4, rules.Wan5,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong5, rules.Tong5,
			rules.EastWind, rules.EastWind,
			rules.RedDragon, rules.RedDragon, rules.RedDragon,
			rules.Wan8, rules.Suo9, rules.Tong1,
		},
	}})

	if got := st.Snapshot().JustClaimedTile; got != rules.TileInvalid {
		t.Fatalf("initial JustClaimedTile = %v, want TileInvalid", got)
	}

	// Opponent discards Wan4, bot chows Wan4 -> JustClaimedTile set to Wan4.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Wan4}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat2,
		RemovedFromRiver: true,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldChow,
			Tiles:    []rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5},
			FromSeat: rules.Seat1,
		},
	}})
	if got := st.Snapshot().JustClaimedTile; got != rules.Wan4 {
		t.Fatalf("after self chow JustClaimedTile = %v, want %v", got, rules.Wan4)
	}

	// Self discard clears JustClaimedTile.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.Tong1}})
	if got := st.Snapshot().JustClaimedTile; got != rules.TileInvalid {
		t.Fatalf("after self discard JustClaimedTile = %v, want TileInvalid", got)
	}

	// Opponent discards Tong5, bot pongs Tong5 -> JustClaimedTile set to Tong5.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat3, Tile: rules.Tong5}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat2,
		RemovedFromRiver: true,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldPong,
			Tiles:    []rules.Tile{rules.Tong5, rules.Tong5, rules.Tong5},
			FromSeat: rules.Seat3,
		},
	}})
	if got := st.Snapshot().JustClaimedTile; got != rules.Tong5 {
		t.Fatalf("after self pong JustClaimedTile = %v, want %v", got, rules.Tong5)
	}

	// Self draw clears JustClaimedTile.
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Wan9}})
	if got := st.Snapshot().JustClaimedTile; got != rules.TileInvalid {
		t.Fatalf("after self draw JustClaimedTile = %v, want TileInvalid", got)
	}

	// Exposed kong (draws replacement next) must NOT set JustClaimedTile.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat4, Tile: rules.RedDragon}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat2,
		RemovedFromRiver: true,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldExposedKong,
			Tiles:    []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon, rules.RedDragon},
			FromSeat: rules.Seat4,
		},
	}})
	if got := st.Snapshot().JustClaimedTile; got != rules.TileInvalid {
		t.Fatalf("after self exposed kong JustClaimedTile = %v, want TileInvalid", got)
	}

	// Opponent meld does not affect bot's JustClaimedTile.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Suo5}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat3,
		RemovedFromRiver: true,
		Meld: rules.PublicMeld{
			Kind:     rules.MeldPong,
			Tiles:    []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5},
			FromSeat: rules.Seat1,
		},
	}})
	if got := st.Snapshot().JustClaimedTile; got != rules.TileInvalid {
		t.Fatalf("after opponent meld JustClaimedTile = %v, want TileInvalid", got)
	}
}

func TestStateTracker_IsDesignatedAllPayLoser(t *testing.T) {
	t.Parallel()

	summary := table.Summary{
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Human", IsBot: false},
			{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true},
			{Seat: rules.Seat3, Username: "QKMJ1", IsBot: true},
			{Seat: rules.Seat4, Username: "QKMJ2", IsBot: true},
		},
	}

	bots := []*StateTracker{
		NewStateTracker(rules.Seat2, "QKMJ0"),
		NewStateTracker(rules.Seat3, "QKMJ1"),
		NewStateTracker(rules.Seat4, "QKMJ2"),
	}
	for _, b := range bots {
		b.ApplySummary(summary)
	}

	// Across multiple hands when Seat1 (human) self-draws, exactly 1 of the 3 paying bots is designated.
	for hand := range 6 {
		for _, b := range bots {
			b.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
		}
		designatedCount := 0
		for _, b := range bots {
			if b.IsDesignatedAllPayLoser(rules.Seat1) {
				designatedCount++
			}
		}
		if designatedCount != 1 {
			t.Fatalf("hand %d: designated all-pay losers = %d, want exactly 1", hand, designatedCount)
		}
	}

	// When Seat2 (bot) self-draws, Seat2 is NEVER designated as a loser, and exactly 1 of Seat3/Seat4 is.
	if bots[0].IsDesignatedAllPayLoser(rules.Seat2) {
		t.Fatal("winner bot must never be designated as all-pay loser")
	}
	otherCount := 0
	for _, b := range bots[1:] {
		if b.IsDesignatedAllPayLoser(rules.Seat2) {
			otherCount++
		}
	}
	if otherCount != 1 {
		t.Fatalf("when bot Seat2 wins, designated other paying bots = %d, want 1", otherCount)
	}

	// Fallback when summary has not populated seated bots: any non-winner seat returns true, winner returns false.
	uninitialized := NewStateTracker(rules.Seat2, "QKMJ0")
	if !uninitialized.IsDesignatedAllPayLoser(rules.Seat1) {
		t.Fatal("uninitialized tracker should fall back to true for non-winner")
	}
	if uninitialized.IsDesignatedAllPayLoser(rules.Seat2) {
		t.Fatal("uninitialized tracker must return false for winner")
	}
}
