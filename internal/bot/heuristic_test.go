package bot

import (
	"errors"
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
}
