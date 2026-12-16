package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

const (
	// DefaultGoogleBaseURL is the official Google AI (Gemini Developer API) endpoint.
	DefaultGoogleBaseURL = "https://generativelanguage.googleapis.com"
	// DefaultDecisionModel is Google's Gemini Decision 2 single-pass decision model.
	DefaultDecisionModel = "gemini-decision-2"
	// DefaultChatModel is Google's Gemini 3.8 Flash model for low-latency table banter.
	DefaultChatModel = "gemini-3.8-flash"
	// DefaultChatThinkingLevel selects the lowest supported thinking depth on Gemini 3.8 Flash.
	DefaultChatThinkingLevel = "LOW"
	// DefaultChatMaxOutputTokens leaves sufficient headroom for LOW thinking tokens plus a short reply.
	DefaultChatMaxOutputTokens = 1024
	// DefaultDecisionTimeout bounds each live external Decision API request.
	DefaultDecisionTimeout = 2 * time.Second
	// DefaultChatTimeout bounds each async table banter LLM request.
	DefaultChatTimeout = 8 * time.Second

	maxGoogleResponseBytes = 256 << 10
)

type googleConfig struct {
	baseURL             string
	decisionModel       string
	chatModel           string
	chatThinkingLevel   string
	chatMaxOutputTokens int
	includeHints        bool
	minConfidence       float64
	decisionTimeout     time.Duration
	chatTimeout         time.Duration
	httpClient          *http.Client
	fallback            DecisionPolicy
	logger              *slog.Logger
}

// GoogleOption configures a GoogleClient with construction-time validation.
type GoogleOption func(*googleConfig) error

// WithBaseURL overrides the Google AI API base URL (e.g. for proxies or httptest servers).
func WithBaseURL(raw string) GoogleOption {
	return func(c *googleConfig) error {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		u, err := url.Parse(trimmed)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("invalid base URL %q: %w", raw, ErrInvalidConfig)
		}
		c.baseURL = trimmed
		return nil
	}
}

// WithDecisionModel overrides the Google Decisions API model ID.
func WithDecisionModel(model string) GoogleOption {
	return func(c *googleConfig) error {
		trimmed := strings.TrimSpace(model)
		if trimmed == "" {
			return fmt.Errorf("decision model must not be empty: %w", ErrInvalidConfig)
		}
		c.decisionModel = trimmed
		return nil
	}
}

// WithChatModel overrides the Gemini generateContent model ID used for table banter.
// Passing an empty or whitespace-only model explicitly disables AI table banter.
func WithChatModel(model string) GoogleOption {
	return func(c *googleConfig) error {
		c.chatModel = strings.TrimSpace(model)
		return nil
	}
}

// WithChatThinkingLevel sets generationConfig.thinkingConfig.thinkingLevel for table banter.
// On gemini-3.8-flash, valid values are LOW, MEDIUM, HIGH (MINIMAL and XHIGH are rejected).
func WithChatThinkingLevel(level string) GoogleOption {
	return func(c *googleConfig) error {
		normalized := strings.ToUpper(strings.TrimSpace(level))
		switch normalized {
		case "", "MINIMAL", "LOW", "MEDIUM", "HIGH", "XHIGH":
			c.chatThinkingLevel = normalized
			return nil
		default:
			return fmt.Errorf("unsupported thinking level %q: %w", level, ErrInvalidConfig)
		}
	}
}

// WithChatMaxOutputTokens sets maxOutputTokens for banter generation.
func WithChatMaxOutputTokens(n int) GoogleOption {
	return func(c *googleConfig) error {
		if n <= 0 {
			return fmt.Errorf("chat max output tokens %d must be positive: %w", n, ErrInvalidConfig)
		}
		c.chatMaxOutputTokens = n
		return nil
	}
}

// WithIncludeHints controls whether local Taiwan 16-tile feature hints are attached to decision criteria.
func WithIncludeHints(include bool) GoogleOption {
	return func(c *googleConfig) error {
		c.includeHints = include
		return nil
	}
}

// WithMinConfidence sets the minimum accepted confidence in [0, 1]; lower confidence triggers fallback.
func WithMinConfidence(threshold float64) GoogleOption {
	return func(c *googleConfig) error {
		if threshold < 0 || threshold > 1 {
			return fmt.Errorf("min confidence %v must be within [0, 1]: %w", threshold, ErrInvalidConfig)
		}
		c.minConfidence = threshold
		return nil
	}
}

