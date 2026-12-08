package rules_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestScore_ValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     rules.ScoreContext
		wantErr error
	}{
		{
			name:    "unknown win kind rejected",
			ctx:     rules.ScoreContext{Winner: rules.Seat1, Dealer: rules.Seat1, RoundWind: rules.WindEast, SeatWind: rules.WindEast},
			wantErr: rules.ErrInvalidScoreContext,
		},
		{
			name: "discard win without payer rejected",
			ctx: rules.ScoreContext{
				WinKind:   rules.WinDiscard,
				Winner:    rules.Seat2,
				Dealer:    rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindSouth,
			},
			wantErr: rules.ErrInvalidScoreContext,
		},
		{
			name: "negative base rejected",
			ctx: rules.ScoreContext{
				WinKind:   rules.WinEightImmortals,
				Winner:    rules.Seat1,
				Dealer:    rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindEast,
				Base:      -100,
				PerFan:    200,
			},
			wantErr: rules.ErrInvalidScoreContext,
		},
		{
			name: "duplicate flower rejected",
			ctx: rules.ScoreContext{
				WinKind:   rules.WinEightImmortals,
				Winner:    rules.Seat1,
				Dealer:    rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindEast,
				Flowers:   []rules.Tile{rules.FlowerSpring, rules.FlowerSpring},
			},
			wantErr: rules.ErrInvalidScoreContext,
		},
		{
			name: "non-winning hand rejected",
			ctx: rules.ScoreContext{
				Concealed: []rules.Tile{
					rules.Wan1, rules.Wan2, rules.Wan3,
					rules.Wan4, rules.Wan5, rules.Wan6,
					rules.Suo7, rules.Suo8, rules.Suo9,
					rules.Tong2, rules.Tong3, rules.Tong4,
					rules.EastWind, rules.SouthWind,
					rules.WhiteDragon, rules.WhiteDragon,
				},
				WinTile:   rules.WestWind,
				WinKind:   rules.WinSelfDraw,
				Winner:    rules.Seat2,
				Dealer:    rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindNorth,
			},
			wantErr: rules.ErrNotWinningHand,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := rules.Score(tt.ctx)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Score() err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestScore_HighestDecompositionChosen(t *testing.T) {
	t.Parallel()

	// 1,2,3 Wan x3 can be 3 triplets (三暗刻 2 + 門清 1 = 3) OR 3 sequences (一杯口 1 + 門清 1 = 2).
	// Scoring engine must choose the 3-triplet decomposition (3 fan).
	res, err := rules.Score(rules.ScoreContext{
		Concealed: []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Wan2, rules.Wan2, rules.Wan2,
			rules.Wan3, rules.Wan3, rules.Wan3,
			rules.Suo4, rules.Suo5, rules.Suo6,
			rules.Tong7, rules.Tong8,
			rules.RedDragon, rules.RedDragon,
		},
		WinTile:   rules.Tong9,
		WinKind:   rules.WinDiscard,
		Winner:    rules.Seat2,
		Payer:     rules.Seat3,
		Dealer:    rules.Seat1,
		RoundWind: rules.WindEast,
		SeatWind:  rules.WindNorth,
	})
	if err != nil {
		t.Fatalf("Score() unexpected err = %v", err)
	}
	if res.TotalFan != 3 {
		t.Fatalf("TotalFan = %d, want 3 (fans: %+v)", res.TotalFan, res.Fans)
	}
	assertHasFan(t, res, rules.FanThreeConcealedTriplets, 2)
	assertHasFan(t, res, rules.FanConcealed, 1)
}

func TestScore_SpecialWinsAndRobKong(t *testing.T) {
	t.Parallel()

	t.Run("rob kong", func(t *testing.T) {
		t.Parallel()
		res, err := rules.Score(rules.ScoreContext{
			Concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Suo9, rules.Suo9,
				rules.Tong2, rules.Tong3, rules.Tong4,
				rules.Tong6, rules.Tong7,
			},
			Melds: []rules.Meld{
				{Kind: rules.MeldPong, Tiles: []rules.Tile{rules.Suo2, rules.Suo2, rules.Suo2}},
			},
			WinTile:   rules.Tong8,
			WinKind:   rules.WinRobKong,
			Winner:    rules.Seat4,
			Payer:     rules.Seat2,
			Dealer:    rules.Seat1,
			RoundWind: rules.WindEast,
			SeatWind:  rules.WindWest,
		})
		if err != nil {
			t.Fatalf("Score() err = %v", err)
		}
		if res.TotalFan != 1 {
			t.Fatalf("TotalFan = %d, want 1 (fans: %+v)", res.TotalFan, res.Fans)
		}
		assertHasFan(t, res, rules.FanRobKong, 1)
		// Base 500 + 1*200 = 700 paid by Seat2.
		if res.Deltas[rules.Seat2] != -700 || res.Deltas[rules.Seat4] != 700 {
			t.Fatalf("Deltas = %+v, want Seat2=-700 Seat4=+700", res.Deltas)
		}
	})

	t.Run("seven rob one by non-dealer against dealer", func(t *testing.T) {
		t.Parallel()
		res, err := rules.Score(rules.ScoreContext{
			WinKind:      rules.WinSevenRobOne,
			Winner:       rules.Seat2,
			Payer:        rules.Seat1,
			Dealer:       rules.Seat1,
			DealerStreak: 1,
			RoundWind:    rules.WindEast,
			SeatWind:     rules.WindSouth,
		})
		if err != nil {
			t.Fatalf("Score() err = %v", err)
		}
		if res.TotalFan != 8 {
			t.Fatalf("TotalFan = %d, want 8", res.TotalFan)
		}
		if res.DealerExtraFan != 3 {
			t.Fatalf("DealerExtraFan = %d, want 3 (1 + 2*1)", res.DealerExtraFan)
		}
		// Dealer pays 500 + (8 + 3) * 200 = 2700.
		if res.Deltas[rules.Seat1] != -2700 || res.Deltas[rules.Seat2] != 2700 {
			t.Fatalf("Deltas = %+v, want Seat1=-2700 Seat2=+2700", res.Deltas)
		}
	})

	t.Run("eight immortals by dealer with streak 1", func(t *testing.T) {
		t.Parallel()
		res, err := rules.Score(rules.ScoreContext{
			WinKind:      rules.WinEightImmortals,
			Winner:       rules.Seat1,
			Dealer:       rules.Seat1,
			DealerStreak: 1,
			RoundWind:    rules.WindEast,
			SeatWind:     rules.WindEast,
		})
		if err != nil {
			t.Fatalf("Score() err = %v", err)
		}
		// 16 + 1 (莊家) + 2 (連１拉１) = 19 fan; each of 3 non-dealers pays 500 + 19*200 = 4300.
		if res.TotalFan != 19 {
			t.Fatalf("TotalFan = %d, want 19 (fans: %+v)", res.TotalFan, res.Fans)
		}
		if res.DealerExtraFan != 0 {
			t.Fatalf("DealerExtraFan = %d, want 0 when dealer is winner", res.DealerExtraFan)
		}
		if res.Deltas[rules.Seat2] != -4300 || res.Deltas[rules.Seat3] != -4300 ||
			res.Deltas[rules.Seat4] != -4300 || res.Deltas[rules.Seat1] != 12900 {
			t.Fatalf("Deltas = %+v, want -4300 each, +12900 for Seat1", res.Deltas)
		}
	})
}

