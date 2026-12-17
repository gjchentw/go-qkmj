package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	charmssh "charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/tui"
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

func newTestLobby(_ *testing.T, nodeName string) tui.LobbyClient {
	return &stubLobbyClient{nodeName: nodeName}
}

func TestHostKeys_GenerateFingerprintAndFilePersistence(t *testing.T) {
	t.Parallel()

	pemBytes, err := GenerateEd25519PEM()
	if err != nil {
		t.Fatalf("GenerateEd25519PEM: %v", err)
	}
	fp, err := HostKeyFingerprint(pemBytes)
	if err != nil {
		t.Fatalf("HostKeyFingerprint: %v", err)
	}
	if !strings.HasPrefix(fp, "SHA256:") {
		t.Fatalf("fingerprint = %q, want SHA256: prefix", fp)
	}
	if _, err := HostKeyFingerprint(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty PEM err = %v, want ErrInvalidConfig", err)
	}
	if _, err := HostKeyFingerprint([]byte("not-a-pem")); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid PEM err = %v, want ErrInvalidConfig", err)
	}

	keyPath := filepath.Join(t.TempDir(), "nested", "ssh_host_ed25519_key")
	created, err := LoadOrCreateHostKeyFile(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKeyFile(create): %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("Stat(%s): %v", keyPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("host key file perm = %o, want 600", perm)
	}

	reloaded, err := LoadOrCreateHostKeyFile(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateHostKeyFile(reload): %v", err)
	}
	if !bytes.Equal(created, reloaded) {
		t.Fatalf("reloaded key bytes differ from created key")
	}

	badPath := filepath.Join(t.TempDir(), "corrupt.pem")
	if err := os.WriteFile(badPath, []byte("corrupted"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if _, err := LoadOrCreateHostKeyFile(badPath); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("corrupt host key err = %v, want ErrInvalidConfig", err)
	}
	if _, err := LoadOrCreateHostKeyFile("   "); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty host key path err = %v, want ErrInvalidConfig", err)
	}
}

