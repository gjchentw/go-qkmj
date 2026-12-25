package bot

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestHeuristicPolicy_DiscardSelectsTenpaiOptimalTile(t *testing.T) {
	t.Parallel()

	hand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong5, rules.Tong6,
		rules.RedDragon, rules.RedDragon, rules.RedDragon,
		rules.EastWind, rules.EastWind,
		rules.WhiteDragon,
	}
	var vis [rules.NonFlowerMax + 1]int
	for _, tile := range hand {
		vis[tile]++
	}
	view := BoardView{
		Seat:              rules.Seat2,
		RoundWind:         rules.WindEast,
		SeatWind:          rules.WindSouth,
		DrawableRemaining: 40,
		Concealed:         hand,
		LastDrawn:         rules.WhiteDragon,
		VisibleCounts:     vis,
	}

	req := BuildDiscardRequest(view, true)
	if len(req.Options) == 0 {
		t.Fatal("expected non-empty discard options")
	}
	for _, opt := range req.Options {
		if err := opt.Validate(); err != nil {
			t.Fatalf("option %q invalid: %v", opt.Key, err)
		}
		if opt.Hint == "" {
			t.Fatalf("expected non-empty hint when includeHints=true for %q", opt.Key)
		}
	}

	reqNoHint := BuildDiscardRequest(view, false)
	for _, opt := range reqNoHint.Options {
		if opt.Hint != "" {
			t.Fatalf("expected empty hint when includeHints=false, got %q", opt.Hint)
		}
	}

	policy := NewHeuristicPolicy()
	action, err := policy.Decide(t.Context(), req)
	if err != nil {
		t.Fatalf("Decide() error = %v", err)
	}
	if err := action.Validate(); err != nil {
		t.Fatalf("action invalid: %v", err)
	}
	if action.Kind != rules.ActionDiscard || action.Tile != rules.WhiteDragon {
		t.Fatalf("got discard %v, want WhiteDragon", action.Tile)
	}
}

func TestHeuristicPolicy_RiichiLockedDiscardHasSingleOption(t *testing.T) {
	t.Parallel()

	view := BoardView{
		Seat:       rules.Seat3,
		SelfRiichi: true,
		Concealed:  []rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3, rules.NorthWind},
		LastDrawn:  rules.NorthWind,
	}
	req := BuildDiscardRequest(view, true)
	if len(req.Options) != 1 || req.Options[0].Action.Tile != rules.NorthWind {
		t.Fatalf("expected single Riichi-locked discard NorthWind, got %+v", req.Options)
	}
}