func TestScore_Payments(t *testing.T) {
	t.Parallel()

	t.Run("non-dealer self draw 5 fan with dealer streak 1", func(t *testing.T) {
		t.Parallel()
		// Concealed self-draw (3) + 三色同順 (2) = 5 fan.
		res, err := rules.Score(rules.ScoreContext{
			Concealed: []rules.Tile{
				rules.Wan2, rules.Wan3, rules.Wan4,
				rules.Wan6, rules.Wan7, rules.Wan8,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Suo5, rules.Suo6,
				rules.Tong2, rules.Tong3, rules.Tong4,
				rules.WhiteDragon, rules.WhiteDragon,
			},
			WinTile:      rules.Suo7,
			WinKind:      rules.WinSelfDraw,
			Winner:       rules.Seat2,
			Dealer:       rules.Seat1,
			DealerStreak: 1,
			RoundWind:    rules.WindEast,
			SeatWind:     rules.WindNorth,
		})
		if err != nil {
			t.Fatalf("Score() err = %v", err)
		}
		if res.TotalFan != 5 {
			t.Fatalf("TotalFan = %d, want 5 (fans: %+v)", res.TotalFan, res.Fans)
		}
		// Dealer pays 500 + (5 + 1 + 2) * 200 = 2100; others pay 500 + 5 * 200 = 1500; winner gets 5100.
		if res.Deltas[rules.Seat1] != -2100 || res.Deltas[rules.Seat3] != -1500 ||
			res.Deltas[rules.Seat4] != -1500 || res.Deltas[rules.Seat2] != 5100 {
			t.Fatalf("Deltas = %+v, want Seat1=-2100 Seat3=-1500 Seat4=-1500 Seat2=+5100", res.Deltas)
		}
	})

	t.Run("non-dealer wins on dealer discard marks dealer extra fan", func(t *testing.T) {
		t.Parallel()
		// 門清 (1) + 一條龍 (2) = 3 fan; dealer streak 0 -> dealer pays 4 fan = 1300.
		res, err := rules.Score(rules.ScoreContext{
			Concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Wan7, rules.Wan8, rules.Wan9,
				rules.Suo5, rules.Suo6,
				rules.Tong2, rules.Tong3, rules.Tong4,
				rules.WhiteDragon, rules.WhiteDragon,
			},
			WinTile:      rules.Suo7,
			WinKind:      rules.WinDiscard,
			Winner:       rules.Seat2,
			Payer:        rules.Seat1,
			Dealer:       rules.Seat1,
			DealerStreak: 0,
			RoundWind:    rules.WindEast,
			SeatWind:     rules.WindNorth,
		})
		if err != nil {
			t.Fatalf("Score() err = %v", err)
		}
		if res.TotalFan != 3 {
			t.Fatalf("TotalFan = %d, want 3 (fans: %+v)", res.TotalFan, res.Fans)
		}
		if res.DealerExtraFan != 1 {
			t.Fatalf("DealerExtraFan = %d, want 1", res.DealerExtraFan)
		}
		if res.Deltas[rules.Seat1] != -1300 || res.Deltas[rules.Seat2] != 1300 ||
			res.Deltas[rules.Seat3] != 0 || res.Deltas[rules.Seat4] != 0 {
			t.Fatalf("Deltas = %+v, want Seat1=-1300 Seat2=+1300 others=0", res.Deltas)
		}
	})
}

