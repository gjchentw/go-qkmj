package bot

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestNewGoogleClient_Validation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		apiKey  string
		opts    []GoogleOption
		wantErr error
	}{
		{
			name:    "empty api key fails with ErrAINotConfigured",
			apiKey:  "",
			wantErr: ErrAINotConfigured,
		},
		{
			name:    "whitespace api key fails with ErrAINotConfigured",
			apiKey:  "   \t\n ",
			wantErr: ErrAINotConfigured,
		},
		{
			name:    "rejects MINIMAL thinking level on gemini-3.8-flash",
			apiKey:  "test-key",
			opts:    []GoogleOption{WithChatThinkingLevel("MINIMAL")},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "rejects XHIGH thinking level on gemini-3.8-flash",
			apiKey:  "test-key",
			opts:    []GoogleOption{WithChatThinkingLevel("XHIGH")},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "rejects invalid confidence threshold",
			apiKey:  "test-key",
			opts:    []GoogleOption{WithMinConfidence(1.5)},
			wantErr: ErrInvalidConfig,
		},
		{
			name:    "rejects non-positive timeout",
			apiKey:  "test-key",
			opts:    []GoogleOption{WithDecisionTimeout(0)},
			wantErr: ErrInvalidConfig,
		},
		{
			name:   "allows XHIGH on custom chat model",
			apiKey: "test-key",
			opts:   []GoogleOption{WithChatModel("gemini-4-hydrogen"), WithChatThinkingLevel("XHIGH")},
		},
		{
			name:   "valid default config",
			apiKey: "test-key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			client, err := NewGoogleClient(tt.apiKey, tt.opts...)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("NewGoogleClient() err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewGoogleClient() unexpected err = %v", err)
			}
			if len(tt.opts) == 0 && (DefaultChatModel != "gemini-3.8-flash" || client.ChatModel() != "gemini-3.8-flash") {
				t.Fatalf("default chat model = (%q, %q), want gemini-3.8-flash", DefaultChatModel, client.ChatModel())
			}
			if !client.IncludeHints() {
				t.Fatal("expected IncludeHints() default to be true")
			}
			if DefaultChatTimeout != 8*time.Second || client.chatTimeout != 8*time.Second {
				t.Fatalf("default chat timeout = (%v, %v), want 8s", DefaultChatTimeout, client.chatTimeout)
			}
			if DefaultDecisionTimeout != 2*time.Second || client.decisionTimeout != 2*time.Second {
				t.Fatalf("default decision timeout = (%v, %v), want 2s", DefaultDecisionTimeout, client.decisionTimeout)
			}
		})
	}
}

