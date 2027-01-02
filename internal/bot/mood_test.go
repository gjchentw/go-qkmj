package bot

import (
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestMoodLevelAndScoreClassification(t *testing.T) {
	t.Parallel()

	levelTests := []struct {
		name      string
		level     MoodLevel
		wantValid bool
		wantStr   string
		wantLabel string
	}{
		{name: "unset zero value", level: MoodUnset, wantValid: false, wantStr: "unset", wantLabel: ""},
		{name: "down", level: MoodDown, wantValid: true, wantStr: "down", wantLabel: "低迷受挫"},
		{name: "tense", level: MoodTense, wantValid: true, wantStr: "tense", wantLabel: "緊繃微悶"},
		{name: "neutral", level: MoodNeutral, wantValid: true, wantStr: "neutral", wantLabel: "平穩觀望"},
		{name: "upbeat", level: MoodUpbeat, wantValid: true, wantStr: "upbeat", wantLabel: "順手升溫"},
		{name: "hyped", level: MoodHyped, wantValid: true, wantStr: "hyped", wantLabel: "手感火熱"},
		{name: "out of range", level: MoodLevel(99), wantValid: false, wantStr: "unset", wantLabel: ""},
	}
	for _, tt := range levelTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.level.Valid(); got != tt.wantValid {
				t.Fatalf("Valid() = %v, want %v", got, tt.wantValid)
			}
			if got := tt.level.String(); got != tt.wantStr {
				t.Fatalf("String() = %q, want %q", got, tt.wantStr)
			}
			if got := tt.level.Label(); got != tt.wantLabel {
				t.Fatalf("Label() = %q, want %q", got, tt.wantLabel)
			}
		})
	}

	scoreTests := []struct {
		score int
		want  MoodLevel
	}{
		{-100, MoodDown},
		{-35, MoodDown},
		{-34, MoodTense},
		{-15, MoodTense},
		{-14, MoodNeutral},
		{0, MoodNeutral},
		{14, MoodNeutral},
		{15, MoodUpbeat},
		{44, MoodUpbeat},
		{45, MoodHyped},
		{100, MoodHyped},
	}
	for _, tt := range scoreTests {
		if got := moodLevelForScore(tt.score); got != tt.want {
			t.Fatalf("moodLevelForScore(%d) = %v, want %v", tt.score, got, tt.want)
		}
	}

	if (MoodSnapshot{}).Valid() {
		t.Fatal("zero MoodSnapshot must not be Valid()")
	}
	if !(MoodSnapshot{Level: MoodUpbeat, Score: 25}).Valid() {
		t.Fatal("MoodSnapshot with MoodUpbeat must be Valid()")
	}
}

