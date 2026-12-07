package rules_test

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func makeSnapshotBalances() map[rules.Seat]int {
	return map[rules.Seat]int{
		rules.Seat1: 20000,
		rules.Seat2: 20000,
		rules.Seat3: 20000,
		rules.Seat4: 20000,
	}
}

func TestMatchEngine_HandSnapshotFor_UnavailableStates(t *testing.T) {
	t.Parallel()

	m, err := rules.NewMatchEngine(rand.NewPCG(1, 2))
	if err != nil {
		t.Fatalf("NewMatchEngine: %v", err)
	}
	if _, ok := m.HandSnapshotFor(rules.Seat1); ok {
		t.Fatal("expected ok=false before StartMatch")
	}

	if _, err := m.StartMatch(makeSnapshotBalances()); err != nil {
		t.Fatalf("StartMatch: %v", err)
	}
	if _, ok := m.HandSnapshotFor(rules.SeatUnknown); ok {
		t.Fatal("expected ok=false for SeatUnknown")
	}
}

func TestMatchEngine_HandSnapshotFor_ConcealedKongMaskingAndReveal(t *testing.T) {
	t.Parallel()

	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Wan2, rules.Wan3, rules.Wan4,
			rules.Suo2, rules.Suo3, rules.Suo4,
			rules.Tong2, rules.Tong3, rules.Tong4,
			rules.Tong7, rules.Tong8, rules.Tong9,
		},
		rules.Seat2: {
			rules.Wan5, rules.Wan5, rules.Wan6, rules.Wan7,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
		rules.Seat3: {
			rules.Wan8, rules.Wan8, rules.Wan9, rules.Wan9,
			rules.Suo1, rules.Suo1, rules.Suo9, rules.Suo9,
			rules.Tong1, rules.Tong1, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.WhiteDragon, rules.WhiteDragon,
		},
		rules.Seat4: {
			rules.Wan5, rules.Wan6, rules.Wan7, rules.Wan8,
			rules.Suo5, rules.Suo6, rules.Suo7, rules.Suo8,
			rules.Tong5, rules.Tong6, rules.EastWind, rules.SouthWind,
			rules.WestWind, rules.NorthWind, rules.RedDragon, rules.GreenDragon,
		},
	}

	m, err := rules.NewMatchEngine(
		nil,
		rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
			return buildDeterministicWall(t, rules.Seat1, hands, rules.WhiteDragon, []rules.Tile{rules.WhiteDragon}), nil
		}),
		rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
	)
	if err != nil {
		t.Fatalf("NewMatchEngine: %v", err)
	}
	if _, err := m.StartMatch(makeSnapshotBalances()); err != nil {
		t.Fatalf("StartMatch: %v", err)
	}

	// Seat1 should have a concealed kong self-declare prompt visible ONLY to Seat1.
	snap1, ok := m.HandSnapshotFor(rules.Seat1)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat1) = false, want true")
	}
	if !slices.Contains(snap1.Private.SelfPrompt, rules.SelfDeclareConcealedKong) {
		t.Fatalf("Seat1 SelfPrompt = %v, want SelfDeclareConcealedKong", snap1.Private.SelfPrompt)
	}
	if snap1.Private.SelfPromptDetail == nil || !slices.Contains(snap1.Private.SelfPromptDetail.ConcealedKongTiles, rules.Wan1) {
		t.Fatalf("Seat1 SelfPromptDetail = %+v, want Wan1 concealed kong", snap1.Private.SelfPromptDetail)
	}
	if snap1.Revealed != nil {
		t.Fatalf("Revealed before hand end = %+v, want nil", snap1.Revealed)
	}

	snap2, ok := m.HandSnapshotFor(rules.Seat2)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat2) = false, want true")
	}
	if len(snap2.Private.SelfPrompt) != 0 || snap2.Private.SelfPromptDetail != nil {
		t.Fatalf("Seat2 leaked Seat1 SelfPrompt: %+v", snap2.Private)
	}
	if snap2.Private.LastDrawn != rules.TileInvalid {
		t.Fatalf("Seat2 leaked LastDrawn = %v, want TileInvalid", snap2.Private.LastDrawn)
	}

	// Seat1 declares concealed kong of Wan1 -> supplement draw WhiteDragon -> Seat1 can SelfWin.
	if _, err := m.Apply(rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareConcealedKong,
		Tile:        rules.Wan1,
	}, 0); err != nil {
		t.Fatalf("Apply ConcealedKong: %v", err)
	}

	// Before hand ends: Seat1 sees own concealed kong face; Seat2 sees masked concealed kong (Tiles empty).
	snap1AfterKong, ok := m.HandSnapshotFor(rules.Seat1)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat1) after kong = false")
	}
	if len(snap1AfterKong.Seats[rules.Seat1].Melds) != 1 || len(snap1AfterKong.Seats[rules.Seat1].Melds[0].Tiles) != 4 {
		t.Fatalf("Seat1 own concealed kong should show 4 tiles, got %+v", snap1AfterKong.Seats[rules.Seat1].Melds)
	}

	snap2AfterKong, ok := m.HandSnapshotFor(rules.Seat2)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat2) after kong = false")
	}
	if len(snap2AfterKong.Seats[rules.Seat1].Melds) != 1 {
		t.Fatalf("Seat2 should see 1 meld for Seat1, got %+v", snap2AfterKong.Seats[rules.Seat1].Melds)
	}
	if got := snap2AfterKong.Seats[rules.Seat1].Melds[0]; got.Kind != rules.MeldConcealedKong || len(got.Tiles) != 0 {
		t.Fatalf("Seat2 leaked Seat1 concealed kong faces: %+v", got)
	}
	if snap2AfterKong.Revealed != nil {
		t.Fatalf("Seat2 Revealed before win = %+v, want nil", snap2AfterKong.Revealed)
	}

	if !snap1AfterKong.Private.WaitingDraw || !snap1AfterKong.Private.IsSupplementDraw {
		t.Fatalf("Seat1 after kong should be waiting for supplement draw, got %+v", snap1AfterKong.Private)
	}
	if snap2AfterKong.Private.WaitingDraw || snap2AfterKong.Private.IsSupplementDraw {
		t.Fatalf("Seat2 should not see Seat1 WaitingDraw, got %+v", snap2AfterKong.Private)
	}

	// Seat1 draws the supplement tile (WhiteDragon) -> enters SelfDeclare with SelfWin.
	if _, err := m.Apply(rules.PlayerAction{
		Seat: rules.Seat1,
		Kind: rules.ActionDraw,
	}, 0); err != nil {
		t.Fatalf("Apply supplement Draw: %v", err)
	}

	// Seat1 declares SelfWin -> hand revealed!
	if _, err := m.Apply(rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}, 0); err != nil {
		t.Fatalf("Apply SelfWin: %v", err)
	}

	snap2Revealed, ok := m.HandSnapshotFor(rules.Seat2)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat2) after win = false")
	}
	if len(snap2Revealed.Revealed) != 4 {
		t.Fatalf("Revealed seats = %d, want 4", len(snap2Revealed.Revealed))
	}
	if len(snap2Revealed.Seats[rules.Seat1].Melds[0].Tiles) != 4 {
		t.Fatalf("Seat2 should see unmasked concealed kong after reveal, got %+v", snap2Revealed.Seats[rules.Seat1].Melds[0])
	}
}