func TestGoogleClient_Decide_SuccessAndHintsToggle(t *testing.T) {
	t.Parallel()

	type capturedReq struct {
		APIKey       string
		Path         string
		Model        string
		Instructions string
		Criteria     map[string]string
		InputText    string
	}
	capturedCh := make(chan capturedReq, 3)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model     string `json:"model"`
			Input     string `json:"input"`
			Questions map[string]struct {
				Type         string            `json:"type"`
				Instructions string            `json:"instructions"`
				Criteria     map[string]string `json:"criteria"`
			} `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		capturedCh <- capturedReq{
			APIKey:       r.Header.Get("x-goog-api-key"),
			Path:         r.URL.Path,
			Model:        body.Model,
			Instructions: body.Questions["move"].Instructions,
			Criteria:     body.Questions["move"].Criteria,
			InputText:    body.Input,
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{
			"answers": {
				"move": {
					"type": "choice",
					"choice": "discard_w1",
					"confidence": 0.94
				}
			}
		}`)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer srv.Close()

	req := DecisionRequest{
		Kind:       DecisionDiscard,
		Seat:       rules.Seat2,
		PromptText: "台灣16張麻將測試局況",
		Options: []CandidateOption{
			{
				Key:    "discard_w1",
				Label:  "打出一萬",
				Hint:   "聽牌, 有效進張8張, 安全高",
				Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.Wan1},
			},
			{
				Key:    "discard_white",
				Label:  "打出白板",
				Hint:   "向聽1, 有效進張4張, 安全中",
				Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.WhiteDragon},
			},
		},
	}

	// Default IncludeHints=true sends local feature hints in criteria and uses with-hints instructions.
	cWithHints, err := NewGoogleClient("secret-key-123",
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewGoogleClient() err = %v", err)
	}
	act, err := cWithHints.Decide(t.Context(), req)
	if err != nil {
		t.Fatalf("Decide() err = %v", err)
	}
	if act.Tile != rules.Wan1 {
		t.Fatalf("got tile %v, want Wan1", act.Tile)
	}
	cap1 := <-capturedCh
	if DefaultDecisionModel != "gemini-decision-2" {
		t.Fatalf("DefaultDecisionModel = %q, want gemini-decision-2", DefaultDecisionModel)
	}
	if cap1.APIKey != "secret-key-123" || cap1.Path != "/v1beta/decisions" || cap1.Model != "gemini-decision-2" {
		t.Fatalf("unexpected request metadata: %+v", cap1)
	}
	if cap1.InputText != "台灣16張麻將測試局況\n" {
		t.Fatalf("InputText = %q, want trailing newline separator", cap1.InputText)
	}
	if !strings.Contains(cap1.Criteria["discard_w1"], "有效進張8張") {
		t.Fatalf("expected hint included in criteria, got %q", cap1.Criteria["discard_w1"])
	}
	if cap1.Instructions != decisionInstructionsWithHints {
		t.Fatalf("with-hints instructions = %q, want %q", cap1.Instructions, decisionInstructionsWithHints)
	}

	// IncludeHints=false omits local feature hints and switches to without-hints instructions.
	cNoHints, err := NewGoogleClient("secret-key-123",
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithIncludeHints(false),
	)
	if err != nil {
		t.Fatalf("NewGoogleClient() err = %v", err)
	}
	if _, err := cNoHints.Decide(t.Context(), req); err != nil {
		t.Fatalf("Decide(no hints) err = %v", err)
	}
	cap2 := <-capturedCh
	if strings.Contains(cap2.Criteria["discard_w1"], "有效進張") {
		t.Fatalf("expected hint omitted when IncludeHints=false, got %q", cap2.Criteria["discard_w1"])
	}
	if cap2.Instructions != decisionInstructionsWithoutHints {
		t.Fatalf("without-hints instructions = %q, want %q", cap2.Instructions, decisionInstructionsWithoutHints)
	}

	// IncludeHints=true with options carrying no hints also switches to without-hints instructions.
	hintlessReq := DecisionRequest{
		Kind:       DecisionDiscard,
		Seat:       rules.Seat2,
		PromptText: "台灣16張麻將無提示測試局況",
		Options: []CandidateOption{
			{
				Key:    "discard_w1",
				Label:  "打出一萬",
				Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.Wan1},
			},
			{
				Key:    "discard_white",
				Label:  "打出白板",
				Action: rules.PlayerAction{Seat: rules.Seat2, Kind: rules.ActionDiscard, Tile: rules.WhiteDragon},
			},
		},
	}
	if _, err := cWithHints.Decide(t.Context(), hintlessReq); err != nil {
		t.Fatalf("Decide(hintless options) err = %v", err)
	}
	cap3 := <-capturedCh
	if cap3.Instructions != decisionInstructionsWithoutHints {
		t.Fatalf("hintless-options instructions = %q, want %q", cap3.Instructions, decisionInstructionsWithoutHints)
	}
}

