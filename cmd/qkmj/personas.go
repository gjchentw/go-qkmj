package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"

	"github.com/gjchentw/go-qkmj/internal/bot"
)

const maxBotPersonasFileBytes = 64 * 1024

type personaFileDocument struct {
	Personas map[string]personaOverrideDoc `yaml:"personas"`
}

type personaOverrideDoc struct {
	Title         *string   `yaml:"title"`
	Background    *string   `yaml:"background"`
	Personality   *string   `yaml:"personality"`
	SpeechStyle   *string   `yaml:"speech_style"`
	Examples      *[]string `yaml:"examples"`
	Talkativeness *float64  `yaml:"talkativeness"`
}

type filePersonaProvider struct {
	path   string
	logger *slog.Logger

	mu       sync.RWMutex
	catalog  *bot.PersonaCatalog
	lastInfo os.FileInfo
}

func newFilePersonaProvider(path string, logger *slog.Logger) (*filePersonaProvider, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, errors.New("bot personas file path must not be empty")
	}
	cleanPath = filepath.Clean(cleanPath)
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	catalog, info, err := loadBotPersonasFile(cleanPath)
	if err != nil {
		return nil, err
	}
	return &filePersonaProvider{
		path:     cleanPath,
		logger:   logger,
		catalog:  catalog,
		lastInfo: info,
	}, nil
}

func (p *filePersonaProvider) Resolve(username string) bot.Persona {
	if p == nil {
		return bot.PersonaFor(username)
	}
	p.refreshIfChanged()

	p.mu.RLock()
	catalog := p.catalog
	p.mu.RUnlock()
	return catalog.Resolve(username)
}

func (p *filePersonaProvider) Catalog() *bot.PersonaCatalog {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.catalog
}

func (p *filePersonaProvider) refreshIfChanged() {
	info, err := os.Stat(p.path)
	if err != nil {
		p.logger.Warn("failed to stat bot personas file; keeping previous valid personas",
			"path", p.path,
			"err", err,
		)
		return
	}

	p.mu.RLock()
	unchanged := fileInfoUnchanged(p.lastInfo, info)
	p.mu.RUnlock()
	if unchanged {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if fileInfoUnchanged(p.lastInfo, info) {
		return
	}

	nextCatalog, loadedInfo, loadErr := loadBotPersonasFile(p.path)
	if loadErr != nil {
		p.lastInfo = info
		p.logger.Warn("failed to reload bot personas file; keeping previous valid personas",
			"path", p.path,
			"err", loadErr,
		)
		return
	}
	p.catalog = nextCatalog
	p.lastInfo = loadedInfo
	p.logger.Info("reloaded bot personas file", "path", p.path)
}

func fileInfoUnchanged(prev, cur os.FileInfo) bool {
	return prev != nil && cur != nil &&
		os.SameFile(prev, cur) &&
		prev.Size() == cur.Size() &&
		prev.ModTime().Equal(cur.ModTime())
}

func loadBotPersonasFile(path string) (*bot.PersonaCatalog, os.FileInfo, error) {
	cleanPath := filepath.Clean(path)
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open bot personas file %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("stat bot personas file %q: %w", path, err)
	}
	if info.IsDir() {
		return nil, nil, fmt.Errorf("bot personas path %q is a directory", path)
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxBotPersonasFileBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read bot personas file %q: %w", path, err)
	}
	if len(raw) > maxBotPersonasFileBytes {
		return nil, nil, fmt.Errorf("bot personas file %q exceeds max size %d bytes", path, maxBotPersonasFileBytes)
	}

	catalog, err := parseBotPersonasYAML(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("parse bot personas file %q: %w", path, err)
	}
	return catalog, info, nil
}

func parseBotPersonasYAML(raw []byte) (*bot.PersonaCatalog, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("bot personas file is empty")
	}
	var doc personaFileDocument
	dec := yaml.NewDecoder(bytes.NewReader(raw), yaml.Strict())
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode yaml: %w", err)
	}

	overrides := make(map[string]bot.PersonaOverride, len(doc.Personas))
	for name, entry := range doc.Personas {
		overrides[name] = bot.PersonaOverride{
			Title:         entry.Title,
			Background:    entry.Background,
			Personality:   entry.Personality,
			SpeechStyle:   entry.SpeechStyle,
			Examples:      entry.Examples,
			Talkativeness: entry.Talkativeness,
		}
	}
	return bot.MergePersonaOverrides(overrides)
}
