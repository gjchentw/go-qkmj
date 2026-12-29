package web

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-kittyd/pkg/kittyd"
	"github.com/gorilla/websocket"
)

var (
	scriptAssetRe        = regexp.MustCompile(`<script[^>]+src="(/dist/assets/[^"]+\.js)"`)
	requestModeDefRe     = regexp.MustCompile(`\brequestMode\([A-Za-z_$][\w$]*,[A-Za-z_$][\w$]*\)\{`)
	esbuildDroppedDeclRe = regexp.MustCompile(`void 0\|\|\([A-Za-z_$][\w$]*=\{\}\)`)
	blackBackgroundRe    = regexp.MustCompile(`(?i)background-color\s*:\s*#000(?:000)?\b`)
)

func insecureHTTPSClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true,
			},
		},
	}
}

func insecureWSDialer() *websocket.Dialer {
	return &websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true,
		},
	}
}

func TestNewGateway_OptionValidation(t *testing.T) {
	t.Parallel()
	lb := &stubLobbyClient{nodeName: "val-node"}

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
		{"zero max sessions", WithMaxSessions(0)},
		{"zero backpressure timeout", WithSessionBackpressureTimeout(0)},
		{"nil logger", WithLogger(nil)},
		{"mismatched tls files", WithTLSCertFiles("/only/cert.pem", "")},
		{"nil health provider", WithHealthProvider(nil)},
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

func TestGateway_HTTPSFallbackRootUpgradeWSSAliasOriginCSWSHAndShutdown(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	lb := &stubLobbyClient{nodeName: "coral-fox"}

	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithVersion("v1.2.3-web"),
		WithTLSHosts("play.qkmj.local"),
		WithAllowedOrigins("https://play.qkmj.example"),
		WithMaxSessions(2),
		WithSessionBackpressureTimeout(2*time.Second),
		WithHealthProvider(func() HealthStatus {
			return HealthStatus{
				Status:  "ok",
				Version: "v1.2.3-web",
				Node:    "coral-fox",
				Driver:  "sqlite",
				AI:      "disabled",
			}
		}),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if !gw.SelfSigned() {
		t.Fatal("expected SelfSigned() == true when no cert/key files provided")
	}
	if !strings.HasPrefix(gw.CertFingerprint(), "SHA256:") {
		t.Fatalf("CertFingerprint() = %q, want SHA256: prefix", gw.CertFingerprint())
	}
	if gw.Addr() != "127.0.0.1:0" {
		t.Fatalf("pre-start Addr() = %q, want 127.0.0.1:0", gw.Addr())
	}
	if gw.Errs() == nil {
		t.Fatal("Errs() must not be nil")
	}

	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start(idempotent): %v", err)
	}

	httpClient := insecureHTTPSClient()
	defer httpClient.CloseIdleConnections()
	baseURL := "https://" + gw.Addr()

	// 1. Plain HTTPS GET / falls back cleanly to go-kittyd's embedded index.html (HTTP 200, no redirect).
	reqRoot, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(/): %v", err)
	}
	respRoot, err := httpClient.Do(reqRoot)
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	rootBody, err := io.ReadAll(respRoot.Body)
	_ = respRoot.Body.Close()
	if err != nil {
		t.Fatalf("read / body: %v", err)
	}
	if respRoot.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", respRoot.StatusCode)
	}
	if ct := respRoot.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(strings.ToLower(string(rootBody)), "<html") {
		t.Fatalf("GET / body missing HTML markup: %q", string(rootBody[:min(len(rootBody), 200)]))
	}

	// 2. GET /dist/index.html static asset endpoint works cleanly.
	reqDist, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/dist/index.html", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(/dist/index.html): %v", err)
	}
	respDist, err := httpClient.Do(reqDist)
	if err != nil {
		t.Fatalf("GET /dist/index.html: %v", err)
	}
	if _, copyErr := io.Copy(io.Discard, respDist.Body); copyErr != nil {
		t.Fatalf("drain /dist/index.html: %v", copyErr)
	}
	_ = respDist.Body.Close()
	if respDist.StatusCode != http.StatusOK {
		t.Fatalf("GET /dist/index.html status = %d, want 200", respDist.StatusCode)
	}

	// 3. GET /healthz returns structured JSON status.
	reqHealth, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/healthz", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(/healthz): %v", err)
	}
	respHealth, err := httpClient.Do(reqHealth)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var status HealthStatus
	decErr := json.NewDecoder(respHealth.Body).Decode(&status)
	_, drainErr := io.Copy(io.Discard, respHealth.Body)
	_ = respHealth.Body.Close()
	if decErr != nil {
		t.Fatalf("decode /healthz: %v", decErr)
	}
	if drainErr != nil {
		t.Fatalf("drain /healthz: %v", drainErr)
	}
	if respHealth.StatusCode != http.StatusOK || status.Status != "ok" || status.Node != "coral-fox" || status.Version != "v1.2.3-web" {
		t.Fatalf("/healthz status=%d payload=%+v", respHealth.StatusCode, status)
	}
	httpClient.CloseIdleConnections()

	dialer := insecureWSDialer()
	wsBase := "wss://" + gw.Addr()

	// 4. Cross-origin CSWSH attempt MUST be rejected with 403 Forbidden on both / and /ws.
	for _, path := range []string{"/", "/ws"} {
		badHdr := http.Header{"Origin": []string{"https://evil.example"}}
		conn, resp, dialErr := dialer.DialContext(ctx, wsBase+path, badHdr)
		if conn != nil {
			_ = conn.Close()
		}
		if dialErr == nil {
			t.Fatalf("expected 403 rejection for evil origin on %s, got nil error", path)
		}
		if resp == nil || resp.StatusCode != http.StatusForbidden {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			t.Fatalf("evil origin on %s status = %d, want 403", path, code)
		}
		_ = resp.Body.Close()
	}

	// 5. Protocol Upgrade on GET / with Same-Origin succeeds, renders TUI, and handles resize + input.
	sameOriginHdr := http.Header{"Origin": []string{"https://" + gw.Addr()}}
	wsRoot, respWS1, err := dialer.DialContext(ctx, wsBase+"/", sameOriginHdr)
	if respWS1 != nil {
		_ = respWS1.Body.Close()
	}
	if err != nil {
		t.Fatalf("Dial wss:///: %v", err)
	}
	defer func() { _ = wsRoot.Close() }()

	// Send initial resize control frame matching go-kittyd protocol.
	if err := wsRoot.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","rows":30,"cols":100}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	readUntilContains(t, wsRoot, "coral-fox")

	// 6. AllowedOrigin whitelist works on GET /ws alias too.
	allowedHdr := http.Header{"Origin": []string{"https://play.qkmj.example"}}
	wsAlias, respWS2, err := dialer.DialContext(ctx, wsBase+"/ws", allowedHdr)
	if respWS2 != nil {
		_ = respWS2.Body.Close()
	}
	if err != nil {
		t.Fatalf("Dial wss:///ws (allowed origin): %v", err)
	}
	defer func() { _ = wsAlias.Close() }()
	readUntilContains(t, wsAlias, "coral-fox")

	// 7. Third concurrent session exceeds MaxSessions=2 -> rejected pre-upgrade with 503.
	wsThird, respWS3, dialErr3 := dialer.DialContext(ctx, wsBase+"/", sameOriginHdr)
	if wsThird != nil {
		_ = wsThird.Close()
	}
	if dialErr3 == nil {
		t.Fatal("expected 3rd session exceeding MaxSessions=2 to be rejected")
	}
	if respWS3 == nil || respWS3.StatusCode != http.StatusServiceUnavailable {
		code := 0
		if respWS3 != nil {
			code = respWS3.StatusCode
		}
		t.Fatalf("3rd session status = %d, want 503", code)
	}
	_ = respWS3.Body.Close()

	// 8. Graceful Shutdown terminates active WS sessions cleanly within timeout.
	shutCtx, shutCancel := context.WithTimeout(ctx, 3*time.Second)
	defer shutCancel()
	if err := gw.Shutdown(shutCtx); err != nil {
		t.Fatalf("gw.Shutdown: %v", err)
	}
}

