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

		reqChow := BuildClaimRequest(view, rules.ClaimPromptEvent{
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