func TestHeuristicPolicy_SelfDeclareAndClaims(t *testing.T) {
	t.Parallel()

	policy := NewHeuristicPolicy()

	t.Run("always takes self win when available", func(t *testing.T) {
		t.Parallel()
		view := BoardView{Seat: rules.Seat1, Concealed: []rules.Tile{rules.Wan1, rules.Wan1}}
		prompt := rules.SelfDeclarePromptEvent{
			Seat:               rules.Seat1,
			CanSelfWin:         true,
			ConcealedKongTiles: []rules.Tile{rules.Wan5},
		}
		req := BuildSelfDeclareRequest(view, prompt, true)
		act, err := policy.Decide(t.Context(), req)
		if err != nil {
			t.Fatalf("Decide() error = %v", err)
		}
		if act.Kind != rules.ActionSelfDeclare || act.SelfDeclare != rules.SelfDeclareSelfWin {
			t.Fatalf("got %+v, want SelfDeclareSelfWin", act)
		}
	})

	t.Run("always takes claim win when available", func(t *testing.T) {
		t.Parallel()
		view := BoardView{Seat: rules.Seat2}
		prompt := rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			WindowKind:  rules.ClaimWindowDiscard,
			TriggerSeat: rules.Seat1,
			TriggerTile: rules.Tong7,
			Options:     []rules.ClaimKind{rules.ClaimPass, rules.ClaimPong, rules.ClaimWin},
		}
		req := BuildClaimRequest(view, prompt, true)
		act, err := policy.Decide(t.Context(), req)
		if err != nil {
			t.Fatalf("Decide() error = %v", err)
		}
		if act.Kind != rules.ActionClaim || act.Claim != rules.ClaimWin {
			t.Fatalf("got %+v, want ClaimWin", act)
		}
	})

	t.Run("takes pong when it strictly improves shanten", func(t *testing.T) {
		t.Parallel()
		hand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong5, rules.Tong6,
			rules.RedDragon, rules.RedDragon,
			rules.EastWind, rules.EastWind,
			rules.WhiteDragon,
		}
		view := BoardView{Seat: rules.Seat2, Concealed: hand}
		prompt := rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			WindowKind:  rules.ClaimWindowDiscard,
			TriggerSeat: rules.Seat1,
			TriggerTile: rules.RedDragon,
			Options:     []rules.ClaimKind{rules.ClaimPass, rules.ClaimPong},
		}
		req := BuildClaimRequest(view, prompt, true)
		act, err := policy.Decide(t.Context(), req)
		if err != nil {
			t.Fatalf("Decide() error = %v", err)
		}
		if act.Kind != rules.ActionClaim || act.Claim != rules.ClaimPong {
			t.Fatalf("got %+v, want ClaimPong", act)
		}
	})

	t.Run("chow choice returns valid chow option", func(t *testing.T) {
		t.Parallel()
		hand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.EastWind, rules.EastWind, rules.NorthWind,
		}
		view := BoardView{Seat: rules.Seat2, Concealed: hand}
		prompt := rules.ChowChoicePromptEvent{
			Seat:        rules.Seat2,
			TriggerSeat: rules.Seat1,
			TriggerTile: rules.Wan3,
			Choices: []rules.ChowOption{
				{Tiles: [3]rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3}},
				{Tiles: [3]rules.Tile{rules.Wan2, rules.Wan3, rules.Wan4}},
				{Tiles: [3]rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5}},
			},
		}
		req := BuildChowChoiceRequest(view, prompt, true)
		act, err := policy.Decide(t.Context(), req)
		if err != nil {
			t.Fatalf("Decide() error = %v", err)
		}
		if err := act.Validate(); err != nil {
			t.Fatalf("action invalid: %v", err)
		}
		if act.Kind != rules.ActionClaim || act.Claim != rules.ClaimChow {
			t.Fatalf("got %+v, want ClaimChow", act)
		}
	})

	t.Run("empty options returns ErrEmptyOptions", func(t *testing.T) {
		t.Parallel()
		_, err := policy.Decide(t.Context(), DecisionRequest{Kind: DecisionDiscard})
		if !errors.Is(err, ErrEmptyOptions) {
			t.Fatalf("Decide() error = %v, want ErrEmptyOptions", err)
		}
	})

	t.Run("self declare picks nine terminals, riichi, concealed kong, added kong, or pass", func(t *testing.T) {
		t.Parallel()
		// 1. Weak hand with 9 distinct terminals/honors chooses nine terminals draw.
		weakHand := []rules.Tile{
			rules.Wan1, rules.Wan9, rules.Suo1, rules.Suo9, rules.Tong1, rules.Tong9,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
			rules.RedDragon, rules.GreenDragon, rules.WhiteDragon,
			rules.Wan4, rules.Suo5, rules.Tong6, rules.Wan7,
		}
		req9 := BuildSelfDeclareRequest(BoardView{Seat: rules.Seat1, Concealed: weakHand}, rules.SelfDeclarePromptEvent{
			Seat:             rules.Seat1,
			CanNineTerminals: true,
		}, true)
		if act, err := policy.Decide(t.Context(), req9); err != nil || act.SelfDeclare != rules.SelfDeclareNineTerminals {
			t.Fatalf("nine terminals = (%+v, %v)", act, err)
		}

		// 2. Tenpai concealed hand with >=4 waits declares Riichi during DecisionDiscard.
		tenpaiHand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong5, rules.Tong6,
			rules.RedDragon, rules.RedDragon, rules.RedDragon,
			rules.EastWind, rules.EastWind, rules.WhiteDragon,
		}
		reqR := BuildDiscardRequest(BoardView{Seat: rules.Seat1, Concealed: tenpaiHand, DrawableRemaining: 20}, true)
		if act, err := policy.Decide(t.Context(), reqR); err != nil || act.Kind != rules.ActionDiscard || !act.DeclareRiichi || act.Tile != rules.WhiteDragon {
			t.Fatalf("riichi discard = (%+v, %v), want ActionDiscard(WhiteDragon, DeclareRiichi=true)", act, err)
		}

		// Open-meld ready declaration gives 0 extra fan -> BuildDiscardRequest skips Riichi option; normal discard chosen.
		openTenpaiHand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong5, rules.Tong6,
			rules.EastWind, rules.EastWind, rules.WhiteDragon,
		}
		openMeld := []rules.PublicMeld{{
			Kind:  rules.MeldPong,
			Tiles: []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon},
		}}
		reqOpenR := BuildDiscardRequest(BoardView{
			Seat:              rules.Seat1,
			Concealed:         openTenpaiHand,
			OwnMelds:          openMeld,
			DrawableRemaining: 20,
		}, true)
		if act, err := policy.Decide(t.Context(), reqOpenR); err != nil || act.Kind != rules.ActionDiscard || act.DeclareRiichi {
			t.Fatalf("open-meld discard = (%+v, %v), want normal ActionDiscard without DeclareRiichi", act, err)
		}

		// PassedWin or DrawableRemaining==0 must not offer DeclareRiichi options.
		reqPassed := BuildDiscardRequest(BoardView{Seat: rules.Seat1, Concealed: tenpaiHand, DrawableRemaining: 20, PassedWin: true}, true)
		for _, opt := range reqPassed.Options {
			if opt.Action.DeclareRiichi {
				t.Fatalf("passed-win BuildDiscardRequest must not include DeclareRiichi option: %+v", opt)
			}
		}

		// 3. Safe concealed kong (does not worsen shanten) and added kong (no opponent riichi).
		kongHand := []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.EastWind, rules.EastWind, rules.RedDragon, rules.WhiteDragon,
		}
		reqCK := BuildSelfDeclareRequest(BoardView{Seat: rules.Seat1, Concealed: kongHand}, rules.SelfDeclarePromptEvent{
			Seat:               rules.Seat1,
			ConcealedKongTiles: []rules.Tile{rules.Wan1},
		}, true)
		if act, err := policy.Decide(t.Context(), reqCK); err != nil || act.SelfDeclare != rules.SelfDeclareConcealedKong {
			t.Fatalf("concealed kong = (%+v, %v)", act, err)
		}

		reqAK := BuildSelfDeclareRequest(BoardView{Seat: rules.Seat1, Concealed: kongHand}, rules.SelfDeclarePromptEvent{
			Seat:           rules.Seat1,
			AddedKongTiles: []rules.Tile{rules.RedDragon},
		}, true)
		if act, err := policy.Decide(t.Context(), reqAK); err != nil || act.SelfDeclare != rules.SelfDeclareAddedKong {
			t.Fatalf("added kong = (%+v, %v)", act, err)
		}

		// Added kong skipped when an opponent declared Riichi -> Pass.
		reqAKRisky := BuildSelfDeclareRequest(BoardView{
			Seat:           rules.Seat1,
			Concealed:      kongHand,
			OpponentRiichi: map[rules.Seat]bool{rules.Seat3: true},
			River:          []rules.DiscardRecord{{Seat: rules.Seat3, Tile: rules.NorthWind}},
		}, rules.SelfDeclarePromptEvent{
			Seat:           rules.Seat1,
			AddedKongTiles: []rules.Tile{rules.RedDragon},
		}, true)
		if act, err := policy.Decide(t.Context(), reqAKRisky); err != nil || act.SelfDeclare != rules.SelfDeclarePass {
			t.Fatalf("risky added kong = (%+v, %v), want Pass", act, err)
		}
	})

	t.Run("claim kong and claim chow options evaluate cleanly", func(t *testing.T) {
		t.Parallel()
		hand := []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Suo2, rules.Suo3,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.EastWind, rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
		}
		view := BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth, Concealed: hand}
		reqKong := BuildClaimRequest(view, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Wan1,
			Options:     []rules.ClaimKind{rules.ClaimKong, rules.ClaimPass},
		}, true)
		if act, err := policy.Decide(t.Context(), reqKong); err != nil || act.Claim != rules.ClaimKong {
			t.Fatalf("claim kong = (%+v, %v)", act, err)
		}

		lateView := view
		lateView.DrawableRemaining = 16
		reqChow := BuildClaimRequest(lateView, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Suo4,
			Options:     []rules.ClaimKind{rules.ClaimChow},
			ChowOptions: []rules.ChowOption{{Tiles: [3]rules.Tile{rules.Suo2, rules.Suo3, rules.Suo4}}},
		}, true)
		if act, err := policy.Decide(t.Context(), reqChow); err != nil || act.Claim != rules.ClaimChow {
			t.Fatalf("claim chow = (%+v, %v)", act, err)
		}

		// Empty ChowOptions fallback still emits a valid claim_chow candidate.
		reqChowEmpty := BuildClaimRequest(view, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Suo4,
			Options:     []rules.ClaimKind{rules.ClaimChow, rules.ClaimPass},
		}, false)
		if len(reqChowEmpty.Options) != 2 {
			t.Fatalf("empty chow options len = %d, want 2", len(reqChowEmpty.Options))
		}
	})

	t.Run("context cancel and unknown kind handled cleanly", func(t *testing.T) {
		t.Parallel()
		// Exercise tileASCIIKey for all winds, dragons, and invalid tiles.
		for _, tile := range []rules.Tile{
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
			rules.RedDragon, rules.WhiteDragon, rules.GreenDragon, rules.FlowerSpring,
		} {
			if key := tileASCIIKey(tile); key == "" {
				t.Fatalf("tileASCIIKey(%v) returned empty", tile)
			}
		}
		if got, err := policy.Decide(t.Context(), DecisionRequest{
			Kind: DecisionUnknown,
			Options: []CandidateOption{
				{Key: "a", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionReady}},
				{Key: "b", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDraw}},
			},
		}); err != nil || got.Kind != rules.ActionReady {
			t.Fatalf("unknown kind Decide = (%+v, %v)", got, err)
		}
	})
}