func assertHasFan(t *testing.T, res rules.ScoreResult, id rules.FanID, wantPoints int) {
	t.Helper()
	for _, f := range res.Fans {
		if f.ID == id {
			if f.Points != wantPoints {
				t.Errorf("fan %v (%s) points = %d, want %d", id, f.Name, f.Points, wantPoints)
			}
			return
		}
	}
	t.Errorf("missing expected fan %v (%d pts) in %+v", id, wantPoints, res.Fans)
}

func TestScore_RiichiAndTianTing(t *testing.T) {
	t.Parallel()

	baseHand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong5, rules.Tong6, rules.Tong7,
		rules.Tong8, rules.Tong9,
		rules.EastWind, rules.EastWind,
	}

	t.Run("mid-hand concealed riichi scores 1 fan", func(t *testing.T) {
		t.Parallel()
		res, err := rules.Score(rules.ScoreContext{
			Concealed: baseHand,
			WinTile:   rules.Tong7,
			WinKind:   rules.WinDiscard,
			Winner:    rules.Seat2,
			Payer:     rules.Seat3,
			Dealer:    rules.Seat1,
			RoundWind: rules.WindSouth,
			SeatWind:  rules.WindWest,
			IsRiichi:  true,
		})
		if err != nil {
			t.Fatalf("Score: %v", err)
		}
		assertHasFan(t, res, rules.FanRiichi, 1)
		assertHasFan(t, res, rules.FanConcealed, 1)
		if res.TotalFan != 2 {
			t.Errorf("TotalFan = %d, want 2 (%+v)", res.TotalFan, res.Fans)
		}
	})

	t.Run("first-round tian ting scores 8 fan and replaces riichi", func(t *testing.T) {
		t.Parallel()
		res, err := rules.Score(rules.ScoreContext{
			Concealed:  baseHand,
			WinTile:    rules.Tong7,
			WinKind:    rules.WinSelfDraw,
			Winner:     rules.Seat2,
			Dealer:     rules.Seat1,
			RoundWind:  rules.WindSouth,
			SeatWind:   rules.WindWest,
			IsRiichi:   true,
			IsTianTing: true,
		})
		if err != nil {
			t.Fatalf("Score: %v", err)
		}
		assertHasFan(t, res, rules.FanTianTing, 8)
		assertHasFan(t, res, rules.FanConcealedSelfDraw, 3)
		for _, f := range res.Fans {
			if f.ID == rules.FanRiichi {
				t.Fatalf("FanRiichi must be replaced by FanTianTing, got %+v", res.Fans)
			}
		}
		if res.TotalFan != 11 {
			t.Errorf("TotalFan = %d, want 11 (TianTing 8 + ConcealedSelfDraw 3), got %+v", res.TotalFan, res.Fans)
		}
	})

	t.Run("2006 QKMJ streak-4 dealer riichi pinghu matches exact D13 fan order", func(t *testing.T) {
		t.Parallel()
		// Exact hand from 2006 PTT killercorp QKMJ screenshot:
		// 345678 Wan + 345678 Suo + 99 Suo (pair) + 67 Tong winning on 5 Tong (two-sided wait).
		hand := []rules.Tile{
			rules.Wan3, rules.Wan4, rules.Wan5,
			rules.Wan6, rules.Wan7, rules.Wan8,
			rules.Suo3, rules.Suo4, rules.Suo5,
			rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Suo9, rules.Suo9,
			rules.Tong6, rules.Tong7,
		}
		res, err := rules.Score(rules.ScoreContext{
			Concealed:    hand,
			WinTile:      rules.Tong5,
			WinKind:      rules.WinDiscard,
			Winner:       rules.Seat1,
			Payer:        rules.Seat3,
			Dealer:       rules.Seat1,
			DealerStreak: 4,
			RoundWind:    rules.WindEast,
			SeatWind:     rules.WindEast,
			IsRiichi:     true,
		})
		if err != nil {
			t.Fatalf("Score: %v", err)
		}
		wantOrder := []rules.FanID{
			rules.FanDealer,
			rules.FanConcealed,
			rules.FanPingHu,
			rules.FanRiichi,
			rules.FanDealerStreak,
		}
		gotOrder := make([]rules.FanID, len(res.Fans))
		for i, f := range res.Fans {
			gotOrder[i] = f.ID
		}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("fan order = %v, want %v (fans=%+v)", gotOrder, wantOrder, res.Fans)
		}
		if res.TotalFan != 13 {
			t.Fatalf("TotalFan = %d, want 13", res.TotalFan)
		}
	})

	t.Run("tian ting appears after standard fans and before dealer streak", func(t *testing.T) {
		t.Parallel()
		handWithRed := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo1, rules.Suo2, rules.Suo3,
			rules.RedDragon, rules.RedDragon, rules.RedDragon,
			rules.Tong5, rules.Tong6,
			rules.EastWind, rules.EastWind,
		}
		res, err := rules.Score(rules.ScoreContext{
			Concealed:    handWithRed,
			WinTile:      rules.Tong7,
			WinKind:      rules.WinDiscard,
			Winner:       rules.Seat1,
			Payer:        rules.Seat2,
			Dealer:       rules.Seat1,
			DealerStreak: 2,
			RoundWind:    rules.WindSouth,
			SeatWind:     rules.WindWest,
			IsRiichi:     true,
			IsTianTing:   true,
		})
		if err != nil {
			t.Fatalf("Score: %v", err)
		}
		n := len(res.Fans)
		if n < 3 || res.Fans[n-2].ID != rules.FanTianTing || res.Fans[n-1].ID != rules.FanDealerStreak {
			t.Fatalf("expected TianTing right before DealerStreak at tail, got %+v", res.Fans)
		}
	})

	t.Run("open-meld ready declaration scores zero FanRiichi", func(t *testing.T) {
		t.Parallel()
		concealed := []rules.Tile{
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Suo1, rules.Suo2, rules.Suo3,
			rules.Tong5, rules.Tong6,
			rules.EastWind, rules.EastWind,
		}
		melds := []rules.Meld{{
			Kind:     rules.MeldPong,
			Tiles:    []rules.Tile{rules.Suo7, rules.Suo7, rules.Suo7},
			FromSeat: rules.Seat3,
		}}
		res, err := rules.Score(rules.ScoreContext{
			Concealed: concealed,
			Melds:     melds,
			WinTile:   rules.Tong7,
			WinKind:   rules.WinDiscard,
			Winner:    rules.Seat2,
			Payer:     rules.Seat3,
			Dealer:    rules.Seat1,
			RoundWind: rules.WindSouth,
			SeatWind:  rules.WindWest,
			IsRiichi:  true,
		})
		if err != nil {
			t.Fatalf("Score: %v", err)
		}
		for _, f := range res.Fans {
			if f.ID == rules.FanRiichi || f.ID == rules.FanTianTing {
				t.Fatalf("open-meld ready declaration must not score Riichi/TianTing, got %+v", res.Fans)
			}
		}
	})
}

