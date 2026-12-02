package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	gossh "golang.org/x/crypto/ssh"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/store"
)

func TestParseConfig_SSHAndWebFlagsAndEnv(t *testing.T) {
	t.Parallel()

	envMap := map[string]string{
		"QKMJ_SSH_ADDR":            ":2200",
		"QKMJ_SSH_HOST_KEY_PATH":   "/var/lib/qkmj/host_key",
		"QKMJ_WEB_ADDR":            ":9443",
		"QKMJ_WEB_TLS_CERT":        "/etc/certs/fullchain.pem",
		"QKMJ_WEB_TLS_KEY":         "/etc/certs/privkey.pem",
		"QKMJ_WEB_TLS_HOSTS":       "play.qkmj.example, 10.0.0.10",
		"QKMJ_WEB_ALLOWED_ORIGINS": "https://play.qkmj.example, https://alt.qkmj.example",
	}
	cfg, err := parseConfig(nil, func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("parseConfig(env): %v", err)
	}
	if cfg.sshAddr != ":2200" || cfg.sshHostKeyPath != "/var/lib/qkmj/host_key" ||
		cfg.webAddr != ":9443" || cfg.webTLSCert != "/etc/certs/fullchain.pem" ||
		cfg.webTLSKey != "/etc/certs/privkey.pem" {
		t.Fatalf("unexpected gateway env cfg: %+v", cfg)
	}
	if !slices.Equal(cfg.webTLSHosts, []string{"play.qkmj.example", "10.0.0.10"}) {
		t.Fatalf("webTLSHosts = %v", cfg.webTLSHosts)
	}
	if !slices.Equal(cfg.webAllowedOrigins, []string{"https://play.qkmj.example", "https://alt.qkmj.example"}) {
		t.Fatalf("webAllowedOrigins = %v", cfg.webAllowedOrigins)
	}

	// Default ports when env/flags are unset.
	defCfg, err := parseConfig(nil, func(string) string { return "" })
	if err != nil {
		t.Fatalf("parseConfig(default): %v", err)
	}
	if defCfg.sshAddr != ":2222" || defCfg.webAddr != ":8443" || defCfg.healthAddr != ":8081" {
		t.Fatalf("defaults = ssh:%q web:%q health:%q, want :2222/:8443/:8081",
			defCfg.sshAddr, defCfg.webAddr, defCfg.healthAddr)
	}

	// Empty flags explicitly disable gateways.
	disabledCfg, err := parseConfig([]string{"--ssh-addr=", "--web-addr=", "--health-addr="}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("parseConfig(disable): %v", err)
	}
	if disabledCfg.sshAddr != "" || disabledCfg.webAddr != "" || disabledCfg.healthAddr != "" {
		t.Fatalf("expected all addrs disabled, got %+v", disabledCfg)
	}
}

func dialSSHFingerprint(t *testing.T, addr string) (client *gossh.Client, fp string) {
	t.Helper()
	var mu sync.Mutex
	cfg := &gossh.ClientConfig{
		User: "player",
		HostKeyCallback: func(_ string, _ net.Addr, key gossh.PublicKey) error {
			mu.Lock()
			fp = gossh.FingerprintSHA256(key)
			mu.Unlock()
			return nil
		},
		Timeout: 4 * time.Second,
	}
	var err error
	client, err = gossh.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatalf("gossh.Dial(%s): %v", addr, err)
	}
	mu.Lock()
	got := fp
	mu.Unlock()
	return client, got
}

