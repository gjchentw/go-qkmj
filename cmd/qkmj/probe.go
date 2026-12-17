package main

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

const (
	defaultStoreProbeInterval = 15 * time.Second
	defaultStoreProbeTimeout  = 2 * time.Second
)

type storePinger interface {
	Ping(ctx context.Context) error
}

// startStoreProbe runs an immediate store ping and then polls periodically on a background
// goroutine to maintain qkmj_dependency_ready{dependency="store"} and qkmj_node_ready.
// The returned stop function marks qkmj_node_ready=0 immediately and waits for the goroutine to exit.
func startStoreProbe(
	ctx context.Context,
	pinger storePinger,
	reg *metrics.Registry,
	interval time.Duration,
	timeout time.Duration,
	logger *slog.Logger,
) (stop func()) {
	if pinger == nil || reg == nil {
		return func() {}
	}
	if interval <= 0 {
		interval = defaultStoreProbeInterval
	}
	if timeout <= 0 {
		timeout = defaultStoreProbeTimeout
	}

	probeCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	var shuttingDown atomic.Bool
	done := make(chan struct{})

	probeOnce := func() {
		if shuttingDown.Load() {
			return
		}
		pingCtx, pingCancel := context.WithTimeout(probeCtx, timeout)
		err := pinger.Ping(pingCtx)
		pingCancel()

		ok := err == nil
		reg.SetStoreReady(ok)
		if shuttingDown.Load() {
			reg.SetNodeReady(false)
			return
		}
		reg.SetNodeReady(ok)
		if err != nil && logger != nil {
			logger.Warn("store readiness probe failed", "err", err)
		}
	}

	// Run one synchronous initial probe so /metrics reflects readiness immediately at startup.
	probeOnce()

	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-probeCtx.Done():
				return
			case <-ticker.C:
				probeOnce()
			}
		}
	}()

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			shuttingDown.Store(true)
			reg.SetNodeReady(false)
			cancel()
			<-done
		})
	}
}
