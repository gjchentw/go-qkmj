package frontend

import (
	"io"
	"strings"
	"testing"
)

func TestGetFileSystem_ServesIndexHTML(t *testing.T) {
	t.Parallel()

	f, err := GetFileSystem().Open("index.html")
	if err != nil {
		t.Fatalf("open index.html: %v", err)
	}
	defer func() { _ = f.Close() }()

	body, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	got := string(body)
	if !strings.Contains(got, "<!--KITTYD_CONFIG-->") {
		t.Errorf("index.html missing <!--KITTYD_CONFIG--> placeholder")
	}
	if !strings.Contains(got, "qkmj-toolbar") {
		t.Errorf("index.html missing qkmj-toolbar")
	}
	if !strings.Contains(got, "<title>QKMJ 網路休閒麻將</title>") {
		t.Errorf("index.html missing expected title QKMJ 網路休閒麻將")
	}
	if !strings.Contains(got, `content="QKMJ 網路休閒麻將 Web 終端介面"`) {
		t.Errorf("index.html missing expected meta description")
	}
}
