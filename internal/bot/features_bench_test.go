package bot

import (
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// heavySuitView returns a 17-tile concealed hand concentrated in a single suit,
// which is the worst case for per-suit group/taatsu decomposition search.
func heavySuitView() BoardView {
	concealed := []rules.Tile{
		rules.Wan1, rules.Wan1, rules.Wan2, rules.Wan2, rules.Wan3, rules.Wan3,
		rules.Wan4, rules.Wan4, rules.Wan5, rules.Wan5, rules.Wan6, rules.Wan6,
		rules.Wan7, rules.Wan8, rules.Wan9, rules.Wan9, rules.Tong5,
	}
	return BoardView{Seat: rules.Seat1, Concealed: concealed, LastDrawn: rules.Tong5}
}

func BenchmarkEvaluateDiscard_HeavySuit(b *testing.B) {
	view := heavySuitView()
	for b.Loop() {
		_ = EvaluateDiscard(view, rules.Wan5)
	}
}

func BenchmarkBuildDiscardRequest_HeavySuit(b *testing.B) {
	view := heavySuitView()
	for b.Loop() {
		_ = BuildDiscardRequest(view, true)
	}
}
