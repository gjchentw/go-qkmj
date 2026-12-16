package bot

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

const (
	// lateGameDrawableThreshold marks the final ~6 turns of a hand where speed overrides big-hand ambition.
	lateGameDrawableThreshold = 24
	// bigHandFanThreshold defines the minimum fan value that qualifies as a high-fan route.
	bigHandFanThreshold = 4
)

// FanEstimate summarizes exact tenpai scoring or construction-phase high-fan potential for a candidate hand.
type FanEstimate struct {
	MinFan    int
	MaxFan    int
	Potential int
	Labels    []string
	IsBigHand bool
}

// FormatTenpaiHint formats exact tenpai fan range and top fan labels for Decision AI criteria hints.
func (f FanEstimate) FormatTenpaiHint() string {
	if f.MaxFan <= 0 && len(f.Labels) == 0 {
		return ""
	}
	var rangeStr string
	if f.MinFan == f.MaxFan {
		rangeStr = fmt.Sprintf("預估%d台", f.MaxFan)
	} else {
		rangeStr = fmt.Sprintf("預估%d-%d台", f.MinFan, f.MaxFan)
	}
	if len(f.Labels) == 0 {
		return rangeStr
	}
	return fmt.Sprintf("%s(%s)", rangeStr, strings.Join(f.Labels, "/"))
}

// FormatPotentialHint formats construction-phase high-fan potential for Decision AI criteria hints.
func (f FanEstimate) FormatPotentialHint() string {
	if f.Potential <= 0 || len(f.Labels) == 0 {
		return ""
	}
	return fmt.Sprintf("潛力%s%d台", strings.Join(f.Labels, "/"), f.Potential)
}

// isFirstRoundUnbroken reports whether no meld has been declared on the table and view.Seat has not discarded yet.
func isFirstRoundUnbroken(view BoardView) bool {
	if len(view.OwnMelds) > 0 {
		return false
	}
	for _, melds := range view.PublicMelds {
		if len(melds) > 0 {
			return false
		}
	}
	if view.Seat.Valid() {
		for _, rec := range view.River {
			if rec.Seat == view.Seat {
				return false
			}
		}
	}
	return true
}

// isEarlyMidGame reports whether sufficient drawable wall remains to pursue high-fan routes.
// An unspecified 0 DrawableRemaining (minimal unit-test fixtures) defaults to early/mid game.
func isEarlyMidGame(view BoardView) bool {
	return view.DrawableRemaining == 0 || view.DrawableRemaining > lateGameDrawableThreshold
}

// EvaluateTenpaiFan uses rules.Score to compute exact min/max fan values and representative fan labels
// across all winning waits for a tenpai concealed hand (16 - 3*len(OwnMelds) tiles).
func EvaluateTenpaiFan(view BoardView, concealed []rules.Tile, declareRiichi bool) FanEstimate {
	var counts [rules.NonFlowerMax + 1]int
	for _, t := range concealed {
		if t >= rules.Wan1 && t <= rules.NonFlowerMax {
			counts[t]++
		}
	}
	melds := ownMeldsToRules(view.OwnMelds)
	waits := collectTenpaiWaits(concealed, melds, &counts, view.VisibleCounts)
	if len(waits) == 0 {
		return FanEstimate{}
	}

	baseCtx := buildSafeScoreContext(view, concealed, melds, declareRiichi)
	minFan := -1
	maxFan := 0
	topLabels := make(map[string]int, 8)

	for _, w := range waits {
		baseCtx.WinTile = w
		for _, wk := range [2]rules.WinKind{rules.WinDiscard, rules.WinSelfDraw} {
			ctx := baseCtx
			ctx.WinKind = wk
			if wk == rules.WinSelfDraw {
				ctx.Payer = rules.SeatUnknown
			}
			res, err := rules.Score(ctx)
			if err != nil {
				continue
			}
			if minFan < 0 || res.TotalFan < minFan {
				minFan = res.TotalFan
			}
			if res.TotalFan > maxFan {
				maxFan = res.TotalFan
			}
			recordRepresentativeFans(topLabels, res.Fans)
		}
	}
	if minFan < 0 {
		return FanEstimate{}
	}

	labels := pickTopFanLabels(topLabels, 2)
	potential := (minFan + maxFan + 1) / 2
	return FanEstimate{
		MinFan:    minFan,
		MaxFan:    maxFan,
		Potential: potential,
		Labels:    labels,
		IsBigHand: minFan >= bigHandFanThreshold || maxFan >= 6,
	}
}

