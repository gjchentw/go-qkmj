package store

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStore_Ping_SQLite(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	st, err := OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping on open sqlite store failed: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := st.Ping(ctx); err == nil {
		t.Fatal("expected Ping on closed sqlite store to fail, got nil")
	}
}

func TestStore_Ping_RqliteFailover(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	downSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	t.Cleanup(downSrv.Close)

	healthy := newFakeRqliteServer(ctx, t)
	st, err := OpenRqlite(ctx, []string{downSrv.URL, healthy.server.URL})
	if err != nil {
		t.Fatalf("OpenRqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping should failover to healthy rqlite endpoint: %v", err)
	}

	// Shut down healthy endpoint so all endpoints fail.
	healthy.server.Close()
	if err := st.Ping(ctx); err == nil {
		t.Fatal("expected Ping to fail when all rqlite endpoints are down, got nil")
	}
}
