package table_test

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func riichiAutoPlayHands() (map[rules.Seat][]rules.Tile, rules.Tile) {
	// Seat1 (dealer): 4 groups + pair WhiteDragon + Suo5, Suo6 + extra EastWind -> tenpai waiting Suo4/Suo7!
	// Seat2, Seat3, Seat4: non-tenpai, non-claiming hands.
	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.WhiteDragon, rules.WhiteDragon,
			rules.Suo5, rules.Suo6,
		},
		rules.Seat2: {
			rules.Wan1, rules.Wan4, rules.Wan7, rules.Wan8,
			rules.Suo2, rules.Suo3, rules.Suo7, rules.Suo8,
			rules.Tong2, rules.Tong4, rules.Tong6, rules.Tong8,
			rules.EastWind, rules.SouthWind, rules.WestWind, rules.RedDragon,
		},
		rules.Seat3: {
			rules.Wan2, rules.Wan5, rules.Wan7, rules.Wan8,
			rules.Suo2, rules.Suo3, rules.Suo7, rules.Suo8,
			rules.Tong2, rules.Tong4, rules.Tong5, rules.Tong8,
			rules.SouthWind, rules.WestWind, rules.NorthWind, rules.GreenDragon,
		},
		rules.Seat4: {
			rules.Wan3, rules.Wan6, rules.Wan7, rules.Wan8,
			rules.Suo2, rules.Suo3, rules.Suo7, rules.Suo8,
			rules.Tong2, rules.Tong4, rules.Tong6, rules.Tong7,
			rules.EastWind, rules.WestWind, rules.NorthWind, rules.GreenDragon,
		},
	}
	return hands, rules.EastWind
}

func seatFourPlayers(t *testing.T, tbl *table.Table, hostSess *table.PlayerSession) map[rules.Seat]*table.PlayerSession {
	t.Helper()
	ctx := t.Context()
	sessions := map[rules.Seat]*table.PlayerSession{rules.Seat1: hostSess}
	names := []string{"Bob", "Carol", "Dave"}
	for _, name := range names {
		sess, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, "")
		if err != nil {
			t.Fatalf("Join(%s): %v", name, err)
		}
		sessions[sess.Seat()] = sess
	}
	return sessions
}

func drainSessionEvents(ch <-chan table.Event) []table.Event {
	var out []table.Event
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
}

func waitForRulesEvent[T rules.Event](t *testing.T, ch <-chan table.Event, match func(T) bool) (T, []table.Event) {
	t.Helper()
	var seen []table.Event
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				var zero T
				t.Fatalf("channel closed before %T (seen %d events)", zero, len(seen))
			}
			seen = append(seen, ev)
			if re, ok := ev.(table.RulesEvent); ok {
				if typed, ok := re.Event.(T); ok && (match == nil || match(typed)) {
					return typed, seen
				}
			}
		case <-deadline:
			var zero T
			t.Fatalf("timed out waiting for %T (seen %d events)", zero, len(seen))
		}
	}
}