func TestDecisionInstructions_LiteralContract(t *testing.T) {
	t.Parallel()

	tenpaiHint := DiscardFeature{
		ShantenAfter: 0,
		Ukeire:       8,
		Fan:          FanEstimate{MinFan: 4, MaxFan: 7, Potential: 6, Labels: []string{"混一色", "門清自摸"}, IsBigHand: true},
	}.FormatHint()
	shanten1Hint := DiscardFeature{
		ShantenAfter: 1,
		Ukeire:       12,
		Fan:          FanEstimate{MaxFan: 8, Potential: 8, Labels: []string{"清一色"}, IsBigHand: true},
	}.FormatHint()
	riichiBoard := formatBoardContext(BoardView{
		Seat:           rules.Seat1,
		RoundWind:      rules.WindEast,
		SeatWind:       rules.WindEast,
		OpponentRiichi: map[rules.Seat]bool{rules.Seat2: true},
	}, "請選擇出牌")

	contracts := []struct {
		literal string
		source  string
		inWith  bool
		inNo    bool
	}{
		{literal: "聽牌", source: tenpaiHint, inWith: true, inNo: false},
		{literal: "向聽", source: shanten1Hint, inWith: true, inNo: false},
		{literal: "有效進張", source: tenpaiHint, inWith: true, inNo: false},
		{literal: "預估", source: tenpaiHint, inWith: true, inNo: false},
		{literal: "潛力", source: shanten1Hint, inWith: true, inNo: false},
		{literal: "有他家已宣告立直", source: riichiBoard, inWith: true, inNo: true},
	}

	for _, c := range contracts {
		if !strings.Contains(c.source, c.literal) {
			t.Fatalf("engine output %q no longer contains %q; sync decision instructions", c.source, c.literal)
		}
		if c.inWith && !strings.Contains(decisionInstructionsWithHints, c.literal) {
			t.Fatalf("decisionInstructionsWithHints missing literal %q", c.literal)
		}
		if c.inNo && !strings.Contains(decisionInstructionsWithoutHints, c.literal) {
			t.Fatalf("decisionInstructionsWithoutHints missing literal %q", c.literal)
		}
	}

	for _, riichiLiteral := range []string{"天聽+8台", "報聽+1台"} {
		if !strings.Contains(decisionInstructionsWithHints, riichiLiteral) {
			t.Fatalf("decisionInstructionsWithHints missing riichi literal %q", riichiLiteral)
		}
	}
	if !strings.Contains(decisionInstructionsWithHints, "bracketed hint") {
		t.Fatalf("decisionInstructionsWithHints must explain bracketed hints: %q", decisionInstructionsWithHints)
	}
	if strings.Contains(decisionInstructionsWithoutHints, "bracketed hint") {
		t.Fatalf("decisionInstructionsWithoutHints must not mention bracketed hints: %q", decisionInstructionsWithoutHints)
	}
}

func TestGoogleClient_Decide_FallbacksOnErrors(t *testing.T) {
	t.Parallel()

	// Build a hand where heuristic strongly picks WhiteDragon (leaves tenpai).
	hand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong5, rules.Tong6,
		rules.RedDragon, rules.RedDragon, rules.RedDragon,
		rules.EastWind, rules.EastWind,
		rules.WhiteDragon,
	}
	req := BuildDiscardRequest(BoardView{Seat: rules.Seat2, Concealed: hand}, true)

	tests := []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
	}{
		{
			name: "HTTP 429 rate limit falls back to heuristic",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "rate limited", http.StatusTooManyRequests)
			},
			timeout: time.Second,
		},
		{
			name: "unknown choice key falls back to heuristic",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(`{"answers":{"move":{"type":"choice","choice":"hallucinated_key","confidence":0.99}}}`)); err != nil {
					t.Errorf("write response: %v", err)
				}
			},
			timeout: time.Second,
		},
		{
			name: "low confidence below threshold falls back to heuristic",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(`{"answers":{"move":{"type":"choice","choice":"discard_w1","confidence":0.10}}}`)); err != nil {
					t.Errorf("write response: %v", err)
				}
			},
			timeout: time.Second,
		},
		{
			name: "upstream timeout falls back to heuristic",
			handler: func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-time.After(300 * time.Millisecond):
				case <-r.Context().Done():
				}
				w.WriteHeader(http.StatusOK)
			},
			timeout: 40 * time.Millisecond,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()

			client, err := NewGoogleClient("test-key",
				WithBaseURL(srv.URL),
				WithHTTPClient(srv.Client()),
				WithDecisionTimeout(tt.timeout),
				WithMinConfidence(0.5),
			)
			if err != nil {
				t.Fatalf("NewGoogleClient() err = %v", err)
			}
			act, err := client.Decide(t.Context(), req)
			if err != nil {
				t.Fatalf("Decide() should fallback without error, got %v", err)
			}
			if act.Tile != rules.WhiteDragon {
				t.Fatalf("fallback chose %v, want heuristic WhiteDragon", act.Tile)
			}
		})
	}
}