func TestBuildClaimRequest_PassOptionHintNeutral(t *testing.T) {
	t.Parallel()

	concealedHand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3,
		rules.Tong1, rules.Tong2, rules.Tong3,
		rules.Tong7, rules.Tong8,
		rules.EastWind, rules.EastWind, rules.NorthWind,
	}
	openHand := []rules.Tile{
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3,
		rules.Tong1, rules.Tong2, rules.Tong3,
		rules.Tong7, rules.Tong8,
		rules.EastWind, rules.EastWind, rules.NorthWind,
	}
	openMelds := []rules.PublicMeld{{
		Kind:  rules.MeldPong,
		Tiles: []rules.Tile{rules.Wan1, rules.Wan1, rules.Wan1},
	}}

	cases := []struct {
		name         string
		view         BoardView
		options      []rules.ClaimKind
		includeHints bool
	}{
		{
			name:         "concealed explicit pass with hints",
			view:         BoardView{Seat: rules.Seat2, Concealed: concealedHand},
			options:      []rules.ClaimKind{rules.ClaimPong, rules.ClaimPass},
			includeHints: true,
		},
		{
			name:         "open meld explicit pass with hints",
			view:         BoardView{Seat: rules.Seat2, Concealed: openHand, OwnMelds: openMelds},
			options:      []rules.ClaimKind{rules.ClaimPong, rules.ClaimPass},
			includeHints: true,
		},
		{
			name:         "omitted pass fallback with hints",
			view:         BoardView{Seat: rules.Seat2, Concealed: openHand, OwnMelds: openMelds},
			options:      []rules.ClaimKind{rules.ClaimPong},
			includeHints: true,
		},
		{
			name:         "explicit pass without hints",
			view:         BoardView{Seat: rules.Seat2, Concealed: concealedHand},
			options:      []rules.ClaimKind{rules.ClaimPong, rules.ClaimPass},
			includeHints: false,
		},
		{
			name:         "omitted pass fallback without hints",
			view:         BoardView{Seat: rules.Seat2, Concealed: concealedHand},
			options:      []rules.ClaimKind{rules.ClaimPong},
			includeHints: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := BuildClaimRequest(tc.view, rules.ClaimPromptEvent{
				Seat:        tc.view.Seat,
				TriggerTile: rules.EastWind,
				Options:     tc.options,
			}, tc.includeHints)

			idx := slices.IndexFunc(req.Options, func(o CandidateOption) bool {
				return o.Key == "claim_pass"
			})
			if idx < 0 {
				t.Fatalf("missing claim_pass option in %+v", req.Options)
			}
			gotHint := req.Options[idx].Hint
			if strings.Contains(gotHint, "保持門清") {
				t.Fatalf("claim_pass hint must not contain 保持門清, got %q", gotHint)
			}
			if !tc.includeHints {
				if gotHint != "" {
					t.Fatalf("claim_pass hint = %q, want empty when includeHints=false", gotHint)
				}
				return
			}
			wantHint := fmt.Sprintf("現狀向聽%d", Shanten16(tc.view.Concealed, len(tc.view.OwnMelds)))
			if gotHint != wantHint {
				t.Fatalf("claim_pass hint = %q, want %q", gotHint, wantHint)
			}
		})
	}
}

