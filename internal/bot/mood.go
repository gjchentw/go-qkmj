package bot

import "github.com/gjchentw/go-qkmj/internal/rules"

const (
	moodScoreMin        = -100
	moodScoreMax        = 100
	moodCarryoverCap    = 25
	moodDownCeiling     = -35
	moodTenseCeiling    = -15
	moodUpbeatFloor     = 15
	moodHypedFloor      = 45
	moodLateWallThresh  = 20
	moodTenpaiWaitStart = 3
)

// MoodLevel classifies a bot's abstract emotional state during a hand.
// Zero is MoodUnset so legacy BanterContext values omit the mood block cleanly.
type MoodLevel uint8

const (
	MoodUnset MoodLevel = iota
	MoodDown
	MoodTense
	MoodNeutral
	MoodUpbeat
	MoodHyped
)

// Valid reports whether l is a defined non-unset MoodLevel.
func (l MoodLevel) Valid() bool {
	return l >= MoodDown && l <= MoodHyped
}

// String returns the canonical lowercase identifier for l.
func (l MoodLevel) String() string {
	switch l {
	case MoodDown:
		return "down"
	case MoodTense:
		return "tense"
	case MoodNeutral:
		return "neutral"
	case MoodUpbeat:
		return "upbeat"
	case MoodHyped:
		return "hyped"
	case MoodUnset:
		return "unset"
	default:
		return "unset"
	}
}

// Label returns the natural Traditional Chinese mood label for l.
func (l MoodLevel) Label() string {
	switch l {
	case MoodDown:
		return "低迷受挫"
	case MoodTense:
		return "緊繃微悶"
	case MoodNeutral:
		return "平穩觀望"
	case MoodUpbeat:
		return "順手升溫"
	case MoodHyped:
		return "手感火熱"
	case MoodUnset:
		return ""
	default:
		return ""
	}
}

// MoodSnapshot is a read-only, leak-free snapshot of a bot's emotional trajectory.
// It deliberately excludes concealed tiles, waiting tiles, and exact shanten numbers.
type MoodSnapshot struct {
	Level  MoodLevel
	Score  int
	Delta  int
	Trend  string
	Reason string
}

// Valid reports whether the snapshot carries a populated MoodLevel.
func (m MoodSnapshot) Valid() bool {
	return m.Level.Valid()
}

type drawSwingKind uint8

const (
	drawSwingNone drawSwingKind = iota
	drawSwingPositive
	drawSwingNegative
)

type moodTracker struct {
	score           int
	lastDelta       int
	trend           string
	reason          string
	baselineShanten int
	progressStreak  int
	dryStreak       int
	lastDrawSwing   drawSwingKind
}

func (m *moodTracker) resetMatch() {
	*m = moodTracker{
		trend:           "平穩觀望",
		baselineShanten: -1,
	}
}

func (m *moodTracker) startHand() {
	carry := clampMoodCarryover(m.score / 3)
	trend := "平穩開局"
	reason := ""
	switch {
	case carry >= 10:
		trend = "延續好手感"
		reason = "延續上局順暢節奏"
	case carry > 0:
		trend = "略帶好心情"
		reason = "上局手氣還不錯"
	case carry <= -10:
		trend = "重整節奏"
		reason = "上局有點受挫，這把想討回來"
	case carry < 0:
		trend = "稍微收斂"
		reason = "上局手氣偏悶，這把慢慢來"
	}
	*m = moodTracker{
		score:           carry,
		trend:           trend,
		reason:          reason,
		baselineShanten: -1,
	}
}

func (m *moodTracker) snapshot() MoodSnapshot {
	return MoodSnapshot{
		Level:  moodLevelForScore(m.score),
		Score:  m.score,
		Delta:  m.lastDelta,
		Trend:  m.trend,
		Reason: m.reason,
	}
}

func (m *moodTracker) onHandDealt(concealed []rules.Tile, meldCount int) {
	shanten := currentHandShanten(concealed, meldCount)
	m.baselineShanten = shanten
	m.lastDrawSwing = drawSwingNone
	switch {
	case shanten <= 2:
		m.shift(12, "起手牌勢順暢，心裡很有底")
	case shanten >= 5:
		m.shift(-8, "起手有點散，得慢慢整理節奏")
	}
}

func (m *moodTracker) onSelfDraw(concealed []rules.Tile, meldCount, drawableRemaining int) {
	m.lastDrawSwing = drawSwingNone
	after := currentHandShanten(concealed, meldCount)
	if m.baselineShanten < 0 {
		m.baselineShanten = after
		return
	}

	if after < m.baselineShanten {
		m.applyDrawProgress(after)
		return
	}
	m.applyDrawStall(drawableRemaining)
}