func collectTenpaiWaits(
	concealed []rules.Tile,
	melds []rules.Meld,
	counts *[rules.NonFlowerMax + 1]int,
	visible [rules.NonFlowerMax + 1]int,
) []rules.Tile {
	visibleWaits := make([]rules.Tile, 0, 6)
	allWaits := make([]rules.Tile, 0, 6)
	for w := rules.Wan1; w <= rules.NonFlowerMax; w++ {
		if !drawCanConnect(counts, w) {
			continue
		}
		if len(rules.Decompose(concealed, melds, w)) == 0 {
			continue
		}
		allWaits = append(allWaits, w)
		if 4-max(visible[w], counts[w]) > 0 {
			visibleWaits = append(visibleWaits, w)
		}
	}
	if len(visibleWaits) > 0 {
		return visibleWaits
	}
	return allWaits
}

func buildSafeScoreContext(view BoardView, concealed []rules.Tile, melds []rules.Meld, declareRiichi bool) rules.ScoreContext {
	winner := view.Seat
	if !winner.Valid() {
		winner = rules.Seat1
	}
	dealer := view.Dealer
	if !dealer.Valid() {
		dealer = winner.Prev()
	}
	roundWind := view.RoundWind
	if !roundWind.Valid() {
		roundWind = rules.WindEast
	}
	seatWind := view.SeatWind
	if !seatWind.Valid() {
		seatWind = rules.WindSouth
	}
	concealedOnly := isConcealedOwnMelds(view.OwnMelds)
	isRiichi := (view.SelfRiichi || declareRiichi) && concealedOnly
	isTianTing := declareRiichi && concealedOnly && isFirstRoundUnbroken(view)

	return rules.ScoreContext{
		Concealed:    concealed,
		Melds:        melds,
		Flowers:      validFlowersOnly(view.OwnFlowers),
		Winner:       winner,
		Payer:        winner.Next(),
		Dealer:       dealer,
		DealerStreak: max(0, view.DealerStreak),
		RoundWind:    roundWind,
		SeatWind:     seatWind,
		IsRiichi:     isRiichi,
		IsTianTing:   isTianTing,
		Base:         rules.DefaultBase,
		PerFan:       rules.DefaultPerFan,
	}
}

func validFlowersOnly(flowers []rules.Tile) []rules.Tile {
	if len(flowers) == 0 {
		return nil
	}
	var seen [rules.TileMax + 1]bool
	out := make([]rules.Tile, 0, len(flowers))
	for _, f := range flowers {
		if f.IsFlower() && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

func recordRepresentativeFans(dst map[string]int, fans []rules.Fan) {
	for _, f := range fans {
		if f.Name == "" || f.Points <= 0 {
			continue
		}
		priority := f.Points*10 + fanLabelPriorityOffset(f.ID)
		if priority > dst[f.Name] {
			dst[f.Name] = priority
		}
	}
}

func fanLabelPriorityOffset(id rules.FanID) int {
	switch id {
	case rules.FanTianTing, rules.FanFullFlush, rules.FanHalfFlush, rules.FanAllTriplets,
		rules.FanBigThreeDragons, rules.FanSmallThreeDragons, rules.FanBigFourWinds, rules.FanSmallFourWinds,
		rules.FanAllHonors, rules.FanPureTerminals, rules.FanMixedTerminals,
		rules.FanFiveConcealedTriplets, rules.FanFourConcealedTriplets, rules.FanThreeConcealedTriplets,
		rules.FanPureOutsideHand, rules.FanMixedOutsideHand, rules.FanPureStraight, rules.FanThreeSuitedSequences,
		rules.FanThreeSuitedTriplets, rules.FanPingHu:
		return 50
	case rules.FanDealer, rules.FanDealerStreak, rules.FanConcealed, rules.FanSelfDraw:
		return -5
	default:
		return 0
	}
}

func pickTopFanLabels(scores map[string]int, limit int) []string {
	type item struct {
		name  string
		score int
	}
	items := make([]item, 0, len(scores))
	for name, sc := range scores {
		items = append(items, item{name: name, score: sc})
	}
	slices.SortFunc(items, func(a, b item) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.name, b.name)
	})
	n := min(limit, len(items))
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, items[i].name)
	}
	return out
}