func TestFormatBoardContext_FullRiverOpponentMeldsAndTrailingNewline(t *testing.T) {
	t.Parallel()

	twelveDiscards := []rules.DiscardRecord{
		{Seat: rules.Seat1, Tile: rules.Wan1},
		{Seat: rules.Seat2, Tile: rules.Wan2},
		{Seat: rules.Seat3, Tile: rules.Wan3},
		{Seat: rules.Seat4, Tile: rules.Wan4},
		{Seat: rules.Seat1, Tile: rules.Suo1},
		{Seat: rules.Seat2, Tile: rules.Suo2},
		{Seat: rules.Seat3, Tile: rules.Suo3},
		{Seat: rules.Seat4, Tile: rules.Suo4},
		{Seat: rules.Seat1, Tile: rules.Tong1},
		{Seat: rules.Seat2, Tile: rules.Tong2},
		{Seat: rules.Seat3, Tile: rules.Tong3},
		{Seat: rules.Seat4, Tile: rules.Tong4},
	}

	cases := []struct {
		name        string
		view        BoardView
		task        string
		wantContain []string
		wantAbsent  []string
	}{
		{
			name: "full 12-tile river, opponent public melds, masked concealed kong, and riichi warning",
			view: BoardView{
				Seat:              rules.Seat1,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindEast,
				DrawableRemaining: 42,
				DealerStreak:      1,
				Concealed:         []rules.Tile{rules.Wan5, rules.Wan6},
				OpponentRiichi:    map[rules.Seat]bool{rules.Seat4: true},
				PublicMelds: map[rules.Seat][]rules.PublicMeld{
					rules.Seat1: {{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.EastWind, rules.EastWind, rules.EastWind}}},
					rules.Seat2: {
						{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Wan1, rules.Wan1, rules.Wan1}},
						{Kind: rules.MeldChow, Tiles: []rules.Tile{rules.Suo5, rules.Suo6, rules.Suo7}},
					},
					rules.Seat3: {
						// Even if Tiles were accidentally populated on a concealed kong, faces MUST be masked.
						{Kind: rules.MeldConcealedKong, Tiles: []rules.Tile{rules.RedDragon, rules.RedDragon, rules.RedDragon, rules.RedDragon}},
					},
					rules.Seat4: {
						{Kind: rules.MeldExposedKong, Tiles: []rules.Tile{rules.NorthWind, rules.NorthWind, rules.NorthWind, rules.NorthWind}},
						{Kind: rules.MeldAddedKong, Tiles: []rules.Tile{rules.WhiteDragon, rules.WhiteDragon, rules.WhiteDragon, rules.WhiteDragon}},
					},
				},
				River: twelveDiscards,
			},
			task: "請選擇打出一張手牌",
			wantContain: []string{
				"已捨牌：一萬 二萬 三萬 四萬 一索 二索 三索 四索 一筒 二筒 三筒 四筒\n",
				"他家副露：下家：碰一萬一萬一萬、吃五索六索七索；對家：暗槓；上家：明槓北風北風北風北風、加槓白板白板白板白板\n",
				"警告：有他家已宣告立直\n",
				"任務：請選擇打出一張手牌\n",
			},
			wantAbsent: []string{
				"紅中",
				"近期捨牌：",
			},
		},
		{
			name: "no river and no opponent melds omits empty sections and still ends with newline",
			view: BoardView{
				Seat:              rules.Seat2,
				RoundWind:         rules.WindSouth,
				SeatWind:          rules.WindWest,
				DrawableRemaining: 64,
				Concealed:         []rules.Tile{rules.Tong9},
			},
			task: "請選擇打出一張手牌",
			wantContain: []string{
				"台灣16張麻將｜南風圈｜自風西｜剩餘64張｜連莊0\n",
				"任務：請選擇打出一張手牌\n",
			},
			wantAbsent: []string{
				"他家副露：",
				"已捨牌：",
				"警告：",
			},
		},
		{
			name: "only own or unknown opponent melds omits opponent meld line",
			view: BoardView{
				Seat:      rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindEast,
				Concealed: []rules.Tile{rules.Wan1},
				PublicMelds: map[rules.Seat][]rules.PublicMeld{
					rules.Seat1: {{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Wan2, rules.Wan2, rules.Wan2}}},
					rules.Seat2: {{Kind: rules.MeldUnknown}},
				},
			},
			task: "請選擇打出一張手牌",
			wantContain: []string{
				"任務：請選擇打出一張手牌\n",
			},
			wantAbsent: []string{
				"他家副露：",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := formatBoardContext(tc.view, tc.task)
			if !strings.HasSuffix(got, "\n") {
				t.Fatalf("formatBoardContext must end with newline, got %q", got)
			}
			for _, want := range tc.wantContain {
				if !strings.Contains(got, want) {
					t.Fatalf("formatBoardContext missing %q\nfull:\n%s", want, got)
				}
			}
			for _, bad := range tc.wantAbsent {
				if strings.Contains(got, bad) {
					t.Fatalf("formatBoardContext must not contain %q\nfull:\n%s", bad, got)
				}
			}
		})
	}
}