func TestMatchEngine_HandSnapshotFor_ClaimPromptIsolationAndDefensiveCopy(t *testing.T) {
	t.Parallel()

	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan3, rules.Wan5, rules.Wan7,
			rules.Suo1, rules.Suo3, rules.Suo5, rules.Suo7,
			rules.Tong1, rules.Tong3, rules.Tong5, rules.Tong7,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
		},
		rules.Seat2: {
			rules.RedDragon, rules.RedDragon, rules.Wan2, rules.Wan4,
			rules.Wan6, rules.Wan8, rules.Suo2, rules.Suo4,
			rules.Suo6, rules.Suo8, rules.Tong2, rules.Tong4,
			rules.Tong6, rules.Tong8, rules.WhiteDragon, rules.GreenDragon,
		},
		rules.Seat3: {
			rules.Wan1, rules.Wan2, rules.Wan9, rules.Wan9,
			rules.Suo1, rules.Suo2, rules.Suo9, rules.Suo9,
			rules.Tong1, rules.Tong2, rules.Tong9, rules.Tong9,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind,
		},
		rules.Seat4: {
			rules.Wan3, rules.Wan4, rules.Wan7, rules.Wan8,
			rules.Suo3, rules.Suo4, rules.Suo7, rules.Suo8,
			rules.Tong3, rules.Tong4, rules.Tong7, rules.Tong8,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.WhiteDragon,
		},
	}

	m, err := rules.NewMatchEngine(
		nil,
		rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
			return buildDeterministicWall(t, rules.Seat1, hands, rules.RedDragon, nil), nil
		}),
		rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
	)
	if err != nil {
		t.Fatalf("NewMatchEngine: %v", err)
	}
	if _, err := m.StartMatch(makeSnapshotBalances()); err != nil {
		t.Fatalf("StartMatch: %v", err)
	}
	if _, err := m.Apply(rules.PlayerAction{
		Seat: rules.Seat1,
		Kind: rules.ActionDiscard,
		Tile: rules.RedDragon,
	}, 0); err != nil {
		t.Fatalf("Apply Discard RedDragon: %v", err)
	}

	snap2, ok := m.HandSnapshotFor(rules.Seat2)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat2) = false")
	}
	if !slices.Contains(snap2.Private.Claims, rules.ClaimPong) || snap2.Private.ClaimPromptDetail == nil {
		t.Fatalf("Seat2 Claims = %v, Detail = %+v, want ClaimPong", snap2.Private.Claims, snap2.Private.ClaimPromptDetail)
	}

	for _, other := range []rules.Seat{rules.Seat1, rules.Seat3, rules.Seat4} {
		snap, ok := m.HandSnapshotFor(other)
		if !ok {
			t.Fatalf("HandSnapshotFor(%v) = false", other)
		}
		if len(snap.Private.Claims) != 0 || snap.Private.ClaimPromptDetail != nil {
			t.Fatalf("seat %v leaked Seat2 claim options: %+v", other, snap.Private)
		}
	}

	// Mutate every mutable collection on snap2 and verify engine state is unaffected.
	origTile := snap2.Private.Concealed[0]
	snap2.Private.Concealed[0] = rules.FlowerSpring
	snap2.Private.Claims[0] = rules.ClaimWin
	snap2.Discards[0].Tile = rules.FlowerSpring
	snap2.Riichi[rules.Seat1] = true
	snap2.ReadySeats[rules.Seat1] = true

	snap2Fresh, ok := m.HandSnapshotFor(rules.Seat2)
	if !ok {
		t.Fatal("HandSnapshotFor(Seat2) fresh = false")
	}
	if snap2Fresh.Private.Concealed[0] != origTile {
		t.Fatalf("concealed hand mutated through snapshot: got %v, want %v", snap2Fresh.Private.Concealed[0], origTile)
	}
	if snap2Fresh.Private.Claims[0] != rules.ClaimPong {
		t.Fatalf("claims mutated through snapshot: got %v, want ClaimPong", snap2Fresh.Private.Claims[0])
	}
	if snap2Fresh.Discards[0].Tile != rules.RedDragon {
		t.Fatalf("discards mutated through snapshot: got %v, want RedDragon", snap2Fresh.Discards[0].Tile)
	}
	if snap2Fresh.Riichi[rules.Seat1] || snap2Fresh.ReadySeats[rules.Seat1] {
		t.Fatal("riichi or ready map mutated through snapshot")
	}
}