func TestStateTracker_MoodDrawProgressionAndDryStreak(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{
		RoundWind: rules.WindEast,
		Dealer:    rules.Seat1,
		SeatWinds: map[rules.Seat]rules.Wind{rules.Seat2: rules.WindSouth},
	}})

	// Start with a 16-tile hand at shanten 2:
	// Melds: Wan1-2-3, Suo2-3-4, Tong7-8-9 (3 groups), Pair: Wan5-5, Taatsu: Wan7-8, Isolated: Suo7, East, North.
	startHand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong7, rules.Tong8, rules.Tong9,
		rules.Wan5, rules.Wan5,
		rules.Wan7, rules.Wan8, rules.Suo7, rules.EastWind, rules.NorthWind,
	}
	st.Apply(table.RulesEvent{Event: rules.HandDealtPublicEvent{DrawableRemaining: 64}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat2, Tiles: startHand}})

	// Draw 1: Wan9 completes 4th meld Wan7-8-9 (shanten drops 2 -> 1). Single improvement raises mood.
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Wan9}})
	snap1 := st.MoodSnapshot()
	if !snap1.Valid() || snap1.Delta <= 0 || snap1.Score <= 0 {
		t.Fatalf("expected positive mood delta after first shanten improvement, got %+v", snap1)
	}
	if nonTaiwanMahjongExpr.MatchString(snap1.Trend + snap1.Reason) {
		t.Fatalf("mood text contains non-Taiwan Mahjong term: %+v", snap1)
	}
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.NorthWind}})

	// Draw 2: Suo7 pairs up (shanten drops 1 -> 0, consecutive progressStreak == 2!).
	// Must produce big positive delta AND positive draw swing milestone without leaking tile or "聽牌".
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Suo7}})
	snap2 := st.MoodSnapshot()
	if snap2.Delta < 18 || snap2.Score <= snap1.Score {
		t.Fatalf("expected strong positive boost on consecutive breakthrough draw, snap1=%+v snap2=%+v", snap1, snap2)
	}
	if st.lastDrawSwing() != drawSwingPositive {
		t.Fatalf("LastDrawSwing() = %v, want drawSwingPositive", st.lastDrawSwing())
	}
	for _, forbidden := range []string{"七索", "聽牌", "向聽", "萬", "筒", "索"} {
		if strings.Contains(snap2.Reason, forbidden) {
			t.Fatalf("draw progress mood reason leaked %q: %+v", forbidden, snap2)
		}
	}
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.EastWind}})

	// Now at tenpai (shanten 0): 2 non-winning draws should stay calm (no harsh dry penalty),
	// 3rd non-winning draw applies mild impatience (-3) rather than harsh stall.
	for i := range 3 {
		st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.WestWind}})
		if i < 2 && st.MoodSnapshot().Delta < 0 {
			t.Fatalf("tenpai wait draw %d should not penalize mood early: %+v", i+1, st.MoodSnapshot())
		}
		if i == 2 && st.MoodSnapshot().Delta != -3 {
			t.Fatalf("3rd tenpai wait draw delta = %d, want mild -3", st.MoodSnapshot().Delta)
		}
		st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.WestWind}})
	}

	// Intentional high-fan tile break: discard Wan8 (drops back from shanten 0 -> 1).
	// Then draw 4 bricks in a row: 1st-3rd should NOT trigger drawSwingNegative, 4th MUST trigger drawSwingNegative.
	st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.Tong1}})
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.Wan8}})

	// Reset into fresh hand with scattered shanten-4 hand to test clean 4-turn dry streak milestone.
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	scattered := []rules.Tile{
		rules.Wan1, rules.Wan4, rules.Wan7, rules.Wan9,
		rules.Suo1, rules.Suo4, rules.Suo7, rules.Suo9,
		rules.Tong1, rules.Tong4, rules.Tong7, rules.Tong9,
		rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
	}
	st.Apply(table.RulesEvent{Event: rules.HandDealtPublicEvent{DrawableRemaining: 40}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat2, Tiles: scattered}})

	for i := 1; i <= 4; i++ {
		st.Apply(table.RulesEvent{Event: rules.TileDrawnEvent{Seat: rules.Seat2, Tile: rules.WhiteDragon}})
		gotSwing := st.lastDrawSwing()
		if i < 4 && gotSwing != drawSwingNone {
			t.Fatalf("dry draw %d unexpectedly triggered swing %v", i, gotSwing)
		}
		if i == 4 && gotSwing != drawSwingNegative {
			t.Fatalf("dry draw 4 LastDrawSwing() = %v, want drawSwingNegative", gotSwing)
		}
		st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.WhiteDragon}})
	}
	stalledSnap := st.MoodSnapshot()
	if stalledSnap.Delta >= 0 || stalledSnap.Score >= 0 {
		t.Fatalf("expected negative mood after 4 dry draws, got %+v", stalledSnap)
	}
	if strings.Contains(stalledSnap.Reason, "白板") {
		t.Fatalf("dry draw mood reason leaked drawn tile: %+v", stalledSnap)
	}
}