func (m *moodTracker) applyDrawProgress(afterShanten int) {
	m.dryStreak = 0
	m.progressStreak++
	m.baselineShanten = afterShanten

	delta := 14
	reason := "剛進了一手好牌，手感漸入佳境"
	if afterShanten == 0 {
		delta += 10
		reason = "摸到關鍵一手，手感大幅升溫"
	}
	if m.progressStreak >= 2 {
		delta += 6
		reason = "連著幾手進牌很順，手感越打越燙"
	}
	m.shift(delta, reason)

	if delta >= 18 || m.progressStreak == 2 || m.progressStreak == 4 {
		m.lastDrawSwing = drawSwingPositive
	}
}

func (m *moodTracker) applyDrawStall(drawableRemaining int) {
	m.progressStreak = 0
	m.dryStreak++

	// When already waiting (shanten == 0), stay patient for the first two draws
	// and apply only a gentle nudge from the third draw onward.
	if m.baselineShanten == 0 {
		if m.dryStreak < moodTenpaiWaitStart {
			m.lastDelta = 0
			return
		}
		m.shift(-3, "等了好幾輪還沒來關鍵張，稍微有點焦急")
		return
	}

	delta := -4
	reason := "這手進牌沒幫上忙"
	if m.dryStreak >= 3 {
		delta = -8
		reason = "連著幾輪進牌卡關，手感有點悶"
	}
	if drawableRemaining > 0 && drawableRemaining <= moodLateWallThresh {
		delta -= 2
		if m.dryStreak >= 3 {
			reason = "快到海底還一直卡關，心裡有點焦急"
		}
	}
	m.shift(delta, reason)

	if m.dryStreak == 4 || m.dryStreak == 7 {
		m.lastDrawSwing = drawSwingNegative
	}
}

func (m *moodTracker) onSelfDiscard(concealed []rules.Tile, meldCount int) {
	m.baselineShanten = currentHandShanten(concealed, meldCount)
}

func (m *moodTracker) onSelfMeld(
	meld rules.PublicMeld,
	concealed []rules.Tile,
	meldCount int,
	roundWind, seatWind rules.Wind,
) {
	m.dryStreak = 0
	m.lastDrawSwing = drawSwingNone
	after := currentHandShanten(concealed, meldCount)
	improved := m.baselineShanten >= 0 && (after < m.baselineShanten || after == 0)
	m.baselineShanten = after

	delta, reason := selfMeldMoodDelta(meld, improved, roundWind, seatWind)
	m.shift(delta, reason)
}

func selfMeldMoodDelta(meld rules.PublicMeld, improved bool, roundWind, seatWind rules.Wind) (delta int, reason string) {
	switch meld.Kind {
	case rules.MeldChow:
		if improved {
			return 18, "自己吃牌切進節奏，順手多了"
		}
		return 12, "自己吃牌加快節奏"
	case rules.MeldPong:
		if (len(meld.Tiles) > 0 && isValueHonor(meld.Tiles[0], roundWind, seatWind)) || improved {
			return 22, "自己碰出關鍵一張，場上氣勢拉起來了"
		}
		return 16, "自己碰牌拉起氣勢"
	case rules.MeldExposedKong, rules.MeldAddedKong:
		return 20, "自己開槓一手，氣勢大振"
	case rules.MeldConcealedKong:
		// Never inspect or reveal concealed kong tile faces.
		return 20, "自己暗槓一手，氣勢大振"
	case rules.MeldUnknown:
		return 12, "自己吃碰拉快了節奏"
	default:
		return 12, "自己吃碰拉快了節奏"
	}
}

func (m *moodTracker) onSelfFlower() {
	m.shift(5, "摸到花牌小確幸，手氣不錯")
}

func (m *moodTracker) onOpponentMeld(opponentMeldCount int) {
	delta := -6
	reason := "對手吃碰拉快節奏，稍微警覺"
	if opponentMeldCount >= 2 && m.dryStreak >= 2 {
		delta = -10
		reason = "對手連番吃碰、自己又卡關，壓力變大了"
	}
	m.shift(delta, reason)
}

func (m *moodTracker) onRiichi(isSelf, isTianTing bool) {
	if isSelf {
		if isTianTing {
			m.shift(30, "起手天聽氣勢全開，超期待這把")
			return
		}
		m.shift(22, "自己報聽就定位，等著開胡囉")
		return
	}
	level := moodLevelForScore(m.score)
	switch {
	case level == MoodUpbeat || level == MoodHyped:
		m.shift(-6, "他家先報聽了，但自己手感還在得穩住")
	case m.dryStreak >= 2 || level == MoodDown || level == MoodTense:
		m.shift(-18, "自己還卡著就被搶先聽牌，心裡繃緊了")
	default:
		m.shift(-12, "他家搶先報聽，每張都要小心打")
	}
}