func TestNewGateway_OptionValidation(t *testing.T) {
	t.Parallel()
	lb := newTestLobby(t, "test-node")

	if _, err := NewGateway(nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewGateway(nil) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewGateway(lb, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewGateway(nil opt) err = %v, want ErrInvalidConfig", err)
	}
	cases := []struct {
		name string
		opt  Option
	}{
		{"invalid PEM", WithHostKeyPEM([]byte("bad-pem"))},
		{"zero max sessions", WithMaxSessions(0)},
		{"negative idle timeout", WithIdleTimeout(-time.Second)},
		{"nil logger", WithLogger(nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewGateway(lb, tc.opt); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewGateway(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}
}

func dialSSHCaptureFingerprint(t *testing.T, addr string) (client *gossh.Client, fingerprint string) {
	t.Helper()
	var mu sync.Mutex
	cfg := &gossh.ClientConfig{
		User: "player",
		HostKeyCallback: func(_ string, _ net.Addr, key gossh.PublicKey) error {
			mu.Lock()
			fingerprint = gossh.FingerprintSHA256(key)
			mu.Unlock()
			return nil
		},
		Timeout: 3 * time.Second,
	}
	var err error
	client, err = gossh.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatalf("gossh.Dial(%s): %v", addr, err)
	}
	mu.Lock()
	gotFP := fingerprint
	mu.Unlock()
	return client, gotFP
}

func TestGateway_PersistentFingerprintPTYResizeNonPTYMaxSessionsAndShutdown(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	lb := newTestLobby(t, "amber-tiger")
	pemBytes, err := GenerateEd25519PEM()
	if err != nil {
		t.Fatalf("GenerateEd25519PEM: %v", err)
	}
	wantFP, err := HostKeyFingerprint(pemBytes)
	if err != nil {
		t.Fatalf("HostKeyFingerprint: %v", err)
	}

	// First boot with persisted PEM and MaxSessions=1.
	gw1, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithVersion("v1.0.0-ssh"),
		WithHostKeyPEM(pemBytes),
		WithMaxSessions(1),
		WithIdleTimeout(5*time.Minute),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway(1): %v", err)
	}
	if gw1.Fingerprint() != wantFP {
		t.Fatalf("gw1.Fingerprint() = %q, want %q", gw1.Fingerprint(), wantFP)
	}
	if gw1.Addr() != "127.0.0.1:0" {
		t.Fatalf("pre-start Addr() = %q, want 127.0.0.1:0", gw1.Addr())
	}
	if gw1.Errs() == nil {
		t.Fatal("Errs() channel must not be nil")
	}
	if err := gw1.Start(ctx); err != nil {
		t.Fatalf("gw1.Start: %v", err)
	}
	if err := gw1.Start(ctx); err != nil {
		t.Fatalf("gw1.Start(idempotent): %v", err)
	}

	// 1. Non-PTY command must be rejected cleanly by activeterm middleware.
	cNonPTY, fp1 := dialSSHCaptureFingerprint(t, gw1.Addr())
	if fp1 != wantFP {
		t.Fatalf("handshake fingerprint = %q, want %q", fp1, wantFP)
	}
	sessNonPTY, err := cNonPTY.NewSession()
	if err != nil {
		t.Fatalf("NewSession(non-pty): %v", err)
	}
	outNonPTY, nonPTYErr := sessNonPTY.CombinedOutput("whoami")
	if nonPTYErr == nil && len(outNonPTY) == 0 {
		t.Fatalf("expected non-PTY rejection error or message")
	}
	if !strings.Contains(strings.ToLower(string(outNonPTY)), "pty") && len(outNonPTY) == 0 {
		t.Fatalf("expected non-PTY rejection message, got empty")
	}
	_ = sessNonPTY.Close()
	_ = cNonPTY.Close()

	// 2. Active PTY session receives 80x24 welcome banner and handles WindowChange.
	c1, _ := dialSSHCaptureFingerprint(t, gw1.Addr())
	defer func() { _ = c1.Close() }()
	s1, err := c1.NewSession()
	if err != nil {
		t.Fatalf("NewSession(pty 1): %v", err)
	}
	defer func() { _ = s1.Close() }()

	if err := s1.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty(1): %v", err)
	}
	stdout1, err := s1.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe(1): %v", err)
	}
	stdin1, err := s1.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe(1): %v", err)
	}
	if err := s1.Shell(); err != nil {
		t.Fatalf("Shell(1): %v", err)
	}

	outCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 4096)
		for {
			n, rerr := stdout1.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if strings.Contains(buf.String(), "amber-tiger") {
					select {
					case outCh <- buf.String():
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
	case got := <-outCh:
		if !strings.Contains(got, "amber-tiger") {
			t.Fatalf("SSH PTY output missing node name: %q", got)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for SSH TUI welcome output")
	}

	if err := s1.WindowChange(30, 100); err != nil {
		t.Fatalf("WindowChange: %v", err)
	}

	// 3. Second concurrent PTY session exceeds MaxSessions=1 and is cleanly rejected.
	c2, _ := dialSSHCaptureFingerprint(t, gw1.Addr())
	s2, err := c2.NewSession()
	if err != nil {
		t.Fatalf("NewSession(pty 2): %v", err)
	}
	if err := s2.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty(2): %v", err)
	}
	out2, err2 := s2.CombinedOutput("")
	if err2 == nil {
		t.Fatalf("expected non-zero exit for max-sessions rejection, got nil (out=%q)", string(out2))
	}
	if !strings.Contains(string(out2), "已滿") {
		t.Fatalf("expected max-sessions rejection message, got %q", string(out2))
	}
	_ = s2.Close()
	_ = c2.Close()

	// Send Ctrl-C to session 1 and shutdown gw1 cleanly.
	if _, err := stdin1.Write([]byte{0x03}); err != nil {
		t.Fatalf("stdin1.Write(Ctrl-C): %v", err)
	}
	shutCtx, shutCancel := context.WithTimeout(ctx, 3*time.Second)
	defer shutCancel()
	if err := gw1.Shutdown(shutCtx); err != nil {
		t.Fatalf("gw1.Shutdown: %v", err)
	}

	// 4. Restart with same PEM -> handshake fingerprint MUST be identical!
	gw2, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithHostKeyPEM(pemBytes),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway(2): %v", err)
	}
	if err := gw2.Start(ctx); err != nil {
		t.Fatalf("gw2.Start: %v", err)
	}
	defer func() {
		sCtx, sCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer sCancel()
		if err := gw2.Shutdown(sCtx); err != nil {
			t.Errorf("gw2.Shutdown: %v", err)
		}
	}()

	c3, fp2 := dialSSHCaptureFingerprint(t, gw2.Addr())
	_ = c3.Close()
	if fp2 != fp1 || fp2 != wantFP {
		t.Fatalf("restarted fingerprint = %q, want %q (first=%q)", fp2, wantFP, fp1)
	}
}

