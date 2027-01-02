package bot

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

const (
	maxHandPublicEvents = 3
	maxRecentAILines    = 4
)

type seatMeta struct {
	username string
	isBot    bool
}

type handPublicEvent struct {
	flowerSeat rules.Seat
	text       string
}

type matchStats struct {
	handsPlayed      int
	netScore         map[rules.Seat]int
	dealIns          map[rules.Seat]int
	lastWinner       rules.Seat
	winStreak        int
	selfDealInStreak int
}

// StateTracker maintains a bot's perspective-only view of the current table, hand,
// and active ping-pong banter skit, updated exclusively from TableSummary and table.Player.Events().
type StateTracker struct {
	seat             rules.Seat
	username         string
	muted            bool
	seats            map[rules.Seat]seatMeta
	pendingCK        rules.Tile
	view             BoardView
	awaitDraw        bool
	awaitDisc        bool
	awaitReady       bool
	selfPrompt       *rules.SelfDeclarePromptEvent
	claimPrompt      *rules.ClaimPromptEvent
	chowPrompt       *rules.ChowChoicePromptEvent
	handSeq          uint64
	humanChatSeq     uint64
	botChatStreak    int
	chainOriginSeat  rules.Seat
	chainPartnerSeat rules.Seat
	lastHumanMsg     string
	skitLines        []BanterLine
	handEvents       []handPublicEvent
	match            matchStats
	recentAILines    []BanterLine
	mood             moodTracker
}

// NewStateTracker creates a perspective-only tracker for the given bot seat and username.
func NewStateTracker(seat rules.Seat, username string) *StateTracker {
	st := &StateTracker{
		seat:     seat,
		username: strings.TrimSpace(username),
		seats:    make(map[rules.Seat]seatMeta, 4),
	}
	if st.seat.Valid() && st.username != "" {
		st.seats[st.seat] = seatMeta{username: st.username, isBot: true}
	}
	st.resetMatch()
	return st
}

func (s *StateTracker) resetMatch() {
	s.match = matchStats{
		netScore:   make(map[rules.Seat]int, 4),
		dealIns:    make(map[rules.Seat]int, 4),
		lastWinner: rules.SeatUnknown,
	}
	s.recentAILines = nil
	s.mood.resetMatch()
	s.resetHand()
}

func (s *StateTracker) resetHand() {
	s.pendingCK = rules.TileInvalid
	s.awaitDraw = false
	s.awaitDisc = false
	s.awaitReady = false
	s.selfPrompt = nil
	s.claimPrompt = nil
	s.chowPrompt = nil
	s.resetSkit()
	s.lastHumanMsg = ""
	s.handEvents = nil
	s.view = BoardView{
		Seat:           s.seat,
		OpponentRiichi: make(map[rules.Seat]bool),
		PublicMelds:    make(map[rules.Seat][]rules.PublicMeld),
		PublicFlowers:  make(map[rules.Seat][]rules.Tile),
	}
}

func (s *StateTracker) resetSkit() {
	s.botChatStreak = 0
	s.chainOriginSeat = rules.SeatUnknown
	s.chainPartnerSeat = rules.SeatUnknown
	s.skitLines = nil
}

// ApplySummary synchronizes already-seated participants and mute state from a read-only table.Summary
// so late-joining bots immediately know every seated human and AI bot on the table.
func (s *StateTracker) ApplySummary(summary table.Summary) {
	s.muted = summary.Muted
	for _, seatSum := range summary.Seats {
		if !seatSum.Seat.Valid() {
			continue
		}
		name := strings.TrimSpace(seatSum.Username)
		if name == "" {
			continue
		}
		s.seats[seatSum.Seat] = seatMeta{
			username: name,
			isBot:    seatSum.IsBot,
		}
	}
}

// Muted reports whether table-level chat mute is currently enabled.
func (s *StateTracker) Muted() bool { return s.muted }

// HandSeq returns the monotonic hand sequence counter observed by this tracker.
func (s *StateTracker) HandSeq() uint64 { return s.handSeq }

// BotChatStreak returns the count of consecutive bot chat messages in the current banter skit.
func (s *StateTracker) BotChatStreak() int { return s.botChatStreak }