func TestTable_RiichiSystemAutoPlay_FlowerSupplementSelfWinPassAndManualGuard(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	hands, extra := riichiAutoPlayHands()
	// Draw order:
	// Round 1: Seat2 draws Tong5, Seat3 draws Wan7, Seat4 draws Tong3 (all non-winning, unclaimable by Seat1)
	// Round 2: Seat1 auto-draws FlowerSpring -> auto-supplements Wan9 -> auto-discards Wan9!
	//          Seat2 draws Wan9, Seat3 draws Suo1, Seat4 draws Tong1
	// Round 3: Seat1 auto-draws Suo7 (winning tile!) -> pauses at SelfDeclarePrompt(CanSelfWin=true)!
	//          Seat1 passes -> enters permanent 相公 -> Table auto-discards Suo7 -> Seat2 gets WaitDraw!
	wall := buildTableTestWall(t, rules.Seat1, hands, extra, []rules.Tile{
		rules.RedDragon,    // Seat2 R1 (nobody has 2 RedDragons)
		rules.RedDragon,    // Seat3 R1
		rules.RedDragon,    // Seat4 R1
		rules.FlowerSpring, // Seat1 R2 auto-draw -> flower
		rules.GreenDragon,  // Seat1 R2 supplement -> non-win -> auto-discard!
		rules.GreenDragon,  // Seat2 R2
		rules.NorthWind,    // Seat3 R2
		rules.SouthWind,    // Seat4 R2
		rules.Suo7,         // Seat1 R3 auto-draw -> WINNING TILE -> pause!
		rules.WestWind,     // Seat2 R3
	})

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-riichi-auto-1",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(11, 22),
		table.WithAutoPlayDelay(0),
		table.WithEventBuffer(256),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) { return wall, nil }),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()
	sessions := seatFourPlayers(t, tbl, hostSess)

	// Seat1 declares Riichi discarding EastWind.
	waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(sp rules.SelfDeclarePromptEvent) bool {
		return sp.Seat == rules.Seat1 && sp.CanRiichi
	})
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareRiichi,
		Tile:        rules.EastWind,
	}); err != nil {
		t.Fatalf("Seat1 Riichi: %v", err)
	}
	// Drain Seat1 events up through its own discard so we can verify no DrawPromptEvent arrives later.
	waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(de rules.DiscardedEvent) bool {
		return de.Seat == rules.Seat1 && de.Tile == rules.EastWind
	})

	// Round 1: Seat2, Seat3, Seat4 draw and discard their drawn tiles.
	round1 := []struct {
		seat rules.Seat
		tile rules.Tile
	}{
		{rules.Seat2, rules.RedDragon},
		{rules.Seat3, rules.RedDragon},
		{rules.Seat4, rules.RedDragon},
	}
	for _, step := range round1 {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDraw}); err != nil {
			t.Fatalf("%v draw: %v", step.seat, err)
		}
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDiscard, Tile: step.tile}); err != nil {
			t.Fatalf("%v discard: %v", step.seat, err)
		}
	}

	// After Seat4 discards RedDragon, Seat1 MUST have auto-drawn FlowerSpring, supplemented GreenDragon, and auto-discarded GreenDragon!
	_, seenR2 := waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(de rules.DiscardedEvent) bool {
		return de.Seat == rules.Seat1 && de.Tile == rules.GreenDragon
	})
	sawFlower := false
	for _, ev := range seenR2 {
		re, ok := ev.(table.RulesEvent)
		if !ok {
			continue
		}
		if dp, ok := re.Event.(rules.DrawPromptEvent); ok && dp.Seat == rules.Seat1 {
			t.Fatalf("Riichi Seat1 must NOT receive DrawPromptEvent, got %+v", dp)
		}
		if fe, ok := re.Event.(rules.FlowerExposedEvent); ok && fe.Seat == rules.Seat1 && fe.Flower == rules.FlowerSpring {
			sawFlower = true
		}
	}
	if !sawFlower {
		t.Fatal("expected Seat1 FlowerExposedEvent(FlowerSpring) during auto-play")
	}

	// Turn should now be Seat2 PhaseWaitDraw!
	pv, err := tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil || pv.Hand == nil || pv.Hand.CurrentTurn != rules.Seat2 || pv.Hand.TurnPhase != rules.PhaseWaitDraw {
		t.Fatalf("after Seat1 auto-play: pv=%+v err=%v, want Seat2 PhaseWaitDraw", pv.Hand, err)
	}

	// Round 2: Seat2, Seat3, Seat4 play -> Seat1 auto-draws Suo7 and MUST pause with CanSelfWin=true!
	for _, step := range []struct {
		seat rules.Seat
		tile rules.Tile
	}{
		{rules.Seat2, rules.GreenDragon},
		{rules.Seat3, rules.NorthWind},
		{rules.Seat4, rules.SouthWind},
	} {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDraw}); err != nil {
			t.Fatalf("%v R2 draw: %v", step.seat, err)
		}
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDiscard, Tile: step.tile}); err != nil {
			t.Fatalf("%v R2 discard: %v", step.seat, err)
		}
	}

	spWin, _ := waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(sp rules.SelfDeclarePromptEvent) bool {
		return sp.Seat == rules.Seat1 && sp.CanSelfWin
	})
	if !spWin.CanSelfWin {
		t.Fatalf("expected CanSelfWin=true for Seat1, got %+v", spWin)
	}

	// Manual ActionDraw / ActionDiscard by Riichi Seat1 MUST be rejected with ErrRiichiAutoPlay.
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Suo7}); !errors.Is(err, table.ErrRiichiAutoPlay) {
		t.Fatalf("manual discard by Riichi seat err = %v, want ErrRiichiAutoPlay", err)
	}

	// Seat1 declines self-win -> becomes permanent 相公 -> Table MUST auto-discard Suo7 immediately!
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclarePass,
	}); err != nil {
		t.Fatalf("Seat1 decline self-win: %v", err)
	}

	_, seenAfterPass := waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(de rules.DiscardedEvent) bool {
		return de.Seat == rules.Seat1 && de.Tile == rules.Suo7
	})
	sawPassedWin := false
	for _, ev := range seenAfterPass {
		if re, ok := ev.(table.RulesEvent); ok {
			if pe, ok := re.Event.(rules.PassedWinChangedEvent); ok && pe.Seat == rules.Seat1 && pe.Passed {
				sawPassedWin = true
			}
		}
	}
	if !sawPassedWin {
		t.Fatal("expected PassedWinChangedEvent(Seat1, Passed=true) on self-win pass")
	}

	pv2, err := tbl.SnapshotFor(ctx, rules.Seat2)
	if err != nil || pv2.Hand == nil || pv2.Hand.CurrentTurn != rules.Seat2 || pv2.Hand.TurnPhase != rules.PhaseWaitDraw {
		t.Fatalf("after Seat1 self-win pass auto-discard: hand=%+v err=%v, want Seat2 PhaseWaitDraw", pv2.Hand, err)
	}

	for _, s := range sessions {
		drainSessionEvents(s.Events())
	}
}