func TestRun_PersistentSSHFingerprintAcrossRestartsAndFileOverride(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "persist.db")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	emptyEnv := func(string) string { return "" }

	bootOnce := func(extraArgs ...string) (ep readyEndpoints, sshFP string) {
		ctx, cancel := context.WithCancel(t.Context())
		epCh := make(chan readyEndpoints, 1)
		errCh := make(chan error, 1)
		args := append([]string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--node-name=persist-node",
			"--ssh-addr=127.0.0.1:0",
			"--web-addr=127.0.0.1:0",
			"--health-addr=127.0.0.1:0",
		}, extraArgs...)

		go func() {
			errCh <- runWithHooks(ctx, args, emptyEnv, io.Discard, logger, currentBuildInfo(), startupHooks{
				readyEndpoints: epCh,
			})
		}()

		select {
		case ep = <-epCh:
		case err := <-errCh:
			cancel()
			t.Fatalf("server exited early: %v", err)
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatal("timed out waiting for gateways ready")
		}

		c, fp := dialSSHFingerprint(t, ep.sshAddr)
		_ = c.Close()

		// Verify Web HTTPS GET / returns 200 HTML.
		httpClient := &http.Client{
			Timeout: 3 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
			},
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+ep.webAddr+"/", http.NoBody)
		if err != nil {
			cancel()
			t.Fatalf("NewRequest: %v", err)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			cancel()
			t.Fatalf("GET https:///: %v", err)
		}
		if _, copyErr := io.Copy(io.Discard, resp.Body); copyErr != nil {
			cancel()
			t.Fatalf("drain https:/// body: %v", copyErr)
		}
		_ = resp.Body.Close()
		httpClient.CloseIdleConnections()
		if resp.StatusCode != http.StatusOK {
			cancel()
			t.Fatalf("GET https:/// status = %d, want 200", resp.StatusCode)
		}

		cancel()
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("graceful shutdown returned error: %v", err)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("timed out waiting for graceful shutdown")
		}
		return ep, fp
	}

	ep1, fp1 := bootOnce()
	ep2, fp2 := bootOnce()
	if fp1 == "" || fp1 != fp2 || fp1 != ep1.sshFP || fp2 != ep2.sshFP {
		t.Fatalf("persisted SSH fingerprint mismatch: run1=(%q,%q) run2=(%q,%q)", fp1, ep1.sshFP, fp2, ep2.sshFP)
	}

	// File override creates a separate 0600 host key file and uses it across restarts.
	keyFile := filepath.Join(t.TempDir(), "custom_ssh_key")
	_, fpFile1 := bootOnce("--ssh-host-key-path=" + keyFile)
	info, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("Stat(%s): %v", keyFile, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("key file perm = %o, want 600", perm)
	}
	_, fpFile2 := bootOnce("--ssh-host-key-path=" + keyFile)
	if fpFile1 != fpFile2 || fpFile1 == fp1 {
		t.Fatalf("file override fingerprints: file1=%q file2=%q store=%q", fpFile1, fpFile2, fp1)
	}
}

