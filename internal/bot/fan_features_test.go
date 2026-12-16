package bot

import (
	"slices"
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestEvaluateTenpaiFan_ExactRulesScoring(t *testing.T) {
	t.Parallel()

	// Concealed Half-Flush (Wan + RedDragon + EastWind) waiting on Wan4 / Wan7 (16 tiles).
	halfFlush16 := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan5, rules.Wan6,
		rules.Wan7, rules.Wan8, rules.Wan9,
		rules.Wan9, rules.Wan9, rules.Wan9,
		rules.RedDragon, rules.RedDragon, rules.RedDragon,
		rules.EastWind, rules.EastWind,
	}
	// Concealed Full-Flush (Wan only) waiting on Wan4 / Wan7 (16 tiles).
	fullFlush16 := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan2, rules.Wan3, rules.Wan4,
		rules.Wan5, rules.Wan6,
		rules.Wan7, rules.Wan8, rules.Wan9,
		rules.Wan8, rules.Wan8, rules.Wan8,
		rules.Wan1, rules.Wan1,
	}
	// Open All-Triplets waiting on RedDragon / Suo9 (13 concealed + 1 open Pong).
	openAllTriplets13 := []rules.Tile{
		rules.Wan1, rules.Wan1, rules.Wan1,
		rules.Suo5, rules.Suo5, rules.Suo5,
		rules.Tong7, rules.Tong7, rules.Tong7,
		rules.RedDragon, rules.RedDragon,
		rules.Suo9, rules.Suo9,
	}
	openPongMeld := []rules.PublicMeld{{
		Kind:  rules.MeldPong,
		Tiles: []rules.Tile{rules.Tong2, rules.Tong2, rules.Tong2},
	}}

	cases := []struct {
		name           string
		view           BoardView
		concealed      []rules.Tile
		declareRiichi  bool
		wantMinAtLeast int
		wantMaxAtLeast int
		wantBigHand    bool
		wantLabel      string
		wantHintSub    string
	}{
		{
			name: "concealed half flush with red dragon mid-game",
			view: BoardView{
				Seat:              rules.Seat2,
				Dealer:            rules.Seat1,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindSouth,
				DrawableRemaining: 40,
				River:             []rules.DiscardRecord{{Seat: rules.Seat2, Tile: rules.Tong1}},
			},
			concealed:      halfFlush16,
			declareRiichi:  false,
			wantMinAtLeast: 6, // 混一色4 + 紅中1 + 門清1
			wantMaxAtLeast: 8, // +2 from 門清自摸3 replacing 門清1
			wantBigHand:    true,
			wantLabel:      "混一色",
			wantHintSub:    "預估",
		},
		{
			name: "concealed half flush with first-round TianTing +8",
			view: BoardView{
				Seat:              rules.Seat1,
				Dealer:            rules.Seat1,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindEast,
				DrawableRemaining: 64,
			},
			concealed:      halfFlush16,
			declareRiichi:  true,
			wantMinAtLeast: 15, // 莊家1 + 混一色4 + 紅中1 + 門清1 + 天聽8
			wantMaxAtLeast: 17, // self-draw
			wantBigHand:    true,
			wantLabel:      "天聽",
			wantHintSub:    "台",
		},
		{
			name: "concealed half flush with regular Riichi +1 after discard",
			view: BoardView{
				Seat:              rules.Seat2,
				Dealer:            rules.Seat1,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindSouth,
				DrawableRemaining: 36,
				River:             []rules.DiscardRecord{{Seat: rules.Seat2, Tile: rules.Tong1}},
			},
			concealed:      halfFlush16,
			declareRiichi:  true,
			wantMinAtLeast: 7, // 混一色4 + 紅中1 + 門清1 + 立直1
			wantMaxAtLeast: 9,
			wantBigHand:    true,
			wantLabel:      "混一色",
			wantHintSub:    "預估",
		},
		{
			name: "concealed full flush with dealer streak and seat flower",
			view: BoardView{
				Seat:              rules.Seat1,
				Dealer:            rules.Seat1,
				DealerStreak:      2,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindEast,
				OwnFlowers:        []rules.Tile{rules.FlowerSpring}, // East seat flower +1
				DrawableRemaining: 40,
				River:             []rules.DiscardRecord{{Seat: rules.Seat1, Tile: rules.Tong1}},
			},
			concealed:      fullFlush16,
			declareRiichi:  false,
			wantMinAtLeast: 15, // 清一色8 + 莊家1 + 連2拉2(4) + 正花1 + 門清1
			wantMaxAtLeast: 17,
			wantBigHand:    true,
			wantLabel:      "清一色",
			wantHintSub:    "清一色",
		},
		{
			name: "open all triplets with red dragon",
			view: BoardView{
				Seat:              rules.Seat3,
				Dealer:            rules.Seat1,
				RoundWind:         rules.WindEast,
				SeatWind:          rules.WindWest,
				OwnMelds:          openPongMeld,
				DrawableRemaining: 30,
			},
			concealed:      openAllTriplets13,
			declareRiichi:  false,
			wantMinAtLeast: 4, // 碰碰胡4 (+三暗刻2/+紅中1 depending on wait)
			wantMaxAtLeast: 7,
			wantBigHand:    true,
			wantLabel:      "碰碰胡",
			wantHintSub:    "碰碰胡",
		},
		{
			name:           "partial zero-value BoardView safely scores without panicking",
			view:           BoardView{},
			concealed:      fullFlush16,
			declareRiichi:  false,
			wantMinAtLeast: 9, // 清一色8 + 門清1 (with safe defaults)
			wantMaxAtLeast: 11,
			wantBigHand:    true,
			wantLabel:      "清一色",
			wantHintSub:    "預估",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			est := EvaluateTenpaiFan(tc.view, tc.concealed, tc.declareRiichi)
			if est.MinFan < tc.wantMinAtLeast {
				t.Fatalf("MinFan = %d, want >= %d (est=%+v)", est.MinFan, tc.wantMinAtLeast, est)
			}
			if est.MaxFan < tc.wantMaxAtLeast {
				t.Fatalf("MaxFan = %d, want >= %d (est=%+v)", est.MaxFan, tc.wantMaxAtLeast, est)
			}
			if est.IsBigHand != tc.wantBigHand {
				t.Fatalf("IsBigHand = %v, want %v (est=%+v)", est.IsBigHand, tc.wantBigHand, est)
			}
			if tc.wantLabel != "" && !slices.Contains(est.Labels, tc.wantLabel) {
				t.Fatalf("Labels = %v, want to contain %q", est.Labels, tc.wantLabel)
			}
			hint := est.FormatTenpaiHint()
			if tc.wantHintSub != "" && !strings.Contains(hint, tc.wantHintSub) {
				t.Fatalf("FormatTenpaiHint() = %q, want to contain %q", hint, tc.wantHintSub)
			}
		})
	}
}