type handShapeStats struct {
	allCounts         [rules.NonFlowerMax + 1]int
	concealedCounts   [rules.NonFlowerMax + 1]int
	suitCounts        [3]int // 0: Wan, 1: Suo, 2: Tong
	meldSuits         [3]bool
	meldHasHonor      bool
	hasOpenChow       bool
	hasOpenMeld       bool
	honorCount        int
	terminalOrHonor   int
	concealedTriplets int
	totalTriplets     int
	pairs             int
	dragonTriplets    int
	dragonPairs       int
	windTriplets      int
	windPairs         int
	valueHonorFan     int
}

type routeScore struct {
	label   string
	points  int
	bigHand bool
}

// EvaluateHandPotential estimates construction-phase Taiwan 16-tile high-fan routes
// (Full/Half Flush, All Triplets, Concealed Triplets, Dragons/Winds, Straight, All Simples)
// using only visible hand + own melds information.
func EvaluateHandPotential(view BoardView, concealed []rules.Tile, melds []rules.PublicMeld) FanEstimate {
	st := collectHandShapeStats(view, concealed, melds)
	routes := collectPotentialRoutes(st, len(concealed)+3*len(melds))
	if len(routes) == 0 {
		return FanEstimate{}
	}
	return summarizePotentialRoutes(routes)
}

func collectPotentialRoutes(st handShapeStats, tileTotal int) []routeScore {
	routes := make([]routeScore, 0, 5)
	if r, ok := evalFlushRoute(st); ok {
		routes = append(routes, r)
	}
	if r, ok := evalDragonWindRoute(st); ok {
		routes = append(routes, r)
	}
	if !st.hasOpenChow && st.totalTriplets >= 2 && st.totalTriplets+st.pairs >= 5 {
		routes = append(routes, routeScore{label: "碰碰胡", points: 4, bigHand: true})
	}
	if r, ok := evalConcealedTripletsRoute(st); ok {
		routes = append(routes, r)
	}
	if hasPureStraightPotential(&st.allCounts) {
		pts := 2
		if st.hasOpenMeld {
			pts = 1
		}
		routes = append(routes, routeScore{label: "一條龍", points: pts})
	}
	if st.terminalOrHonor == 0 && tileTotal >= 12 {
		routes = append(routes, routeScore{label: "斷么", points: 1})
	}
	return routes
}

func evalConcealedTripletsRoute(st handShapeStats) (routeScore, bool) {
	if st.concealedTriplets >= 4 {
		return routeScore{label: "四暗刻", points: 6, bigHand: true}, true
	}
	if st.concealedTriplets == 3 {
		return routeScore{label: "三暗刻", points: 3, bigHand: true}, true
	}
	return routeScore{}, false
}

func summarizePotentialRoutes(routes []routeScore) FanEstimate {
	slices.SortFunc(routes, func(a, b routeScore) int {
		if a.points != b.points {
			return b.points - a.points
		}
		return strings.Compare(a.label, b.label)
	})

	potential := 0
	isBig := false
	labels := make([]string, 0, min(2, len(routes)))
	for i, r := range routes {
		if i < 2 {
			labels = append(labels, r.label)
		}
		potential += r.points
		if r.bigHand {
			isBig = true
		}
	}
	if potential >= bigHandFanThreshold {
		isBig = true
	}
	return FanEstimate{
		MaxFan:    potential,
		Potential: potential,
		Labels:    labels,
		IsBigHand: isBig,
	}
}

func dominantSuit(st handShapeStats) (bestCount int, hasOtherSuitMeld bool) {
	bestIdx := 0
	for i := 1; i < len(st.suitCounts); i++ {
		if st.suitCounts[i] > st.suitCounts[bestIdx] {
			bestIdx = i
		}
	}
	for i := range st.meldSuits {
		if i != bestIdx && st.meldSuits[i] {
			hasOtherSuitMeld = true
		}
	}
	return st.suitCounts[bestIdx], hasOtherSuitMeld
}

func hasAnyNumberedMeld(meldSuits [3]bool) bool {
	return meldSuits[0] || meldSuits[1] || meldSuits[2]
}

func evalFlushRoute(st handShapeStats) (routeScore, bool) {
	if st.honorCount >= 11 && !hasAnyNumberedMeld(st.meldSuits) {
		return routeScore{label: "字一色", points: 8, bigHand: true}, true
	}
	bestSuitCount, otherSuitMeld := dominantSuit(st)
	if otherSuitMeld {
		return routeScore{}, false
	}
	if bestSuitCount >= 11 && !st.meldHasHonor {
		return routeScore{label: "清一色", points: 8, bigHand: true}, true
	}
	if bestSuitCount+st.honorCount >= 13 && st.honorCount >= 2 {
		return routeScore{label: "混一色", points: 4, bigHand: true}, true
	}
	return routeScore{}, false
}