func TestGoogleClient_GenerateBanter_Gemini38FlashWireFormatAndSanitization(t *testing.T) {
	t.Parallel()

	var gotKey, gotPath, gotThinking string
	var gotMaxOut int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path

		var body struct {
			GenerationConfig struct {
				MaxOutputTokens int `json:"maxOutputTokens"`
				ThinkingConfig  struct {
					ThinkingLevel string `json:"thinkingLevel"`
				} `json:"thinkingConfig"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotThinking = body.GenerationConfig.ThinkingConfig.ThinkingLevel
		gotMaxOut = body.GenerationConfig.MaxOutputTokens

		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{
			"candidates": [{
				"content": {
					"parts": [{"text": "「手氣背到我都在幫大家發紅包了哈哈」"}]
				}
			}]
		}`)); err != nil {
			t.Errorf("write banter response: %v", err)
		}
	}))
	defer srv.Close()

	client, err := NewGoogleClient("shared-gemini-key",
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewGoogleClient() err = %v", err)
	}

	line, err := client.GenerateBanter(t.Context(), BanterContext{
		BotUsername:       "QKMJ4",
		Persona:           PersonaFor("QKMJ4"),
		Trigger:           BanterTriggerHandDealtIn,
		RoundWind:         rules.WindEast,
		DrawableRemaining: 20,
		EventSummary:      "放槍給對手",
	})
	if err != nil {
		t.Fatalf("GenerateBanter() err = %v", err)
	}
	if gotKey != "shared-gemini-key" {
		t.Fatalf("x-goog-api-key = %q, want shared-gemini-key", gotKey)
	}
	const wantPath = "/v1beta/models/gemini-3.8-flash:generateContent"
	if gotPath != wantPath {
		t.Fatalf("path = %q, want %q", gotPath, wantPath)
	}
	if gotThinking != "LOW" {
		t.Fatalf("thinkingLevel = %q, want LOW", gotThinking)
	}
	if gotMaxOut != DefaultChatMaxOutputTokens {
		t.Fatalf("maxOutputTokens = %d, want %d", gotMaxOut, DefaultChatMaxOutputTokens)
	}
	if line != "手氣背到我都在幫大家發紅包了哈哈" {
		t.Fatalf("line = %q, want sanitized quote-free line", line)
	}
}