func readUntilContains(t *testing.T, conn *websocket.Conn, substr string) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	var buf bytes.Buffer
	for time.Now().Before(deadline) {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline: %v", err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ws ReadMessage waiting for %q: %v (got so far: %q)", substr, err, buf.String())
		}
		buf.Write(data)
		if strings.Contains(buf.String(), substr) {
			return
		}
	}
	t.Fatalf("timed out waiting for %q in ws stream (got %q)", substr, buf.String())
}

func TestBuildOriginChecker_EdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("default empty or blank allowlist allows all origins", func(t *testing.T) {
		t.Parallel()

		for _, allowlist := range [][]string{nil, {}, {"", "   "}} {
			check := buildOriginChecker(allowlist)
			for _, origin := range []string{
				"",
				"https://any-frontend.example",
				"http://reverse-proxy.local:3000",
				"https://play.local:8443",
			} {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://internal.local:8443/", http.NoBody)
				if err != nil {
					t.Fatalf("NewRequest: %v", err)
				}
				req.Host = "internal.local:8443"
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				if !check(req) {
					t.Fatalf("buildOriginChecker(%v)(origin=%q) = false, want true", allowlist, origin)
				}
			}
		}
	})

	check := buildOriginChecker([]string{"https://play.qkmj.example", "http://LOCAL.TEST:8443"})
	cases := []struct {
		name   string
		host   string
		origin string
		want   bool
	}{
		{"empty origin allowed for non-browser clients", "127.0.0.1:8443", "", true},
		{"same origin exact match", "play.local:8443", "https://play.local:8443", true},
		{"same origin case insensitive", "Play.Local:8443", "https://play.local:8443", true},
		{"same host cleartext scheme rejected unless whitelisted", "play.local:8443", "http://play.local:8443", false},
		{"same host bogus scheme rejected", "play.local:8443", "evil://play.local:8443", false},
		{"allowed origin exact match", "internal:8443", "https://play.qkmj.example", true},
		{"allowed origin case insensitive", "internal:8443", "http://local.test:8443", true},
		{"cross origin rejected", "play.local:8443", "https://evil.example", false},
		{"malformed origin rejected", "play.local:8443", "://bad-url", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+tc.host+"/", http.NoBody)
			if err != nil {
				t.Fatalf("NewRequest: %v", err)
			}
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := check(req); got != tc.want {
				t.Fatalf("check(host=%q, origin=%q) = %v, want %v", tc.host, tc.origin, got, tc.want)
			}
		})
	}
}