func TestStateTracker_MoodSelfMeldsFlowersPressureAndLifecycle(t *testing.T) {
	t.Parallel()

	st := NewStateTracker(rules.Seat2, "QKMJ0")
	st.Apply(table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{
		RoundWind: rules.WindEast,
		Dealer:    rules.Seat1,
		SeatWinds: map[rules.Seat]rules.Wind{rules.Seat2: rules.WindSouth},
	}})
	hand := []rules.Tile{
		rules.Wan2, rules.Wan3, rules.RedDragon, rules.RedDragon,
		rules.Suo5, rules.Suo5, rules.Suo5, rules.Suo5,
		rules.Tong1, rules.Tong2, rules.Tong3,
		rules.Tong6, rules.Tong7, rules.Tong8,
		rules.Wan9, rules.Wan9,
	}
	st.Apply(table.RulesEvent{Event: rules.HandDealtPublicEvent{DrawableRemaining: 60}})
	st.Apply(table.RulesEvent{Event: rules.HandDealtEvent{Seat: rules.Seat2, Tiles: hand}})

	// Self flower gives mild boost.
	beforeFlower := st.MoodSnapshot().Score
	st.Apply(table.RulesEvent{Event: rules.FlowerExposedEvent{Seat: rules.Seat2, Flower: rules.FlowerSpring, DrawableRemaining: 59}})
	if st.MoodSnapshot().Score <= beforeFlower {
		t.Fatalf("expected self flower to increase mood: before=%d after=%+v", beforeFlower, st.MoodSnapshot())
	}

	// Self chow pushes mood positive.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat1, Tile: rules.Wan4}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat2,
		RemovedFromRiver: true,
		Meld:             rules.PublicMeld{Kind: rules.MeldChow, Tiles: []rules.Tile{rules.Wan2, rules.Wan3, rules.Wan4}, FromSeat: rules.Seat1},
	}})
	chowSnap := st.MoodSnapshot()
	if chowSnap.Delta <= 0 || !strings.Contains(chowSnap.Reason, "吃") {
		t.Fatalf("self chow mood = %+v, want positive delta mentioning 吃", chowSnap)
	}
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat2, Tile: rules.Wan9}})

	// Self value-honor pong (RedDragon) gives strong positive boost.
	st.Apply(table.RulesEvent{Event: rules.DiscardedEvent{Seat: rules.Seat3, Tile: rules.RedDragon}})
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat:             rules.Seat2,
		RemovedFromRiver: true,
		Meld:             rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon}, FromSeat: rules.Seat3},
	}})
	pongSnap := st.MoodSnapshot()
	if pongSnap.Delta < 16 || !strings.Contains(pongSnap.Reason, "碰") {
		t.Fatalf("self value-honor pong mood = %+v, want delta >= 16 mentioning 碰", pongSnap)
	}

	// Self concealed kong pushes mood up AND NEVER leaks concealed kong tile face.
	st.RecordSelfConcealedKong(rules.Suo5)
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat2,
		Meld: rules.PublicMeld{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.Suo5, rules.Suo5, rules.Suo5, rules.Suo5}},
	}})
	ckSnap := st.MoodSnapshot()
	if ckSnap.Delta < 18 || strings.Contains(ckSnap.Reason, "五索") || !strings.Contains(ckSnap.Reason, "暗槓") {
		t.Fatalf("self concealed kong mood = %+v, want strong positive delta mentioning 暗槓 without tile face", ckSnap)
	}

	// Opponent meld & opponent riichi apply downward pressure.
	beforeOpp := st.MoodSnapshot().Score
	st.Apply(table.RulesEvent{Event: rules.MeldDeclaredEvent{
		Seat: rules.Seat4,
		Meld: rules.PublicMeld{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.GreenDragon, rules.GreenDragon, rules.GreenDragon}},
	}})
	if st.MoodSnapshot().Score >= beforeOpp {
		t.Fatalf("opponent meld should apply downward pressure: before=%d after=%+v", beforeOpp, st.MoodSnapshot())
	}
	beforeOppRiichi := st.MoodSnapshot().Score
	st.Apply(table.RulesEvent{Event: rules.RiichiDeclaredEvent{Seat: rules.Seat4}})
	if st.MoodSnapshot().Score >= beforeOppRiichi {
		t.Fatalf("opponent riichi should apply downward pressure: before=%d after=%+v", beforeOppRiichi, st.MoodSnapshot())
	}

	// Self big win pushes score up (clamped <= 100), then HandStartedEvent carries decayed mood within [-25, 25].
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat2,
			WinKind:  rules.WinSelfDraw,
			WinTile:  rules.Wan9,
			TotalFan: 6,
		},
	}})
	wonSnap := st.MoodSnapshot()
	if wonSnap.Score <= 45 || wonSnap.Score > 100 || wonSnap.Level != MoodHyped {
		t.Fatalf("after big self win mood = %+v, want Score in (45,100] MoodHyped", wonSnap)
	}

	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat2}})
	carrySnap := st.MoodSnapshot()
	if carrySnap.Score <= 0 || carrySnap.Score > 25 || carrySnap.Delta != 0 {
		t.Fatalf("expected decayed positive carryover in (0,25] with Delta=0, got %+v", carrySnap)
	}

	// Huge deal-in pushes score strongly negative (clamped >= -100), HandStarted carries negative [-25, 0).
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat3,
			Payer:    rules.Seat2,
			WinKind:  rules.WinDiscard,
			WinTile:  rules.Wan5,
			TotalFan: 8,
		},
	}})
	st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
		Reason: rules.HandEndWin,
		Score: &rules.ScoreResult{
			Winner:   rules.Seat3,
			Payer:    rules.Seat2,
			WinKind:  rules.WinDiscard,
			WinTile:  rules.Wan5,
			TotalFan: 8,
		},
	}})
	dealtSnap := st.MoodSnapshot()
	if dealtSnap.Score < -100 || dealtSnap.Level != MoodDown {
		t.Fatalf("after repeated deal-in mood = %+v, want Score >= -100 MoodDown", dealtSnap)
	}
	st.Apply(table.RulesEvent{Event: rules.HandStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat3}})
	negCarry := st.MoodSnapshot()
	if negCarry.Score >= 0 || negCarry.Score < -25 {
		t.Fatalf("expected decayed negative carryover in [-25,0), got %+v", negCarry)
	}

	// MatchStartedEvent / MatchAbortedEvent fully resets mood to 0.
	st.Apply(table.RulesEvent{Event: rules.MatchStartedEvent{RoundWind: rules.WindEast, Dealer: rules.Seat1}})
	resetSnap := st.MoodSnapshot()
	if resetSnap.Score != 0 || resetSnap.Delta != 0 || resetSnap.Level != MoodNeutral {
		t.Fatalf("expected MatchStartedEvent to reset mood to neutral 0, got %+v", resetSnap)
	}
}