// SkitLines returns a cloned slice of prior sanitized lines in the active banter skit window.
func (s *StateTracker) SkitLines() []BanterLine { return slices.Clone(s.skitLines) }

// RecentBanter returns a cloned slice of recent sanitized AI-only table lines across the current match.
func (s *StateTracker) RecentBanter() []BanterLine { return slices.Clone(s.recentAILines) }

// MoodSnapshot returns a read-only, leak-free snapshot of the bot's current emotional trajectory.
func (s *StateTracker) MoodSnapshot() MoodSnapshot { return s.mood.snapshot() }

// lastDrawSwing reports whether the bot's latest own TileDrawnEvent crossed a notable positive or negative swing milestone.
func (s *StateTracker) lastDrawSwing() drawSwingKind { return s.mood.lastDrawSwing }

// RecentPublicEvents returns a cloned slice of recent server-formatted public milestones in the current hand.
func (s *StateTracker) RecentPublicEvents() []string {
	if len(s.handEvents) == 0 {
		return nil
	}
	out := make([]string, len(s.handEvents))
	for i, ev := range s.handEvents {
		out[i] = ev.text
	}
	return out
}

// TablePublicSnapshot summarizes the current hand's public pace, multi-meld, multi-flower, and riichi states
// using strictly server-computed relative seat labels (never concealed tiles or raw player usernames).
func (s *StateTracker) TablePublicSnapshot() string {
	var parts []string
	if len(s.view.River) > 0 {
		parts = append(parts, fmt.Sprintf("第 %d 輪", len(s.view.River)/4+1))
	}
	for _, seat := range rules.AllSeats {
		role := s.RelativeRole(seat)
		if n := len(s.view.PublicMelds[seat]); n >= 2 {
			parts = append(parts, fmt.Sprintf("%s已吃碰槓 %d 組", role, n))
		}
		if n := len(s.view.PublicFlowers[seat]); n >= 2 {
			parts = append(parts, fmt.Sprintf("%s%d 花", role, n))
		}
		if (seat == s.seat && s.view.SelfRiichi) || s.view.OpponentRiichi[seat] {
			parts = append(parts, role+"聽牌中")
		}
	}
	return strings.Join(parts, "｜")
}

// MatchStandingSummary formats a compact single-line cross-hand public standing summary for the current match
// using strictly server-computed relative seat labels (empty before any hand completes).
func (s *StateTracker) MatchStandingSummary() string {
	if s.match.handsPlayed == 0 {
		return ""
	}
	parts := []string{fmt.Sprintf("本將已打 %d 局", s.match.handsPlayed)}
	if s.match.winStreak >= 2 && s.match.lastWinner.Valid() {
		parts = append(parts, fmt.Sprintf("%s連胡 %d 把", s.RelativeRole(s.match.lastWinner), s.match.winStreak))
	}
	if s.match.selfDealInStreak >= 2 {
		parts = append(parts, fmt.Sprintf("自己連放 %d 槍", s.match.selfDealInStreak))
	}

	leaderSeat := rules.SeatUnknown
	leaderScore := 0
	trailerSeat := rules.SeatUnknown
	trailerScore := 0
	for _, seat := range rules.AllSeats {
		score := s.match.netScore[seat]
		if score > leaderScore {
			leaderScore = score
			leaderSeat = seat
		}
		if score < trailerScore {
			trailerScore = score
			trailerSeat = seat
		}
	}
	if leaderSeat.Valid() {
		parts = append(parts, fmt.Sprintf("領先：%s（+%d）", s.RelativeRole(leaderSeat), leaderScore))
	}
	if trailerSeat.Valid() {
		if di := s.match.dealIns[trailerSeat]; di >= 2 {
			parts = append(parts, fmt.Sprintf("落後：%s（%d，放槍 %d 次）", s.RelativeRole(trailerSeat), trailerScore, di))
		} else {
			parts = append(parts, fmt.Sprintf("落後：%s（%d）", s.RelativeRole(trailerSeat), trailerScore))
		}
	}
	return strings.Join(parts, "｜")
}

// LastHumanMessage returns the single latest human chat message observed in the current hand (if any).
func (s *StateTracker) LastHumanMessage() string { return s.lastHumanMsg }

