package table_test

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/metrics"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func assertMetricContains(t *testing.T, reg *metrics.Registry, want string) {
	t.Helper()
	var buf bytes.Buffer
	reg.WritePrometheus(&buf)
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("metrics output missing %q:\n%s", want, buf.String())
	}
}

func TestTable_MetricsLifecycleSettlementAndCloseIdempotency(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	reg := metrics.NewRegistry()
	settler := &fakeHandSettler{}
	botFactory := newFakeBotFactory("QKMJ0")

	hands, extra := immediateSelfWinHands()

	tbl, _, err := table.NewTable(
		ctx,
		"tbl-metrics-1",
		table.PlayerIdentity{Username: "host1", Balance: 20000},
		rand.NewPCG(1, 2),
		table.WithHandSettler(settler),
		table.WithBotFactory(botFactory),
		table.WithMetrics(reg),
		table.WithMatchOptions(
			rules.WithWallFactory(func(rand.Source) (*rules.Wall, error) {
				return buildTableTestWall(t, rules.Seat1, hands, extra, nil), nil
			}),
			rules.WithDoorSeatPicker(func(rand.Source) rules.Seat { return rules.Seat1 }),
		),
	)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}

	assertMetricContains(t, reg, `qkmj_tables_active{state="open"} 1`)
	assertMetricContains(t, reg, `qkmj_tables_active{state="playing"} 0`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 1`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="bot"} 0`)

	for _, name := range []string{"p2", "p3"} {
		if _, err := tbl.Join(ctx, table.PlayerIdentity{Username: name, Balance: 20000}, ""); err != nil {
			t.Fatalf("Join(%s): %v", name, err)
		}
	}
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 3`)
	assertMetricContains(t, reg, `qkmj_tables_active{state="open"} 1`)

	// 4th seat filled by AI bot -> auto-starts match, transitions open -> playing.
	if _, err := tbl.AddBot(ctx, "host1"); err != nil {
		t.Fatalf("AddBot: %v", err)
	}
	assertMetricContains(t, reg, `qkmj_tables_active{state="open"} 0`)
	assertMetricContains(t, reg, `qkmj_tables_active{state="playing"} 1`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 3`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="bot"} 1`)

	// Seat1 declares immediate self-win -> settlement succeeds.
	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("SubmitAction(win 1): %v", err)
	}
	assertMetricContains(t, reg, `qkmj_hand_settlements_total{result="success"} 1`)
	assertMetricContains(t, reg, `qkmj_hand_settlements_total{result="failure"} 0`)
	assertMetricContains(t, reg, "qkmj_hand_settlement_duration_seconds_count 1")

	// Ready up all 4 seats to begin hand 2, then inject settlement failure.
	for _, s := range rules.AllSeats {
		if err := tbl.SubmitAction(ctx, rules.PlayerAction{
			Seat: s,
			Kind: rules.ActionReady,
		}); err != nil {
			t.Fatalf("SubmitAction(ready %v): %v", s, err)
		}
	}

	// Next hand: inject settlement failure -> failure counter increments and table returns to StateOpen.
	settler.mu.Lock()
	settler.settleErr = errors.New("db unavailable")
	settler.mu.Unlock()

	if err := tbl.SubmitAction(ctx, rules.PlayerAction{
		Seat:        rules.Seat1,
		Kind:        rules.ActionSelfDeclare,
		SelfDeclare: rules.SelfDeclareSelfWin,
	}); err != nil {
		t.Fatalf("SubmitAction(win 2): %v", err)
	}
	assertMetricContains(t, reg, `qkmj_hand_settlements_total{result="success"} 1`)
	assertMetricContains(t, reg, `qkmj_hand_settlements_total{result="failure"} 1`)
	assertMetricContains(t, reg, "qkmj_hand_settlement_duration_seconds_count 2")
	assertMetricContains(t, reg, `qkmj_tables_active{state="open"} 1`)
	assertMetricContains(t, reg, `qkmj_tables_active{state="playing"} 0`)

	// Concurrent Close() calls must cleanly zero gauges without double-decrementing.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			tbl.Close()
		})
	}
	wg.Wait()

	assertMetricContains(t, reg, `qkmj_tables_active{state="open"} 0`)
	assertMetricContains(t, reg, `qkmj_tables_active{state="playing"} 0`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 0`)
	assertMetricContains(t, reg, `qkmj_table_seats_occupied{kind="bot"} 0`)
}