func TestEvaluateHandPotential_ConstructionRoutes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		view           BoardView
		concealed      []rules.Tile
		melds          []rules.PublicMeld
		wantBigHand    bool
		wantMinPot     int
		wantLabel      string
		wantNoBigLabel bool
	}{
		{
			name: "pure flush construction (13 Wan + 3 scatter)",
			view: BoardView{Seat: rules.Seat1, RoundWind: rules.WindEast, SeatWind: rules.WindEast},
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3, rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Wan7, rules.Wan8, rules.Wan9, rules.Wan2, rules.Wan4, rules.Wan6, rules.Wan8,
				rules.Suo1, rules.Tong5, rules.Tong9,
			},
			wantBigHand: true,
			wantMinPot:  7,
			wantLabel:   "清一色",
		},
		{
			name: "half flush construction (10 Suo + 4 honors)",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Suo1, rules.Suo2, rules.Suo3, rules.Suo4, rules.Suo5,
				rules.Suo6, rules.Suo7, rules.Suo8, rules.Suo8, rules.Suo9,
				rules.RedDragon, rules.RedDragon, rules.SouthWind, rules.SouthWind,
				rules.Wan3, rules.Tong7,
			},
			wantBigHand: true,
			wantMinPot:  4,
			wantLabel:   "混一色",
		},
		{
			name: "all triplets construction (3 triplets + 3 pairs)",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Wan2, rules.Wan2, rules.Wan2,
				rules.Suo5, rules.Suo5, rules.Suo5,
				rules.Tong8, rules.Tong8, rules.Tong8,
				rules.Wan9, rules.Wan9,
				rules.Tong3, rules.Tong3,
				rules.NorthWind, rules.NorthWind,
				rules.Suo1,
			},
			wantBigHand: true,
			wantMinPot:  4,
			wantLabel:   "碰碰胡",
		},
		{
			name: "three concealed triplets construction",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Wan2, rules.Wan2, rules.Wan2,
				rules.Suo5, rules.Suo5, rules.Suo5,
				rules.Tong8, rules.Tong8, rules.Tong8,
				rules.Wan4, rules.Wan5, rules.Suo2, rules.Suo3,
				rules.Tong1, rules.Tong2, rules.Tong4,
			},
			wantBigHand: true,
			wantMinPot:  3,
			wantLabel:   "三暗刻",
		},
		{
			name: "big/small three dragons construction",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.GreenDragon, rules.GreenDragon, rules.GreenDragon,
				rules.WhiteDragon, rules.WhiteDragon,
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Suo4, rules.Suo5, rules.Tong6, rules.Tong7, rules.Tong9,
			},
			wantBigHand: true,
			wantMinPot:  5,
			wantLabel:   "三元",
		},
		{
			name: "pure straight potential",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Wan7, rules.Wan8, rules.Wan9,
				rules.Suo2, rules.Suo3, rules.Tong4, rules.Tong5,
				rules.Tong7, rules.Tong8, rules.NorthWind,
			},
			wantBigHand: false,
			wantMinPot:  2,
			wantLabel:   "一條龍",
		},
		{
			name: "all simples without terminals or honors",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Wan2, rules.Wan3, rules.Wan4,
				rules.Wan5, rules.Wan6, rules.Wan7,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Suo6, rules.Suo7,
				rules.Tong3, rules.Tong4, rules.Tong5,
				rules.Tong7, rules.Tong8,
			},
			wantBigHand: false,
			wantMinPot:  1,
			wantLabel:   "斷么",
		},
		{
			name: "ordinary mixed scattered hand is NOT flagged as big hand",
			view: BoardView{Seat: rules.Seat2, RoundWind: rules.WindEast, SeatWind: rules.WindSouth},
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan3, rules.Wan7, rules.Wan9,
				rules.Suo2, rules.Suo4, rules.Suo6, rules.Suo8,
				rules.Tong1, rules.Tong3, rules.Tong5, rules.Tong9,
				rules.WestWind, rules.NorthWind, rules.Suo9, rules.Wan5,
			},
			wantBigHand:    false,
			wantMinPot:     0,
			wantNoBigLabel: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			est := EvaluateHandPotential(tc.view, tc.concealed, tc.melds)
			if est.IsBigHand != tc.wantBigHand {
				t.Fatalf("IsBigHand = %v, want %v (est=%+v)", est.IsBigHand, tc.wantBigHand, est)
			}
			if est.Potential < tc.wantMinPot {
				t.Fatalf("Potential = %d, want >= %d (est=%+v)", est.Potential, tc.wantMinPot, est)
			}
			if tc.wantLabel != "" {
				found := slices.ContainsFunc(est.Labels, func(lbl string) bool {
					return strings.Contains(lbl, tc.wantLabel)
				})
				if !found {
					t.Fatalf("Labels = %v, want label containing %q (est=%+v)", est.Labels, tc.wantLabel, est)
				}
			}
			if tc.wantNoBigLabel && est.FormatPotentialHint() != "" {
				t.Fatalf("expected empty potential hint for scattered hand, got %q", est.FormatPotentialHint())
			}
		})
	}
}

