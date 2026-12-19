package web

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

func TestGateway_MetricsActiveCapacityRejectionAndDrain(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	reg := metrics.NewRegistry()
	lb := &stubLobbyClient{nodeName: "metrics-web"}

	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithMaxSessions(1),
		WithMetrics(reg),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	})

	assertMetric := func(want string) {
		t.Helper()
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("metrics output missing %q:\n%s", want, buf.String())
		}
	}

	assertMetric("qkmj_web_sessions_capacity 1")
	assertMetric("qkmj_web_sessions_active 0")

	wsURL := "wss://" + gw.Addr() + "/"
	dialer := insecureWSDialer()
	conn1, resp1, err := dialer.DialContext(ctx, wsURL, nil)
	if resp1 != nil && resp1.Body != nil {
		_ = resp1.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial conn1: %v", err)
	}
	waitMetric := func(want string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			var buf bytes.Buffer
			reg.WritePrometheus(&buf)
			if strings.Contains(buf.String(), want) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		assertMetric(want)
	}
	waitMetric("qkmj_web_sessions_active 1")

	// Second connection exceeds maxSessions=1 and must be rejected without leaking active count.
	_, resp2, err := dialer.DialContext(ctx, wsURL, nil)
	if resp2 != nil && resp2.Body != nil {
		_ = resp2.Body.Close()
	}
	if err == nil {
		t.Fatal("expected second connection to be rejected at capacity")
	}
	if resp2 != nil && resp2.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("rejected status = %d, want 503", resp2.StatusCode)
	}
	assertMetric("qkmj_web_sessions_active 1")

	_ = conn1.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if strings.Contains(buf.String(), "qkmj_web_sessions_active 0") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertMetric("qkmj_web_sessions_active 0")
}
