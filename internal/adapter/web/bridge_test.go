package web

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gjchentw/go-qkmj/internal/lobby"
)

type stubLobbyClient struct {
	nodeName string
}

func (s *stubLobbyClient) NodeName() string { return s.nodeName }

func (*stubLobbyClient) LookupAccount(context.Context, string) (lobby.AccountInfo, error) {
	return lobby.AccountInfo{}, lobby.ErrAccountNotFound
}

func (*stubLobbyClient) Login(context.Context, string, string, bool) (*lobby.ClientSession, lobby.AuthOutcome, error) {
	return nil, lobby.AuthOutcome{}, lobby.ErrInvalidCredentials
}

func (*stubLobbyClient) Register(context.Context, string, string) (*lobby.ClientSession, lobby.AccountInfo, error) {
	return nil, lobby.AccountInfo{}, lobby.ErrInvalidCredentials
}

func (*stubLobbyClient) SessionPreferences(context.Context, string) (lobby.UserPreferences, error) {
	return lobby.UserPreferences{}, nil
}

func (*stubLobbyClient) ChangePassword(context.Context, string, string, string) error { return nil }

func (*stubLobbyClient) Disconnect(context.Context, string, lobby.DisconnectReason) error {
	return nil
}

func (s *stubLobbyClient) Summary(context.Context) (lobby.Summary, error) {
	return lobby.Summary{NodeName: s.nodeName}, nil
}

func (*stubLobbyClient) ExecuteLine(context.Context, string, string) error { return nil }

func writeTestCertFiles(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: "custom.qkmj.local"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"custom.qkmj.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	certPath = filepath.Join(dir, "server.crt")
	keyPath = filepath.Join(dir, "server.key")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certPath, keyPath
}