func TestGoogleClient_OptionsAccessorsAndEdgeCases(t *testing.T) {
	t.Parallel()

	invalidCases := []struct {
		name string
		opt  GoogleOption
	}{
		{name: "nil option", opt: nil},
		{name: "invalid base URL", opt: WithBaseURL("ftp://bad-scheme")},
		{name: "empty decision model", opt: WithDecisionModel("  ")},
		{name: "unsupported thinking level", opt: WithChatThinkingLevel("ULTRA")},
		{name: "non-positive max output tokens", opt: WithChatMaxOutputTokens(0)},
		{name: "non-positive chat timeout", opt: WithChatTimeout(0)},
		{name: "nil http client", opt: WithHTTPClient(nil)},
		{name: "nil fallback policy", opt: WithFallbackPolicy(nil)},
		{name: "nil logger", opt: WithGoogleLogger(nil)},
	}
	for _, tt := range invalidCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := NewGoogleClient("k", tt.opt); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewGoogleClient() err = %v, want ErrInvalidConfig", err)
			}
		})
	}

	t.Run("custom models, fast paths, and banter edge cases", func(t *testing.T) {
		t.Parallel()

		var mode string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			switch mode {
			case "thought":
				if _, err := w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"internal chain of thought","thought":true},{"text":"這把運氣真迷哈哈"}]}}]}`)); err != nil {
					t.Errorf("write: %v", err)
				}
			case "empty":
				if _, err := w.Write([]byte(`{"candidates":[]}`)); err != nil {
					t.Errorf("write: %v", err)
				}
			case "badjson":
				if _, err := w.Write([]byte(`{not-json`)); err != nil {
					t.Errorf("write: %v", err)
				}
			default:
				http.Error(w, "boom", http.StatusInternalServerError)
			}
		}))
		t.Cleanup(srv.Close)

		client, err := NewGoogleClient("k",
			WithBaseURL(srv.URL),
			WithDecisionModel("custom-dec"),
			WithChatModel("custom-chat"),
			WithChatThinkingLevel("MINIMAL"),
			WithChatMaxOutputTokens(512),
			WithDecisionTimeout(3*time.Second),
			WithChatTimeout(time.Second),
			WithHTTPClient(srv.Client()),
			WithFallbackPolicy(NewHeuristicPolicy()),
		)
		if err != nil {
			t.Fatalf("NewGoogleClient(custom) err = %v", err)
		}
		if client.DecisionModel() != "custom-dec" || client.ChatModel() != "custom-chat" || !client.ChatEnabled() {
			t.Fatalf("models = (%q, %q, enabled=%v)", client.DecisionModel(), client.ChatModel(), client.ChatEnabled())
		}
		if client.decisionTimeout != 3*time.Second || client.chatTimeout != time.Second {
			t.Fatalf("timeouts = (%v, %v), want (3s, 1s)", client.decisionTimeout, client.chatTimeout)
		}

		if _, err := client.Decide(t.Context(), DecisionRequest{Kind: DecisionDiscard}); !errors.Is(err, ErrEmptyOptions) {
			t.Fatalf("empty Decide err = %v, want ErrEmptyOptions", err)
		}
		only := rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan1}
		act, err := client.Decide(t.Context(), DecisionRequest{
			Kind:    DecisionDiscard,
			Options: []CandidateOption{{Key: "discard_w1", Label: "打一萬", Action: only}},
		})
		if err != nil || act != only {
			t.Fatalf("single-option Decide = (%+v, %v), want %+v", act, err, only)
		}

		ctxReq := BanterContext{BotUsername: "QKMJ0", Trigger: BanterTriggerMatchStart, RoundWind: rules.WindEast}
		mode = "thought"
		if got, err := client.GenerateBanter(t.Context(), ctxReq); err != nil || got != "這把運氣真迷哈哈" {
			t.Fatalf("thought filter = (%q, %v)", got, err)
		}
		mode = "empty"
		if got, err := client.GenerateBanter(t.Context(), ctxReq); err != nil || got != "" {
			t.Fatalf("empty candidates = (%q, %v)", got, err)
		}
		mode = "badjson"
		if _, err := client.GenerateBanter(t.Context(), ctxReq); err == nil {
			t.Fatal("expected decode error for invalid JSON")
		}
		mode = "500"
		if _, err := client.GenerateBanter(t.Context(), ctxReq); err == nil {
			t.Fatal("expected error for HTTP 500")
		}
	})
}

func TestGoogleClient_EmptyChatModelDisablesBanter(t *testing.T) {
	t.Parallel()

	for _, rawModel := range []string{"", "   "} {
		t.Run("chat_model_"+strings.ReplaceAll(rawModel, " ", "space"), func(t *testing.T) {
			t.Parallel()

			var decisionCalls, chatCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1beta/decisions" {
					decisionCalls.Add(1)
					if _, err := w.Write([]byte(`{"answers":{"move":{"type":"choice","choice":"discard_w2","confidence":0.95}}}`)); err != nil {
						t.Errorf("write decisions response: %v", err)
					}
					return
				}
				chatCalls.Add(1)
				http.Error(w, "chat endpoint must not be called", http.StatusInternalServerError)
			}))
			t.Cleanup(srv.Close)

			client, err := NewGoogleClient("secret-key",
				WithBaseURL(srv.URL),
				WithChatModel(rawModel),
				WithHTTPClient(srv.Client()),
			)
			if err != nil {
				t.Fatalf("NewGoogleClient(WithChatModel(%q)) err = %v", rawModel, err)
			}
			if client.ChatEnabled() {
				t.Fatalf("ChatEnabled() = true, want false for %q", rawModel)
			}
			if client.ChatModel() != "" {
				t.Fatalf("ChatModel() = %q, want empty", client.ChatModel())
			}

			line, err := client.GenerateBanter(t.Context(), BanterContext{
				BotUsername: "QKMJ0",
				Trigger:     BanterTriggerHandWon,
				RoundWind:   rules.WindEast,
			})
			if err != nil || line != "" {
				t.Fatalf("GenerateBanter() = (%q, %v), want (\"\", nil)", line, err)
			}
			if got := chatCalls.Load(); got != 0 {
				t.Fatalf("chat HTTP calls = %d, want 0", got)
			}

			opt1 := CandidateOption{Key: "discard_w1", Label: "打一萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan1}}
			opt2 := CandidateOption{Key: "discard_w2", Label: "打二萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan2}}
			act, err := client.Decide(t.Context(), DecisionRequest{
				Kind:       DecisionDiscard,
				PromptText: "test",
				Options:    []CandidateOption{opt1, opt2},
			})
			if err != nil || act != opt2.Action {
				t.Fatalf("Decide() = (%+v, %v), want %+v", act, err, opt2.Action)
			}
			if got := decisionCalls.Load(); got != 1 {
				t.Fatalf("decision HTTP calls = %d, want 1", got)
			}
		})
	}
}

func TestGoogleClient_DecisionModelAndInputSeparator(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		opts      []GoogleOption
		prompt    string
		wantModel string
		wantInput string
	}{
		{
			name:      "default model appends trailing newline to non-empty prompt",
			prompt:    "台灣16張麻將｜東風圈\n任務：出牌",
			wantModel: "gemini-decision-2",
			wantInput: "台灣16張麻將｜東風圈\n任務：出牌\n",
		},
		{
			name:      "override model preserves existing trailing newline without duplicating",
			opts:      []GoogleOption{WithDecisionModel("gemini-decision-1")},
			prompt:    "台灣16張麻將｜東風圈\n任務：出牌\n",
			wantModel: "gemini-decision-1",
			wantInput: "台灣16張麻將｜東風圈\n任務：出牌\n",
		},
		{
			name:      "empty prompt stays empty",
			prompt:    "",
			wantModel: "gemini-decision-2",
			wantInput: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			type captured struct {
				Model string
				Input string
			}
			ch := make(chan captured, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model string `json:"model"`
					Input string `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				ch <- captured{Model: body.Model, Input: body.Input}
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(`{"answers":{"move":{"type":"choice","choice":"discard_w1","confidence":0.9}}}`)); err != nil {
					t.Errorf("write response: %v", err)
				}
			}))
			defer srv.Close()

			allOpts := append([]GoogleOption{WithBaseURL(srv.URL), WithHTTPClient(srv.Client())}, tc.opts...)
			client, err := NewGoogleClient("test-key", allOpts...)
			if err != nil {
				t.Fatalf("NewGoogleClient() err = %v", err)
			}
			if client.DecisionModel() != tc.wantModel {
				t.Fatalf("DecisionModel() = %q, want %q", client.DecisionModel(), tc.wantModel)
			}

			_, err = client.Decide(t.Context(), DecisionRequest{
				Kind:       DecisionDiscard,
				Seat:       rules.Seat1,
				PromptText: tc.prompt,
				Options: []CandidateOption{
					{Key: "discard_w1", Label: "打一萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan1}},
					{Key: "discard_w2", Label: "打二萬", Action: rules.PlayerAction{Seat: rules.Seat1, Kind: rules.ActionDiscard, Tile: rules.Wan2}},
				},
			})
			if err != nil {
				t.Fatalf("Decide() err = %v", err)
			}

			got := <-ch
			if got.Model != tc.wantModel {
				t.Fatalf("request model = %q, want %q", got.Model, tc.wantModel)
			}
			if got.Input != tc.wantInput {
				t.Fatalf("request input = %q, want %q", got.Input, tc.wantInput)
			}
		})
	}
}