func TestHighFanStrategy_BalancedAmbition(t *testing.T) {
	t.Parallel()
	policy := NewHeuristicPolicy()

	t.Run("early_mid_game_preserves_pure_flush_tolerating_plus_one_shanten_and_late_game_prioritizes_speed", func(t *testing.T) {
		t.Parallel()
		// 11 Wan (Wan111, Wan444, Wan77, Wan2, Wan6, Wan9) + Suo345 + Tong678.
		// Discarding Wan2/6/9 drops to 10 Wan (loses Pure Flush) with Shanten 1 (not tenpai).
		// Discarding Suo3/4/5 or Tong6/7/8 keeps 11 Wan Pure Flush (8 fan) with Shanten 2 (+1 shanten).
		hand := []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Wan4, rules.Wan4, rules.Wan4,
			rules.Wan7, rules.Wan7, rules.Wan2, rules.Wan6, rules.Wan9,
			rules.Suo3, rules.Suo4, rules.Suo5,
			rules.Tong6, rules.Tong7, rules.Tong8,
		}

		earlyView := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 48,
			Concealed:         hand,
			River:             []rules.DiscardRecord{{Seat: rules.Seat2, Tile: rules.NorthWind}},
		}
		earlyReq := BuildDiscardRequest(earlyView, true)
		actEarly, err := policy.Decide(t.Context(), earlyReq)
		if err != nil {
			t.Fatalf("early Decide: %v", err)
		}
		if actEarly.Tile.Suit() == rules.SuitWan {
			t.Fatalf("early/mid game discarded %v (broke 11-tile Pure Flush), want non-Wan discard", actEarly.Tile)
		}

		// Verify Pure Flush candidate hints explicitly advertise 潛力清一色.
		foundFlushHint := false
		for _, opt := range earlyReq.Options {
			if opt.Action.Tile.Suit() != rules.SuitWan && strings.Contains(opt.Hint, "潛力") && strings.Contains(opt.Hint, "清一色") {
				foundFlushHint = true
				break
			}
		}
		if !foundFlushHint {
			t.Fatalf("expected non-Wan discard option to carry 潛力清一色 hint, options=%+v", earlyReq.Options)
		}

		// Late game (<=24 remaining): speed overrides +1 shanten big-hand ambition.
		lateView := earlyView
		lateView.DrawableRemaining = 16
		lateReq := BuildDiscardRequest(lateView, true)
		actLate, err := policy.Decide(t.Context(), lateReq)
		if err != nil {
			t.Fatalf("late Decide: %v", err)
		}
		if actLate.Tile.Suit() != rules.SuitWan {
			t.Fatalf("late game discarded %v, want fastest Wan discard to stay Shanten 1", actLate.Tile)
		}
	})

	t.Run("opponent_riichi_folds_weak_far_shanten_hand_and_pushes_high_fan_tenpai", func(t *testing.T) {
		t.Parallel()
		// Case A: Weak Shanten 3 hand; Seat3 declared Riichi and discarded NorthWind (genbutsu).
		weakHand := []rules.Tile{
			rules.Wan1, rules.Wan4, rules.Wan7, rules.Wan9,
			rules.Suo2, rules.Suo4, rules.Suo5, rules.Suo8,
			rules.Tong1, rules.Tong3, rules.Tong6, rules.Tong8,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind, rules.GreenDragon,
		}
		weakView := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 28,
			Concealed:         weakHand,
			OpponentRiichi:    map[rules.Seat]bool{rules.Seat3: true},
			River:             []rules.DiscardRecord{{Seat: rules.Seat3, Tile: rules.NorthWind}, {Seat: rules.Seat2, Tile: rules.Tong9}},
		}
		actFold, err := policy.Decide(t.Context(), BuildDiscardRequest(weakView, true))
		if err != nil {
			t.Fatalf("fold Decide: %v", err)
		}
		if actFold.Tile != rules.NorthWind {
			t.Fatalf("weak hand vs opponent riichi discarded %v, want genbutsu NorthWind", actFold.Tile)
		}

		// Case B: High-fan Pure Flush Tenpai hand (discard Suo5 to stay Pure Flush Tenpai, even though Wan1 is genbutsu).
		flushTenpaiHand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan2, rules.Wan3, rules.Wan4,
			rules.Wan5, rules.Wan6,
			rules.Wan7, rules.Wan8, rules.Wan9,
			rules.Wan8, rules.Wan8, rules.Wan8,
			rules.Wan1, rules.Wan1,
			rules.Suo5,
		}
		pushView := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 28,
			Concealed:         flushTenpaiHand,
			OpponentRiichi:    map[rules.Seat]bool{rules.Seat3: true},
			River:             []rules.DiscardRecord{{Seat: rules.Seat3, Tile: rules.Wan1}, {Seat: rules.Seat2, Tile: rules.Tong9}},
		}
		actPush, err := policy.Decide(t.Context(), BuildDiscardRequest(pushView, true))
		if err != nil {
			t.Fatalf("push Decide: %v", err)
		}
		if actPush.Tile != rules.Suo5 {
			t.Fatalf("high-fan tenpai hand vs opponent riichi discarded %v, want push discard Suo5", actPush.Tile)
		}
	})

	t.Run("concealed_claim_discipline_skips_zero_fan_meld_and_takes_value_honor_big_hand_or_tenpai", func(t *testing.T) {
		t.Parallel()
		// Shanten 2 concealed ordinary hand: eating Wan3 drops Shanten 2->1 with zero fan -> Pass.
		ordinaryHand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan7, rules.Wan8,
			rules.Suo2, rules.Suo4, rules.Suo6, rules.Suo7,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong7, rules.Tong8,
			rules.WestWind, rules.WestWind, rules.NorthWind,
		}
		ordinaryView := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 48,
			Concealed:         ordinaryHand,
		}
		reqZeroChow := BuildClaimRequest(ordinaryView, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Wan3,
			Options:     []rules.ClaimKind{rules.ClaimChow, rules.ClaimPass},
			ChowOptions: []rules.ChowOption{{Tiles: [3]rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3}}},
		}, true)
		if act, err := policy.Decide(t.Context(), reqZeroChow); err != nil || act.Claim != rules.ClaimPass {
			t.Fatalf("early zero-fan chow = (%+v, %v), want ClaimPass", act, err)
		}

		// Non-value guest wind (WestWind) pong on Shanten 2 ordinary hand -> Pass.
		reqGuestPong := BuildClaimRequest(ordinaryView, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.WestWind,
			Options:     []rules.ClaimKind{rules.ClaimPong, rules.ClaimPass},
		}, true)
		if act, err := policy.Decide(t.Context(), reqGuestPong); err != nil || act.Claim != rules.ClaimPass {
			t.Fatalf("early guest-wind pong = (%+v, %v), want ClaimPass", act, err)
		}

		// Value honor (RedDragon) pong on Shanten 2 hand -> ClaimPong!
		valueHonorHand := slices.Clone(ordinaryHand)
		valueHonorHand[13] = rules.RedDragon
		valueHonorHand[14] = rules.RedDragon
		valueView := ordinaryView
		valueView.Concealed = valueHonorHand
		reqValuePong := BuildClaimRequest(valueView, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.RedDragon,
			Options:     []rules.ClaimKind{rules.ClaimPong, rules.ClaimPass},
		}, true)
		if act, err := policy.Decide(t.Context(), reqValuePong); err != nil || act.Claim != rules.ClaimPong {
			t.Fatalf("early value-honor pong = (%+v, %v), want ClaimPong", act, err)
		}

		// Half-flush Wan+Honors Shanten 2 hand: eating Wan3 advances Half-Flush big hand -> ClaimChow!
		halfFlushHand := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
			rules.Wan7, rules.Wan8, rules.Wan9, rules.Wan5, rules.Wan7,
			rules.RedDragon, rules.RedDragon, rules.SouthWind, rules.SouthWind,
			rules.EastWind, rules.Suo9, rules.Tong1,
		}
		hfView := ordinaryView
		hfView.Concealed = halfFlushHand
		reqHFChow := BuildClaimRequest(hfView, rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Wan3,
			Options:     []rules.ClaimKind{rules.ClaimChow, rules.ClaimPass},
			ChowOptions: []rules.ChowOption{{Tiles: [3]rules.Tile{rules.Wan1, rules.Wan2, rules.Wan3}}},
		}, true)
		if act, err := policy.Decide(t.Context(), reqHFChow); err != nil || act.Claim != rules.ClaimChow {
			t.Fatalf("early half-flush chow = (%+v, %v), want ClaimChow", act, err)
		}
		// Verify claim_pass hint on big-hand never uses misleading 保持門清.
		passIdx := slices.IndexFunc(reqHFChow.Options, func(o CandidateOption) bool { return o.Key == "claim_pass" })
		if passIdx < 0 || strings.Contains(reqHFChow.Options[passIdx].Hint, "保持門清") {
			t.Fatalf("claim_pass hint invalid: %+v", reqHFChow.Options)
		}
	})

	t.Run("tianting_declares_riichi_even_with_narrow_wait_while_midgame_narrow_wait_keeps_flexibility", func(t *testing.T) {
		t.Parallel()
		// Single-wait (kanchan on Tong6, 2 visible remaining -> ukeire == 2) concealed tenpai hand.
		narrowTenpai := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong5, rules.Tong7,
			rules.Suo7, rules.Suo8, rules.Suo9,
			rules.Tong2, rules.Tong2,
			rules.NorthWind,
		}
		var vis [rules.NonFlowerMax + 1]int
		for _, tile := range narrowTenpai {
			vis[tile]++
		}
		vis[rules.Tong6] = 2 // leaves only 2 copies of Tong6 visible -> ukeire == 2

		// Case A: First-round unbroken -> 天聽+8台 MUST declare Riichi!
		firstRoundView := BoardView{
			Seat:              rules.Seat1,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindEast,
			DrawableRemaining: 64,
			Concealed:         narrowTenpai,
			VisibleCounts:     vis,
		}
		reqTianTing := BuildDiscardRequest(firstRoundView, true)
		riichiIdx := slices.IndexFunc(reqTianTing.Options, func(o CandidateOption) bool {
			return o.Action.DeclareRiichi && o.Action.Tile == rules.NorthWind
		})
		if riichiIdx < 0 || !strings.Contains(reqTianTing.Options[riichiIdx].Hint, "天聽+8台") {
			t.Fatalf("expected riichi_north hint to contain 天聽+8台, got %+v", reqTianTing.Options)
		}
		actTT, err := policy.Decide(t.Context(), reqTianTing)
		if err != nil || !actTT.DeclareRiichi || actTT.Tile != rules.NorthWind {
			t.Fatalf("first-round TianTing Decide = (%+v, %v), want DeclareRiichi on NorthWind", actTT, err)
		}

		// Case B: Mid-game (already discarded) with same narrow 2-wait low-fan hand -> hint shows 報聽+1台(鎖手牌), heuristic keeps flexibility (no Riichi).
		midGameView := firstRoundView
		midGameView.DrawableRemaining = 40
		midGameView.River = []rules.DiscardRecord{{Seat: rules.Seat1, Tile: rules.EastWind}}
		reqMid := BuildDiscardRequest(midGameView, true)
		riichiMidIdx := slices.IndexFunc(reqMid.Options, func(o CandidateOption) bool {
			return o.Action.DeclareRiichi && o.Action.Tile == rules.NorthWind
		})
		if riichiMidIdx < 0 || !strings.Contains(reqMid.Options[riichiMidIdx].Hint, "報聽+1台(鎖手牌)") {
			t.Fatalf("expected mid-game riichi_north hint to contain 報聽+1台(鎖手牌), got %+v", reqMid.Options)
		}
		actMid, err := policy.Decide(t.Context(), reqMid)
		if err != nil || actMid.DeclareRiichi || actMid.Tile != rules.NorthWind {
			t.Fatalf("mid-game narrow wait Decide = (%+v, %v), want normal discard NorthWind without Riichi", actMid, err)
		}
	})

	t.Run("value_honor_pair_protected_over_guest_wind_and_never_tolerates_plus_two_shanten", func(t *testing.T) {
		t.Parallel()
		// Equal shanten/ukeire/danger between shedding guest WestWind vs value RedDragon pair -> keeps RedDragon.
		view := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 45,
			Concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Suo4, rules.Suo5, rules.Suo6,
				rules.Tong7, rules.Tong8, rules.Tong9,
				rules.RedDragon, rules.RedDragon,
				rules.WestWind, rules.NorthWind,
				rules.Wan5, rules.Suo2, rules.Tong3, rules.Tong5,
			},
		}
		guestScore := scoreDiscardFeature(view, DiscardFeature{Tile: rules.WestWind, ShantenAfter: 2, Ukeire: 10, DangerScore: 18})
		valuePairScore := scoreDiscardFeature(view, DiscardFeature{Tile: rules.RedDragon, ShantenAfter: 2, Ukeire: 10, DangerScore: 18})
		if guestScore <= valuePairScore {
			t.Fatalf("guest wind discard score (%d) must exceed value honor pair discard score (%d)", guestScore, valuePairScore)
		}

		// +2 shanten must NEVER be sacrificed even for an 8-fan Pure Flush.
		shanten1Ordinary := scoreDiscardFeature(view, DiscardFeature{Tile: rules.Wan9, ShantenAfter: 1, Ukeire: 12})
		shanten3Flush := scoreDiscardFeature(view, DiscardFeature{
			Tile:         rules.Suo5,
			ShantenAfter: 3,
			Ukeire:       12,
			Fan:          FanEstimate{MaxFan: 8, Potential: 8, Labels: []string{"清一色"}, IsBigHand: true},
		})
		if shanten3Flush >= shanten1Ordinary {
			t.Fatalf("Shanten 3 flush (%d) must not beat Shanten 1 ordinary (%d) (+2 shanten forbidden)", shanten3Flush, shanten1Ordinary)
		}
	})
}