func (m *moodTracker) onHandEnded(e rules.HandEndedEvent, selfSeat rules.Seat) {
	m.lastDrawSwing = drawSwingNone
	if e.Reason.IsDraw() {
		delta := -5
		if m.score >= moodUpbeatFloor {
			delta = -10
		}
		m.shift(delta, "這局臭莊白忙一場，下把再拚")
		return
	}
	if e.Reason != rules.HandEndWin || e.Score == nil {
		return
	}
	dramaticLabel := primaryDramaticFanLabel(e.Score.Fans)
	switch {
	case e.Score.Winner == selfSeat:
		delta := 35
		reason := "順利開胡入袋，心情大好"
		if e.Score.TotalFan >= 5 {
			delta = 45
			reason = "胡到大牌超爽快，手感整個發燙"
		}
		if dramaticLabel != "" {
			reason = dramaticLabel + "胡牌太痛快，手感整個發燙"
		}
		m.shift(delta, reason)
	case !e.Score.WinKind.IsAllPay() && e.Score.Payer == selfSeat:
		delta := -35
		reason := "剛才放槍有點懊惱，下把討回來"
		if e.Score.TotalFan >= 5 {
			delta = -45
			reason = "放了一把大槍超痛，得先深呼吸"
		}
		if dramaticLabel != "" {
			reason = "放槍撞上" + dramaticLabel + "超痛，得先深呼吸"
		}
		m.shift(delta, reason)
	case e.Score.WinKind.IsAllPay():
		delta := -22
		reason := "被自摸躺著也中槍，下把要扳回來"
		if e.Score.TotalFan >= 5 {
			delta = -32
			reason = "被自摸一把大牌超無奈，全桌一起買單"
		}
		if dramaticLabel != "" {
			reason = "被" + dramaticLabel + "一起買單超無奈，下把討回來"
		}
		m.shift(delta, reason)
	default:
		m.shift(-8, "別家先胡走，慶幸沒放槍但有點可惜")
	}
}

func primaryDramaticFanLabel(fans []rules.Fan) string {
	for _, f := range fans {
		switch f.ID {
		case rules.FanHeavenlyWin, rules.FanEarthlyWin, rules.FanHumanWin, rules.FanTianTing,
			rules.FanEightImmortals, rules.FanSevenRobOne,
			rules.FanLastTileSelfDraw, rules.FanLastTileDiscard,
			rules.FanKongFlowerWin, rules.FanRobKong,
			rules.FanConcealedSelfDraw:
			if f.Name != "" {
				return f.Name
			}
		case rules.FanUnknown:
		default:
			if f.Points >= 4 && f.Name != "" {
				return f.Name
			}
		}
	}
	return ""
}

func (m *moodTracker) shift(delta int, reason string) {
	m.score = clampMoodScore(m.score + delta)
	m.lastDelta = delta
	m.reason = reason
	m.trend = trendForShift(delta, m.score, m.progressStreak, m.dryStreak)
}

func currentHandShanten(concealed []rules.Tile, meldCount int) int {
	if len(concealed) == 0 {
		return 0
	}
	if len(concealed)%3 == 2 {
		return bestDiscardShanten(concealed, meldCount)
	}
	return Shanten16(concealed, meldCount)
}

func moodLevelForScore(score int) MoodLevel {
	switch {
	case score <= moodDownCeiling:
		return MoodDown
	case score <= moodTenseCeiling:
		return MoodTense
	case score >= moodHypedFloor:
		return MoodHyped
	case score >= moodUpbeatFloor:
		return MoodUpbeat
	default:
		return MoodNeutral
	}
}

func clampMoodScore(score int) int {
	return min(moodScoreMax, max(moodScoreMin, score))
}

func clampMoodCarryover(score int) int {
	return min(moodCarryoverCap, max(-moodCarryoverCap, score))
}

func trendForShift(delta, score, progressStreak, dryStreak int) string {
	switch {
	case delta >= 18:
		return "大幅升溫"
	case progressStreak >= 2 && delta > 0:
		return "持續走高"
	case delta > 0:
		return "明顯轉順"
	case delta <= -18:
		return "明顯受挫"
	case dryStreak >= 3 && delta < 0:
		return "連輪卡關"
	case delta < 0:
		return "略為降溫"
	case score >= moodUpbeatFloor:
		return "維持順手"
	case score <= moodTenseCeiling:
		return "偏悶觀望"
	default:
		return "平穩觀望"
	}
}
