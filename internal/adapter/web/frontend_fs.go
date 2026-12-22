package web

import (
	"errors"
	"io/fs"
	"net/http"

	kittydfrontend "github.com/gjchentw/go-kittyd/frontend"

	qkmjfrontend "github.com/gjchentw/go-qkmj/web/frontend"
)

// overlayFS serves files from primary and falls back to secondary when a file
// does not exist in primary. Used so go-qkmj overrides index.html and JS/CSS
// while reusing go-kittyd's embedded Sarasa Fixed TC font chunks.
type overlayFS struct {
	primary   http.FileSystem
	secondary http.FileSystem
}

func newOverlayFS(primary, secondary http.FileSystem) http.FileSystem {
	return overlayFS{primary: primary, secondary: secondary}
}

func (o overlayFS) Open(name string) (http.File, error) {
	f, err := o.primary.Open(name)
	if err == nil {
		return f, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return o.secondary.Open(name)
}

func defaultFrontendDist() http.FileSystem {
	return newOverlayFS(qkmjfrontend.GetFileSystem(), kittydfrontend.GetFileSystem())
}
