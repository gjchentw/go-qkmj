// Package metrics provides lightweight, lock-free Prometheus metrics isolated in
// a dedicated VictoriaMetrics Set without exposing Go runtime or process collectors.
package metrics

import (
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	vmmetrics "github.com/VictoriaMetrics/metrics"
)

const prometheusContentType = "text/plain; version=0.0.4; charset=utf-8"

var exposeMetadataOnce sync.Once

// TableState identifies the low-cardinality state label for qkmj_tables_active.
type TableState uint8

const (
	TableStateUnknown TableState = iota
	TableStateOpen
	TableStatePlaying
	TableStateOther
)

// SeatKind identifies the low-cardinality occupant kind label for qkmj_table_seats_occupied.
type SeatKind uint8

const (
	SeatKindUnknown SeatKind = iota
	SeatKindHuman
	SeatKindBot
)

// Registry holds all node-local Prometheus metrics inside an isolated VictoriaMetrics Set.
// All mutating and reading methods are nil-safe no-ops so callers can leave metrics optional.
type Registry struct {
	set *vmmetrics.Set

	nodeReady           atomic.Int64
	storeReady          atomic.Int64
	webSessionsActive   atomic.Int64
	webSessionsCapacity atomic.Int64
	sshSessionsActive   atomic.Int64
	sshSessionsCapacity atomic.Int64
	lobbyHumanSessions  atomic.Int64
	tablesOpen          atomic.Int64
	tablesPlaying       atomic.Int64
	tablesOther         atomic.Int64
	seatsHuman          atomic.Int64
	seatsBot            atomic.Int64

	settlementSuccess  *vmmetrics.Counter
	settlementFailure  *vmmetrics.Counter
	settlementDuration *vmmetrics.PrometheusHistogram
}

// NewRegistry initializes an isolated Registry with all Phase 1 metrics pre-registered.
func NewRegistry() *Registry {
	exposeMetadataOnce.Do(func() {
		vmmetrics.ExposeMetadata(true)
	})

	set := vmmetrics.NewSet()
	r := &Registry{
		set:                set,
		settlementSuccess:  set.NewCounter(`qkmj_hand_settlements_total{result="success"}`),
		settlementFailure:  set.NewCounter(`qkmj_hand_settlements_total{result="failure"}`),
		settlementDuration: set.NewPrometheusHistogram("qkmj_hand_settlement_duration_seconds"),
	}

	set.NewGauge("qkmj_node_ready", func() float64 {
		return float64(r.nodeReady.Load())
	})
	set.NewGauge(`qkmj_dependency_ready{dependency="store"}`, func() float64 {
		return float64(r.storeReady.Load())
	})
	set.NewGauge("qkmj_web_sessions_active", func() float64 {
		return float64(r.webSessionsActive.Load())
	})
	set.NewGauge("qkmj_web_sessions_capacity", func() float64 {
		return float64(r.webSessionsCapacity.Load())
	})
	set.NewGauge("qkmj_ssh_sessions_active", func() float64 {
		return float64(r.sshSessionsActive.Load())
	})
	set.NewGauge("qkmj_ssh_sessions_capacity", func() float64 {
		return float64(r.sshSessionsCapacity.Load())
	})
	set.NewGauge("qkmj_lobby_human_sessions_active", func() float64 {
		return float64(r.lobbyHumanSessions.Load())
	})
	set.NewGauge(`qkmj_tables_active{state="open"}`, func() float64 {
		return float64(r.tablesOpen.Load())
	})
	set.NewGauge(`qkmj_tables_active{state="playing"}`, func() float64 {
		return float64(r.tablesPlaying.Load())
	})
	set.NewGauge(`qkmj_tables_active{state="other"}`, func() float64 {
		return float64(r.tablesOther.Load())
	})
	set.NewGauge(`qkmj_table_seats_occupied{kind="human"}`, func() float64 {
		return float64(r.seatsHuman.Load())
	})
	set.NewGauge(`qkmj_table_seats_occupied{kind="bot"}`, func() float64 {
		return float64(r.seatsBot.Load())
	})

	return r
}