func TestTable_RiichiAutoPlay_NonBlockingDelayAllowsChatAndCleanClose(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	hands, extra := riichiAutoPlayHands()
	wall := buildTableTestWall(t, rules.Seat1, hands, extra, []rules.Tile{
		rules.RedDragon,
		rules.RedDragon,
		rules.RedDragon,
		rules.GreenDragon,
		rules.NorthWind,
	})

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-riichi-delay",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(33, 44),
		table.WithAutoPlayDelay(80*time.Millisecond),
		table.WithEventBuffer(256),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) { return wall, nil }),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	sessions := seatFourPlayers(t, tbl, hostSess)

	waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(sp rules.SelfDeclarePromptEvent) bool {
		return sp.Seat == rules.Seat1 && sp.CanRiichi
	})
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareRiichi,
		Tile:        rules.EastWind,
	}); err != nil {
		t.Fatalf("Seat1 Riichi: %v", err)
	}

	for _, step := range []struct {
		seat rules.Seat
		tile rules.Tile
	}{
		{rules.Seat2, rules.RedDragon},
		{rules.Seat3, rules.RedDragon},
		{rules.Seat4, rules.RedDragon},
	} {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDraw}); err != nil {
			t.Fatalf("%v draw: %v", step.seat, err)
		}
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDiscard, Tile: step.tile}); err != nil {
			t.Fatalf("%v discard: %v", step.seat, err)
		}
	}

	// Seat1's auto-play timer (80ms) is pending right now:
	// 1. Manual ActionDraw by Seat1 MUST return ErrRiichiAutoPlay.
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDraw}); !errors.Is(err, table.ErrRiichiAutoPlay) {
		t.Fatalf("manual draw during pending auto-play err = %v, want ErrRiichiAutoPlay", err)
	}
	// 2. Chat MUST succeed immediately without waiting for the 80ms timer.
	chatStart := time.Now()
	if err := tbl.SendChat(ctx, "Alice", "立直加油"); err != nil {
		t.Fatalf("SendChat during auto-play timer: %v", err)
	}
	if elapsed := time.Since(chatStart); elapsed >= 60*time.Millisecond {
		t.Fatalf("SendChat blocked for %v while auto-play timer pending", elapsed)
	}

	// 3. Letting the timer fire executes stepAutoPlay (draw GreenDragon, then discard GreenDragon).
	waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(de rules.DiscardedEvent) bool {
		return de.Seat == rules.Seat1 && de.Tile == rules.GreenDragon
	})

	// 4. Closing exits cleanly and rapidly.
	closeStart := time.Now()
	tbl.Close()
	if elapsed := time.Since(closeStart); elapsed >= 500*time.Millisecond {
		t.Fatalf("Close took %v", elapsed)
	}
}

