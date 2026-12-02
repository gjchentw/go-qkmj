package store

import (
	"context"
	"fmt"
	"strings"
)

// GetOrCreateServerKey atomically loads or persists a named server key (such as the SSH Ed25519
// host private key PEM). On concurrent first-boot races across nodes, INSERT OR IGNORE followed by
// a read returns the single authoritative key stored in SQLite or rqlite without overwriting.
func (s *Store) GetOrCreateServerKey(
	ctx context.Context,
	keyName string,
	generateFn func() ([]byte, error),
) ([]byte, error) {
	name := strings.TrimSpace(keyName)
	if name == "" {
		return nil, fmt.Errorf("server key name must not be empty: %w", ErrInvalidInput)
	}
	if generateFn == nil {
		return nil, fmt.Errorf("server key generator must not be nil: %w", ErrInvalidInput)
	}

	if existing, found, err := s.loadServerKey(ctx, name); err != nil {
		return nil, err
	} else if found {
		return existing, nil
	}

	generated, err := generateFn()
	if err != nil {
		return nil, fmt.Errorf("generate server key %q: %w", name, err)
	}
	if len(generated) == 0 {
		return nil, fmt.Errorf("generated server key %q must not be empty: %w", name, ErrInvalidInput)
	}

	nowStr := formatTimeUTC(s.nowUTC())
	if _, batchErr := s.exec.ExecBatch(ctx, []stmt{{
		query: `INSERT OR IGNORE INTO server_keys (key_name, key_pem, created_at)
			VALUES (?, ?, ?)`,
		args: []any{name, string(generated), nowStr},
	}}); batchErr != nil {
		return nil, fmt.Errorf("persist server key %q: %w", name, batchErr)
	}

	stored, found, err := s.loadServerKey(ctx, name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("server key %q missing after persist: %w", name, ErrBackendFailure)
	}
	return stored, nil
}

func (s *Store) loadServerKey(ctx context.Context, name string) (keyPEM []byte, found bool, err error) {
	rows, err := s.exec.Query(ctx, stmt{
		query: "SELECT key_pem FROM server_keys WHERE key_name = ?",
		args:  []any{name},
	})
	if err != nil {
		return nil, false, fmt.Errorf("query server key %q: %w", name, err)
	}
	if len(rows) == 0 {
		return nil, false, nil
	}
	raw := toString(rows[0][0])
	if raw == "" {
		return nil, false, nil
	}
	return []byte(raw), true, nil
}
