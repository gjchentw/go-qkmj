package tui

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

// Baseline terminal dimensions defined by qkmj-ux/screen-matrix.
const (
	ScreenCols  = 80
	ScreenRows  = 24
	FrameCols   = 78 // columns 0..77 hold the classic QKMJ matrix; columns 78..79 are unused
	LobbyMsgW   = 74 // cols 2..75
	LobbyMsgH   = 22 // rows 0..21
	LobbyInputW = 63 // cols 11..73
	TableMsgW   = 54 // cols 2..55
	TableMsgH   = 4  // rows 19..22
	TableInputW = 43 // cols 11..53
)

// ErrInvalidConfig indicates an invalid TUI option or missing required dependency.
var ErrInvalidConfig = errors.New("invalid tui configuration")

// ColorLevel identifies the terminal color capability tier. Zero is ColorLevelUnknown.
type ColorLevel uint8

const (
	ColorLevelUnknown ColorLevel = iota
	ColorLevelNone
	ColorLevel16
	ColorLevel256
	ColorLevelTrueColor
)

// Valid reports whether c is a defined ColorLevel.
func (c ColorLevel) Valid() bool {
	return c >= ColorLevelNone && c <= ColorLevelTrueColor
}

// String returns the canonical lowercase name of c.
func (c ColorLevel) String() string {
	switch c {
	case ColorLevelNone:
		return "none"
	case ColorLevel16:
		return "16"
	case ColorLevel256:
		return "256"
	case ColorLevelTrueColor:
		return "truecolor"
	case ColorLevelUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// GlyphMode selects how Unicode East Asian Ambiguous box/block characters are rendered.
type GlyphMode uint8

const (
	GlyphModeUnknown GlyphMode = iota
	GlyphModeNarrow
	GlyphModeWide
	GlyphModeASCII
)

// Valid reports whether g is a defined GlyphMode.
func (g GlyphMode) Valid() bool {
	return g >= GlyphModeNarrow && g <= GlyphModeASCII
}

// String returns the canonical lowercase name of g.
func (g GlyphMode) String() string {
	switch g {
	case GlyphModeNarrow:
		return "narrow"
	case GlyphModeWide:
		return "wide"
	case GlyphModeASCII:
		return "ascii"
	case GlyphModeUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// ShellPhase represents the top-level client session screen/auth state.
type ShellPhase uint8

const (
	PhaseUnknown ShellPhase = iota
	PhaseWaitName
	PhaseWaitPassword
	PhaseWaitNewUser
	PhaseWaitNewPassword
	PhaseWaitConfirmPassword
	PhaseWaitKillDup
	PhaseLobby
	PhaseAtTable
	PhasePlaying
)

// Valid reports whether p is a defined ShellPhase.
func (p ShellPhase) Valid() bool {
	return p >= PhaseWaitName && p <= PhasePlaying
}

// InputMode represents the single-focus keyboard input mode.
type InputMode uint8

const (
	InputModeUnknown InputMode = iota
	InputModeTalk
	InputModePlay
	InputModeAction
	InputModeChow
	InputModeContinue
	InputModePrompt
)

// Valid reports whether m is a defined InputMode.
func (m InputMode) Valid() bool {
	return m >= InputModeTalk && m <= InputModePrompt
}

// PlaySubState tracks sub-states inside InputModePlay.
type PlaySubState uint8

const (
	PlaySubUnknown PlaySubState = iota
	PlaySubWait
	PlaySubWaitDraw
	PlaySubWaitThrow
)

// OverlayKind identifies the active modal overlay rendered over the canvas.
type OverlayKind uint8

const (
	OverlayNone OverlayKind = iota
	OverlayWin
	OverlaySettle
	OverlayDraw
	OverlayCycleStats
	OverlayPager
)

// CellStyle describes visual attributes for a single canvas cell.
type CellStyle struct {
	FG        string
	BG        string
	Bold      bool
	Reverse   bool
	Underline bool
}

type config struct {
	version       string
	motdProvider  func() []string
	colorLevel    ColorLevel
	colorOverride bool
	noColor       bool
	glyphMode     GlyphMode
	glyphOverride bool
	termWidth     int
	termHeight    int
	clock         func() time.Time
	logger        *slog.Logger
	opTimeout     time.Duration
}

// Option configures a TUI Model with construction-time validation.
type Option func(*config) error

// WithVersion sets the version string displayed in the startup welcome banner.
func WithVersion(v string) Option {
	return func(c *config) error {
		c.version = strings.TrimSpace(v)
		return nil
	}
}

// WithMOTDProvider injects an optional callback returning MOTD lines displayed below the welcome banner.
func WithMOTDProvider(fn func() []string) Option {
	return func(c *config) error {
		c.motdProvider = fn
		return nil
	}
}

// WithColorLevel explicitly sets the color tier (overriding preference defaults unless NO_COLOR is set).
func WithColorLevel(level ColorLevel) Option {
	return func(c *config) error {
		if !level.Valid() {
			return fmt.Errorf("invalid color level %v: %w", level, ErrInvalidConfig)
		}
		c.colorLevel = level
		c.colorOverride = true
		return nil
	}
}

// WithNoColor forces monochrome output when enabled (e.g., from NO_COLOR env).
func WithNoColor(noColor bool) Option {
	return func(c *config) error {
		c.noColor = noColor
		return nil
	}
}

// WithGlyphMode explicitly selects Narrow UTF-8, Wide CJK, or Pure ASCII rendering.
func WithGlyphMode(mode GlyphMode) Option {
	return func(c *config) error {
		if !mode.Valid() {
			return fmt.Errorf("invalid glyph mode %v: %w", mode, ErrInvalidConfig)
		}
		c.glyphMode = mode
		c.glyphOverride = true
		return nil
	}
}

// WithInitialSize sets the initial terminal dimensions before the first WindowSizeMsg arrives.
func WithInitialSize(width, height int) Option {
	return func(c *config) error {
		if width <= 0 || height <= 0 {
			return fmt.Errorf("terminal size %dx%d must be positive: %w", width, height, ErrInvalidConfig)
		}
		c.termWidth = width
		c.termHeight = height
		return nil
	}
}

// WithClock injects a deterministic clock for thinking timers and tests.
func WithClock(fn func() time.Time) Option {
	return func(c *config) error {
		if fn == nil {
			return fmt.Errorf("clock must not be nil: %w", ErrInvalidConfig)
		}
		c.clock = fn
		return nil
	}
}

// WithLogger injects a structured logger.
func WithLogger(logger *slog.Logger) Option {
	return func(c *config) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// WithOpTimeout sets the timeout applied to async lobby/table RPC calls from the TUI.
func WithOpTimeout(d time.Duration) Option {
	return func(c *config) error {
		if d <= 0 {
			return fmt.Errorf("op timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.opTimeout = d
		return nil
	}
}

func applyConfig(opts ...Option) (config, error) {
	cfg := config{
		version:    "dev",
		colorLevel: ColorLevelTrueColor,
		glyphMode:  GlyphModeNarrow,
		termWidth:  ScreenCols,
		termHeight: ScreenRows,
		clock:      time.Now,
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		opTimeout:  5 * time.Second,
	}
	for _, opt := range opts {
		if opt == nil {
			return config{}, fmt.Errorf("nil tui option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return config{}, err
		}
	}
	if cfg.noColor {
		cfg.colorLevel = ColorLevelNone
	}
	return cfg, nil
}