func TestGateway_DefaultAllowsCrossOriginWebSocketUpgrade(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	gw, err := NewGateway(
		&stubLobbyClient{nodeName: "open-origin"},
		WithAddr("127.0.0.1:0"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	}()

	dialer := insecureWSDialer()
	wsBase := "wss://" + gw.Addr()
	crossOriginHdr := http.Header{"Origin": []string{"https://external-frontend.example"}}

	for _, path := range []string{"/", "/ws"} {
		conn, resp, dialErr := dialer.DialContext(ctx, wsBase+path, crossOriginHdr)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if dialErr != nil {
			t.Fatalf("default gateway rejected cross-origin upgrade on %s: %v", path, dialErr)
		}
		readUntilContains(t, conn, "open-origin")
		_ = conn.Close()
	}
}

func TestGateway_ServedFrontendBundleHasNoRequestModeBug(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	gw, err := NewGateway(
		&stubLobbyClient{nodeName: "bundle-check"},
		WithAddr("127.0.0.1:0"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}

	httpClient := insecureHTTPSClient()
	t.Cleanup(func() {
		httpClient.CloseIdleConnections()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := gw.Shutdown(shutdownCtx); err != nil {
			t.Errorf("gw.Shutdown: %v", err)
		}
	})
	baseURL := "https://" + gw.Addr()

	reqRoot, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest(/): %v", err)
	}
	respRoot, err := httpClient.Do(reqRoot)
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	rootBody, err := io.ReadAll(respRoot.Body)
	_ = respRoot.Body.Close()
	if err != nil {
		t.Fatalf("read / body: %v", err)
	}
	if respRoot.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", respRoot.StatusCode)
	}

	matches := scriptAssetRe.FindAllStringSubmatch(string(rootBody), -1)
	if len(matches) == 0 {
		t.Fatalf("GET / HTML missing /dist/assets/*.js script tag")
	}

	foundRequestMode := false
	for _, m := range matches {
		assetPath := m[1]
		reqJS, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+assetPath, http.NoBody)
		if err != nil {
			t.Fatalf("NewRequest(%s): %v", assetPath, err)
		}
		respJS, err := httpClient.Do(reqJS)
		if err != nil {
			t.Fatalf("GET %s: %v", assetPath, err)
		}
		jsBytes, err := io.ReadAll(respJS.Body)
		_ = respJS.Body.Close()
		if err != nil {
			t.Fatalf("read %s: %v", assetPath, err)
		}
		if respJS.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", assetPath, respJS.StatusCode)
		}

		js := string(jsBytes)
		if esbuildDroppedDeclRe.MatchString(js) {
			t.Fatalf("served bundle %s contains dropped-declaration logical assignment bug (evanw/esbuild#4508)", assetPath)
		}
		if loc := requestModeDefRe.FindStringIndex(js); loc != nil {
			foundRequestMode = true
			snippet := js[loc[0]:min(len(js), loc[0]+400)]
			if esbuildDroppedDeclRe.MatchString(snippet) {
				t.Fatalf("requestMode in %s assigns to undeclared variable: %s", assetPath, snippet)
			}
		}
	}

	if !foundRequestMode {
		t.Fatal("served frontend JS bundles missing xterm InputHandler.requestMode definition")
	}
}