// IsBotUsername reports whether username belongs to a currently tracked seated AI bot
// strictly from structured table identity metadata (never guessing by username prefix).
func (s *StateTracker) IsBotUsername(username string) bool {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return false
	}
	for _, meta := range s.seats {
		if strings.EqualFold(meta.username, trimmed) {
			return meta.isBot
		}
	}
	return false
}

// RelativeRole returns the fixed Traditional Chinese relative seat label for other
// from this bot's perspective (e.g. "上家", "對家", "下家", "莊家（對家）", "牌友").
func (s *StateTracker) RelativeRole(other rules.Seat) string {
	return RelativeSeatLabel(s.seat, other, s.view.Dealer)
}

// SeatedBotSeats returns currently seated AI bot seats in canonical clockwise order.
func (s *StateTracker) SeatedBotSeats() []rules.Seat {
	out := make([]rules.Seat, 0, len(rules.AllSeats))
	for _, seat := range rules.AllSeats {
		if meta, ok := s.seats[seat]; ok && meta.isBot {
			out = append(out, seat)
		}
	}
	return out
}

// SeatedBotUsernames returns a deterministic sorted list of currently seated AI bot usernames
// (always including this bot's own username when set).
func (s *StateTracker) SeatedBotUsernames() []string {
	seen := make(map[string]string, len(s.seats)+1)
	if s.username != "" {
		seen[strings.ToLower(s.username)] = s.username
	}
	for _, meta := range s.seats {
		if !meta.isBot || meta.username == "" {
			continue
		}
		seen[strings.ToLower(meta.username)] = meta.username
	}
	out := make([]string, 0, len(seen))
	for _, name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// NextSeatedBotSeat returns the next clockwise seated AI bot seat after from (excluding from).
func (s *StateTracker) NextSeatedBotSeat(from rules.Seat) rules.Seat {
	if !from.Valid() {
		return rules.SeatUnknown
	}
	cur := from.Next()
	for range 3 {
		if cur == from || !cur.Valid() {
			break
		}
		if meta, ok := s.seats[cur]; ok && meta.isBot {
			return cur
		}
		cur = cur.Next()
	}
	return rules.SeatUnknown
}

// IsDesignatedHumanChatResponder deterministically picks a single seated bot to respond
// to a human chat message (explicit leading @mention wins; otherwise round-robin by hand+chat seq)
// so multiple bots never dogpile the same human message.
func (s *StateTracker) IsDesignatedHumanChatResponder(rawMsg string) bool {
	if matchedBot, ok := extractLeadingBotMention(rawMsg, s.SeatedBotUsernames()); ok {
		return strings.EqualFold(matchedBot, s.username)
	}
	botSeats := s.SeatedBotSeats()
	if len(botSeats) == 0 {
		return true
	}
	idx := (s.handSeq + s.humanChatSeq) % uint64(len(botSeats))
	return botSeats[idx] == s.seat
}

// IsDesignatedAllPayLoser deterministically selects at most one paying seated bot
// to comment when a hand ends via all-pay win (self-draw or Eight Immortals), preventing
// multiple losing bots from flooding table chat simultaneously.
func (s *StateTracker) IsDesignatedAllPayLoser(winner rules.Seat) bool {
	if s.seat == winner {
		return false
	}
	botSeats := s.SeatedBotSeats()
	payingBots := make([]rules.Seat, 0, len(botSeats))
	for _, seat := range botSeats {
		if seat != winner {
			payingBots = append(payingBots, seat)
		}
	}
	if len(payingBots) == 0 {
		return true
	}
	idx := (s.handSeq + uint64(winner)) % uint64(len(payingBots))
	return payingBots[idx] == s.seat
}

// ShouldReplyToBotChat reports whether this bot is the sole designated responder for a bot ChatEvent
// under the AI-A => AI-B => AI-A ping-pong skit protocol capped at maxChain consecutive bot lines.
// For AI-A's closing punchline (streak == 2), bypassCooldown is true so AI-A is not blocked by
// the cooldown from its own opening line.
func (s *StateTracker) ShouldReplyToBotChat(e table.ChatEvent, maxChain int) (bypassCooldown, ok bool) {
	if maxChain <= 1 || !e.IsBot || e.Seat == s.seat || s.botChatStreak >= maxChain {
		return false, false
	}
	switch s.botChatStreak {
	case 1:
		return false, s.chainPartnerSeat == s.seat
	case 2:
		return true, s.chainOriginSeat == s.seat
	default:
		// If a caller configures maxChain > 3, continue alternating cleanly between A and B.
		if e.Seat == s.chainOriginSeat {
			return false, s.chainPartnerSeat == s.seat
		}
		if e.Seat == s.chainPartnerSeat {
			return true, s.chainOriginSeat == s.seat
		}
		return false, false
	}
}

// RecordSelfConcealedKong records the tile face of a concealed kong the bot itself just declared,
// since public MeldDeclaredEvent masks concealed kong faces for all seats.
func (s *StateTracker) RecordSelfConcealedKong(tile rules.Tile) {
	if tile.Valid() && !tile.IsFlower() {
		s.pendingCK = tile
	}
}

// Snapshot returns an immutable deep copy of the bot's current BoardView.
func (s *StateTracker) Snapshot() BoardView {
	out := s.view
	out.Concealed = slices.Clone(s.view.Concealed)
	out.OwnFlowers = slices.Clone(s.view.OwnFlowers)
	out.River = slices.Clone(s.view.River)
	out.OpponentRiichi = maps.Clone(s.view.OpponentRiichi)

	out.OwnMelds = clonePublicMelds(s.view.OwnMelds)
	out.PublicMelds = make(map[rules.Seat][]rules.PublicMeld, len(s.view.PublicMelds))
	for seat, melds := range s.view.PublicMelds {
		out.PublicMelds[seat] = clonePublicMelds(melds)
	}
	out.PublicFlowers = make(map[rules.Seat][]rules.Tile, len(s.view.PublicFlowers))
	for seat, flowers := range s.view.PublicFlowers {
		out.PublicFlowers[seat] = slices.Clone(flowers)
	}
	return out
}

func clonePublicMelds(src []rules.PublicMeld) []rules.PublicMeld {
	if len(src) == 0 {
		return nil
	}
	dst := make([]rules.PublicMeld, len(src))
	for i, m := range src {
		dst[i] = rules.PublicMeld{
			Kind:     m.Kind,
			Tiles:    slices.Clone(m.Tiles),
			FromSeat: m.FromSeat,
		}
	}
	return dst
}

// Apply updates the tracker with a single table.Event delivered to this bot's seat.
func (s *StateTracker) Apply(ev table.Event) {
	switch e := ev.(type) {
	case table.SeatJoinedEvent:
		if e.Seat.Valid() {
			s.seats[e.Seat] = seatMeta{
				username: strings.TrimSpace(e.Player.Username),
				isBot:    e.Player.IsBot,
			}
		}
	case table.SeatLeftEvent:
		delete(s.seats, e.Seat)
	case table.MutedChangedEvent:
		s.muted = e.Muted
	case table.ChatEvent:
		s.applyChatEvent(e)
	case table.RulesEvent:
		s.applyRulesEvent(e.Event)
	default:
		// NoteChangedEvent, DissolvedEvent, SettlementFailedEvent do not alter board state.
	}
}

func (s *StateTracker) applyChatEvent(e table.ChatEvent) {
	if e.Seat.Valid() && strings.TrimSpace(e.Username) != "" {
		if _, known := s.seats[e.Seat]; !known {
			s.seats[e.Seat] = seatMeta{
				username: strings.TrimSpace(e.Username),
				isBot:    e.IsBot,
			}
		}
	}

	if !e.IsBot {
		s.humanChatSeq++
		s.resetSkit()
		s.lastHumanMsg = e.Message
		return
	}

	s.botChatStreak++
	line := BanterLine{
		SenderRole: s.RelativeRole(e.Seat),
		IsSelf:     e.Seat == s.seat,
		Text:       SanitizeBanter(e.Message),
	}
	if line.Text != "" {
		s.recentAILines = append(s.recentAILines, line)
		if len(s.recentAILines) > maxRecentAILines {
			s.recentAILines = slices.Delete(s.recentAILines, 0, len(s.recentAILines)-maxRecentAILines)
		}
	}
	if s.botChatStreak == 1 {
		s.chainOriginSeat = e.Seat
		s.chainPartnerSeat = s.NextSeatedBotSeat(e.Seat)
		s.skitLines = []BanterLine{line}
		return
	}
	s.skitLines = append(s.skitLines, line)
	if len(s.skitLines) > maxSkitWindowLines {
		s.skitLines = s.skitLines[len(s.skitLines)-maxSkitWindowLines:]
	}
}

func (s *StateTracker) applyRulesEvent(ev rules.Event) {
	if s.applyPromptEvent(ev) {
		return
	}
	s.applyBoardRulesEvent(ev)
}

func (s *StateTracker) applyPromptEvent(ev rules.Event) bool {
	switch e := ev.(type) {
	case rules.DrawPromptEvent:
		if e.Seat == s.seat && !s.view.SelfRiichi {
			s.awaitDraw = true
			s.awaitDisc = false
		}
		return true
	case rules.SelfDeclarePromptEvent:
		if e.Seat == s.seat {
			cp := e
			cp.ConcealedKongTiles = slices.Clone(e.ConcealedKongTiles)
			cp.AddedKongTiles = slices.Clone(e.AddedKongTiles)
			s.selfPrompt = &cp
			s.awaitDisc = false
		}
		return true
	case rules.ClaimPromptEvent:
		if e.Seat == s.seat {
			cp := e
			cp.Options = slices.Clone(e.Options)
			cp.ChowOptions = slices.Clone(e.ChowOptions)
			s.claimPrompt = &cp
		}
		return true
	case rules.ChowChoicePromptEvent:
		if e.Seat == s.seat {
			cp := e
			cp.Choices = slices.Clone(e.Choices)
			s.chowPrompt = &cp
		}
		return true
	default:
		return false
	}
}

func (s *StateTracker) applyBoardRulesEvent(ev rules.Event) {
	switch e := ev.(type) {
	case rules.HandStartedEvent:
		s.applyHandStarted(e)
	case rules.HandDealtPublicEvent:
		s.view.DrawableRemaining = e.DrawableRemaining
	case rules.HandDealtEvent:
		s.applyHandDealt(e)
	case rules.TurnChangedEvent:
		s.applyTurnChanged(e)
	case rules.TileDrawnPublicEvent:
		s.view.DrawableRemaining = e.DrawableRemaining
	case rules.TileDrawnEvent:
		s.applyTileDrawn(e)
	case rules.FlowerExposedEvent:
		s.applyFlowerExposed(e)
	case rules.DiscardedEvent:
		s.applyDiscarded(e)
	case rules.MeldDeclaredEvent:
		s.applyMeldDeclared(e)
	default:
		s.applyStatusRulesEvent(ev)
	}
}

func (s *StateTracker) applyStatusRulesEvent(ev rules.Event) {
	switch e := ev.(type) {
	case rules.MatchStartedEvent:
		s.resetMatch()
		s.view.RoundWind = e.RoundWind
		s.view.Dealer = e.Dealer
		s.view.DealerStreak = e.DealerStreak
	case rules.RiichiDeclaredEvent:
		if e.Seat == s.seat {
			s.view.SelfRiichi = true
			s.awaitDraw = false
			s.awaitDisc = false
		} else {
			s.view.OpponentRiichi[e.Seat] = true
		}
		s.mood.onRiichi(e.Seat == s.seat, e.IsTianTing)
		s.appendPublicEvent(handPublicEvent{
			flowerSeat: rules.SeatUnknown,
			text:       formatRiichiSummary(s.RelativeRole(e.Seat), e.Seat == s.seat, e.IsTianTing),
		})
	case rules.PassedWinChangedEvent:
		if e.Seat == s.seat {
			s.view.PassedWin = e.Passed
		}
	case rules.HandEndedEvent:
		s.clearPendingPrompts()
		s.recordHandEnded(e)
		s.mood.onHandEnded(e, s.seat)
	case rules.WaitReadyEvent:
		s.clearPendingPrompts()
		s.awaitReady = true
	case rules.PlayerReadyEvent:
		if e.Seat == s.seat {
			s.awaitReady = false
		}
	case rules.MatchAbortedEvent:
		s.resetMatch()
	default:
		// Informational events need no board state mutation.
	}
}

func (s *StateTracker) recordHandEnded(e rules.HandEndedEvent) {
	if e.Reason.IsDraw() {
		s.match.handsPlayed++
		s.match.lastWinner = rules.SeatUnknown
		s.match.winStreak = 0
		s.match.selfDealInStreak = 0
		return
	}
	if e.Reason != rules.HandEndWin || e.Score == nil {
		return
	}
	s.match.handsPlayed++
	for seat, delta := range e.Score.Deltas {
		if seat.Valid() {
			s.match.netScore[seat] += delta
		}
	}
	if e.Score.Winner.Valid() {
		if s.match.lastWinner == e.Score.Winner {
			s.match.winStreak++
		} else {
			s.match.lastWinner = e.Score.Winner
			s.match.winStreak = 1
		}
	}
	if !e.Score.WinKind.IsAllPay() && e.Score.Payer.Valid() {
		s.match.dealIns[e.Score.Payer]++
		if e.Score.Payer == s.seat {
			s.match.selfDealInStreak++
		} else {
			s.match.selfDealInStreak = 0
		}
	} else {
		s.match.selfDealInStreak = 0
	}
}

func (s *StateTracker) appendPublicEvent(ev handPublicEvent) {
	if ev.text == "" {
		return
	}
	if ev.flowerSeat.Valid() {
		idx := slices.IndexFunc(s.handEvents, func(item handPublicEvent) bool {
			return item.flowerSeat == ev.flowerSeat
		})
		if idx >= 0 {
			s.handEvents = slices.Delete(s.handEvents, idx, idx+1)
		}
	}
	s.handEvents = append(s.handEvents, ev)
	if len(s.handEvents) > maxHandPublicEvents {
		s.handEvents = slices.Delete(s.handEvents, 0, len(s.handEvents)-maxHandPublicEvents)
	}
}

func (s *StateTracker) clearPendingPrompts() {
	s.awaitDraw = false
	s.awaitDisc = false
	s.selfPrompt = nil
	s.claimPrompt = nil
	s.chowPrompt = nil
}

func (s *StateTracker) applyHandStarted(e rules.HandStartedEvent) {
	s.handSeq++
	s.mood.startHand()
	s.resetHand()
	s.view.RoundWind = e.RoundWind
	s.view.Dealer = e.Dealer
	s.view.DealerStreak = e.DealerStreak
	s.view.SeatWind = e.SeatWinds[s.seat]
}

func (s *StateTracker) applyHandDealt(e rules.HandDealtEvent) {
	if e.Seat != s.seat {
		return
	}
	s.view.Concealed = slices.Clone(e.Tiles)
	slices.Sort(s.view.Concealed)
	for _, t := range s.view.Concealed {
		s.incVisible(t)
	}
	s.mood.onHandDealt(s.view.Concealed, len(s.view.OwnMelds))
}

func (s *StateTracker) applyTurnChanged(e rules.TurnChangedEvent) {
	if e.Seat != s.seat || s.view.SelfRiichi {
		s.awaitDraw = false
		s.awaitDisc = false
		return
	}
	if e.WaitingForDraw {
		s.awaitDraw = true
		s.awaitDisc = false
		return
	}
	s.awaitDraw = false
	s.awaitDisc = true
}

func (s *StateTracker) applyTileDrawn(e rules.TileDrawnEvent) {
	if e.Seat != s.seat {
		return
	}
	s.awaitDraw = false
	if e.Tile.IsFlower() || !e.Tile.Valid() {
		return
	}
	s.view.Concealed = append(s.view.Concealed, e.Tile)
	slices.Sort(s.view.Concealed)
	s.view.LastDrawn = e.Tile
	s.view.JustClaimedTile = rules.TileInvalid
	s.incVisible(e.Tile)
	s.mood.onSelfDraw(s.view.Concealed, len(s.view.OwnMelds), s.view.DrawableRemaining)
	if !s.view.SelfRiichi {
		s.awaitDisc = true
	}
}

func (s *StateTracker) applyFlowerExposed(e rules.FlowerExposedEvent) {
	s.view.DrawableRemaining = e.DrawableRemaining
	s.view.PublicFlowers[e.Seat] = append(s.view.PublicFlowers[e.Seat], e.Flower)
	if e.Seat == s.seat {
		s.view.OwnFlowers = append(s.view.OwnFlowers, e.Flower)
		s.mood.onSelfFlower()
	}
	if n := len(s.view.PublicFlowers[e.Seat]); n >= 2 {
		s.appendPublicEvent(handPublicEvent{
			flowerSeat: e.Seat,
			text:       fmt.Sprintf("%s補花（累計 %d 花）", s.RelativeRole(e.Seat), n),
		})
	}
}

func (s *StateTracker) applyDiscarded(e rules.DiscardedEvent) {
	s.view.River = append(s.view.River, rules.DiscardRecord{Seat: e.Seat, Tile: e.Tile})
	if e.Seat == s.seat {
		s.removeFromConcealed(e.Tile, 1)
		s.view.LastDrawn = rules.TileInvalid
		s.view.JustClaimedTile = rules.TileInvalid
		s.awaitDisc = false
		s.mood.onSelfDiscard(s.view.Concealed, len(s.view.OwnMelds))
		return
	}
	s.incVisible(e.Tile)
}

func (s *StateTracker) applyMeldDeclared(e rules.MeldDeclaredEvent) {
	claimedTile := rules.TileInvalid
	if e.RemovedFromRiver && len(s.view.River) > 0 {
		claimedTile = s.view.River[len(s.view.River)-1].Tile
		s.view.River = s.view.River[:len(s.view.River)-1]
	}

	if e.Seat == s.seat {
		s.applySelfMeld(e.Meld, claimedTile)
		s.mood.onSelfMeld(e.Meld, s.view.Concealed, len(s.view.OwnMelds), s.view.RoundWind, s.view.SeatWind)
	} else {
		s.applyOpponentMeld(e.Seat, e.Meld, claimedTile)
		s.mood.onOpponentMeld(len(s.view.PublicMelds[e.Seat]))
	}
	s.appendPublicEvent(handPublicEvent{
		flowerSeat: rules.SeatUnknown,
		text:       formatPublicMeldSummary(s.RelativeRole(e.Seat), e.Meld, len(s.view.PublicMelds[e.Seat])),
	})
}

func formatPublicMeldSummary(role string, meld rules.PublicMeld, meldCount int) string {
	suffix := ""
	if meldCount > 0 {
		suffix = fmt.Sprintf("（第 %d 組吃碰槓）", meldCount)
	}
	switch meld.Kind {
	case rules.MeldConcealedKong:
		// Never inspect or reveal concealed kong tile faces in public banter context.
		return role + "宣告暗槓" + suffix
	case rules.MeldChow:
		if seq := joinValidTileNames(meld.Tiles); seq != "" {
			return role + "吃進" + seq + suffix
		}
		return role + "吃牌" + suffix
	case rules.MeldPong:
		return formatSingleTileMeld(role, "碰了", "碰牌", meld.Tiles, suffix)
	case rules.MeldExposedKong:
		return formatSingleTileMeld(role, "明槓", "明槓", meld.Tiles, suffix)
	case rules.MeldAddedKong:
		return formatSingleTileMeld(role, "加槓", "加槓", meld.Tiles, suffix)
	case rules.MeldUnknown:
		return role + "吃碰槓" + suffix
	default:
		return role + "吃碰槓" + suffix
	}
}

func formatSingleTileMeld(role, verbWithTile, verbFallback string, tiles []rules.Tile, suffix string) string {
	if len(tiles) > 0 && tiles[0].Valid() {
		return role + verbWithTile + tiles[0].String() + suffix
	}
	return role + verbFallback + suffix
}

func joinValidTileNames(tiles []rules.Tile) string {
	var b strings.Builder
	for _, t := range tiles {
		if t.Valid() {
			b.WriteString(t.String())
		}
	}
	return b.String()
}

func formatRiichiSummary(role string, isSelf, isTianTing bool) string {
	if isSelf {
		if isTianTing {
			return "自己宣告天聽"
		}
		return "自己宣告聽牌"
	}
	if isTianTing {
		return role + "宣告天聽了"
	}
	return role + "宣告聽牌了"
}

func (s *StateTracker) applySelfMeld(meld rules.PublicMeld, claimedTile rules.Tile) {
	switch meld.Kind {
	case rules.MeldConcealedKong:
		s.view.JustClaimedTile = rules.TileInvalid
		tile := s.pendingCK
		s.pendingCK = rules.TileInvalid
		if !tile.Valid() && len(meld.Tiles) > 0 {
			tile = meld.Tiles[0]
		}
		if tile.Valid() {
			s.removeFromConcealed(tile, 4)
			meld.Tiles = []rules.Tile{tile, tile, tile, tile}
		}
		s.view.OwnMelds = append(s.view.OwnMelds, meld)
		s.view.PublicMelds[s.seat] = append(s.view.PublicMelds[s.seat], rules.PublicMeld{
			Kind:     rules.MeldConcealedKong,
			FromSeat: meld.FromSeat,
		})
	case rules.MeldAddedKong:
		s.view.JustClaimedTile = rules.TileInvalid
		if len(meld.Tiles) > 0 {
			tile := meld.Tiles[0]
			s.removeFromConcealed(tile, 1)
			upgradePongToAddedKong(s.view.OwnMelds, tile)
			upgradePongToAddedKong(s.view.PublicMelds[s.seat], tile)
		}
	case rules.MeldChow, rules.MeldPong, rules.MeldExposedKong:
		removedClaim := false
		for _, t := range meld.Tiles {
			if !removedClaim && t == claimedTile {
				removedClaim = true
				continue
			}
			s.removeFromConcealed(t, 1)
		}
		if meld.Kind == rules.MeldExposedKong {
			s.view.JustClaimedTile = rules.TileInvalid
		} else {
			s.view.JustClaimedTile = claimedTile
		}
		cloned := rules.PublicMeld{Kind: meld.Kind, Tiles: slices.Clone(meld.Tiles), FromSeat: meld.FromSeat}
		s.view.OwnMelds = append(s.view.OwnMelds, cloned)
		s.view.PublicMelds[s.seat] = append(s.view.PublicMelds[s.seat], cloned)
	case rules.MeldUnknown:
	default:
	}
}

func (s *StateTracker) applyOpponentMeld(seat rules.Seat, meld rules.PublicMeld, claimedTile rules.Tile) {
	switch meld.Kind {
	case rules.MeldAddedKong:
		if len(meld.Tiles) > 0 {
			tile := meld.Tiles[0]
			s.incVisible(tile)
			upgradePongToAddedKong(s.view.PublicMelds[seat], tile)
		}
	case rules.MeldConcealedKong:
		s.view.PublicMelds[seat] = append(s.view.PublicMelds[seat], rules.PublicMeld{
			Kind:     rules.MeldConcealedKong,
			FromSeat: meld.FromSeat,
		})
	case rules.MeldChow, rules.MeldPong, rules.MeldExposedKong:
		skippedClaim := false
		for _, t := range meld.Tiles {
			if !skippedClaim && t == claimedTile {
				skippedClaim = true
				continue
			}
			s.incVisible(t)
		}
		s.view.PublicMelds[seat] = append(s.view.PublicMelds[seat], rules.PublicMeld{
			Kind:     meld.Kind,
			Tiles:    slices.Clone(meld.Tiles),
			FromSeat: meld.FromSeat,
		})
	case rules.MeldUnknown:
	default:
	}
}

func upgradePongToAddedKong(melds []rules.PublicMeld, tile rules.Tile) {
	for i := range melds {
		if melds[i].Kind == rules.MeldPong && len(melds[i].Tiles) > 0 && melds[i].Tiles[0] == tile {
			melds[i].Kind = rules.MeldAddedKong
			melds[i].Tiles = []rules.Tile{tile, tile, tile, tile}
			return
		}
	}
}

func (s *StateTracker) incVisible(tile rules.Tile) {
	if tile >= rules.Wan1 && tile <= rules.NonFlowerMax {
		s.view.VisibleCounts[tile] = min(4, s.view.VisibleCounts[tile]+1)
	}
}

func (s *StateTracker) removeFromConcealed(tile rules.Tile, count int) {
	for range count {
		idx := slices.Index(s.view.Concealed, tile)
		if idx < 0 {
			return
		}
		s.view.Concealed = slices.Delete(s.view.Concealed, idx, idx+1)
	}
}
