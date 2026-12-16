package bot

import (
	"fmt"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// DiscardFeature captures exact local Taiwan 16-tile metrics for discarding one tile.
type DiscardFeature struct {
	Tile          rules.Tile
	ShantenBefore int
	ShantenAfter  int
	Ukeire        int
	DangerScore   int
	IsGenbutsu    bool
	Fan           FanEstimate
}

// FormatHint formats the local feature metrics as a compact Traditional Chinese hint
// suitable for Decision AI candidate criteria descriptions.
func (f DiscardFeature) FormatHint() string {
	shantenLabel := fmt.Sprintf("向聽%d", f.ShantenAfter)
	switch {
	case f.ShantenAfter < 0:
		shantenLabel = "已胡"
	case f.ShantenAfter == 0:
		shantenLabel = "聽牌"
	}

	safetyLabel := "安全中"
	switch {
	case f.IsGenbutsu:
		safetyLabel = "安全高(現物)"
	case f.DangerScore <= 15:
		safetyLabel = "安全高"
	case f.DangerScore >= 60:
		safetyLabel = "危險高"
	}

	var fanHint string
	if f.ShantenAfter == 0 {
		fanHint = f.Fan.FormatTenpaiHint()
	} else if f.ShantenAfter > 0 {
		fanHint = f.Fan.FormatPotentialHint()
	}
	if fanHint != "" {
		return fmt.Sprintf("%s, 有效進張%d張, %s, %s", shantenLabel, f.Ukeire, fanHint, safetyLabel)
	}
	return fmt.Sprintf("%s, 有效進張%d張, %s", shantenLabel, f.Ukeire, safetyLabel)
}

// Shanten16 computes the exact standard Taiwan 16-tile Mahjong shanten number
// (5 groups + 1 pair; -1 = winning, 0 = tenpai, >=1 = tiles away from tenpai).
func Shanten16(concealed []rules.Tile, meldCount int) int {
	var counts [rules.NonFlowerMax + 1]int
	for _, t := range concealed {
		if t >= rules.Wan1 && t <= rules.NonFlowerMax {
			counts[t]++
		}
	}
	return shantenFromCounts(&counts, max(0, 5-meldCount))
}

type suitTables struct {
	noPair   [6]int
	withPair [6]int
	hasPair  bool
}

func shantenFromCounts(counts *[rules.NonFlowerMax + 1]int, needGroups int) int {
	if needGroups < 0 {
		needGroups = 0
	}
	wan := computeSuitTables(counts, rules.Wan1)
	suo := computeSuitTables(counts, rules.Suo1)
	tong := computeSuitTables(counts, rules.Tong1)
	return shantenFromTables(counts, needGroups, &wan, &suo, &tong)
}

func shantenFromTables(counts *[rules.NonFlowerMax + 1]int, needGroups int, wan, suo, tong *suitTables) int {
	if needGroups == 0 {
		for t := rules.Wan1; t <= rules.NonFlowerMax; t++ {
			if counts[t] >= 2 {
				return -1
			}
		}
		return 0
	}

	hGroups, hTaatsu := honorGroupsAndTaatsu(counts)
	bestScore := combineMeldScore(&wan.noPair, &suo.noPair, &tong.noPair, hGroups, hTaatsu, needGroups)

	if wan.hasPair {
		bestScore = max(bestScore, combineMeldScore(&wan.withPair, &suo.noPair, &tong.noPair, hGroups, hTaatsu, needGroups)+1)
	}
	if suo.hasPair {
		bestScore = max(bestScore, combineMeldScore(&wan.noPair, &suo.withPair, &tong.noPair, hGroups, hTaatsu, needGroups)+1)
	}
	if tong.hasPair {
		bestScore = max(bestScore, combineMeldScore(&wan.noPair, &suo.noPair, &tong.withPair, hGroups, hTaatsu, needGroups)+1)
	}
	for t := rules.EastWind; t <= rules.NonFlowerMax; t++ {
		if counts[t] < 2 {
			continue
		}
		counts[t] -= 2
		hg, ht := honorGroupsAndTaatsu(counts)
		counts[t] += 2
		bestScore = max(bestScore, combineMeldScore(&wan.noPair, &suo.noPair, &tong.noPair, hg, ht, needGroups)+1)
	}
	return 2*needGroups - bestScore
}

func computeSuitTables(counts *[rules.NonFlowerMax + 1]int, base rules.Tile) suitTables {
	var suit [9]int
	for i := range 9 {
		suit[i] = counts[base+rules.Tile(i)]
	}
	out := suitTables{
		noPair: suitBestTaatsuDP(&suit),
	}
	for i := range out.withPair {
		out.withPair[i] = -1
	}
	for i := range 9 {
		if suit[i] < 2 {
			continue
		}
		out.hasPair = true
		suit[i] -= 2
		tbl := suitBestTaatsuDP(&suit)
		suit[i] += 2
		for g := range tbl {
			if tbl[g] > out.withPair[g] {
				out.withPair[g] = tbl[g]
			}
		}
	}
	return out
}

func combineMeldScore(wanTable, suoTable, tongTable *[6]int, hGroups, hTaatsu, needGroups int) int {
	best := 0
	for g1 := range len(wanTable) {
		t1 := wanTable[g1]
		if t1 < 0 {
			continue
		}
		for g2 := range len(suoTable) {
			t2 := suoTable[g2]
			if t2 < 0 {
				continue
			}
			for g3 := range len(tongTable) {
				t3 := tongTable[g3]
				if t3 < 0 {
					continue
				}
				g := min(g1+g2+g3+hGroups, needGroups)
				t := min(t1+t2+t3+hTaatsu, needGroups-g)
				if score := 2*g + t; score > best {
					best = score
				}
			}
		}
	}
	return best
}

func honorGroupsAndTaatsu(counts *[rules.NonFlowerMax + 1]int) (groups, taatsu int) {
	for t := rules.EastWind; t <= rules.NonFlowerMax; t++ {
		switch {
		case counts[t] >= 3:
			groups++
		case counts[t] == 2:
			taatsu++
		}
	}
	return groups, taatsu
}

// suitBestTaatsuDP computes, for a single 9-rank numbered suit, the exact maximum
// number of taatsu achievable for each extracted group count g in [0..5].
// Stack-allocated forward DP over ranks 0..8 runs in microseconds even on 17-tile single-suit hands.
func suitBestTaatsuDP(suit *[9]int) [6]int {
	hasAny := false
	for _, c := range suit {
		if c > 0 {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return [6]int{0, -1, -1, -1, -1, -1}
	}

	empty := newEmptyDP()
	dp := empty
	dp[0][0][0] = 0

	for idx := range 9 {
		next := empty
		c0 := suit[idx]
		c1 := 0
		if idx+1 < 9 {
			c1 = suit[idx+1]
		}
		c2 := 0
		if idx+2 < 9 {
			c2 = suit[idx+2]
		}

		for u0 := 0; u0 <= c0; u0++ {
			r0 := c0 - u0
			for u1 := 0; u1 <= c1; u1++ {
				src := &dp[u0][u1]
				if !hasActiveGroup(src) {
					continue
				}
				if r0 == 0 {
					mergeGroupRow(src, &next[u1][0], 0, 0)
					continue
				}
				r1 := c1 - u1
				transitionRank(src, &next, u1, r0, r1, c2)
			}
		}
		dp = next
	}
	return dp[0][0]
}

func newEmptyDP() [5][5][6]int {
	row := [6]int{-1, -1, -1, -1, -1, -1}
	plane := [5][6]int{row, row, row, row, row}
	return [5][5][6]int{plane, plane, plane, plane, plane}
}

func hasActiveGroup(row *[6]int) bool {
	return row[0] >= 0 || row[1] >= 0 || row[2] >= 0 || row[3] >= 0 || row[4] >= 0 || row[5] >= 0
}

func mergeGroupRow(src, dst *[6]int, addG, addT int) {
	for g := range 6 {
		if src[g] < 0 {
			continue
		}
		ng := min(g+addG, 5)
		if cand := src[g] + addT; cand > dst[ng] {
			dst[ng] = cand
		}
	}
}

func transitionRank(src *[6]int, next *[5][5][6]int, u1, r0, r1, r2 int) {
	maxK := r0 / 3
	for k := 0; k <= maxK; k++ {
		remAfterK := r0 - 3*k
		maxS := min(remAfterK, min(r1, r2))
		for s := 0; s <= maxS; s++ {
			remAfterS := remAfterK - s
			r1Rem := r1 - s
			r2Rem := r2 - s
			maxP := remAfterS / 2
			for p := 0; p <= maxP; p++ {
				remAfterP := remAfterS - 2*p
				maxA := min(remAfterP, r1Rem)
				for a := 0; a <= maxA; a++ {
					remAfterA := remAfterP - a
					maxB := min(remAfterA, r2Rem)
					for b := 0; b <= maxB; b++ {
						mergeGroupRow(src, &next[u1+s+a][s+b], k+s, p+a+b)
					}
				}
			}
		}
	}
}

type discardBaseEvaluator struct {
	view       BoardView
	counts     [rules.NonFlowerMax + 1]int
	needGroups int
	wan        suitTables
	suo        suitTables
	tong       suitTables
	before     int
}

func newDiscardBaseEvaluator(view BoardView) discardBaseEvaluator {
	var counts [rules.NonFlowerMax + 1]int
	for _, t := range view.Concealed {
		if t >= rules.Wan1 && t <= rules.NonFlowerMax {
			counts[t]++
		}
	}
	needGroups := max(0, 5-len(view.OwnMelds))
	wan := computeSuitTables(&counts, rules.Wan1)
	suo := computeSuitTables(&counts, rules.Suo1)
	tong := computeSuitTables(&counts, rules.Tong1)
	before := shantenFromTables(&counts, needGroups, &wan, &suo, &tong)
	return discardBaseEvaluator{
		view:       view,
		counts:     counts,
		needGroups: needGroups,
		wan:        wan,
		suo:        suo,
		tong:       tong,
		before:     before,
	}
}

func (e *discardBaseEvaluator) evaluate(tile rules.Tile) DiscardFeature {
	counts := e.counts
	wan, suo, tong := e.wan, e.suo, e.tong
	if tile >= rules.Wan1 && tile <= rules.NonFlowerMax && counts[tile] > 0 {
		counts[tile]--
		switch {
		case tile <= rules.Wan9:
			wan = computeSuitTables(&counts, rules.Wan1)
		case tile <= rules.Suo9:
			suo = computeSuitTables(&counts, rules.Suo1)
		case tile <= rules.Tong9:
			tong = computeSuitTables(&counts, rules.Tong1)
		}
	}
	after := shantenFromTables(&counts, e.needGroups, &wan, &suo, &tong)
	ukeire := countVisibleUkeire(&counts, e.view.VisibleCounts, e.needGroups, after, &wan, &suo, &tong)
	danger, genbutsu := evaluateTileDanger(e.view, tile)

	afterConcealed := removeTileCopies(e.view.Concealed, tile, 1)
	var fan FanEstimate
	switch {
	case after == 0:
		fan = EvaluateTenpaiFan(e.view, afterConcealed, false)
	case after > 0:
		fan = EvaluateHandPotential(e.view, afterConcealed, e.view.OwnMelds)
	}

	return DiscardFeature{
		Tile:          tile,
		ShantenBefore: e.before,
		ShantenAfter:  after,
		Ukeire:        ukeire,
		DangerScore:   danger,
		IsGenbutsu:    genbutsu,
		Fan:           fan,
	}
}

// EvaluateDiscard computes exact shanten, visible ukeire, and defensive danger for discarding tile.
func EvaluateDiscard(view BoardView, tile rules.Tile) DiscardFeature {
	eval := newDiscardBaseEvaluator(view)
	return eval.evaluate(tile)
}

func countVisibleUkeire(
	counts *[rules.NonFlowerMax + 1]int,
	visible [rules.NonFlowerMax + 1]int,
	needGroups, baseShanten int,
	wanBase, suoBase, tongBase *suitTables,
) int {
	total := 0
	for draw := rules.Wan1; draw <= rules.NonFlowerMax; draw++ {
		rem := 4 - max(visible[draw], counts[draw])
		if rem <= 0 || !drawCanConnect(counts, draw) {
			continue
		}
		counts[draw]++
		var next int
		switch {
		case draw <= rules.Wan9:
			wan := computeSuitTables(counts, rules.Wan1)
			next = shantenFromTables(counts, needGroups, &wan, suoBase, tongBase)
		case draw <= rules.Suo9:
			suo := computeSuitTables(counts, rules.Suo1)
			next = shantenFromTables(counts, needGroups, wanBase, &suo, tongBase)
		case draw <= rules.Tong9:
			tong := computeSuitTables(counts, rules.Tong1)
			next = shantenFromTables(counts, needGroups, wanBase, suoBase, &tong)
		default:
			next = shantenFromTables(counts, needGroups, wanBase, suoBase, tongBase)
		}
		counts[draw]--
		if next < baseShanten {
			total += rem
		}
	}
	return total
}

// drawCanConnect reports whether drawing tile could possibly form any pair, taatsu, or group
// with existing tiles in counts. An isolated tile with no neighbors within rank distance 2
// can never improve shanten.
func drawCanConnect(counts *[rules.NonFlowerMax + 1]int, tile rules.Tile) bool {
	if counts[tile] > 0 {
		return true
	}
	var suitMin, suitMax rules.Tile
	switch {
	case tile >= rules.Wan1 && tile <= rules.Wan9:
		suitMin, suitMax = rules.Wan1, rules.Wan9
	case tile >= rules.Suo1 && tile <= rules.Suo9:
		suitMin, suitMax = rules.Suo1, rules.Suo9
	case tile >= rules.Tong1 && tile <= rules.Tong9:
		suitMin, suitMax = rules.Tong1, rules.Tong9
	default:
		return false
	}
	lo := suitMin
	if tile > suitMin+2 {
		lo = tile - 2
	}
	hi := min(tile+2, suitMax)
	for t := lo; t <= hi; t++ {
		if counts[t] > 0 {
			return true
		}
	}
	return false
}

func evaluateTileDanger(view BoardView, tile rules.Tile) (score int, genbutsu bool) {
	if !tile.Valid() || tile.IsFlower() {
		return 100, false
	}

	riichiCount, allGenbutsu := checkOpponentRiichiGenbutsu(view, tile)
	if riichiCount > 0 && allGenbutsu {
		return 0, true
	}

	score = tileShapeBaseDanger(tile) - visibleCopySafetyDiscount(view.VisibleCounts[tile])
	if riichiCount > 0 {
		score += 30 * riichiCount
	}
	if view.DrawableRemaining > 0 && view.DrawableRemaining <= 20 {
		score += 12
	}
	return max(0, score), false
}

func checkOpponentRiichiGenbutsu(view BoardView, tile rules.Tile) (riichiCount int, allGenbutsu bool) {
	allGenbutsu = true
	for seat, isRiichi := range view.OpponentRiichi {
		if !isRiichi || seat == view.Seat {
			continue
		}
		riichiCount++
		if !seatDiscardedTile(view.River, seat, tile) {
			allGenbutsu = false
		}
	}
	return riichiCount, allGenbutsu
}

func tileShapeBaseDanger(tile rules.Tile) int {
	switch {
	case tile.IsHonor():
		return 18
	case tile.IsTerminal():
		return 24
	case tile.Rank() == 2 || tile.Rank() == 8:
		return 34
	default:
		return 45
	}
}

func visibleCopySafetyDiscount(vis int) int {
	switch {
	case vis >= 4:
		return 20
	case vis == 3:
		return 14
	case vis == 2:
		return 6
	default:
		return 0
	}
}

func seatDiscardedTile(river []rules.DiscardRecord, seat rules.Seat, tile rules.Tile) bool {
	for _, rec := range river {
		if rec.Seat == seat && rec.Tile == tile {
			return true
		}
	}
	return false
}