func TestGateway_HeartbeatOptionsAndPongTimeoutEviction(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "ws-ping-node"}
	if _, err := NewGateway(lb, WithPingInterval(-time.Second)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("negative ping interval err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewGateway(lb, WithPongTimeout(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("zero pong timeout err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewGateway(lb, WithWriteTimeout(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("zero write timeout err = %v, want ErrInvalidConfig", err)
	}
	// PingInterval=0 explicitly disables keepalive pings cleanly.
	if _, err := NewGateway(lb, WithPingInterval(0)); err != nil {
		t.Fatalf("WithPingInterval(0) unexpected err: %v", err)
	}

	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithPingInterval(30*time.Millisecond),
		WithPongTimeout(80*time.Millisecond),
		WithWriteTimeout(500*time.Millisecond),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(t.Context()); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	t.Cleanup(func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	})

	dialer := websocket.Dialer{
		TLSClientConfig:  &tls.Config{InsecureSkipVerify: true},
		HandshakeTimeout: 2 * time.Second,
	}
	conn, resp, err := dialer.DialContext(t.Context(), "wss://"+gw.Addr()+"/ws", nil)
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	t.Cleanup(func() { _ = conn.Close() })

	// Deliberately never read from conn so no Pong frames are sent; go-kittyd must evict the session.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if gw.activeCount.Load() == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected PongTimeout to evict stalled WebSocket session, activeCount=%d", gw.activeCount.Load())
}

type testInjectedUI struct {
	Title       string  `json:"title"`
	Lang        string  `json:"lang"`
	Cols        int     `json:"cols"`
	Rows        int     `json:"rows"`
	ScaleMode   string  `json:"scaleMode"`
	ScaleRatio  float64 `json:"scaleRatio"`
	MinFontSize int     `json:"minFontSize"`
	MaxFontSize int     `json:"maxFontSize"`
	Theme       struct {
		Background string `json:"background"`
		Foreground string `json:"foreground"`
	} `json:"theme"`
	Scrollback   *int   `json:"scrollback"`
	CloseMessage string `json:"closeMessage"`
	Renderer     string `json:"renderer"`
}

func extractTestInjectedUI(t *testing.T, doc string) testInjectedUI {
	t.Helper()
	const startTag = `<script id="kittyd-config" type="application/json">`
	_, after, ok := strings.Cut(doc, startTag)
	if !ok {
		t.Fatalf("HTML missing %s", startTag)
	}
	payload, _, ok := strings.Cut(after, `</script>`)
	if !ok {
		t.Fatalf("kittyd-config script tag not closed")
	}
	var out testInjectedUI
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		t.Fatalf("unmarshal kittyd-config JSON: %v", err)
	}
	return out
}