func TestMoodTracker_AllPayLossAndDramaticWinReasons(t *testing.T) {
	t.Parallel()

	t.Run("self_draw_loser_takes_meaningful_negative_shift_without_bystander_phrase", func(t *testing.T) {
		t.Parallel()
		st := NewStateTracker(rules.Seat2, "QKMJ0")
		st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:   rules.Seat1,
				WinKind:  rules.WinSelfDraw,
				WinTile:  rules.Wan5,
				TotalFan: 3,
				Fans: []rules.Fan{
					{ID: rules.FanConcealedSelfDraw, Name: "門清自摸", Points: 3},
				},
			},
		}})
		snap := st.MoodSnapshot()
		if snap.Delta > -20 {
			t.Fatalf("self-draw loser delta = %d, want <= -20", snap.Delta)
		}
		if strings.Contains(snap.Reason, "慶幸沒放槍") {
			t.Fatalf("self-draw loser reason must not say 慶幸沒放槍: %q", snap.Reason)
		}
		if !strings.Contains(snap.Reason, "門清自摸") {
			t.Fatalf("self-draw loser reason should mention 門清自摸: %q", snap.Reason)
		}
	})

	t.Run("big_self_draw_loser_drops_deeper_than_normal_self_draw", func(t *testing.T) {
		t.Parallel()
		st := NewStateTracker(rules.Seat2, "QKMJ0")
		st.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:   rules.Seat1,
				WinKind:  rules.WinSelfDraw,
				WinTile:  rules.Wan9,
				TotalFan: 9,
				Fans: []rules.Fan{
					{ID: rules.FanFullFlush, Name: "清一色", Points: 8},
					{ID: rules.FanKongFlowerWin, Name: "槓上開花", Points: 1},
				},
			},
		}})
		snap := st.MoodSnapshot()
		if snap.Delta > -30 {
			t.Fatalf("big self-draw loser delta = %d, want <= -30", snap.Delta)
		}
		if strings.Contains(snap.Reason, "慶幸沒放槍") {
			t.Fatalf("big self-draw loser reason must not say 慶幸沒放槍: %q", snap.Reason)
		}
	})

	t.Run("dramatic_win_and_deal_in_reflect_dramatic_situation_in_reason", func(t *testing.T) {
		t.Parallel()
		winner := NewStateTracker(rules.Seat1, "QKMJ0")
		winner.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:   rules.Seat1,
				WinKind:  rules.WinSelfDraw,
				WinTile:  rules.Tong3,
				TotalFan: 2,
				Fans: []rules.Fan{
					{ID: rules.FanSelfDraw, Name: "自摸", Points: 1},
					{ID: rules.FanLastTileSelfDraw, Name: "海底摸月", Points: 1},
				},
			},
		}})
		if !strings.Contains(winner.MoodSnapshot().Reason, "海底") {
			t.Fatalf("dramatic winner reason should mention 海底: %q", winner.MoodSnapshot().Reason)
		}

		loser := NewStateTracker(rules.Seat2, "QKMJ1")
		loser.Apply(table.RulesEvent{Event: rules.HandEndedEvent{
			Reason: rules.HandEndWin,
			Score: &rules.ScoreResult{
				Winner:   rules.Seat1,
				Payer:    rules.Seat2,
				WinKind:  rules.WinDiscard,
				WinTile:  rules.Tong3,
				TotalFan: 2,
				Fans: []rules.Fan{
					{ID: rules.FanLastTileDiscard, Name: "河底撈魚", Points: 1},
					{ID: rules.FanConcealed, Name: "門清", Points: 1},
				},
			},
		}})
		if !strings.Contains(loser.MoodSnapshot().Reason, "河底") {
			t.Fatalf("dramatic deal-in reason should mention 河底: %q", loser.MoodSnapshot().Reason)
		}
	})
}