// SetNodeReady updates qkmj_node_ready to 1 (ready) or 0 (not ready / shutting down).
func (r *Registry) SetNodeReady(ready bool) {
	if r == nil {
		return
	}
	if ready {
		r.nodeReady.Store(1)
		return
	}
	r.nodeReady.Store(0)
}

// SetStoreReady updates qkmj_dependency_ready{dependency="store"} to 1 or 0.
func (r *Registry) SetStoreReady(ready bool) {
	if r == nil {
		return
	}
	if ready {
		r.storeReady.Store(1)
		return
	}
	r.storeReady.Store(0)
}

// SetWebSessionsCapacity records the configured maximum concurrent Web gateway sessions.
func (r *Registry) SetWebSessionsCapacity(capacity int) {
	if r == nil {
		return
	}
	r.webSessionsCapacity.Store(max(int64(0), int64(capacity)))
}

// AddWebSessionsActive adjusts qkmj_web_sessions_active by delta.
func (r *Registry) AddWebSessionsActive(delta int64) {
	if r == nil {
		return
	}
	r.webSessionsActive.Add(delta)
}

// SetSSHSessionsCapacity records the configured maximum concurrent SSH gateway sessions.
func (r *Registry) SetSSHSessionsCapacity(capacity int) {
	if r == nil {
		return
	}
	r.sshSessionsCapacity.Store(max(int64(0), int64(capacity)))
}

// AddSSHSessionsActive adjusts qkmj_ssh_sessions_active by delta.
func (r *Registry) AddSSHSessionsActive(delta int64) {
	if r == nil {
		return
	}
	r.sshSessionsActive.Add(delta)
}

// SetLobbyHumanSessionsActive sets qkmj_lobby_human_sessions_active to an exact value.
func (r *Registry) SetLobbyHumanSessionsActive(n int64) {
	if r == nil {
		return
	}
	r.lobbyHumanSessions.Store(max(int64(0), n))
}

// AddLobbyHumanSessionsActive adjusts qkmj_lobby_human_sessions_active by delta.
func (r *Registry) AddLobbyHumanSessionsActive(delta int64) {
	if r == nil {
		return
	}
	r.lobbyHumanSessions.Add(delta)
}

// AddTablesActive adjusts qkmj_tables_active{state=...} by delta.
func (r *Registry) AddTablesActive(state TableState, delta int64) {
	if r == nil {
		return
	}
	switch state {
	case TableStateOpen:
		r.tablesOpen.Add(delta)
	case TableStatePlaying:
		r.tablesPlaying.Add(delta)
	case TableStateOther, TableStateUnknown:
		r.tablesOther.Add(delta)
	}
}

// AddTableSeatsOccupied adjusts qkmj_table_seats_occupied{kind=...} by delta.
func (r *Registry) AddTableSeatsOccupied(kind SeatKind, delta int64) {
	if r == nil {
		return
	}
	switch kind {
	case SeatKindHuman:
		r.seatsHuman.Add(delta)
	case SeatKindBot:
		r.seatsBot.Add(delta)
	case SeatKindUnknown:
	}
}

// ObserveHandSettlement records the final settlement outcome and duration for one hand.
func (r *Registry) ObserveHandSettlement(success bool, d time.Duration) {
	if r == nil {
		return
	}
	if success {
		r.settlementSuccess.Inc()
	} else {
		r.settlementFailure.Inc()
	}
	r.settlementDuration.Update(max(0.0, d.Seconds()))
}

// WritePrometheus writes all registered metrics in Prometheus text exposition format (0.0.4).
func (r *Registry) WritePrometheus(w io.Writer) {
	if r == nil || w == nil {
		return
	}
	r.set.WritePrometheus(w)
}

// Handler returns an http.Handler serving GET /metrics with Prometheus text Content-Type.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", prometheusContentType)
		r.WritePrometheus(w)
	})
}