func TestGateway_DefaultUIConfigAndRootDistConsistency(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	gw, err := NewGateway(
		&stubLobbyClient{nodeName: "ui-default-node"},
		WithAddr("127.0.0.1:0"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	httpClient := insecureHTTPSClient()
	t.Cleanup(func() {
		httpClient.CloseIdleConnections()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	})

	fetch := func(path string) string {
		t.Helper()
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+gw.Addr()+path, http.NoBody)
		if reqErr != nil {
			t.Fatalf("NewRequest(%s): %v", path, reqErr)
		}
		resp, doErr := httpClient.Do(req)
		if doErr != nil {
			t.Fatalf("GET %s: %v", path, doErr)
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			t.Fatalf("read %s: %v", path, readErr)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
		return string(body)
	}

	rootDoc := fetch("/")
	distDoc := fetch("/dist/")
	if rootDoc != distDoc {
		t.Fatalf("GET / and GET /dist/ HTML diverged")
	}
	if !strings.Contains(rootDoc, "<title>go-qkmj — 台灣十六張麻將</title>") {
		t.Fatalf("GET / missing default qkmj title: %s", rootDoc)
	}
	if !blackBackgroundRe.MatchString(rootDoc) {
		t.Fatalf("GET / missing #000000/#000 background style")
	}

	ui := extractTestInjectedUI(t, rootDoc)
	if ui.Cols != 80 || ui.Rows != 24 {
		t.Fatalf("grid = %dx%d, want 80x24", ui.Cols, ui.Rows)
	}
	if ui.ScaleMode != string(kittyd.ScaleMaximize) || math.Abs(ui.ScaleRatio-0.98) > 1e-9 {
		t.Fatalf("scale = %q / %v, want maximize / 0.98", ui.ScaleMode, ui.ScaleRatio)
	}
	if ui.MinFontSize != 10 || ui.MaxFontSize != 48 {
		t.Fatalf("font bounds = [%d, %d], want [10, 48]", ui.MinFontSize, ui.MaxFontSize)
	}
	if ui.Theme.Background != "#000000" || ui.Theme.Foreground != "#e5e5e5" {
		t.Fatalf("theme = %+v, want #000000 / #e5e5e5", ui.Theme)
	}
	if ui.Scrollback == nil || *ui.Scrollback != 0 {
		t.Fatalf("scrollback = %v, want 0", ui.Scrollback)
	}
	if ui.CloseMessage != "\r\n連線已關閉。\r\n" {
		t.Fatalf("closeMessage = %q, want Traditional Chinese close message", ui.CloseMessage)
	}
	if ui.Renderer != string(kittyd.RendererDOM) {
		t.Fatalf("renderer = %q, want %q", ui.Renderer, kittyd.RendererDOM)
	}
}

func TestGateway_UIOptionOverridesAndValidation(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "ui-opt-node"}

	invalidCases := []struct {
		name string
		opts []Option
	}{
		{"blank title", []Option{WithUITitle("   ")}},
		{"invalid scale mode", []Option{WithUIScaleMode(kittyd.ScaleMode("bogus"))}},
		{"zero scale ratio", []Option{WithUIScaleRatio(0)}},
		{"negative scale ratio", []Option{WithUIScaleRatio(-0.5)}},
		{"NaN scale ratio", []Option{WithUIScaleRatio(math.NaN())}},
		{"maximize scale ratio > 1.0", []Option{WithUIScaleRatio(1.5)}},
		{"maximize scale ratio < 0.1", []Option{WithUIScaleRatio(0.05)}},
		{"fixed scale ratio > 4.0", []Option{WithUIScaleMode(kittyd.ScaleFixed), WithUIScaleRatio(5.0)}},
		{"fixed scale ratio < 0.25", []Option{WithUIScaleMode(kittyd.ScaleFixed), WithUIScaleRatio(0.1)}},
		{"invalid scale mode in full UI config", []Option{WithUIConfig(kittyd.UIConfig{ScaleMode: kittyd.ScaleMode("bad")})}},
		{"negative scale ratio in full UI config", []Option{WithUIConfig(kittyd.UIConfig{ScaleRatio: -1})}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewGateway(lb, tc.opts...); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewGateway(%s) err = %v, want ErrInvalidConfig", tc.name, err)
			}
		})
	}

	ctx := t.Context()
	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithUITitle("自訂麻將站"),
		WithUIScaleMode(kittyd.ScaleFixed),
		WithUIScaleRatio(1.25),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewGateway valid overrides: %v", err)
	}
	if err := gw.Start(ctx); err != nil {
		t.Fatalf("gw.Start: %v", err)
	}
	httpClient := insecureHTTPSClient()
	t.Cleanup(func() {
		httpClient.CloseIdleConnections()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if shutErr := gw.Shutdown(shutCtx); shutErr != nil {
			t.Errorf("gw.Shutdown: %v", shutErr)
		}
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+gw.Addr()+"/", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read /: %v", err)
	}

	doc := string(body)
	if !strings.Contains(doc, "<title>自訂麻將站</title>") {
		t.Fatalf("GET / missing overridden title")
	}
	ui := extractTestInjectedUI(t, doc)
	if ui.ScaleMode != string(kittyd.ScaleFixed) || math.Abs(ui.ScaleRatio-1.25) > 1e-9 {
		t.Fatalf("overridden scale = %q / %v, want fixed / 1.25", ui.ScaleMode, ui.ScaleRatio)
	}
}