// WithDecisionTimeout sets the per-request timeout for Decisions API calls.
func WithDecisionTimeout(d time.Duration) GoogleOption {
	return func(c *googleConfig) error {
		if d <= 0 {
			return fmt.Errorf("decision timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.decisionTimeout = d
		return nil
	}
}

// WithChatTimeout sets the per-request timeout for banter generateContent calls.
func WithChatTimeout(d time.Duration) GoogleOption {
	return func(c *googleConfig) error {
		if d <= 0 {
			return fmt.Errorf("chat timeout %v must be positive: %w", d, ErrInvalidConfig)
		}
		c.chatTimeout = d
		return nil
	}
}

// WithHTTPClient injects a custom *http.Client (for transport tuning or httptest servers).
func WithHTTPClient(client *http.Client) GoogleOption {
	return func(c *googleConfig) error {
		if client == nil {
			return fmt.Errorf("http client must not be nil: %w", ErrInvalidConfig)
		}
		c.httpClient = client
		return nil
	}
}

// WithFallbackPolicy overrides the live fallback DecisionPolicy used when external calls fail.
func WithFallbackPolicy(fallback DecisionPolicy) GoogleOption {
	return func(c *googleConfig) error {
		if fallback == nil {
			return fmt.Errorf("fallback policy must not be nil: %w", ErrInvalidConfig)
		}
		c.fallback = fallback
		return nil
	}
}

// WithGoogleLogger injects a structured logger for operational fallback and chat warnings.
func WithGoogleLogger(logger *slog.Logger) GoogleOption {
	return func(c *googleConfig) error {
		if logger == nil {
			return fmt.Errorf("logger must not be nil: %w", ErrInvalidConfig)
		}
		c.logger = logger
		return nil
	}
}

// GoogleClient uses a single GEMINI_API_KEY (x-goog-api-key) over Go stdlib net/http
// to power both Google Decisions API (gemini-decision-2) and GenerateContent table banter (gemini-3.8-flash).
type GoogleClient struct {
	apiKey              string
	baseURL             string
	decisionModel       string
	chatModel           string
	chatThinkingLevel   string
	chatMaxOutputTokens int
	includeHints        bool
	minConfidence       float64
	decisionTimeout     time.Duration
	chatTimeout         time.Duration
	httpClient          *http.Client
	fallback            DecisionPolicy
	logger              *slog.Logger
}

var (
	_ DecisionPolicy  = (*GoogleClient)(nil)
	_ BanterGenerator = (*GoogleClient)(nil)
)

// NewGoogleClient validates apiKey and options and returns a ready dual-engine Google AI client.
// When apiKey is empty or whitespace, it immediately returns ErrAINotConfigured.
func NewGoogleClient(apiKey string, opts ...GoogleOption) (*GoogleClient, error) {
	trimmedKey := strings.TrimSpace(apiKey)
	if trimmedKey == "" {
		return nil, ErrAINotConfigured
	}

	cfg := googleConfig{
		baseURL:             DefaultGoogleBaseURL,
		decisionModel:       DefaultDecisionModel,
		chatModel:           DefaultChatModel,
		chatThinkingLevel:   DefaultChatThinkingLevel,
		chatMaxOutputTokens: DefaultChatMaxOutputTokens,
		includeHints:        true,
		minConfidence:       0.0,
		decisionTimeout:     DefaultDecisionTimeout,
		chatTimeout:         DefaultChatTimeout,
		httpClient:          &http.Client{},
		fallback:            NewHeuristicPolicy(),
		logger:              slog.Default(),
	}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("nil google option: %w", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if strings.EqualFold(cfg.chatModel, DefaultChatModel) &&
		(cfg.chatThinkingLevel == "MINIMAL" || cfg.chatThinkingLevel == "XHIGH") {
		return nil, fmt.Errorf("%s does not support %s thinking level: %w", DefaultChatModel, cfg.chatThinkingLevel, ErrInvalidConfig)
	}

	return &GoogleClient{
		apiKey:              trimmedKey,
		baseURL:             cfg.baseURL,
		decisionModel:       cfg.decisionModel,
		chatModel:           cfg.chatModel,
		chatThinkingLevel:   cfg.chatThinkingLevel,
		chatMaxOutputTokens: cfg.chatMaxOutputTokens,
		includeHints:        cfg.includeHints,
		minConfidence:       cfg.minConfidence,
		decisionTimeout:     cfg.decisionTimeout,
		chatTimeout:         cfg.chatTimeout,
		httpClient:          cfg.httpClient,
		fallback:            cfg.fallback,
		logger:              cfg.logger,
	}, nil
}

// IncludeHints reports whether local Taiwan 16-tile feature hints are attached to decision criteria.
func (c *GoogleClient) IncludeHints() bool { return c.includeHints }

// DecisionModel returns the configured Google Decisions API model ID.
func (c *GoogleClient) DecisionModel() string { return c.decisionModel }

// ChatModel returns the configured Gemini GenerateContent model ID (empty when chat is disabled).
func (c *GoogleClient) ChatModel() string { return c.chatModel }

// ChatEnabled reports whether table banter generation is enabled (non-empty chat model).
func (c *GoogleClient) ChatEnabled() bool { return c.chatModel != "" }

type decisionsRequest struct {
	Model     string                      `json:"model"`
	Input     string                      `json:"input"`
	Questions map[string]decisionQuestion `json:"questions"`
}

type decisionQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

type decisionsResponse struct {
	Answers map[string]decisionAnswer `json:"answers"`
}

type decisionAnswer struct {
	Type       string  `json:"type"`
	Choice     string  `json:"choice"`
	Confidence float64 `json:"confidence"`
}

// Decide queries Google Decisions API over the closed legal candidate set.
// Any live error (429, timeout, invalid choice, low confidence) transparently falls back
// to the local Taiwan 16-tile heuristic policy so active hands never stall.
func (c *GoogleClient) Decide(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error) {
	if len(req.Options) == 0 {
		return rules.PlayerAction{}, ErrEmptyOptions
	}
	if len(req.Options) == 1 {
		return req.Options[0].Action, nil
	}

	action, err := c.decideRemote(ctx, req)
	if err == nil {
		return action, nil
	}
	c.logger.WarnContext(ctx, "google decision failed, falling back to local heuristic",
		"model", c.decisionModel,
		"decision_kind", req.Kind.String(),
		"err", err,
	)
	return c.fallback.Decide(ctx, req)
}

const (
	decisionInstructionsWithHints = "Choose the single strongest legal Taiwan 16-tile Mahjong action with a balanced high-fan strategy. " +
		"Each option ends with a bracketed hint computed by the game engine; trust it. " +
		"Priority: (1) if first-round 天聽+8台 is available, strongly prefer declaring it; " +
		"(2) at 聽牌, favor higher 預估 fan with strong 有效進張, choosing 報聽+1台 over normal discard when waits are wide and no major upgrade is open (keep flexibility on narrow waits); " +
		"(3) while building, normally prefer the lowest 向聽 and larger 有效進張, EXCEPT in early/mid game you may tolerate +1 向聽 to preserve a 4+ fan 潛力 big-hand route (清一色/混一色/碰碰胡/三暗刻/三元); " +
		"(4) when concealed (副露0組) in early/mid game, avoid zero-fan claims and prefer claiming for 役牌, big-hand 潛力, or direct 聽牌; " +
		"(5) safety breaks ties, and only when the input contains 有他家已宣告立直 should weak far-shanten hands fold with safe tiles while tenpai or high-fan hands may push."

	decisionInstructionsWithoutHints = "Choose the single strongest legal Taiwan 16-tile Mahjong action with a balanced high-fan strategy. " +
		"Priority: (1) strongly prefer first-round TianTing (+8 fan) when available; " +
		"(2) at tenpai, favor higher expected fan and strong waits (ukeire), declaring riichi (+1 fan) on wide waits while keeping flexibility on narrow waits; " +
		"(3) while building, normally minimize shanten and maximize ukeire, except in early/mid game you may tolerate +1 shanten to keep a 4+ fan big-hand route (full/half flush, all triplets, concealed triplets, dragons); " +
		"(4) when concealed in early/mid game, skip zero-fan claims and claim for value honors, big-hand routes, or direct tenpai; " +
		"(5) safety breaks ties, and only when the input contains 有他家已宣告立直 should weak far-shanten hands fold safely while tenpai or high-fan hands may push."
)

func (c *GoogleClient) decideRemote(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error) {
	criteria := make(map[string]string, len(req.Options))
	byKey := make(map[string]rules.PlayerAction, len(req.Options))
	hasHints := false
	for _, opt := range req.Options {
		if err := opt.Validate(); err != nil {
			return rules.PlayerAction{}, err
		}
		desc := opt.Label
		if c.includeHints && opt.Hint != "" {
			desc = fmt.Sprintf("%s [%s]", opt.Label, opt.Hint)
			hasHints = true
		}
		criteria[opt.Key] = desc
		byKey[opt.Key] = opt.Action
	}

	instructions := decisionInstructionsWithoutHints
	if hasHints {
		instructions = decisionInstructionsWithHints
	}

	payload := decisionsRequest{
		Model: c.decisionModel,
		Input: ensureTrailingNewline(req.PromptText),
		Questions: map[string]decisionQuestion{
			"move": {
				Type:         "choice",
				Instructions: instructions,
				Criteria:     criteria,
			},
		},
	}

	rawResp, err := c.postJSON(ctx, c.decisionTimeout, c.baseURL+"/v1beta/decisions", payload)
	if err != nil {
		return rules.PlayerAction{}, err
	}

	var parsed decisionsResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return rules.PlayerAction{}, fmt.Errorf("decode decisions response: %w", err)
	}
	ans, ok := parsed.Answers["move"]
	if !ok || ans.Choice == "" {
		return rules.PlayerAction{}, errors.New("missing move choice in decisions response")
	}
	if ans.Confidence < c.minConfidence {
		return rules.PlayerAction{}, fmt.Errorf("decision confidence %.3f below threshold %.3f", ans.Confidence, c.minConfidence)
	}
	chosen, ok := byKey[ans.Choice]
	if !ok {
		return rules.PlayerAction{}, fmt.Errorf("unknown choice key %q", ans.Choice)
	}
	return chosen, nil
}

// ensureTrailingNewline appends a newline separator to non-empty text blocks because
// Google Decisions API concatenates adjacent input and instructions without adding whitespace.
func ensureTrailingNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

type generateContentRequest struct {
	SystemInstruction *geminiContent    `json:"systemInstruction,omitzero"`
	Contents          []geminiContent   `json:"contents"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitzero"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text    string `json:"text,omitempty"`
	Thought bool   `json:"thought,omitzero"`
}

type generationConfig struct {
	MaxOutputTokens int             `json:"maxOutputTokens,omitzero"`
	ThinkingConfig  *thinkingConfig `json:"thinkingConfig,omitzero"`
}

type thinkingConfig struct {
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
}

type generateContentResponse struct {
	Candidates []struct {
		Content geminiContent `json:"content"`
	} `json:"candidates"`
}

// GenerateBanter queries Gemini generateContent (default gemini-3.8-flash, LOW thinking)
// and returns a sanitized single-line friendly Taiwanese Mahjong banter string.
// When chatModel is empty, it immediately returns ("", nil) without issuing any HTTP request.
func (c *GoogleClient) GenerateBanter(ctx context.Context, req BanterContext) (string, error) {
	if c.chatModel == "" {
		return "", nil
	}
	sysPrompt, userPrompt := BuildBanterPrompts(req)
	genCfg := &generationConfig{
		MaxOutputTokens: c.chatMaxOutputTokens,
	}
	if c.chatThinkingLevel != "" {
		genCfg.ThinkingConfig = &thinkingConfig{ThinkingLevel: c.chatThinkingLevel}
	}

	payload := generateContentRequest{
		SystemInstruction: &geminiContent{
			Parts: []geminiPart{{Text: sysPrompt}},
		},
		Contents: []geminiContent{{
			Role:  "user",
			Parts: []geminiPart{{Text: userPrompt}},
		}},
		GenerationConfig: genCfg,
	}

	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", c.baseURL, url.PathEscape(c.chatModel))
	rawResp, err := c.postJSON(ctx, c.chatTimeout, endpoint, payload)
	if err != nil {
		return "", err
	}

	var parsed generateContentResponse
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return "", fmt.Errorf("decode generateContent response: %w", err)
	}
	if len(parsed.Candidates) == 0 {
		return "", nil
	}

	var b strings.Builder
	for _, part := range parsed.Candidates[0].Content.Parts {
		if part.Thought || part.Text == "" {
			continue
		}
		b.WriteString(part.Text)
	}
	return SanitizeBanter(b.String()), nil
}

func (c *GoogleClient) postJSON(ctx context.Context, timeout time.Duration, targetURL string, payload any) ([]byte, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("build http request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http post: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGoogleResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("read http response: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google ai api status %d", resp.StatusCode)
	}
	return raw, nil
}