func TestLoadOrGenerateTLSConfig(t *testing.T) {
	t.Parallel()

	// 1. Auto self-signed ECDSA P-256 certificate with default + extra SANs.
	res, err := LoadOrGenerateTLSConfig("", "", []string{"play.qkmj.example", "10.0.0.5", "localhost"})
	if err != nil {
		t.Fatalf("LoadOrGenerateTLSConfig(self-signed): %v", err)
	}
	if !res.SelfSigned {
		t.Fatal("SelfSigned = false, want true")
	}
	if !strings.HasPrefix(res.Fingerprint, "SHA256:") {
		t.Fatalf("Fingerprint = %q, want SHA256: prefix", res.Fingerprint)
	}
	if res.Config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion = %d, want TLS 1.2", res.Config.MinVersion)
	}
	if !slices.Equal(res.Config.NextProtos, []string{"http/1.1"}) {
		t.Fatalf("NextProtos = %v, want [http/1.1]", res.Config.NextProtos)
	}
	leaf, err := x509.ParseCertificate(res.Config.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	if !slices.Contains(leaf.DNSNames, "localhost") || !slices.Contains(leaf.DNSNames, "play.qkmj.example") {
		t.Fatalf("DNSNames = %v, want localhost & play.qkmj.example", leaf.DNSNames)
	}
	hasV4 := slices.ContainsFunc(leaf.IPAddresses, func(ip net.IP) bool { return ip.Equal(net.ParseIP("127.0.0.1")) })
	hasExtra := slices.ContainsFunc(leaf.IPAddresses, func(ip net.IP) bool { return ip.Equal(net.ParseIP("10.0.0.5")) })
	if !hasV4 || !hasExtra {
		t.Fatalf("IPAddresses = %v, want 127.0.0.1 & 10.0.0.5", leaf.IPAddresses)
	}

	// 2. Explicit valid cert/key files.
	certPath, keyPath := writeTestCertFiles(t, t.TempDir())
	loaded, err := LoadOrGenerateTLSConfig(certPath, keyPath, nil)
	if err != nil {
		t.Fatalf("LoadOrGenerateTLSConfig(files): %v", err)
	}
	if loaded.SelfSigned {
		t.Fatal("SelfSigned = true for explicit cert files, want false")
	}
	if !strings.HasPrefix(loaded.Fingerprint, "SHA256:") {
		t.Fatalf("loaded Fingerprint = %q, want SHA256: prefix", loaded.Fingerprint)
	}

	// 3. Mismatched or invalid paths return ErrInvalidConfig.
	for _, tc := range []struct {
		name string
		cert string
		key  string
	}{
		{"cert only", certPath, ""},
		{"key only", "", keyPath},
		{"missing files", "/no/such/cert.pem", "/no/such/key.pem"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := LoadOrGenerateTLSConfig(tc.cert, tc.key, nil); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("LoadOrGenerateTLSConfig(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}
}

func TestTeaTerminal_RenderResizeInputAndCoordinatedClose(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "jade-dragon"}
	term, err := NewTeaTerminal(
		t.Context(),
		lb,
		WithBridgeVersion("v1.0.0-web"),
		WithBridgeLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewTeaTerminal: %v", err)
	}

	// Resize immediately after creation (tests initial resize timing protection) and validate bounds.
	if err := term.Resize(0, 80); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("Resize(0,80) err = %v, want ErrInvalidConfig", err)
	}
	if err := term.Resize(24, 501); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("Resize(24,501) err = %v, want ErrInvalidConfig", err)
	}
	if err := term.Resize(30, 100); err != nil {
		t.Fatalf("Resize(30,100): %v", err)
	}

	gotCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 4096)
		for {
			n, rerr := term.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if strings.Contains(buf.String(), "jade-dragon") {
					select {
					case gotCh <- buf.String():
					default:
					}
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	select {
	case out := <-gotCh:
		if !strings.Contains(out, "jade-dragon") {
			t.Fatalf("initial web TUI render missing node name: %q", out)
		}
		for i := range len(out) {
			if out[i] == '\n' && (i == 0 || out[i-1] != '\r') {
				t.Fatalf("TeaTerminal output contains bare LF at offset %d without ONLCR normalization: %q",
					i, out[max(0, i-20):min(len(out), i+20)])
			}
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for initial web TUI render")
	}

	// Send input (Ctrl-C) and ensure coordinated shutdown finishes cleanly.
	if _, err := term.Write([]byte{0x03}); err != nil {
		t.Fatalf("term.Write(Ctrl-C): %v", err)
	}
	if err := term.Close(); err != nil {
		t.Fatalf("term.Close: %v", err)
	}
	// Idempotent second close.
	if err := term.Close(); err != nil {
		t.Fatalf("term.Close(second): %v", err)
	}

	select {
	case <-term.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for TeaTerminal goroutines to exit")
	}
}

type floodModel struct {
	mu    sync.Mutex
	ticks int
}

type floodTickMsg struct{}

func (m *floodModel) Init() tea.Cmd {
	return func() tea.Msg { return floodTickMsg{} }
}

func (m *floodModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(floodTickMsg); ok {
		m.mu.Lock()
		m.ticks++
		m.mu.Unlock()
		return m, tea.Tick(time.Millisecond, func(time.Time) tea.Msg { return floodTickMsg{} })
	}
	return m, nil
}

func (m *floodModel) View() tea.View {
	m.mu.Lock()
	n := m.ticks
	m.mu.Unlock()
	line := strings.Repeat(string(rune('A'+(n%26))), 70)
	v := tea.NewView(line + "\n" + line)
	v.AltScreen = true
	return v
}

func TestTeaTerminal_SlowConsumerBackpressureEvictsSession(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "slow-turtle"}
	term, err := NewTeaTerminal(
		t.Context(),
		lb,
		WithOutputQueueSize(2),
		WithBackpressureTimeout(40*time.Millisecond),
		withBridgeModelFactory(func() (tea.Model, error) {
			return &floodModel{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewTeaTerminal: %v", err)
	}
	defer func() { _ = term.Close() }()

	// Deliberately never call term.Read -> boundedWriter must time out and terminate the session.
	select {
	case <-term.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("slow consumer was not evicted by bounded output backpressure")
	}

	buf := make([]byte, 64)
	if _, err := term.Read(buf); !errors.Is(err, io.EOF) {
		t.Fatalf("Read after eviction err = %v, want io.EOF", err)
	}
}

type panicModel struct{}

func (*panicModel) Init() tea.Cmd                       { return nil }
func (*panicModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return nil, nil }
func (*panicModel) View() tea.View                      { panic("simulated web tui panic") }

func TestTeaTerminal_PanicIsolationAndValidation(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "safe-crane"}
	if _, err := NewTeaTerminal(t.Context(), nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewTeaTerminal(nil client) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewTeaTerminal(t.Context(), lb, WithOutputQueueSize(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WithOutputQueueSize(0) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewTeaTerminal(t.Context(), lb, WithBackpressureTimeout(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WithBackpressureTimeout(0) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewTeaTerminal(t.Context(), lb, WithBridgeLogger(nil)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("WithBridgeLogger(nil) err = %v, want ErrInvalidConfig", err)
	}

	term, err := NewTeaTerminal(
		t.Context(),
		lb,
		withBridgeModelFactory(func() (tea.Model, error) {
			return &panicModel{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewTeaTerminal(panic): %v", err)
	}

	select {
	case <-term.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("panicking TeaTerminal did not recover and exit")
	}
}

type failingWriter struct{ err error }

func (f failingWriter) Write([]byte) (int, error) { return 0, f.err }

func TestONLCRWriter_NormalizesBareLFAndPreservesCRLF(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		chunks []string
		want   string
	}{
		{
			name:   "no newline passthrough",
			chunks: []string{"hello world"},
			want:   "hello world",
		},
		{
			name:   "empty write is no-op",
			chunks: []string{""},
			want:   "",
		},
		{
			name:   "bare LF normalized to CRLF",
			chunks: []string{"\x1b[?7l\n\x1b[Kline2\n"},
			want:   "\x1b[?7l\r\n\x1b[Kline2\r\n",
		},
		{
			name:   "existing CRLF preserved without doubling",
			chunks: []string{"\nfoo\r\nbar\nmore\rmore\r\r\r\nfoo\n\n"},
			want:   "\r\nfoo\r\nbar\r\nmore\rmore\r\r\r\nfoo\r\n\r\n",
		},
		{
			name:   "CR and LF split across chunks does not double CR",
			chunks: []string{"hello\r", "\nworld\n", "\r", "\r\nend"},
			want:   "hello\r\nworld\r\n\r\r\nend",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var dst bytes.Buffer
			w := newONLCRWriter(&dst)
			for _, chunk := range tc.chunks {
				n, err := w.Write([]byte(chunk))
				if err != nil {
					t.Fatalf("Write(%q) unexpected err: %v", chunk, err)
				}
				if n != len(chunk) {
					t.Fatalf("Write(%q) returned n=%d, want %d (io.Writer contract)", chunk, n, len(chunk))
				}
			}
			if got := dst.String(); got != tc.want {
				t.Fatalf("normalized output = %q, want %q", got, tc.want)
			}
		})
	}

	// Underlying writer errors propagate cleanly without claiming bytes written.
	wantErr := errors.New("write failed")
	fw := newONLCRWriter(failingWriter{err: wantErr})
	if n, err := fw.Write([]byte("line\n")); !errors.Is(err, wantErr) || n != 0 {
		t.Fatalf("Write on failing writer = (%d, %v), want (0, %v)", n, err, wantErr)
	}
}

type closableBridgeModel struct {
	flood    bool
	closedCh chan lobby.DisconnectReason
	closeErr error
}

func (m *closableBridgeModel) Init() tea.Cmd {
	if !m.flood {
		return nil
	}
	return tea.Tick(5*time.Millisecond, func(time.Time) tea.Msg { return struct{}{} })
}

func (m *closableBridgeModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.flood {
		if _, ok := msg.(struct{}); ok {
			return m, tea.Tick(5*time.Millisecond, func(time.Time) tea.Msg { return struct{}{} })
		}
	}
	return m, nil
}

func (m *closableBridgeModel) View() tea.View {
	if m.flood {
		return tea.NewView(strings.Repeat("X", 2048))
	}
	return tea.NewView("closable-web-test")
}

func (m *closableBridgeModel) Close(_ context.Context, reason lobby.DisconnectReason) error {
	m.closedCh <- reason
	return m.closeErr
}

func TestTeaTerminal_CloseReasonDistinguishesClientCloseAndSlowConsumer(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "bridge-close-node"}

	t.Run("client_close_passes_DisconnectClientClosed_before_Done", func(t *testing.T) {
		t.Parallel()

		cm := &closableBridgeModel{closedCh: make(chan lobby.DisconnectReason, 2)}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			withBridgeModelFactory(func() (tea.Model, error) { return cm, nil }),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		buf := make([]byte, 512)
		if _, err := term.Read(buf); err != nil {
			t.Fatalf("initial Read: %v", err)
		}

		if err := term.Close(); err != nil {
			t.Fatalf("term.Close: %v", err)
		}
		select {
		case <-term.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for TeaTerminal.Done")
		}

		select {
		case reason := <-cm.closedCh:
			if reason != lobby.DisconnectClientClosed {
				t.Fatalf("Close reason = %v, want DisconnectClientClosed", reason)
			}
		default:
			t.Fatal("expected closer.Close to finish before TeaTerminal.Done closed")
		}
	})

	t.Run("backpressure_eviction_passes_DisconnectSlowConsumer", func(t *testing.T) {
		t.Parallel()

		cm := &closableBridgeModel{flood: true, closedCh: make(chan lobby.DisconnectReason, 2)}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			WithOutputQueueSize(1),
			WithBackpressureTimeout(30*time.Millisecond),
			withBridgeModelFactory(func() (tea.Model, error) { return cm, nil }),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		// Never call term.Read() so boundedWriter overflows and evicts the slow consumer.
		select {
		case <-term.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for slow consumer eviction")
		}

		select {
		case reason := <-cm.closedCh:
			if reason != lobby.DisconnectSlowConsumer {
				t.Fatalf("Close reason = %v, want DisconnectSlowConsumer", reason)
			}
		default:
			t.Fatal("expected closer.Close(DisconnectSlowConsumer) before Done closed")
		}
	})
}

func TestTeaTerminal_TelnetIAC(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "iac-node"}

	t.Run("filters init_naws and replies to timing mark", func(t *testing.T) {
		t.Parallel()

		cm := &closableBridgeModel{closedCh: make(chan lobby.DisconnectReason, 2)}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			withBridgeModelFactory(func() (tea.Model, error) { return cm, nil }),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		t.Cleanup(func() {
			_ = term.Close()
			<-term.Done()
		})

		initAndTimingMark := []byte{
			0xFF, 0xFB, 0x1F, // IAC WILL NAWS
			0xFF, 0xFA, 0x1F, 0x00, 0x64, 0x00, 0x1E, 0xFF, 0xF0, // IAC SB NAWS 100x30 IAC SE
			0xFF, 0xFB, 0x18, // IAC WILL TTYPE
			0xFF, 0xFD, 0x06, // IAC DO TIMING-MARK
		}
		n, err := term.Write(initAndTimingMark)
		if err != nil {
			t.Fatalf("Write: %v", err)
		}
		if n != len(initAndTimingMark) {
			t.Fatalf("Write n = %d, want %d", n, len(initAndTimingMark))
		}

		// Verify NAWS updated terminal dimensions to 100x30.
		term.sizeMu.Lock()
		gotCols, gotRows := term.cols, term.rows
		term.sizeMu.Unlock()
		if gotCols != 100 || gotRows != 30 {
			t.Fatalf("size = %dx%d, want 100x30", gotCols, gotRows)
		}

		// Read output stream and confirm IAC WONT TIMING-MARK (FF FC 06) arrives.
		want := []byte{0xFF, 0xFC, 0x06}
		deadline := time.After(time.Second)
		var seen []byte
		buf := make([]byte, 4096)
		for !bytes.Contains(seen, want) {
			type readResult struct {
				n   int
				err error
			}
			readCh := make(chan readResult, 1)
			go func() {
				rn, rerr := term.Read(buf)
				readCh <- readResult{n: rn, err: rerr}
			}()
			select {
			case res := <-readCh:
				if res.err != nil && !errors.Is(res.err, io.EOF) {
					t.Fatalf("term.Read: %v", res.err)
				}
				if res.n > 0 {
					seen = append(seen, buf[:res.n]...)
				}
			case <-deadline:
				t.Fatalf("timed out waiting for IAC WONT TIMING-MARK reply; saw %x", seen)
			}
		}
	})

	t.Run("timing mark reply does not block when outCh is full", func(t *testing.T) {
		t.Parallel()

		cm := &closableBridgeModel{flood: true, closedCh: make(chan lobby.DisconnectReason, 2)}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			WithOutputQueueSize(1),
			WithBackpressureTimeout(2*time.Second),
			withBridgeModelFactory(func() (tea.Model, error) { return cm, nil }),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		t.Cleanup(func() {
			_ = term.Close()
			<-term.Done()
		})

		// Let flood fill outCh.
		time.Sleep(20 * time.Millisecond)

		done := make(chan error, 1)
		go func() {
			_, werr := term.Write([]byte{0xFF, 0xFD, 0x06})
			done <- werr
		}()

		select {
		case werr := <-done:
			if werr != nil {
				t.Fatalf("Write with full outCh returned error: %v", werr)
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatal("Write blocked when outCh was full")
		}
	})

	t.Run("invalid NAWS dimensions keep session alive", func(t *testing.T) {
		t.Parallel()

		term, err := NewTeaTerminal(t.Context(), lb)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		t.Cleanup(func() {
			_ = term.Close()
			<-term.Done()
		})

		if _, err := term.Write([]byte{0xFF, 0xFA, 0x1F, 0x00, 0x00, 0x00, 0x00, 0xFF, 0xF0}); err != nil {
			t.Fatalf("Write invalid NAWS: %v", err)
		}
		if _, err := term.Write([]byte("x")); err != nil {
			t.Fatalf("Write after invalid NAWS failed: %v", err)
		}
	})

	t.Run("concurrent write with IAC and close is race-free", func(t *testing.T) {
		t.Parallel()

		term, err := NewTeaTerminal(t.Context(), lb)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 20 {
					if _, werr := term.Write([]byte{0xFF, 0xFD, 0x06, 'a'}); werr != nil && !errors.Is(werr, io.ErrClosedPipe) {
						t.Errorf("unexpected Write error: %v", werr)
					}
				}
			})
		}
		time.Sleep(5 * time.Millisecond)
		_ = term.Close()
		wg.Wait()
		<-term.Done()
	})
}

type prefOverrideLobbyClient struct {
	stubLobbyClient
	prefs lobby.UserPreferences
}

func (c *prefOverrideLobbyClient) LookupAccount(_ context.Context, username string) (lobby.AccountInfo, error) {
	return lobby.AccountInfo{Username: username, Balance: 10000}, nil
}

func (c *prefOverrideLobbyClient) Login(_ context.Context, username, _ string, _ bool) (*lobby.ClientSession, lobby.AuthOutcome, error) {
	return nil, lobby.AuthOutcome{
		Account:     lobby.AccountInfo{Username: username, Balance: 10000},
		Preferences: c.prefs,
	}, nil
}

func (c *prefOverrideLobbyClient) SessionPreferences(_ context.Context, _ string) (lobby.UserPreferences, error) {
	return c.prefs, nil
}

type rawFFModel struct {
	payload string
	closed  chan lobby.DisconnectReason
}

func (*rawFFModel) Init() tea.Cmd                         { return nil }
func (m *rawFFModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m *rawFFModel) View() tea.View                      { return tea.NewView(m.payload) }
func (m *rawFFModel) Close(_ context.Context, reason lobby.DisconnectReason) error {
	if m.closed != nil {
		m.closed <- reason
	}
	return nil
}

func TestTeaTerminal_TelnetMode(t *testing.T) {
	t.Parallel()

	t.Run("sends init negotiation, pure VT100 wide 16-color frame, and preserves lock across login", func(t *testing.T) {
		t.Parallel()

		lb := &prefOverrideLobbyClient{
			nodeName: "telnet-jade",
			prefs: lobby.UserPreferences{
				Display: lobby.DisplayPrefs{
					AmbiguousWidth: "narrow",
					ColorLevel:     "truecolor",
				},
			},
		}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			WithBridgeVersion("v1.0.0-telnet"),
			WithTelnetMode(true),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal(telnet): %v", err)
		}
		t.Cleanup(func() {
			_ = term.Close()
			<-term.Done()
		})

		var collected []byte
		buf := make([]byte, 4096)
		deadline := time.After(4 * time.Second)
		for !bytes.Contains(collected, []byte("telnet-jade")) {
			type readRes struct {
				n   int
				err error
			}
			ch := make(chan readRes, 1)
			go func() {
				rn, rerr := term.Read(buf)
				ch <- readRes{n: rn, err: rerr}
			}()
			select {
			case res := <-ch:
				if res.err != nil {
					t.Fatalf("term.Read: %v", res.err)
				}
				collected = append(collected, buf[:res.n]...)
			case <-deadline:
				t.Fatalf("timed out waiting for telnet TUI frame; saw %q", collected)
			}
		}

		if !bytes.HasPrefix(collected, telnetInitNegotiation) {
			t.Fatalf("telnet output must start with initial IAC negotiation %x, got prefix %x",
				telnetInitNegotiation, collected[:min(len(collected), len(telnetInitNegotiation))])
		}

		screen := string(collected[len(telnetInitNegotiation):])
		if !strings.Contains(screen, "\x1b[2J\x1b[H") {
			t.Fatalf("telnet screen missing VT100 clear+home: %q", screen)
		}
		assertNoAdvancedCSI(t, screen)
		if trueColorSGRRe.MatchString(screen) {
			t.Fatalf("telnet screen must not contain 24-bit TrueColor SGR: %q", screen)
		}

		// Simulate NVT CR-NUL split across frames to submit username & password and verify
		// login preferences (narrow + truecolor) do NOT override Telnet's wide + 16-color lock.
		for _, chunk := range [][]byte{[]byte("alice\r"), []byte("\x00secret\r"), []byte("\x00")} {
			if _, werr := term.Write(chunk); werr != nil {
				t.Fatalf("term.Write(%x): %v", chunk, werr)
			}
		}

		var postLogin []byte
		postDeadline := time.After(4 * time.Second)
		for !bytes.Contains(postLogin, []byte("alice")) && !bytes.Contains(postLogin, []byte("大廳")) {
			type readRes struct {
				n   int
				err error
			}
			ch := make(chan readRes, 1)
			go func() {
				rn, rerr := term.Read(buf)
				ch <- readRes{n: rn, err: rerr}
			}()
			select {
			case res := <-ch:
				if res.err != nil {
					t.Fatalf("term.Read post-login: %v", res.err)
				}
				postLogin = append(postLogin, buf[:res.n]...)
			case <-postDeadline:
				t.Fatalf("timed out waiting for post-login telnet render; saw %q", postLogin)
			}
		}
		postStr := string(postLogin)
		assertNoAdvancedCSI(t, postStr)
		if trueColorSGRRe.MatchString(postStr) {
			t.Fatalf("post-login telnet screen leaked 24-bit TrueColor SGR: %q", postStr)
		}
	})

	t.Run("escapes 0xFF in screen data without double-escaping IAC replies and forwards Close", func(t *testing.T) {
		t.Parallel()

		lb := &stubLobbyClient{nodeName: "escape-node"}
		m := &rawFFModel{
			payload: "data" + string([]byte{0xFF}) + "end",
			closed:  make(chan lobby.DisconnectReason, 1),
		}
		term, err := NewTeaTerminal(
			t.Context(),
			lb,
			WithTelnetMode(true),
			withBridgeModelFactory(func() (tea.Model, error) { return m, nil }),
		)
		if err != nil {
			t.Fatalf("NewTeaTerminal: %v", err)
		}

		// Trigger IAC WONT TIMING-MARK reply alongside screen data containing 0xFF.
		if _, err := term.Write([]byte{0xFF, 0xFD, 0x06}); err != nil {
			t.Fatalf("Write timing mark: %v", err)
		}

		wantEscaped := []byte{'d', 'a', 't', 'a', 0xFF, 0xFF, 'e', 'n', 'd'}
		wantReply := []byte{0xFF, 0xFC, 0x06}
		var seen []byte
		buf := make([]byte, 4096)
		deadline := time.After(3 * time.Second)
		for !bytes.Contains(seen, wantEscaped) || !bytes.Contains(seen, wantReply) {
			type readRes struct {
				n   int
				err error
			}
			ch := make(chan readRes, 1)
			go func() {
				rn, rerr := term.Read(buf)
				ch <- readRes{n: rn, err: rerr}
			}()
			select {
			case res := <-ch:
				if res.err != nil {
					t.Fatalf("term.Read: %v", res.err)
				}
				seen = append(seen, buf[:res.n]...)
			case <-deadline:
				t.Fatalf("timed out waiting for escaped 0xFF and IAC reply; saw %x", seen)
			}
		}

		if err := term.Close(); err != nil {
			t.Fatalf("term.Close: %v", err)
		}
		<-term.Done()
		select {
		case reason := <-m.closed:
			if reason != lobby.DisconnectClientClosed {
				t.Fatalf("Close reason = %v, want DisconnectClientClosed", reason)
			}
		default:
			t.Fatal("expected telnetVT100Model to forward Close to inner model")
		}
	})
}

func TestTeaTerminal_MOTDProvider(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "web-motd-node"}
	term, err := NewTeaTerminal(
		t.Context(),
		lb,
		WithBridgeVersion("v1.0.0-web"),
		WithBridgeMOTDProvider(func() []string { return []string{"WEB-BRIDGE-MOTD-99"} }),
	)
	if err != nil {
		t.Fatalf("NewTeaTerminal: %v", err)
	}
	t.Cleanup(func() {
		_ = term.Close()
		<-term.Done()
	})

	var seen []byte
	buf := make([]byte, 4096)
	deadline := time.After(4 * time.Second)
	for !bytes.Contains(seen, []byte("WEB-BRIDGE-MOTD-99")) {
		type readRes struct {
			n   int
			err error
		}
		ch := make(chan readRes, 1)
		go func() {
			rn, rerr := term.Read(buf)
			ch <- readRes{n: rn, err: rerr}
		}()
		select {
		case res := <-ch:
			if res.err != nil {
				t.Fatalf("term.Read: %v", res.err)
			}
			seen = append(seen, buf[:res.n]...)
		case <-deadline:
			t.Fatalf("timed out waiting for bridge MOTD; saw %q", seen)
		}
	}
}