func TestGateway_PanicRecoveryAndModelErrorIsolateSessions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	lb := newTestLobby(t, "safe-owl")
	var calls int
	var mu sync.Mutex

	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		withModelFactory(func(_ charmssh.Session, w, h int) (tea.Model, error) {
			mu.Lock()
			calls++
			c := calls
			mu.Unlock()
			switch c {
			case 1:
				panic("simulated session panic")
			case 2:
				return nil, errors.New("simulated model error")
			default:
				return tui.NewModel(lb, tui.WithInitialSize(w, h))
			}
		}),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	defer func() {
		sCtx, sCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer sCancel()
		if err := gw.Shutdown(sCtx); err != nil {
			t.Errorf("gw.Shutdown: %v", err)
		}
	}()

	// First session triggers panic -> recovered without crashing gateway.
	c1, _ := dialSSHCaptureFingerprint(t, gw.Addr())
	s1, err := c1.NewSession()
	if err != nil {
		t.Fatalf("NewSession(panic): %v", err)
	}
	if err := s1.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty(panic): %v", err)
	}
	outPanic, errPanic := s1.CombinedOutput("")
	if errPanic == nil || !strings.Contains(string(outPanic), "非預期錯誤") {
		t.Fatalf("panic session out=%q err=%v, want recovery message and error", string(outPanic), errPanic)
	}
	_ = s1.Close()
	_ = c1.Close()

	// Second session returns model initialization error -> handled cleanly without panic.
	cErr, _ := dialSSHCaptureFingerprint(t, gw.Addr())
	sErr, err := cErr.NewSession()
	if err != nil {
		t.Fatalf("NewSession(model err): %v", err)
	}
	if err := sErr.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty(model err): %v", err)
	}
	outErr, modelErr := sErr.CombinedOutput("")
	if modelErr != nil && len(outErr) == 0 {
		t.Fatalf("model error session returned error with empty output: %v", modelErr)
	}
	if !strings.Contains(string(outErr), "無法初始化") {
		t.Fatalf("model error session out=%q, want init error message", string(outErr))
	}
	_ = sErr.Close()
	_ = cErr.Close()

	// Third session still works cleanly!
	c2, _ := dialSSHCaptureFingerprint(t, gw.Addr())
	s2, err := c2.NewSession()
	if err != nil {
		t.Fatalf("NewSession(after panic): %v", err)
	}
	if err := s2.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty(after panic): %v", err)
	}
	stdout2, err := s2.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	stdin2, err := s2.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	if err := s2.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}
	buf := make([]byte, 4096)
	n, readErr := stdout2.Read(buf)
	if readErr != nil || n == 0 {
		t.Fatalf("expected healthy TUI output after panic recovery, got n=%d err=%v", n, readErr)
	}
	if _, err := stdin2.Write([]byte{0x03}); err != nil {
		t.Fatalf("stdin2.Write(Ctrl-C): %v", err)
	}
	_ = s2.Close()
	_ = c2.Close()
}

type closableTestModel struct {
	closedCh chan lobby.DisconnectReason
	closeErr error
}

func newClosableTestModel(closeErr error) *closableTestModel {
	return &closableTestModel{
		closedCh: make(chan lobby.DisconnectReason, 2),
		closeErr: closeErr,
	}
}