func TestFirstRoundAndEarlyMidGameHelpers(t *testing.T) {
	t.Parallel()

	if !isFirstRoundUnbroken(BoardView{Seat: rules.Seat1}) {
		t.Fatal("fresh seat with no melds or discards must be first round unbroken")
	}
	if isFirstRoundUnbroken(BoardView{
		Seat:  rules.Seat1,
		River: []rules.DiscardRecord{{Seat: rules.Seat1, Tile: rules.Wan1}},
	}) {
		t.Fatal("seat that already discarded must not be first round unbroken")
	}
	if isFirstRoundUnbroken(BoardView{
		Seat: rules.Seat1,
		PublicMelds: map[rules.Seat][]rules.PublicMeld{
			rules.Seat2: {{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Wan1, rules.Wan1, rules.Wan1}}},
		},
	}) {
		t.Fatal("any opponent meld breaks first round")
	}

	if !isEarlyMidGame(BoardView{DrawableRemaining: 40}) {
		t.Fatal("40 remaining must be early/mid game")
	}
	if !isEarlyMidGame(BoardView{DrawableRemaining: 0}) {
		t.Fatal("unspecified 0 remaining (test default) treated as early/mid game")
	}
	if isEarlyMidGame(BoardView{DrawableRemaining: 20}) {
		t.Fatal("20 remaining must be late game (not early/mid)")
	}
}