func TestHeuristic_PreventsClaimAndDiscardSameTile(t *testing.T) {
	t.Parallel()

	policy := NewHeuristicPolicy()

	t.Run("triplet_in_hand_never_pongs_fourth_copy", func(t *testing.T) {
		t.Parallel()
		// Bot holds 3 RedDragons (concealed triplet) and opponent declared riichi (so kong is skipped).
		// Must NOT choose ClaimPong (which would leave a dead 4th RedDragon to discard immediately).
		view := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 30,
			OpponentRiichi:    map[rules.Seat]bool{rules.Seat1: true},
			Concealed: []rules.Tile{
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.Wan2, rules.Wan3, rules.Wan4,
				rules.Suo3, rules.Suo4, rules.Suo5,
				rules.Tong6, rules.Tong7, rules.Tong8,
				rules.Wan7, rules.Wan8,
				rules.Tong2, rules.Tong2,
			},
		}
		prompt := rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.RedDragon,
			Options:     []rules.ClaimKind{rules.ClaimKong, rules.ClaimPong, rules.ClaimPass},
		}
		req := BuildClaimRequest(view, prompt, true)
		for _, opt := range req.Options {
			if opt.Action.Claim == rules.ClaimPong {
				t.Fatalf("BuildClaimRequest must exclude ClaimPong when bot already holds 3 copies of %v; opts=%+v", rules.RedDragon, req.Options)
			}
		}

		// Even if ClaimPong is passed directly to HeuristicPolicy, it must refuse to pong a triplet.
		directReq := DecisionRequest{
			Kind:        DecisionClaim,
			Seat:        rules.Seat2,
			TriggerTile: rules.RedDragon,
			State:       view,
			Options: []CandidateOption{
				{Key: "claim_pong", Label: "碰紅中", Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionClaim, Claim: rules.ClaimPong}},
				{Key: "claim_pass", Label: "過", Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionClaim, Claim: rules.ClaimPass}},
			},
		}
		act, err := policy.Decide(t.Context(), directReq)
		if err != nil {
			t.Fatalf("Decide error: %v", err)
		}
		if act.Claim != rules.ClaimPass {
			t.Fatalf("Decide claim = %v, want ClaimPass (must not pong existing triplet)", act.Claim)
		}
	})

	t.Run("chow_requiring_same_tile_discard_is_filtered_and_rejected", func(t *testing.T) {
		t.Parallel()
		// Bot already holds complete sequence Wan3-Wan4-Wan5. Chowing Wan4 with Wan3+Wan5
		// would leave Wan4 only to be discarded back (pure kuikae).
		view := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 20,
			OwnMelds: []rules.PublicMeld{{
				Kind:  rules.MeldPong,
				Tiles: []rules.Tile{rules.GreenDragon, rules.GreenDragon, rules.GreenDragon},
			}},
			Concealed: []rules.Tile{
				rules.Wan3, rules.Wan4, rules.Wan5,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Tong5, rules.Tong6, rules.Tong7,
				rules.Wan8, rules.Wan8,
				rules.Tong1, rules.Suo9,
			},
		}
		chowOpt := rules.ChowOption{Tiles: [3]rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5}}
		prompt := rules.ClaimPromptEvent{
			Seat:        rules.Seat2,
			TriggerTile: rules.Wan4,
			Options:     []rules.ClaimKind{rules.ClaimChow, rules.ClaimPass},
			ChowOptions: []rules.ChowOption{chowOpt},
		}
		req := BuildClaimRequest(view, prompt, true)
		for _, opt := range req.Options {
			if opt.Action.Claim == rules.ClaimChow {
				t.Fatalf("BuildClaimRequest must filter kuikae chow option %+v; opts=%+v", chowOpt, req.Options)
			}
		}

		baseShanten := Shanten16(view.Concealed, len(view.OwnMelds))
		if gain := evaluateChowClaimGain(view, rules.Wan4, baseShanten, chowOpt); gain != 0 {
			t.Fatalf("evaluateChowClaimGain for kuikae chow = %d, want 0", gain)
		}
	})

	t.Run("discard_excludes_just_claimed_tile_when_alternatives_exist", func(t *testing.T) {
		t.Parallel()
		// Even if the just-claimed tile Wan4 looks like the worst orphan, BuildDiscardRequest and
		// HeuristicPolicy must not discard Wan4 immediately when other tiles exist.
		view := BoardView{
			Seat:              rules.Seat2,
			Dealer:            rules.Seat1,
			RoundWind:         rules.WindEast,
			SeatWind:          rules.WindSouth,
			DrawableRemaining: 40,
			JustClaimedTile:   rules.Wan4,
			OwnMelds: []rules.PublicMeld{{
				Kind:  rules.MeldChow,
				Tiles: []rules.Tile{rules.Wan3, rules.Wan4, rules.Wan5},
			}},
			Concealed: []rules.Tile{
				rules.Wan4, // orphan copy of just-claimed tile
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Tong5, rules.Tong6, rules.Tong7,
				rules.Wan7, rules.Wan8, rules.Wan9,
				rules.Tong2, rules.Tong2,
				rules.Suo8, rules.Suo8,
			},
		}
		req := BuildDiscardRequest(view, true)
		for _, opt := range req.Options {
			if opt.Action.Tile == rules.Wan4 {
				t.Fatalf("BuildDiscardRequest must exclude JustClaimedTile %v when alternatives exist", rules.Wan4)
			}
		}

		// Also verify HeuristicPolicy directly even when caller manually includes Wan4 in Options.
		manualReq := DecisionRequest{
			Kind:  DecisionDiscard,
			Seat:  rules.Seat2,
			State: view,
			Options: []CandidateOption{
				{Key: "discard_4m", Label: "打出四萬", Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.Wan4}},
				{Key: "discard_8s", Label: "打出八條", Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.Suo8}},
			},
		}
		act, err := policy.Decide(t.Context(), manualReq)
		if err != nil {
			t.Fatalf("Decide error: %v", err)
		}
		if act.Tile == rules.Wan4 {
			t.Fatalf("HeuristicPolicy discarded JustClaimedTile %v despite alternative", rules.Wan4)
		}
	})

	t.Run("discard_allows_just_claimed_tile_if_no_alternative_exists", func(t *testing.T) {
		t.Parallel()
		view := BoardView{
			Seat:            rules.Seat2,
			JustClaimedTile: rules.Wan4,
			Concealed:       []rules.Tile{rules.Wan4},
		}
		req := BuildDiscardRequest(view, true)
		if len(req.Options) != 1 || req.Options[0].Action.Tile != rules.Wan4 {
			t.Fatalf("expected sole legal discard Wan4 when no alternatives exist, got %+v", req.Options)
		}
	})
}