func TestRun_CrossGatewaySSHAndWebPlayersSameTable(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "cross.db")
	seed, err := store.OpenSQLite(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite(seed): %v", err)
	}
	if _, err := seed.CreateAccount(t.Context(), "sshplayer", "StrongPass123!"); err != nil {
		t.Fatalf("CreateAccount(sshplayer): %v", err)
	}
	if _, err := seed.CreateAccount(t.Context(), "webplayer", "StrongPass123!"); err != nil {
		t.Fatalf("CreateAccount(webplayer): %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("seed.Close: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	epCh := make(chan readyEndpoints, 1)
	lobbyCh := make(chan *lobby.Lobby, 1)
	errCh := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	go func() {
		errCh <- runWithHooks(ctx, []string{
			"--store-driver=sqlite",
			"--store-dsn=" + dbPath,
			"--node-name=cross-node",
			"--ssh-addr=127.0.0.1:0",
			"--web-addr=127.0.0.1:0",
			"--health-addr=127.0.0.1:0",
		}, func(string) string { return "" }, io.Discard, logger, currentBuildInfo(), startupHooks{
			readyEndpoints: epCh,
			readyLobby:     lobbyCh,
		})
	}()

	var (
		ep readyEndpoints
		lb *lobby.Lobby
	)
	select {
	case lb = <-lobbyCh:
	case err := <-errCh:
		t.Fatalf("server exited before lobby ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for lobby")
	}
	select {
	case ep = <-epCh:
	case err := <-errCh:
		t.Fatalf("server exited before gateways ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for gateways")
	}

	// Player A joins via SSH PTY.
	sshClient, _ := dialSSHFingerprint(t, ep.sshAddr)
	defer func() { _ = sshClient.Close() }()
	sshSess, err := sshClient.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer func() { _ = sshSess.Close() }()
	if err := sshSess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}); err != nil {
		t.Fatalf("RequestPty: %v", err)
	}
	sshOut, err := sshSess.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	sshIn, err := sshSess.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	if err := sshSess.Shell(); err != nil {
		t.Fatalf("Shell: %v", err)
	}

	sshBuf := newSyncStreamBuffer()
	go sshBuf.drainReader(sshOut)

	sshBuf.waitContains(t, "cross-node", 5*time.Second)
	writeAll(t, sshIn, "sshplayer\r")
	sshBuf.waitContains(t, "密碼", 4*time.Second)
	writeAll(t, sshIn, "StrongPass123!\r")
	sshBuf.waitContains(t, "來到ＱＫ麻將", 4*time.Second)
	writeAll(t, sshIn, "/serv\r")
	sshBuf.waitContains(t, "您已建立新桌", 4*time.Second)

	// Player B joins via WebSocket Protocol Upgrade on wss://<host>/.
	dialer := &websocket.Dialer{
		HandshakeTimeout: 4 * time.Second,
		TLSClientConfig:  &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
	}
	wsHdr := http.Header{"Origin": []string{"https://" + ep.webAddr}}
	wsConn, wsResp, err := dialer.DialContext(ctx, "wss://"+ep.webAddr+"/", wsHdr)
	if wsResp != nil {
		_ = wsResp.Body.Close()
	}
	if err != nil {
		t.Fatalf("Dial wss:///: %v", err)
	}
	defer func() { _ = wsConn.Close() }()

	if err := wsConn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","rows":24,"cols":80}`)); err != nil {
		t.Fatalf("ws resize: %v", err)
	}
	wsBuf := newSyncStreamBuffer()
	go wsBuf.drainWS(wsConn)

	wsBuf.waitContains(t, "cross-node", 5*time.Second)
	writeWS(t, wsConn, "webplayer\r")
	wsBuf.waitContains(t, "密碼", 4*time.Second)
	writeWS(t, wsConn, "StrongPass123!\r")
	wsBuf.waitContains(t, "來到ＱＫ麻將", 4*time.Second)
	writeWS(t, wsConn, "/join sshplayer\r")

	// Both players share the same Table Actor and exchange live chat across SSH <-> WebSocket!
	sshBuf.waitContains(t, "webplayer 加入此桌", 4*time.Second)

	writeAll(t, sshIn, "HELLO-FROM-SSH\r")
	wsBuf.waitContains(t, "HELLO-FROM-SSH", 4*time.Second)

	writeWS(t, wsConn, "HI-FROM-WEB\r")
	sshBuf.waitContains(t, "HI-FROM-WEB", 4*time.Second)

	// Graceful shutdown drains SSH + Web + Health before closing Lobby and Store.
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runWithHooks shutdown err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful server shutdown")
	}
	select {
	case <-lb.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("expected Lobby.Done() closed after server shutdown")
	}
}

type syncStreamBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	notify chan struct{}
}

func newSyncStreamBuffer() *syncStreamBuffer {
	return &syncStreamBuffer{notify: make(chan struct{}, 1)}
}

func (b *syncStreamBuffer) append(p []byte) {
	b.mu.Lock()
	b.buf.Write(p)
	b.mu.Unlock()
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

func (b *syncStreamBuffer) drainReader(r io.Reader) {
	tmp := make([]byte, 4096)
	for {
		n, err := r.Read(tmp)
		if n > 0 {
			b.append(tmp[:n])
		}
		if err != nil {
			return
		}
	}
}

func (b *syncStreamBuffer) drainWS(conn *websocket.Conn) {
	for {
		_, data, err := conn.ReadMessage()
		if len(data) > 0 {
			b.append(data)
		}
		if err != nil {
			return
		}
	}
}

func (b *syncStreamBuffer) waitContains(t *testing.T, substr string, timeout time.Duration) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		b.mu.Lock()
		text := b.buf.String()
		b.mu.Unlock()
		if strings.Contains(text, substr) {
			return
		}
		select {
		case <-b.notify:
		case <-deadline.C:
			t.Fatalf("timed out waiting for %q in terminal stream", substr)
		}
	}
}

func writeAll(t *testing.T, w io.Writer, s string) {
	t.Helper()
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatalf("write %q: %v", s, err)
	}
}

func writeWS(t *testing.T, conn *websocket.Conn, s string) {
	t.Helper()
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte(s)); err != nil {
		t.Fatalf("ws write %q: %v", s, err)
	}
}
