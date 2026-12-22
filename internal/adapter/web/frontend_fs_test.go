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
