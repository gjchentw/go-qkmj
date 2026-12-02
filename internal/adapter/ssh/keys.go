package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	gossh "golang.org/x/crypto/ssh"
)

// ErrInvalidConfig indicates an invalid SSH gateway option or malformed host key.
var ErrInvalidConfig = errors.New("invalid ssh gateway configuration")

// GenerateEd25519PEM generates a new Ed25519 SSH host private key encoded in OpenSSH PEM format.
func GenerateEd25519PEM() ([]byte, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 host key: %w", err)
	}
	block, err := gossh.MarshalPrivateKey(priv, "")
	if err != nil {
		return nil, fmt.Errorf("marshal ed25519 host key: %w", err)
	}
	return pem.EncodeToMemory(block), nil
}

// HostKeyFingerprint parses an OpenSSH private key PEM and returns its canonical SHA256 fingerprint.
func HostKeyFingerprint(pemBytes []byte) (string, error) {
	if len(pemBytes) == 0 {
		return "", fmt.Errorf("host key PEM must not be empty: %w", ErrInvalidConfig)
	}
	signer, err := gossh.ParsePrivateKey(pemBytes)
	if err != nil {
		return "", fmt.Errorf("parse ssh host key PEM: %w: %w", ErrInvalidConfig, err)
	}
	return gossh.FingerprintSHA256(signer.PublicKey()), nil
}

// LoadOrCreateHostKeyFile loads an existing OpenSSH private key PEM from path, or creates and
// persists a new Ed25519 host key with 0600 permissions when the file does not yet exist.
func LoadOrCreateHostKeyFile(path string) ([]byte, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, fmt.Errorf("host key path must not be empty: %w", ErrInvalidConfig)
	}

	raw, err := os.ReadFile(cleanPath) //nolint:gosec // Operator-configured host key path.
	if err == nil {
		if _, parseErr := HostKeyFingerprint(raw); parseErr != nil {
			return nil, parseErr
		}
		return raw, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read ssh host key %q: %w", cleanPath, err)
	}

	dir := filepath.Dir(cleanPath)
	if dir != "" && dir != "." {
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			return nil, fmt.Errorf("create host key directory %q: %w", dir, mkErr)
		}
	}

	generated, err := GenerateEd25519PEM()
	if err != nil {
		return nil, err
	}

	f, err := os.OpenFile(cleanPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // Operator-configured host key path.
	if errors.Is(err, os.ErrExist) {
		// Another process created the key concurrently; read and validate the winner.
		existing, readErr := os.ReadFile(cleanPath) //nolint:gosec // Operator-configured host key path.
		if readErr != nil {
			return nil, fmt.Errorf("read concurrently created host key %q: %w", cleanPath, readErr)
		}
		if _, parseErr := HostKeyFingerprint(existing); parseErr != nil {
			return nil, parseErr
		}
		return existing, nil
	}
	if err != nil {
		return nil, fmt.Errorf("create ssh host key %q: %w", cleanPath, err)
	}

	if _, writeErr := f.Write(generated); writeErr != nil {
		_ = f.Close()
		_ = os.Remove(cleanPath)
		return nil, fmt.Errorf("write ssh host key %q: %w", cleanPath, writeErr)
	}
	if closeErr := f.Close(); closeErr != nil {
		_ = os.Remove(cleanPath)
		return nil, fmt.Errorf("close ssh host key %q: %w", cleanPath, closeErr)
	}
	return generated, nil
}