func (*closableTestModel) Init() tea.Cmd                         { return nil }
func (m *closableTestModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (*closableTestModel) View() tea.View                        { return tea.NewView("closable-ssh-test") }

func (m *closableTestModel) Close(_ context.Context, reason lobby.DisconnectReason) error {
	m.closedCh <- reason
	return m.closeErr
}

func TestGateway_KeepAliveOptionsAndAbruptDisconnectCleanup(t *testing.T) {
	t.Parallel()

	lb := newTestLobby(t, "keepalive-owl")
	if _, err := NewGateway(lb, WithKeepAliveInterval(-time.Second)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("negative keepalive interval err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewGateway(lb, WithKeepAliveTimeout(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("zero keepalive timeout err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewGateway(lb, WithKeepAliveTimeout(-time.Second)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("negative keepalive timeout err = %v, want ErrInvalidConfig", err)
	}

	t.Run("abrupt_ssh_client_close_calls_model_close_with_client_closed", func(t *testing.T) {
		t.Parallel()

		tm := newClosableTestModel(nil)
		gw, err := NewGateway(
			lb,
			WithAddr("127.0.0.1:0"),
			WithKeepAliveInterval(0),
			WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
			withModelFactory(func(charmssh.Session, int, int) (tea.Model, error) {
				return tm, nil
			}),
		)
		if err != nil {
			t.Fatalf("NewGateway: %v", err)
		}
		if err := gw.Start(t.Context()); err != nil {
			t.Fatalf("gw.Start: %v", err)
		}
		t.Cleanup(func() {
			sCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if shutErr := gw.Shutdown(sCtx); shutErr != nil {
				t.Errorf("gw.Shutdown: %v", shutErr)
			}
		})

		client, _ := dialSSHCaptureFingerprint(t, gw.Addr())
		sess, err := client.NewSession()
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
			t.Fatalf("RequestPty: %v", err)
		}
		stdout, err := sess.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe: %v", err)
		}
		if err := sess.Shell(); err != nil {
			t.Fatalf("Shell: %v", err)
		}
		buf := make([]byte, 1024)
		if _, err := stdout.Read(buf); err != nil {
			t.Fatalf("stdout.Read: %v", err)
		}

		// Abruptly close SSH transport without sending /quit or Ctrl+C.
		_ = client.Close()

		select {
		case reason := <-tm.closedCh:
			if reason != lobby.DisconnectClientClosed {
				t.Fatalf("Close reason = %v, want DisconnectClientClosed", reason)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SSH gateway to invoke Model.Close on abrupt disconnect")
		}
	})

	t.Run("keepalive_timeout_evicts_unresponsive_ssh_peer", func(t *testing.T) {
		t.Parallel()

		tm := newClosableTestModel(nil)
		gw, err := NewGateway(
			lb,
			WithAddr("127.0.0.1:0"),
			WithKeepAliveInterval(30*time.Millisecond),
			WithKeepAliveTimeout(60*time.Millisecond),
			WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
			withModelFactory(func(charmssh.Session, int, int) (tea.Model, error) {
				return tm, nil
			}),
		)
		if err != nil {
			t.Fatalf("NewGateway: %v", err)
		}
		if err := gw.Start(t.Context()); err != nil {
			t.Fatalf("gw.Start: %v", err)
		}
		t.Cleanup(func() {
			sCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if shutErr := gw.Shutdown(sCtx); shutErr != nil {
				t.Errorf("gw.Shutdown: %v", shutErr)
			}
		})

		dialer := net.Dialer{Timeout: 2 * time.Second}
		rawConn, err := dialer.DialContext(t.Context(), "tcp", gw.Addr())
		if err != nil {
			t.Fatalf("net.Dial: %v", err)
		}
		t.Cleanup(func() { _ = rawConn.Close() })

		sshCfg := &gossh.ClientConfig{
			User:            "stalled",
			Auth:            []gossh.AuthMethod{gossh.Password("")},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(),
			Timeout:         2 * time.Second,
		}
		cConn, chans, reqs, err := gossh.NewClientConn(rawConn, gw.Addr(), sshCfg)
		if err != nil {
			t.Fatalf("NewClientConn: %v", err)
		}
		// Hold global requests (keepalive@openssh.com) without replying to simulate a dead/blackholed peer.
		stalledReqs := make(chan *gossh.Request)
		t.Cleanup(func() { close(stalledReqs) })
		go func() {
			for range reqs {
				// Deliberately drop without calling req.Reply so server keepalive times out.
			}
		}()

		client := gossh.NewClient(cConn, chans, stalledReqs)
		t.Cleanup(func() { _ = client.Close() })

		sess, err := client.NewSession()
		if err != nil {
			t.Fatalf("NewSession: %v", err)
		}
		if err := sess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
			t.Fatalf("RequestPty: %v", err)
		}
		stdout, err := sess.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe: %v", err)
		}
		if err := sess.Shell(); err != nil {
			t.Fatalf("Shell: %v", err)
		}
		buf := make([]byte, 1024)
		if _, err := stdout.Read(buf); err != nil {
			t.Fatalf("stdout.Read: %v", err)
		}

		select {
		case reason := <-tm.closedCh:
			if reason != lobby.DisconnectClientClosed {
				t.Fatalf("Close reason after keepalive timeout = %v, want DisconnectClientClosed", reason)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SSH keepalive timeout to close unresponsive session")
		}
	})
}

func TestGateway_MOTDProvider(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	lb := &stubLobbyClient{nodeName: "ssh-motd-node"}
	pemBytes, err := GenerateEd25519PEM()
	if err != nil {
		t.Fatalf("GenerateEd25519PEM: %v", err)
	}
	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithVersion("v1.0.0-ssh"),
		WithHostKeyPEM(pemBytes),
		WithMOTDProvider(func() []string { return []string{"SSH-MOTD-BANNER-42"} }),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	})

	c, _ := dialSSHCaptureFingerprint(t, gw.Addr())
	defer func() { _ = c.Close() }()
	s, err := c.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty: %v", err)
	}
	stdout, err := s.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	if err := s.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}

	gotCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 4096)
		for {
			n, rerr := stdout.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if strings.Contains(buf.String(), "SSH-MOTD-BANNER-42") {
					gotCh <- buf.String()
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	select {
	case <-gotCh:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for SSH MOTD output")
	}
}