func TestScore_PopulatesWinTile(t *testing.T) {
	t.Parallel()

	baseConcealed := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo1, rules.Suo2, rules.Suo3,
		rules.Suo4, rules.Suo5, rules.Suo6,
		rules.Tong5, rules.Tong6,
		rules.EastWind, rules.EastWind,
	}

	cases := []struct {
		name      string
		winKind   rules.WinKind
		winTile   rules.Tile
		payer     rules.Seat
		concealed []rules.Tile
		flowers   []rules.Tile
	}{
		{
			name:      "discard_win",
			winKind:   rules.WinDiscard,
			winTile:   rules.Tong7,
			payer:     rules.Seat3,
			concealed: baseConcealed,
		},
		{
			name:      "self_draw_win",
			winKind:   rules.WinSelfDraw,
			winTile:   rules.Tong4,
			concealed: baseConcealed,
		},
		{
			name:      "rob_kong_win",
			winKind:   rules.WinRobKong,
			winTile:   rules.Tong7,
			payer:     rules.Seat4,
			concealed: baseConcealed,
		},
		{
			name:    "flower_win_preserves_flower_tile",
			winKind: rules.WinEightImmortals,
			winTile: rules.FlowerBamboo,
			flowers: []rules.Tile{
				rules.FlowerSpring, rules.FlowerSummer, rules.FlowerAutumn, rules.FlowerWinter,
				rules.FlowerPlum, rules.FlowerOrchid, rules.FlowerChrysanthemum, rules.FlowerBamboo,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := rules.Score(rules.ScoreContext{
				Concealed: tc.concealed,
				Flowers:   tc.flowers,
				WinTile:   tc.winTile,
				WinKind:   tc.winKind,
				Winner:    rules.Seat2,
				Payer:     tc.payer,
				Dealer:    rules.Seat1,
				RoundWind: rules.WindEast,
				SeatWind:  rules.WindSouth,
			})
			if err != nil {
				t.Fatalf("Score: %v", err)
			}
			if res.WinTile != tc.winTile {
				t.Fatalf("res.WinTile = %v, want %v", res.WinTile, tc.winTile)
			}
		})
	}
}
