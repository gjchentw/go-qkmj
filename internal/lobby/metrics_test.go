package lobby

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/metrics"
)

func assertLobbyMetricContains(t *testing.T, reg *metrics.Registry, want string) {
	t.Helper()
	var buf bytes.Buffer
	reg.WritePrometheus(&buf)
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("metrics output missing %q:\n%s", want, buf.String())
	}
}

func TestLobby_MetricsSessionsAndTableForwarding(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	reg := metrics.NewRegistry()
	st := newFakeAccountStore()
	st.seedAccount("alice", "pw", RolePlayer)
	st.seedAccount("bob", "pw", RolePlayer)

	lb, err := NewLobby(ctx, st, WithNodeName("metrics-node"), WithMetrics(reg))
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}

	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 0")

	sAlice, _, err := lb.Login(ctx, "alice", "pw", false)
	if err != nil {
		t.Fatalf("Login alice: %v", err)
	}
	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 1")

	// Duplicate force-kick login replaces existing session; active human sessions remains 1.
	sAlice2, _, err := lb.Login(ctx, "alice", "pw", true)
	if err != nil {
		t.Fatalf("Login alice force: %v", err)
	}
	_ = sAlice
	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 1")

	sBob, _, err := lb.Login(ctx, "bob", "pw", false)
	if err != nil {
		t.Fatalf("Login bob: %v", err)
	}
	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 2")

	// Opening a table via /serv forwards metrics registry to the Table Actor.
	if err := lb.ExecuteLine(ctx, sAlice2.ID(), "/serv"); err != nil {
		t.Fatalf("/serv: %v", err)
	}
	assertLobbyMetricContains(t, reg, `qkmj_tables_active{state="open"} 1`)
	assertLobbyMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 1`)

	if err := lb.Disconnect(ctx, sBob.ID(), DisconnectQuit); err != nil {
		t.Fatalf("Disconnect bob: %v", err)
	}
	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 1")

	// Closing Lobby zeroes both lobby sessions and managed table metrics.
	lb.Close()
	assertLobbyMetricContains(t, reg, "qkmj_lobby_human_sessions_active 0")
	assertLobbyMetricContains(t, reg, `qkmj_tables_active{state="open"} 0`)
	assertLobbyMetricContains(t, reg, `qkmj_table_seats_occupied{kind="human"} 0`)
}
