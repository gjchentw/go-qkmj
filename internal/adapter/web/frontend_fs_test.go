package web

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

func TestOverlayFS_PrefersPrimaryAndFallsBackToSecondary(t *testing.T) {
	t.Parallel()

	primary := http.FS(fstest.MapFS{
		"index.html":       {Data: []byte("<html>primary</html>")},
		"assets/app.js":    {Data: []byte("console.log('primary');")},
		"fonts/shared.css": {Data: []byte("/* primary font */")},
	})
	fallback := http.FS(fstest.MapFS{
		"index.html":                  {Data: []byte("<html>fallback</html>")},
		"fonts/sarasa-fixed-tc.woff2": {Data: []byte("WOFF2DATA")},
		"fonts/shared.css":            {Data: []byte("/* fallback font */")},
	})

	ofs := newOverlayFS(primary, fallback)

	readFile := func(name string) string {
		t.Helper()
		f, err := ofs.Open(name)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(b)
	}

	if got, want := readFile("index.html"), "<html>primary</html>"; got != want {
		t.Errorf("index.html = %q, want %q", got, want)
	}
	if got, want := readFile("assets/app.js"), "console.log('primary');"; got != want {
		t.Errorf("assets/app.js = %q, want %q", got, want)
	}
	if got, want := readFile("fonts/shared.css"), "/* primary font */"; got != want {
		t.Errorf("fonts/shared.css = %q, want %q", got, want)
	}
	if got, want := readFile("fonts/sarasa-fixed-tc.woff2"), "WOFF2DATA"; got != want {
		t.Errorf("fonts/sarasa-fixed-tc.woff2 = %q, want %q", got, want)
	}

	if _, err := ofs.Open("does-not-exist.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Open missing file err = %v, want fs.ErrNotExist", err)
	}
}

func TestDefaultFrontendDist_ServesCustomIndexAndKittydFonts(t *testing.T) {
	t.Parallel()

	dist := defaultFrontendDist()

	f, err := dist.Open("index.html")
	if err != nil {
		t.Fatalf("open index.html: %v", err)
	}
	body, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	if !strings.Contains(string(body), "qkmj-toolbar") {
		t.Errorf("index.html missing qkmj-toolbar")
	}

	fontCSS, err := dist.Open("fonts/sarasa-fixed-tc/regular/result.css")
	if err != nil {
		t.Fatalf("open kittyd font css: %v", err)
	}
	_ = fontCSS.Close()
}

func TestDefaultFrontendDist_UsesDOMRendererWithoutWebGL(t *testing.T) {
	t.Parallel()

	dist := defaultFrontendDist()
	dir, err := dist.Open("assets")
	if err != nil {
		t.Fatalf("open assets dir: %v", err)
	}
	entries, err := dir.Readdir(-1)
	_ = dir.Close()
	if err != nil {
		t.Fatalf("readdir assets: %v", err)
	}

	var jsCount, cssCount int
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		f, openErr := dist.Open("assets/" + name)
		if openErr != nil {
			t.Fatalf("open assets/%s: %v", name, openErr)
		}
		raw, readErr := io.ReadAll(f)
		_ = f.Close()
		if readErr != nil {
			t.Fatalf("read assets/%s: %v", name, readErr)
		}
		body := string(raw)

		switch {
		case strings.HasSuffix(name, ".js"):
			jsCount++
			for _, forbidden := range []string{"webgl2", "webglcontextlost", "WebglAddon"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("assets/%s still contains WebGL token %q; frontend must use DOM renderer only", name, forbidden)
				}
			}
		case strings.HasSuffix(name, ".css"):
			cssCount++
			if strings.Contains(body, "will-change:transform") || strings.Contains(body, "will-change: transform") {
				t.Errorf("assets/%s still contains unconditional will-change: transform", name)
			}
		}
	}
	if jsCount == 0 {
		t.Fatalf("expected at least one JS asset in assets/")
	}
	if cssCount == 0 {
		t.Fatalf("expected at least one CSS asset in assets/")
	}
}
