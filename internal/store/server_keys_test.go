package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestStore_GetOrCreateServerKey_SQLiteAndRqlite(t *testing.T) {
	t.Parallel()

	t.Run("sqlite file persists across reopen and validates input", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		dbPath := filepath.Join(t.TempDir(), "keys.db")

		st1, err := OpenSQLite(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenSQLite(1): %v", err)
		}

		// Boundary input validation.
		if _, err := st1.GetOrCreateServerKey(ctx, "   ", func() ([]byte, error) { return []byte("k"), nil }); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("empty keyName err = %v, want ErrInvalidInput", err)
		}
		if _, err := st1.GetOrCreateServerKey(ctx, "ssh_host_ed25519", nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("nil generateFn err = %v, want ErrInvalidInput", err)
		}
		if _, err := st1.GetOrCreateServerKey(ctx, "ssh_host_ed25519", func() ([]byte, error) { return nil, nil }); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("empty generated key err = %v, want ErrInvalidInput", err)
		}
		genErr := errors.New("rng failure")
		if _, err := st1.GetOrCreateServerKey(ctx, "ssh_host_ed25519", func() ([]byte, error) { return nil, genErr }); !errors.Is(err, genErr) {
			t.Fatalf("generateFn error = %v, want %v", err, genErr)
		}

		var genCalls atomic.Int32
		first, err := st1.GetOrCreateServerKey(ctx, "ssh_host_ed25519", func() ([]byte, error) {
			n := genCalls.Add(1)
			return fmt.Appendf(nil, "PEM-KEY-%d", n), nil
		})
		if err != nil {
			t.Fatalf("GetOrCreateServerKey(first): %v", err)
		}
		if !bytes.Equal(first, []byte("PEM-KEY-1")) {
			t.Fatalf("first key = %q, want PEM-KEY-1", first)
		}
		if err := st1.Close(); err != nil {
			t.Fatalf("Close(1): %v", err)
		}

		// Reopen same file: must return persisted key without invoking generator.
		st2, err := OpenSQLite(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenSQLite(2): %v", err)
		}
		defer func() {
			if closeErr := st2.Close(); closeErr != nil {
				t.Errorf("Close(2): %v", closeErr)
			}
		}()

		second, err := st2.GetOrCreateServerKey(ctx, "ssh_host_ed25519", func() ([]byte, error) {
			genCalls.Add(1)
			return []byte("SHOULD-NOT-BE-USED"), nil
		})
		if err != nil {
			t.Fatalf("GetOrCreateServerKey(second): %v", err)
		}
		if !bytes.Equal(second, first) {
			t.Fatalf("persisted key = %q, want %q", second, first)
		}
		if genCalls.Load() != 1 {
			t.Fatalf("generator called %d times, want 1", genCalls.Load())
		}
	})

	t.Run("rqlite concurrent multi-node first boot returns identical key", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fake := newFakeRqliteServer(ctx, t)

		const nodes = 4
		stores := make([]*Store, nodes)
		for i := range nodes {
			st, err := OpenRqlite(ctx, []string{fake.server.URL})
			if err != nil {
				t.Fatalf("OpenRqlite(%d): %v", i, err)
			}
			stores[i] = st
			t.Cleanup(func() {
				if closeErr := st.Close(); closeErr != nil {
					t.Errorf("Close(%d): %v", i, closeErr)
				}
			})
		}

		results := make([][]byte, nodes)
		errs := make([]error, nodes)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range nodes {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx], errs[idx] = stores[idx].GetOrCreateServerKey(
					ctx,
					"ssh_host_ed25519",
					func() ([]byte, error) {
						return fmt.Appendf(nil, "NODE-KEY-%d", idx), nil
					},
				)
			}(i)
		}
		close(start)
		wg.Wait()

		for i := range nodes {
			if errs[i] != nil {
				t.Fatalf("node %d GetOrCreateServerKey err: %v", i, errs[i])
			}
			if len(results[i]) == 0 {
				t.Fatalf("node %d returned empty key", i)
			}
			if !bytes.Equal(results[i], results[0]) {
				t.Fatalf("node %d got %q, node 0 got %q: multi-node keys diverged", i, results[i], results[0])
			}
		}
	})
}

func TestStore_GetOrCreateServerKey_ContextCanceled(t *testing.T) {
	t.Parallel()
	st, err := OpenSQLite(t.Context(), ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() {
		if closeErr := st.Close(); closeErr != nil {
			t.Errorf("Close: %v", closeErr)
		}
	}()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := st.GetOrCreateServerKey(ctx, "ssh_host_ed25519", func() ([]byte, error) {
		return []byte("key"), nil
	}); err == nil {
		t.Fatalf("expected error on canceled context")
	}
}