func TestTable_RiichiAutoPlay_FourPlayersAutoPlayToExhaustedDraw(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// All 4 seats start in tenpai waiting on single-tile pairs whose remaining copies are
	// locked in other hands (Red/White/Green Dragon triplets) or the 16-tile dead wall (NorthWind x3),
	// so after all 4 declare Riichi on turn 1, system auto-play drives the entire hand to Exhausted Draw.
	hands := map[rules.Seat][]rules.Tile{
		rules.Seat1: {
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Wan7, rules.Wan8, rules.Wan9,
			rules.Suo1, rules.Suo2, rules.Suo3,
			rules.Suo4, rules.Suo5, rules.Suo6,
			rules.RedDragon,
		},
		rules.Seat2: {
			rules.Wan1, rules.Wan2, rules.Wan3,
			rules.Wan4, rules.Wan5, rules.Wan6,
			rules.Wan7, rules.Wan8, rules.Wan9,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.RedDragon, rules.RedDragon, rules.RedDragon,
			rules.WhiteDragon,
		},
		rules.Seat3: {
			rules.Suo1, rules.Suo2, rules.Suo3,
			rules.Suo4, rules.Suo5, rules.Suo6,
			rules.Suo7, rules.Suo8, rules.Suo9,
			rules.Tong4, rules.Tong5, rules.Tong6,
			rules.WhiteDragon, rules.WhiteDragon, rules.WhiteDragon,
			rules.GreenDragon,
		},
		rules.Seat4: {
			rules.Suo7, rules.Suo8, rules.Suo9,
			rules.Tong1, rules.Tong2, rules.Tong3,
			rules.Tong4, rules.Tong5, rules.Tong6,
			rules.Tong7, rules.Tong8, rules.Tong9,
			rules.GreenDragon, rules.GreenDragon, rules.GreenDragon,
			rules.NorthWind,
		},
	}

	// Build a wall with EastWind x3 for Seat2/3/4 first draws, then all remaining non-NorthWind tiles,
	// and NorthWind x3 at the very tail (inside the 16-tile dead wall).
	used := make(map[rules.Tile]int)
	var wallTiles []rules.Tile
	push := func(ts ...rules.Tile) {
		for _, tile := range ts {
			used[tile]++
			wallTiles = append(wallTiles, tile)
		}
	}
	for _, s := range rules.AllSeats {
		push(hands[s]...)
	}
	push(rules.EastWind)                                  // Seat1 dealer extra
	push(rules.EastWind, rules.EastWind, rules.SouthWind) // Seat2, Seat3, Seat4 turn-1 draws (avoid FourWindsDraw)
	for _, tile := range rules.FullDeck() {
		if tile == rules.NorthWind {
			continue
		}
		maxCount := 4
		if tile.IsFlower() {
			maxCount = 1
		}
		if used[tile] < maxCount {
			used[tile]++
			wallTiles = append(wallTiles, tile)
		}
	}
	for used[rules.NorthWind] < 4 {
		used[rules.NorthWind]++
		wallTiles = append(wallTiles, rules.NorthWind)
	}
	wall, err := rules.NewWallFromTiles(wallTiles)
	if err != nil {
		t.Fatalf("NewWallFromTiles: %v", err)
	}

	tbl, hostSess, err := table.NewTable(
		ctx,
		"tbl-four-riichi",
		table.PlayerIdentity{Username: "Alice", Balance: 20000},
		rand.NewPCG(55, 66),
		table.WithAutoPlayDelay(0),
		table.WithEventBuffer(1024),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) { return wall, nil }),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	defer tbl.Close()
	sessions := seatFourPlayers(t, tbl, hostSess)

	// Seat1 declares Riichi discarding EastWind.
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareRiichi,
		Tile:        rules.EastWind,
	}); err != nil {
		t.Fatalf("Seat1 Riichi: %v", err)
	}
	// Seat2, Seat3, Seat4 each draw and declare Riichi!
	for _, step := range []struct {
		seat rules.Seat
		tile rules.Tile
	}{
		{rules.Seat2, rules.EastWind},
		{rules.Seat3, rules.EastWind},
		{rules.Seat4, rules.SouthWind},
	} {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{Seat: step.seat, Kind: rules.ActionDraw}); err != nil {
			t.Fatalf("%v draw: %v", step.seat, err)
		}
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{
			Seat:        step.seat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclareRiichi,
			Tile:        step.tile,
		}); err != nil {
			t.Fatalf("%v Riichi: %v", step.seat, err)
		}
	}

	// All 4 seats are now Riichi with unwinnable waits -> Table auto-plays all remaining tiles to Exhausted Draw!
	settled, _ := waitForRulesEvent(t, sessions[rules.Seat1].Events(), func(hs rules.HandSettledEvent) bool {
		return hs.Reason == rules.HandEndExhausted
	})
	if settled.Reason != rules.HandEndExhausted {
		t.Fatalf("settled reason = %v, want HandEndExhausted", settled.Reason)
	}
}