func evalDragonWindRoute(st handShapeStats) (routeScore, bool) {
	switch {
	case st.dragonTriplets >= 3:
		return routeScore{label: "大三元", points: 8, bigHand: true}, true
	case st.dragonTriplets == 2 && st.dragonPairs >= 1:
		return routeScore{label: "小三元", points: 5, bigHand: true}, true
	case st.windTriplets >= 4:
		return routeScore{label: "大四喜", points: 16, bigHand: true}, true
	case st.windTriplets == 3 && st.windPairs >= 1:
		return routeScore{label: "小四喜", points: 8, bigHand: true}, true
	case st.valueHonorFan > 0:
		return routeScore{label: "役牌", points: st.valueHonorFan, bigHand: false}, true
	default:
		return routeScore{}, false
	}
}

func collectHandShapeStats(view BoardView, concealed []rules.Tile, melds []rules.PublicMeld) handShapeStats {
	var st handShapeStats
	for _, t := range concealed {
		if t < rules.Wan1 || t > rules.NonFlowerMax {
			continue
		}
		st.concealedCounts[t]++
		st.allCounts[t]++
		addTileShapeCount(&st, t, false)
	}
	for _, m := range melds {
		if m.Kind.BreaksConcealed() {
			st.hasOpenMeld = true
		}
		if m.Kind == rules.MeldChow {
			st.hasOpenChow = true
		}
		if m.Kind == rules.MeldConcealedKong {
			st.concealedTriplets++
		}
		if m.Kind == rules.MeldPong || m.Kind.IsKong() {
			st.totalTriplets++
		}
		limit := min(3, len(m.Tiles))
		for i := range limit {
			t := m.Tiles[i]
			if t < rules.Wan1 || t > rules.NonFlowerMax {
				continue
			}
			st.allCounts[t]++
			addTileShapeCount(&st, t, true)
		}
	}
	summarizeTripletsAndHonors(&st, view)
	return st
}

func addTileShapeCount(st *handShapeStats, t rules.Tile, fromMeld bool) {
	if t.IsTerminal() || t.IsHonor() {
		st.terminalOrHonor++
	}
	switch t.Suit() {
	case rules.SuitWan:
		st.suitCounts[0]++
		if fromMeld {
			st.meldSuits[0] = true
		}
	case rules.SuitSuo:
		st.suitCounts[1]++
		if fromMeld {
			st.meldSuits[1] = true
		}
	case rules.SuitTong:
		st.suitCounts[2]++
		if fromMeld {
			st.meldSuits[2] = true
		}
	case rules.SuitWind, rules.SuitDragon:
		st.honorCount++
		if fromMeld {
			st.meldHasHonor = true
		}
	case rules.SuitFlower, rules.SuitUnknown:
	}
}

func summarizeTripletsAndHonors(st *handShapeStats, view BoardView) {
	for t := rules.Wan1; t <= rules.NonFlowerMax; t++ {
		if st.concealedCounts[t] >= 3 {
			st.concealedTriplets++
			st.totalTriplets++
		} else if st.concealedCounts[t] == 2 {
			st.pairs++
		}
	}
	for _, d := range [3]rules.Tile{rules.RedDragon, rules.GreenDragon, rules.WhiteDragon} {
		if st.allCounts[d] >= 3 {
			st.dragonTriplets++
			st.valueHonorFan++
		} else if st.allCounts[d] == 2 {
			st.dragonPairs++
		}
	}
	for _, w := range [4]rules.Tile{rules.EastWind, rules.SouthWind, rules.WestWind, rules.NorthWind} {
		if st.allCounts[w] >= 3 {
			st.windTriplets++
			st.valueHonorFan += windHonorFanValue(w, view.RoundWind, view.SeatWind)
		} else if st.allCounts[w] == 2 {
			st.windPairs++
		}
	}
}

func windHonorFanValue(tile rules.Tile, roundWind, seatWind rules.Wind) int {
	w := tile.WindValue()
	if !w.Valid() {
		return 0
	}
	fan := 0
	if w == roundWind {
		fan++
	}
	if w == seatWind {
		fan++
	}
	return fan
}

func hasPureStraightPotential(counts *[rules.NonFlowerMax + 1]int) bool {
	for _, base := range [3]rules.Tile{rules.Wan1, rules.Suo1, rules.Tong1} {
		present := 0
		for i := range 9 {
			if counts[base+rules.Tile(i)] > 0 {
				present++
			}
		}
		if present >= 8 {
			return true
		}
	}
	return false
}
