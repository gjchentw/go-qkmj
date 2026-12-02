package bot

import (
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestShanten16(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		concealed []rules.Tile
		meldCount int
		want      int
	}{
		{
			name: "winning 17-tile hand with 0 melds",
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Tong5, rules.Tong6, rules.Tong7,
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.EastWind, rules.EastWind,
			},
			meldCount: 0,
			want:      -1,
		},
		{
			name: "tenpai 16-tile hand two-sided wait",
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Tong5, rules.Tong6,
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.EastWind, rules.EastWind,
			},
			meldCount: 0,
			want:      0,
		},
		{
			name: "tenpai 16-tile hand single pair wait",
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Suo2, rules.Suo3, rules.Suo4,
				rules.Tong5, rules.Tong6, rules.Tong7,
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.EastWind,
			},
			meldCount: 0,
			want:      0,
		},
		{
			name: "1-shanten 16-tile hand",
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Wan4, rules.Wan5, rules.Wan6,
				rules.Suo2, rules.Suo3,
				rules.Tong5, rules.Tong6,
				rules.RedDragon, rules.RedDragon, rules.RedDragon,
				rules.EastWind, rules.EastWind,
				rules.WhiteDragon,
			},
			meldCount: 0,
			want:      1,
		},
		{
			name: "tenpai with 3 melds (7 concealed tiles)",
			concealed: []rules.Tile{
				rules.Wan1, rules.Wan2, rules.Wan3,
				rules.Suo4, rules.Suo5,
				rules.EastWind, rules.EastWind,
			},
			meldCount: 3,
			want:      0,
		},
		{
			name:      "tenpai with 5 melds (1 concealed tile)",
			concealed: []rules.Tile{rules.GreenDragon},
			meldCount: 5,
			want:      0,
		},
		{
			name:      "winning with 5 melds (2 concealed tiles)",
			concealed: []rules.Tile{rules.GreenDragon, rules.GreenDragon},
			meldCount: 5,
			want:      -1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Shanten16(tt.concealed, tt.meldCount); got != tt.want {
				t.Fatalf("Shanten16() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestEvaluateDiscardFeatures_UkeireAndDanger(t *testing.T) {
	t.Parallel()

	// 17-tile hand where discarding WhiteDragon leaves a tenpai hand waiting on Tong4 & Tong7 (8 visible tiles).
	hand := []rules.Tile{
		rules.Wan1, rules.Wan2, rules.Wan3,
		rules.Wan4, rules.Wan5, rules.Wan6,
		rules.Suo2, rules.Suo3, rules.Suo4,
		rules.Tong5, rules.Tong6,
		rules.RedDragon, rules.RedDragon, rules.RedDragon,
		rules.EastWind, rules.EastWind,
		rules.WhiteDragon,
	}

	var visible [rules.NonFlowerMax + 1]int
	for _, tile := range hand {
		visible[tile]++
	}
	// Mark 1 Tong4 already discarded by Seat1 (Riichi opponent) -> 3 Tong4 + 4 Tong7 = 7 ukeire tiles left!
	visible[rules.Tong4]++
	visible[rules.WhiteDragon]++

	view := BoardView{
		Seat:              rules.Seat2,
		RoundWind:         rules.WindEast,
		SeatWind:          rules.WindSouth,
		DrawableRemaining: 24,
		Concealed:         hand,
		OpponentRiichi:    map[rules.Seat]bool{rules.Seat1: true},
		River: []rules.DiscardRecord{
			{Seat: rules.Seat1, Tile: rules.Tong4},
			{Seat: rules.Seat1, Tile: rules.WhiteDragon},
		},
		VisibleCounts: visible,
	}

	fWhite := EvaluateDiscard(view, rules.WhiteDragon)
	if fWhite.ShantenAfter != 0 {
		t.Fatalf("WhiteDragon ShantenAfter = %d, want 0", fWhite.ShantenAfter)
	}
	if fWhite.Ukeire != 7 {
		t.Fatalf("WhiteDragon Ukeire = %d, want 7 (3 Tong4 + 4 Tong7)", fWhite.Ukeire)
	}
	if !fWhite.IsGenbutsu {
		t.Fatal("expected WhiteDragon to be marked Genbutsu against Seat1 riichi")
	}

	// Discarding Tong5 breaks tenpai (worse shanten) and is middle tile against Riichi (higher danger).
	fTong5 := EvaluateDiscard(view, rules.Tong5)
	if fTong5.ShantenAfter <= fWhite.ShantenAfter {
		t.Fatalf("expected Tong5 shanten (%d) > WhiteDragon shanten (%d)", fTong5.ShantenAfter, fWhite.ShantenAfter)
	}
	if fTong5.DangerScore <= fWhite.DangerScore {
		t.Fatalf("expected Tong5 danger (%d) > WhiteDragon genbutsu danger (%d)", fTong5.DangerScore, fWhite.DangerScore)
	}

	hint := fWhite.FormatHint()
	if !strings.Contains(hint, "聽牌") || !strings.Contains(hint, "7") || !strings.Contains(hint, "現物") {
		t.Fatalf("unexpected hint format: %q", hint)
	}
}

func bruteForceSuitBestTaatsu(suit [9]int) [6]int {
	var best [6]int
	for i := range best {
		best[i] = -1
	}
	var searchGroups func(s *[9]int, idx, groups int)
	var countTaatsu func(s *[9]int, idx int) int
	countTaatsu = func(s *[9]int, idx int) int {
		for idx < 9 && s[idx] == 0 {
			idx++
		}
		if idx >= 9 {
			return 0
		}
		res := countTaatsu(s, idx+1)
		if s[idx] >= 2 {
			s[idx] -= 2
			res = max(res, 1+countTaatsu(s, idx))
			s[idx] += 2
		}
		if idx <= 7 && s[idx] > 0 && s[idx+1] > 0 {
			s[idx]--
			s[idx+1]--
			res = max(res, 1+countTaatsu(s, idx))
			s[idx]++
			s[idx+1]++
		}
		if idx <= 6 && s[idx] > 0 && s[idx+2] > 0 {
			s[idx]--
			s[idx+2]--
			res = max(res, 1+countTaatsu(s, idx))
			s[idx]++
			s[idx+2]++
		}
		return res
	}
	searchGroups = func(s *[9]int, idx, groups int) {
		for idx < 9 && s[idx] == 0 {
			idx++
		}
		if idx >= 9 {
			g := min(groups, 5)
			if t := countTaatsu(s, 0); t > best[g] {
				best[g] = t
			}
			return
		}
		if s[idx] >= 3 {
			s[idx] -= 3
			searchGroups(s, idx, groups+1)
			s[idx] += 3
		}
		if idx <= 6 && s[idx] > 0 && s[idx+1] > 0 && s[idx+2] > 0 {
			s[idx]--
			s[idx+1]--
			s[idx+2]--
			searchGroups(s, idx, groups+1)
			s[idx]++
			s[idx+1]++
			s[idx+2]++
		}
		searchGroups(s, idx+1, groups)
	}
	searchGroups(&suit, 0, 0)
	return best
}

func TestSuitBestTaatsuDP_MatchesBruteForceReference(t *testing.T) {
	t.Parallel()

	cases := [][9]int{
		{0, 0, 0, 0, 0, 0, 0, 0, 0},
		{4, 0, 0, 0, 0, 0, 0, 0, 4},
		{1, 1, 1, 1, 1, 1, 1, 1, 1},
		{3, 1, 1, 1, 1, 1, 1, 1, 3},
		{2, 2, 2, 2, 2, 2, 0, 0, 0},
		{1, 2, 3, 2, 1, 0, 2, 2, 2},
		{0, 1, 2, 2, 1, 0, 1, 0, 1},
		{4, 4, 4, 0, 0, 0, 0, 0, 0},
	}
	for _, suit := range cases {
		s := suit
		got := suitBestTaatsuDP(&s)
		want := bruteForceSuitBestTaatsu(suit)
		if got != want {
			t.Fatalf("suit=%v: DP=%v, bruteForce=%v", suit, got, want)
		}
	}
}
