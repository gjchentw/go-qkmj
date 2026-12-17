package metrics_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

func TestRegistry_NilSafeNoOp(t *testing.T) {
	t.Parallel()

	var r *metrics.Registry
	r.SetNodeReady(true)
	r.SetStoreReady(true)
	r.SetWebSessionsCapacity(10)
	r.AddWebSessionsActive(1)
	r.SetSSHSessionsCapacity(10)
	r.AddSSHSessionsActive(1)
	r.AddLobbyHumanSessionsActive(1)
	r.SetLobbyHumanSessionsActive(0)
	r.AddTablesActive(metrics.TableStateOpen, 1)
	r.AddTableSeatsOccupied(metrics.SeatKindHuman, 1)
	r.ObserveHandSettlement(true, 10*time.Millisecond)

	var buf bytes.Buffer
	r.WritePrometheus(&buf)
	if buf.Len() != 0 {
		t.Fatalf("expected empty output for nil registry, got %q", buf.String())
	}
}

func TestRegistry_ExpositionFormatAndIsolation(t *testing.T) {
	t.Parallel()

	r := metrics.NewRegistry()
	r.SetNodeReady(true)
	r.SetStoreReady(true)
	r.SetWebSessionsCapacity(256)
	r.AddWebSessionsActive(3)
	r.SetSSHSessionsCapacity(128)
	r.AddSSHSessionsActive(2)
	r.AddLobbyHumanSessionsActive(5)
	r.AddTablesActive(metrics.TableStateOpen, 2)
	r.AddTablesActive(metrics.TableStatePlaying, 1)
	r.AddTablesActive(metrics.TableStateOther, 0)
	r.AddTableSeatsOccupied(metrics.SeatKindHuman, 6)
	r.AddTableSeatsOccupied(metrics.SeatKindBot, 2)
	r.ObserveHandSettlement(true, 12*time.Millisecond)
	r.ObserveHandSettlement(false, 250*time.Millisecond)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	wantCT := "text/plain; version=0.0.4; charset=utf-8"
	if got := rec.Header().Get("Content-Type"); got != wantCT {
		t.Fatalf("Content-Type = %q, want %q", got, wantCT)
	}

	body := rec.Body.String()
	expectedSubstrings := []string{
		"# TYPE qkmj_node_ready gauge",
		"qkmj_node_ready 1",
		`qkmj_dependency_ready{dependency="store"} 1`,
		"qkmj_web_sessions_active 3",
		"qkmj_web_sessions_capacity 256",
		"qkmj_ssh_sessions_active 2",
		"qkmj_ssh_sessions_capacity 128",
		"qkmj_lobby_human_sessions_active 5",
		`qkmj_tables_active{state="open"} 2`,
		`qkmj_tables_active{state="playing"} 1`,
		`qkmj_tables_active{state="other"} 0`,
		`qkmj_table_seats_occupied{kind="human"} 6`,
		`qkmj_table_seats_occupied{kind="bot"} 2`,
		`qkmj_hand_settlements_total{result="success"} 1`,
		`qkmj_hand_settlements_total{result="failure"} 1`,
		`qkmj_hand_settlement_duration_seconds_bucket{le="0.025"} 1`,
		`qkmj_hand_settlement_duration_seconds_bucket{le="+Inf"} 2`,
		"qkmj_hand_settlement_duration_seconds_count 2",
		"qkmj_hand_settlement_duration_seconds_sum ",
	}
	for _, sub := range expectedSubstrings {
		if !strings.Contains(body, sub) {
			t.Errorf("metrics output missing %q\nfull output:\n%s", sub, body)
		}
	}

	// Isolated Set must never leak Go runtime or process default collectors.
	for _, forbidden := range []string{"go_goroutines", "go_memstats_", "process_cpu_seconds_total"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("metrics output unexpectedly leaked runtime/process metric %q", forbidden)
		}
	}
}

func TestRegistry_ConcurrentUpdatesAndScrapes(t *testing.T) {
	t.Parallel()

	r := metrics.NewRegistry()
	var wg sync.WaitGroup

	for range 8 {
		wg.Go(func() {
			for i := range 200 {
				r.SetNodeReady(i%2 == 0)
				r.SetStoreReady(i%3 == 0)
				r.AddWebSessionsActive(1)
				r.AddWebSessionsActive(-1)
				r.AddSSHSessionsActive(1)
				r.AddSSHSessionsActive(-1)
				r.AddLobbyHumanSessionsActive(1)
				r.AddLobbyHumanSessionsActive(-1)
				r.AddTablesActive(metrics.TableStateOpen, 1)
				r.AddTablesActive(metrics.TableStateOpen, -1)
				r.AddTableSeatsOccupied(metrics.SeatKindHuman, 1)
				r.AddTableSeatsOccupied(metrics.SeatKindHuman, -1)
				r.ObserveHandSettlement(i%2 == 0, time.Millisecond)
			}
		})
	}

	for range 4 {
		wg.Go(func() {
			var buf bytes.Buffer
			for range 50 {
				buf.Reset()
				r.WritePrometheus(&buf)
				if buf.Len() == 0 {
					t.Errorf("concurrent scrape produced empty output")
				}
			}
		})
	}

	wg.Wait()

	var buf bytes.Buffer
	r.WritePrometheus(&buf)
	out := buf.String()
	for _, zeroLine := range []string{
		"qkmj_web_sessions_active 0",
		"qkmj_ssh_sessions_active 0",
		"qkmj_lobby_human_sessions_active 0",
		`qkmj_tables_active{state="open"} 0`,
		`qkmj_table_seats_occupied{kind="human"} 0`,
		`qkmj_hand_settlements_total{result="success"} 800`,
		`qkmj_hand_settlements_total{result="failure"} 800`,
	} {
		if !strings.Contains(out, zeroLine) {
			t.Errorf("after balanced concurrent updates expected %q in:\n%s", zeroLine, out)
		}
	}
}

func BenchmarkWritePrometheus(b *testing.B) {
	r := metrics.NewRegistry()
	r.SetNodeReady(true)
	r.SetStoreReady(true)
	r.SetWebSessionsCapacity(256)
	r.SetSSHSessionsCapacity(256)
	r.ObserveHandSettlement(true, 5*time.Millisecond)

	var buf bytes.Buffer
	buf.Grow(4096)
	for b.Loop() {
		buf.Reset()
		r.WritePrometheus(&buf)
	}
}

func BenchmarkHotPathAtomicUpdate(b *testing.B) {
	r := metrics.NewRegistry()
	for b.Loop() {
		r.AddLobbyHumanSessionsActive(1)
		r.AddLobbyHumanSessionsActive(-1)
	}
}