func TestMatchEngine_HandSnapshotFor_LastDrawnLifecycle(t *testing.T) {
	t.Parallel()

	assertAllSeatsLastDrawnInvalid := func(t *testing.T, m *rules.MatchEngine, phaseDesc string) {
		t.Helper()
		for _, seat := range rules.AllSeats {
			snap, ok := m.HandSnapshotFor(seat)
			if !ok {
				t.Fatalf("%s: HandSnapshotFor(%v) = false", phaseDesc, seat)
			}
			if snap.Private.LastDrawn != rules.TileInvalid {
				t.Fatalf("%s: seat %v Private.LastDrawn = %v, want TileInvalid", phaseDesc, seat, snap.Private.LastDrawn)
			}
		}
	}

	makeBaseHands := func() map[rules.Seat][]rules.Tile {
		return map[rules.Seat][]rules.Tile{
			rules.Seat1: {
				rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
				rules.Wan6, rules.Wan8, rules.Suo1, rules.Suo2,
				rules.Suo4, rules.Suo5, rules.Suo6, rules.Suo8,
				rules.Tong1, rules.Tong2, rules.Tong4, rules.EastWind,
			},
			rules.Seat2: {
				rules.Wan1, rules.Wan2, rules.Wan4, rules.Wan5,
				rules.Wan7, rules.Wan8, rules.Suo1, rules.Suo2,
				rules.Suo4, rules.Suo5, rules.Suo7, rules.Suo8,
				rules.Tong1, rules.Tong2, rules.Tong7, rules.RedDragon,
			},
			rules.Seat3: {
				rules.Wan3, rules.Wan6, rules.Wan7, rules.Wan9,
				rules.Suo3, rules.Suo6, rules.Suo7, rules.Suo9,
				rules.Tong3, rules.Tong4, rules.Tong6, rules.Tong8,
				rules.SouthWind, rules.WestWind, rules.GreenDragon, rules.WhiteDragon,
			},
			rules.Seat4: {
				rules.Wan3, rules.Wan6, rules.Wan7, rules.Wan9,
				rules.Suo3, rules.Suo6, rules.Suo7, rules.Suo9,
				rules.Tong3, rules.Tong5, rules.Tong9, rules.EastWind,
				rules.SouthWind, rules.WestWind, rules.RedDragon, rules.RedDragon,
			},
		}
	}

	startAfterSeat2Draw := func(t *testing.T, drawnTile rules.Tile) *rules.MatchEngine {
		t.Helper()
		m, err := rules.NewMatchEngine(
			nil,
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildDeterministicWall(t, rules.Seat1, makeBaseHands(), rules.NorthWind, []rules.Tile{drawnTile}), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		)
		if err != nil {
			t.Fatalf("NewMatchEngine: %v", err)
		}
		if _, err := m.StartMatch(makeSnapshotBalances()); err != nil {
			t.Fatalf("StartMatch: %v", err)
		}
		if _, err := m.Apply(rules.PlayerAction{
			Seat: rules.Seat1,
			Kind: rules.ActionDiscard,
			Tile: rules.NorthWind,
		}, 0); err != nil {
			t.Fatalf("Seat1 discard NorthWind: %v", err)
		}
		// Seat2 is in WaitDraw before drawing: no seat should have LastDrawn.
		assertAllSeatsLastDrawnInvalid(t, m, "before Seat2 draw")

		if _, err := m.Apply(rules.PlayerAction{
			Seat: rules.Seat2,
			Kind: rules.ActionDraw,
		}, 0); err != nil {
			t.Fatalf("Seat2 draw: %v", err)
		}
		snap2, ok := m.HandSnapshotFor(rules.Seat2)
		if !ok || snap2.Private.LastDrawn != drawnTile {
			t.Fatalf("after Seat2 draw: ok=%v LastDrawn=%v, want %v", ok, snap2.Private.LastDrawn, drawnTile)
		}
		return m
	}

	t.Run("ChowClearsLastDrawnAndDoesNotLeakOpponentDraw", func(t *testing.T) {
		t.Parallel()
		m := startAfterSeat2Draw(t, rules.Wan3)

		// Seat2 discards Tong7, opening a Chow claim window for Seat3.
		if _, err := m.Apply(rules.PlayerAction{
			Seat: rules.Seat2,
			Kind: rules.ActionDiscard,
			Tile: rules.Tong7,
		}, 0); err != nil {
			t.Fatalf("Seat2 discard Tong7: %v", err)
		}
		assertAllSeatsLastDrawnInvalid(t, m, "during Chow claim window")

		// Seat3 (who also holds Wan3!) claims Chow on Tong7 -> enters PhaseWaitDiscard.
		if _, err := m.Apply(rules.PlayerAction{
			Seat:  rules.Seat3,
			Kind:  rules.ActionClaim,
			Claim: rules.ClaimChow,
			Chow:  rules.ChowOption{Tiles: [3]rules.Tile{rules.Tong6, rules.Tong7, rules.Tong8}},
		}, 0); err != nil {
			t.Fatalf("Seat3 ClaimChow: %v", err)
		}
		assertAllSeatsLastDrawnInvalid(t, m, "after Seat3 Chow")
	})

	t.Run("PongClearsLastDrawnAndDoesNotLeakOpponentDraw", func(t *testing.T) {
		t.Parallel()
		m := startAfterSeat2Draw(t, rules.Wan3)

		// Seat2 discards RedDragon, opening a Pong claim window for Seat4.
		if _, err := m.Apply(rules.PlayerAction{
			Seat: rules.Seat2,
			Kind: rules.ActionDiscard,
			Tile: rules.RedDragon,
		}, 0); err != nil {
			t.Fatalf("Seat2 discard RedDragon: %v", err)
		}
		assertAllSeatsLastDrawnInvalid(t, m, "during Pong claim window")

		// Seat4 (who also holds Wan3!) claims Pong on RedDragon -> enters PhaseWaitDiscard.
		if _, err := m.Apply(rules.PlayerAction{
			Seat:  rules.Seat4,
			Kind:  rules.ActionClaim,
			Claim: rules.ClaimPong,
		}, 0); err != nil {
			t.Fatalf("Seat4 ClaimPong: %v", err)
		}
		assertAllSeatsLastDrawnInvalid(t, m, "after Seat4 Pong")
	})

	t.Run("SelfDeclarePassPreservesOwnLastDrawn", func(t *testing.T) {
		t.Parallel()
		hands := makeBaseHands()
		// Give Seat1 four Wan1 so dealer enters PhaseWaitSelfDeclare with ConcealedKong option.
		hands[rules.Seat1] = []rules.Tile{
			rules.Wan1, rules.Wan1, rules.Wan1, rules.Wan1,
			rules.Wan4, rules.Wan5, rules.Wan6, rules.Wan8,
			rules.Suo1, rules.Suo2, rules.Suo4, rules.Suo5,
			rules.Suo6, rules.Suo8, rules.Tong1, rules.Tong2,
		}
		// Remove Seat2's Wan1 so total Wan1 stays <= 4.
		hands[rules.Seat2][0] = rules.Tong4

		m, err := rules.NewMatchEngine(
			nil,
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildDeterministicWall(t, rules.Seat1, hands, rules.WhiteDragon, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		)
		if err != nil {
			t.Fatalf("NewMatchEngine: %v", err)
		}
		if _, err := m.StartMatch(makeSnapshotBalances()); err != nil {
			t.Fatalf("StartMatch: %v", err)
		}
		if _, err := m.Apply(rules.PlayerAction{
			Seat:        rules.Seat1,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclarePass,
		}, 0); err != nil {
			t.Fatalf("Seat1 SelfDeclarePass: %v", err)
		}

		snap1, ok := m.HandSnapshotFor(rules.Seat1)
		if !ok {
			t.Fatal("HandSnapshotFor(Seat1) = false")
		}
		if snap1.Private.LastDrawn != rules.WhiteDragon {
			t.Fatalf("after SelfDeclarePass: Seat1 LastDrawn = %v, want WhiteDragon", snap1.Private.LastDrawn)
		}
	})
}
