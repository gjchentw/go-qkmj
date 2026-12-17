package ssh

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

func TestGateway_MetricsActiveCapacityRejectionAndDrain(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	reg := metrics.NewRegistry()
	lb := newTestLobby(t, "metrics-ssh")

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

	assertMetric("qkmj_ssh_sessions_capacity 1")
	assertMetric("qkmj_ssh_sessions_active 0")

	cfg := &gossh.ClientConfig{
		User:            "player",
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         3 * time.Second,
	}
	c1, err := gossh.Dial("tcp", gw.Addr(), cfg)
	if err != nil {
		t.Fatalf("dial c1: %v", err)
	}
	s1, err := c1.NewSession()
	if err != nil {
		t.Fatalf("c1.NewSession: %v", err)
	}
	if err := s1.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("s1.RequestPty: %v", err)
	}
	if err := s1.Shell(); err != nil {
		t.Fatalf("s1.Shell: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if strings.Contains(buf.String(), "qkmj_ssh_sessions_active 1") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertMetric("qkmj_ssh_sessions_active 1")

	// Second session exceeds capacity and must exit without inflating active count.
	c2, err := gossh.Dial("tcp", gw.Addr(), cfg)
	if err != nil {
		t.Fatalf("dial c2: %v", err)
	}
	s2, err := c2.NewSession()
	if err != nil {
		t.Fatalf("c2.NewSession: %v", err)
	}
	if err := s2.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("s2.RequestPty: %v", err)
	}
	if err := s2.Shell(); err != nil {
		t.Fatalf("s2.Shell: %v", err)
	}
	if waitErr := s2.Wait(); waitErr == nil {
		t.Fatal("expected rejected second SSH session to exit with non-zero status")
	}
	_ = c2.Close()

	assertMetric("qkmj_ssh_sessions_active 1")

	_ = s1.Close()
	_ = c1.Close()

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var buf bytes.Buffer
		reg.WritePrometheus(&buf)
		if strings.Contains(buf.String(), "qkmj_ssh_sessions_active 0") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertMetric("qkmj_ssh_sessions_active 0")
}
