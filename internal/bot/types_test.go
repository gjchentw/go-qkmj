package bot

import (
	"errors"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestErrorsAndConstants(t *testing.T) {
	t.Parallel()

	if AINotConfiguredMessage != "目前未配置 AI 功能" {
		t.Fatalf("AINotConfiguredMessage = %q, want %q", AINotConfiguredMessage, "目前未配置 AI 功能")
	}
	sentinels := []error{
		ErrAINotConfigured,
		ErrNoAvailableBot,
		ErrInvalidConfig,
		ErrEmptyOptions,
	}
	for i, err := range sentinels {
		if err == nil {
			t.Fatalf("sentinel[%d] is nil", i)
		}
		for j := i + 1; j < len(sentinels); j++ {
			if errors.Is(err, sentinels[j]) {
				t.Fatalf("sentinels %d and %d must be distinct", i, j)
			}
		}
	}
}

func TestTableChatSubmitterContract(t *testing.T) {
	t.Parallel()

	var _ table.ChatSubmitter = (*table.Table)(nil)
}

func TestDecisionKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		kind      DecisionKind
		wantValid bool
		wantStr   string
	}{
		{name: "unknown zero value", kind: DecisionUnknown, wantValid: false, wantStr: "unknown"},
		{name: "discard", kind: DecisionDiscard, wantValid: true, wantStr: "discard"},
		{name: "self declare", kind: DecisionSelfDeclare, wantValid: true, wantStr: "self_declare"},
		{name: "claim", kind: DecisionClaim, wantValid: true, wantStr: "claim"},
		{name: "chow choice", kind: DecisionChowChoice, wantValid: true, wantStr: "chow_choice"},
		{name: "out of range", kind: DecisionKind(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.kind.Valid(); got != tt.wantValid {
				t.Fatalf("Valid() = %v, want %v", got, tt.wantValid)
			}
			if got := tt.kind.String(); got != tt.wantStr {
				t.Fatalf("String() = %q, want %q", got, tt.wantStr)
			}
		})
	}
}

func TestBanterTriggerKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		kind      BanterTriggerKind
		wantValid bool
		wantStr   string
	}{
		{name: "unknown zero value", kind: BanterTriggerUnknown, wantValid: false, wantStr: "unknown"},
		{name: "match start", kind: BanterTriggerMatchStart, wantValid: true, wantStr: "match_start"},
		{name: "meld stolen", kind: BanterTriggerMeldStolen, wantValid: true, wantStr: "meld_stolen"},
		{name: "opponent riichi", kind: BanterTriggerOpponentRiichi, wantValid: true, wantStr: "opponent_riichi"},
		{name: "self riichi", kind: BanterTriggerSelfRiichi, wantValid: true, wantStr: "self_riichi"},
		{name: "hand won", kind: BanterTriggerHandWon, wantValid: true, wantStr: "hand_won"},
		{name: "hand dealt in", kind: BanterTriggerHandDealtIn, wantValid: true, wantStr: "hand_dealt_in"},
		{name: "hand lost", kind: BanterTriggerHandLost, wantValid: true, wantStr: "hand_lost"},
		{name: "hand draw", kind: BanterTriggerHandDraw, wantValid: true, wantStr: "hand_draw"},
		{name: "human chat", kind: BanterTriggerHumanChat, wantValid: true, wantStr: "human_chat"},
		{name: "bot chat", kind: BanterTriggerBotChat, wantValid: true, wantStr: "bot_chat"},
		{name: "self meld", kind: BanterTriggerSelfMeld, wantValid: true, wantStr: "self_meld"},
		{name: "draw swing", kind: BanterTriggerDrawSwing, wantValid: true, wantStr: "draw_swing"},
		{name: "out of range", kind: BanterTriggerKind(99), wantValid: false, wantStr: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.kind.Valid(); got != tt.wantValid {
				t.Fatalf("Valid() = %v, want %v", got, tt.wantValid)
			}
			if got := tt.kind.String(); got != tt.wantStr {
				t.Fatalf("String() = %q, want %q", got, tt.wantStr)
			}
		})
	}
}

func TestCandidateOptionValidate(t *testing.T) {
	t.Parallel()

	validAction := rules.PlayerAction{
		Seat: rules.Seat1,
		Kind: rules.ActionDiscard,
		Tile: rules.Wan1,
	}

	tests := []struct {
		name    string
		opt     CandidateOption
		wantErr error
	}{
		{
			name: "valid option",
			opt: CandidateOption{
				Key:    "discard_w1",
				Label:  "打出一萬",
				Action: validAction,
			},
		},
		{
			name: "empty key",
			opt: CandidateOption{
				Key:    "",
				Label:  "打出一萬",
				Action: validAction,
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "invalid key characters",
			opt: CandidateOption{
				Key:    "discard w1!",
				Label:  "打出一萬",
				Action: validAction,
			},
			wantErr: ErrInvalidConfig,
		},
		{
			name: "invalid action",
			opt: CandidateOption{
				Key:    "discard_bad",
				Label:  "無效動作",
				Action: rules.PlayerAction{},
			},
			wantErr: rules.ErrInvalidAction,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.opt.Validate()
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