func TestGateway_SubprotocolsAndWaterballCompat(t *testing.T) {
	t.Parallel()

	t.Run("default negotiates telnet subprotocol on root and /ws and handles waterball frames", func(t *testing.T) {
		t.Parallel()

		lb := &stubLobbyClient{nodeName: "wb-node"}
		ctx := t.Context()
		gw, err := NewGateway(lb, WithAddr("127.0.0.1:0"))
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

		dialer := websocket.Dialer{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			Subprotocols:    []string{"telnet"},
		}
		hdr := http.Header{"Origin": []string{"https://term.ptt.cc"}}

		for _, path := range []string{"/", "/ws"} {
			conn, resp, derr := dialer.DialContext(ctx, "wss://"+gw.Addr()+path, hdr)
			if derr != nil {
				t.Fatalf("dial %s: %v", path, derr)
			}
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "telnet" {
				_ = conn.Close()
				t.Fatalf("%s Sec-WebSocket-Protocol = %q, want %q", path, got, "telnet")
			}

			// Simulate waterball init_naws + IAC DO TIMING-MARK.
			wbInit := []byte{
				0xFF, 0xFB, 0x1F,
				0xFF, 0xFA, 0x1F, 0x00, 0x50, 0x00, 0x18, 0xFF, 0xF0,
				0xFF, 0xFB, 0x18,
				0xFF, 0xFD, 0x06,
			}
			if werr := conn.WriteMessage(websocket.BinaryMessage, wbInit); werr != nil {
				_ = conn.Close()
				t.Fatalf("%s write wbInit: %v", path, werr)
			}

			wantReply := []byte{0xFF, 0xFC, 0x06}
			if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
				_ = conn.Close()
				t.Fatalf("%s SetReadDeadline: %v", path, err)
			}
			var gotStream []byte
			for !bytes.Contains(gotStream, wantReply) || !bytes.Contains(gotStream, []byte("wb-node")) {
				_, data, rerr := conn.ReadMessage()
				if rerr != nil {
					_ = conn.Close()
					t.Fatalf("%s read before IAC WONT TIMING-MARK & frame: %v (saw %d bytes)", path, rerr, len(gotStream))
				}
				gotStream = append(gotStream, data...)
			}
			if !bytes.HasPrefix(gotStream, telnetInitNegotiation) {
				_ = conn.Close()
				t.Fatalf("%s telnet stream must start with initial IAC negotiation %x, got %x",
					path, telnetInitNegotiation, gotStream[:min(len(gotStream), len(telnetInitNegotiation))])
			}
			screen := string(gotStream[len(telnetInitNegotiation):])
			assertNoAdvancedCSI(t, screen)
			if trueColorSGRRe.MatchString(screen) {
				_ = conn.Close()
				t.Fatalf("%s telnet stream must not contain 24-bit TrueColor SGR: %q", path, screen)
			}
			_ = conn.Close()
		}
	})

	t.Run("browser without subprotocol still upgrades cleanly and receives zero IAC bytes", func(t *testing.T) {
		t.Parallel()

		lb := &stubLobbyClient{nodeName: "browser-node"}
		ctx := t.Context()
		gw, err := NewGateway(lb, WithAddr("127.0.0.1:0"))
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

		dialer := websocket.Dialer{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
		conn, resp, derr := dialer.DialContext(ctx, "wss://"+gw.Addr()+"/ws", nil)
		if derr != nil {
			t.Fatalf("dial /ws: %v", derr)
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		t.Cleanup(func() { _ = conn.Close() })
		if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "" {
			t.Fatalf("Sec-WebSocket-Protocol = %q, want empty", got)
		}

		if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatalf("SetReadDeadline: %v", err)
		}
		var browserStream []byte
		for !bytes.Contains(browserStream, []byte("browser-node")) {
			_, data, rerr := conn.ReadMessage()
			if rerr != nil {
				t.Fatalf("read browser stream: %v", rerr)
			}
			browserStream = append(browserStream, data...)
		}
		if bytes.IndexByte(browserStream, telnetIAC) != -1 {
			t.Fatalf("non-telnet browser stream must not contain 0xFF IAC bytes: %x", browserStream)
		}
	})

	t.Run("WithSubprotocols empty disables negotiation and invalid rejects", func(t *testing.T) {
		t.Parallel()

		lb := &stubLobbyClient{nodeName: "subproto-node"}
		ctx := t.Context()

		for _, bad := range [][]string{{""}, {" "}, {"a,b"}, {"tel\x00net"}, {"tel net"}} {
			if _, err := NewGateway(lb, WithSubprotocols(bad...)); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("WithSubprotocols(%q) err = %v, want ErrInvalidConfig", bad, err)
			}
		}

		gw, err := NewGateway(lb, WithAddr("127.0.0.1:0"), WithSubprotocols())
		if err != nil {
			t.Fatalf("NewGateway WithSubprotocols(): %v", err)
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

		dialer := websocket.Dialer{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			Subprotocols:    []string{"telnet"},
		}
		conn, resp, derr := dialer.DialContext(ctx, "wss://"+gw.Addr()+"/ws", nil)
		if derr != nil {
			t.Fatalf("dial /ws: %v", derr)
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		t.Cleanup(func() { _ = conn.Close() })
		if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "" {
			t.Fatalf("Sec-WebSocket-Protocol = %q, want empty when disabled", got)
		}
	})
}

func TestGateway_MOTDProvider(t *testing.T) {
	t.Parallel()

	lb := &stubLobbyClient{nodeName: "gw-motd-node"}
	ctx := t.Context()
	gw, err := NewGateway(
		lb,
		WithAddr("127.0.0.1:0"),
		WithMOTDProvider(func() []string { return []string{"WEB-GW-MOTD-77"} }),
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

	dialer := insecureWSDialer()
	conn, resp, err := dialer.DialContext(ctx, "wss://"+gw.Addr()+"/ws", nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("Dial /ws: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	readUntilContains(t, conn, "WEB-GW-MOTD-77")
}
