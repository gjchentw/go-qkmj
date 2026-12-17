package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

type fakePinger struct {
	fail atomic.Bool
}

func (f *fakePinger) Ping(context.Context) error {
	if f.fail.Load() {
		return errors.New("store unreachable")
	}
	return nil
}

func TestStoreProbe_FailureRecoveryAndShutdown(t *testing.T) {
	t.Parallel()

	reg := metrics.NewRegistry()
	pinger := &fakePinger{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	stop := startStoreProbe(t.Context(), pinger, reg, 20*time.Millisecond, 200*time.Millisecond, logger)

	assertMetric := func(want string) {
		t.Helper()
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("metrics output missing %q:\n%s", want, buf.String())
		}
	}

	assertMetric(`qkmj_dependency_ready{dependency="store"} 1`)
	assertMetric("qkmj_node_ready 1")

	pinger.fail.Store(true)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if strings.Contains(buf.String(), `qkmj_dependency_ready{dependency="store"} 0`) &&
			strings.Contains(buf.String(), "qkmj_node_ready 0") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	assertMetric(`qkmj_dependency_ready{dependency="store"} 0`)
	assertMetric("qkmj_node_ready 0")

	pinger.fail.Store(false)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if strings.Contains(buf.String(), `qkmj_dependency_ready{dependency="store"} 1`) &&
			strings.Contains(buf.String(), "qkmj_node_ready 1") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	assertMetric(`qkmj_dependency_ready{dependency="store"} 1`)
	assertMetric("qkmj_node_ready 1")

	stop()
	assertMetric("qkmj_node_ready 0")
}

func TestServer_HealthMetricsEndpointAndWebIsolation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	dbPath := filepath.Join(t.TempDir(), "metrics_node.db")
	readyCh := make(chan readyEndpoints, 1)
	errCh := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	go func() {
		errCh <- runWithHooks(
			ctx,
			[]string{
				"--store-driver=sqlite",
				"--store-dsn=" + dbPath,
				"--node-name=metrics-e2e",
				"--ssh-addr=127.0.0.1:0",
				"--web-addr=127.0.0.1:0",
				"--health-addr=127.0.0.1:0",
				"--motd-file=",
				"--max-bots=0",
			},
			emptyLookupEnv,
			io.Discard,
			logger,
			buildInfo{version: "v-test"},
			startupHooks{readyEndpoints: readyCh},
		)
	}()

	var ep readyEndpoints
	select {
	case ep = <-readyCh:
	case err := <-errCh:
		t.Fatalf("server exited prematurely: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server startup")
	}

	httpClient := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ep.healthAddr+"/metrics", http.NoBody)
	if err != nil {
		t.Fatalf("build /metrics request: %v", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read /metrics body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; version=0.0.4; charset=utf-8" {
		t.Fatalf("/metrics Content-Type = %q", ct)
	}
	body := string(bodyBytes)
	for _, want := range []string{
		"qkmj_node_ready 1",
		`qkmj_dependency_ready{dependency="store"} 1`,
		"qkmj_web_sessions_capacity 256",
		"qkmj_ssh_sessions_capacity 256",
		"qkmj_lobby_human_sessions_active 0",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %q\nbody:\n%s", want, body)
		}
	}
	if strings.Contains(body, "go_goroutines") {
		t.Errorf("/metrics unexpectedly exposed go_goroutines")
	}

	// Verify /metrics is NOT exposed on player-facing HTTPS web gateway (:8443).
	httpsClient := &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12},
		},
	}
	webReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+ep.webAddr+"/metrics", http.NoBody)
	if err != nil {
		t.Fatalf("build web /metrics request: %v", err)
	}
	webResp, err := httpsClient.Do(webReq)
	if err != nil {
		t.Fatalf("GET web /metrics: %v", err)
	}
	_ = webResp.Body.Close()
	if webResp.StatusCode != http.StatusNotFound {
		t.Fatalf("web gateway /metrics status = %d, want 404", webResp.StatusCode)
	}

	cancel()
	select {
	case runErr := <-errCh:
		if runErr != nil {
			t.Fatalf("graceful shutdown returned error: %v", runErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}
