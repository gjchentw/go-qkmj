package bot

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// HeuristicPolicy implements a pure-Go Taiwan 16-tile Mahjong decision policy
// used as both a deterministic baseline and an automatic live fallback when
// an external Decision AI call fails, times out, or hits rate limits.
type HeuristicPolicy struct{}

var _ DecisionPolicy = (*HeuristicPolicy)(nil)

// NewHeuristicPolicy creates a stateless local Taiwan 16-tile heuristic DecisionPolicy.
func NewHeuristicPolicy() *HeuristicPolicy {
	return &HeuristicPolicy{}
}

// Decide selects one legal rules.PlayerAction from req.Options.
func (p *HeuristicPolicy) Decide(ctx context.Context, req DecisionRequest) (rules.PlayerAction, error) {
	if ctx != nil && ctx.Err() != nil {
		return rules.PlayerAction{}, ctx.Err()
	}
	if len(req.Options) == 0 {
		return rules.PlayerAction{}, ErrEmptyOptions
	}
	if len(req.Options) == 1 {
		return req.Options[0].Action, nil
	}

	switch req.Kind {
	case DecisionDiscard:
		return p.decideDiscard(req), nil
	case DecisionSelfDeclare:
		return p.decideSelfDeclare(req), nil
	case DecisionClaim:
		return p.decideClaim(req), nil
	case DecisionChowChoice:
		return p.decideChowChoice(req), nil
	case DecisionUnknown:
		return req.Options[0].Action, nil
	default:
		return req.Options[0].Action, nil
	}
}

func (p *HeuristicPolicy) decideDiscard(req DecisionRequest) rules.PlayerAction {
	eval := newDiscardBaseEvaluator(req.State)
	if bestRiichi := bestRiichiDiscardOption(req, eval); bestRiichi != nil {
		return bestRiichi.Action
	}

	avoidTile := rules.TileInvalid
	if req.State.JustClaimedTile.Valid() && hasAlternativeDiscardOption(req.Options, req.State.JustClaimedTile) {
		avoidTile = req.State.JustClaimedTile
	}

	var bestOpt CandidateOption
	hasBest := false
	bestScore := 0
	for _, opt := range req.Options {
		if opt.Action.DeclareRiichi {
			continue
		}
		if avoidTile.Valid() && opt.Action.Tile == avoidTile {
			continue
		}
		sc := scoreDiscardFeature(req.State, eval.evaluate(opt.Action.Tile))
		if !hasBest || sc > bestScore {
			bestScore = sc
			bestOpt = opt
			hasBest = true
		}
	}
	if !hasBest {
		return req.Options[0].Action
	}
	return bestOpt.Action
}

func hasAlternativeDiscardOption(opts []CandidateOption, excluded rules.Tile) bool {
	for _, opt := range opts {
		if opt.Action.DeclareRiichi {
			continue
		}
		if opt.Action.Tile.Valid() && opt.Action.Tile != excluded {
			return true
		}
	}
	return false
}

func bestRiichiDiscardOption(req DecisionRequest, eval discardBaseEvaluator) *CandidateOption {
	if !isConcealedOwnMelds(req.State.OwnMelds) {
		return nil
	}
	firstRound := isFirstRoundUnbroken(req.State)
	var best *CandidateOption
	bestRank := -1
	for i := range req.Options {
		opt := &req.Options[i]
		if !opt.Action.DeclareRiichi {
			continue
		}
		feat := eval.evaluate(opt.Action.Tile)
		afterConcealed := removeTileCopies(req.State.Concealed, opt.Action.Tile, 1)
		fan := EvaluateTenpaiFan(req.State, afterConcealed, true)
		eligible := (firstRound && feat.Ukeire >= 1) || feat.Ukeire >= 4 || (feat.Ukeire >= 3 && fan.MaxFan >= bigHandFanThreshold)
		if !eligible {
			continue
		}
		rank := fan.Potential*100 + feat.Ukeire*10
		if firstRound {
			rank += 10000
		}
		if rank > bestRank {
			bestRank = rank
			best = opt
		}
	}
	return best
}

func scoreDiscardFeature(view BoardView, feat DiscardFeature) int {
	score := -feat.ShantenAfter*10000 + feat.Ukeire*120 + discardFanBonus(view, feat)
	score += discardSafetyAdjustment(view, feat)
	score += discardTileTieBreak(view, feat.Tile)
	return score
}

func discardFanBonus(view BoardView, feat DiscardFeature) int {
	if feat.ShantenAfter <= 0 {
		// Completed tenpai always enjoys a strong base advantage so construction-phase big-hand
		// bonuses never cause breaking an existing tenpai hand.
		return 6000 + feat.Fan.Potential*800
	}
	if isEarlyMidGame(view) && feat.Fan.IsBigHand {
		// Allow at most +1 shanten tolerance (10000) in early/mid game to preserve 4+ fan big-hand routes,
		// while staying strictly below +2 shanten (20000) and below completed tenpai.
		return min(15500, 11800+feat.Fan.Potential*450)
	}
	if feat.Fan.Potential > 0 {
		return min(2400, feat.Fan.Potential*450)
	}
	return 0
}

func discardSafetyAdjustment(view BoardView, feat DiscardFeature) int {
	oppRiichi := hasOpponentRiichi(view)
	if oppRiichi && feat.ShantenAfter >= 2 && !feat.Fan.IsBigHand {
		adj := -feat.DangerScore * 160
		if feat.IsGenbutsu {
			adj += 14000
		}
		return adj
	}
	adj := -feat.DangerScore * 8
	if feat.IsGenbutsu {
		adj += 80
	}
	return adj
}

func discardTileTieBreak(view BoardView, tile rules.Tile) int {
	if tile.IsHonor() {
		if isValueHonor(tile, view.RoundWind, view.SeatWind) {
			copies := countTileCopies(view.Concealed, tile)
			if copies >= 2 {
				return -120
			}
			return 5
		}
		return 15
	}
	if tile.IsTerminal() {
		return 8
	}
	return 0
}

func countTileCopies(tiles []rules.Tile, target rules.Tile) int {
	n := 0
	for _, t := range tiles {
		if t == target {
			n++
		}
	}
	return n
}

func (p *HeuristicPolicy) decideSelfDeclare(req DecisionRequest) rules.PlayerAction {
	// 1. Always take self-draw win.
	for _, opt := range req.Options {
		if opt.Action.SelfDeclare == rules.SelfDeclareSelfWin {
			return opt.Action
		}
	}

	// 2. Declare nine-terminals draw only if hand is weak (shanten >= 3).
	baseShanten := Shanten16(req.State.Concealed, len(req.State.OwnMelds))
	if baseShanten >= 3 {
		for _, opt := range req.Options {
			if opt.Action.SelfDeclare == rules.SelfDeclareNineTerminals {
				return opt.Action
			}
		}
	}

	// 3. Take concealed kong if it does not worsen shanten; take added kong if no opponent is Riichi.
	if act, ok := pickSafeKongOption(req, baseShanten); ok {
		return act
	}

	// 4. Default to Pass so the bot enters normal discard evaluation.
	for _, opt := range req.Options {
		if opt.Action.SelfDeclare == rules.SelfDeclarePass {
			return opt.Action
		}
	}
	return req.Options[0].Action
}

func pickSafeKongOption(req DecisionRequest, baseShanten int) (rules.PlayerAction, bool) {
	anyOppRiichi := hasOpponentRiichi(req.State)
	for _, opt := range req.Options {
		switch opt.Action.SelfDeclare {
		case rules.SelfDeclareConcealedKong:
			after := removeTileCopies(req.State.Concealed, opt.Action.Tile, 4)
			if Shanten16(after, len(req.State.OwnMelds)+1) <= baseShanten {
				return opt.Action, true
			}
		case rules.SelfDeclareAddedKong:
			if !anyOppRiichi {
				return opt.Action, true
			}
		case rules.SelfDeclareUnknown, rules.SelfDeclarePass, rules.SelfDeclareSelfWin, rules.SelfDeclareNineTerminals:
		}
	}
	return rules.PlayerAction{}, false
}

func (p *HeuristicPolicy) decideClaim(req DecisionRequest) rules.PlayerAction {
	// 1. Always take ClaimWin (discard win, rob kong, or flower win).
	for _, opt := range req.Options {
		if opt.Action.Claim == rules.ClaimWin {
			return opt.Action
		}
	}

	baseShanten := Shanten16(req.State.Concealed, len(req.State.OwnMelds))
	bestOpt := findPassClaim(req.Options)
	bestGain := 0
	trigger := req.TriggerTile
	if !trigger.Valid() {
		trigger = lastRiverTile(req.State)
	}

	for _, opt := range req.Options {
		gain := evaluateClaimGain(req.State, trigger, baseShanten, opt.Action)
		if gain > bestGain {
			bestGain = gain
			bestOpt = opt
		}
	}
	return bestOpt.Action
}

func evaluateClaimGain(view BoardView, trigger rules.Tile, baseShanten int, act rules.PlayerAction) int {
	switch act.Claim {
	case rules.ClaimPong:
		return evaluatePongClaimGain(view, trigger, baseShanten)
	case rules.ClaimKong:
		if hasOpponentRiichi(view) || !trigger.Valid() {
			return 0
		}
		after := removeTileCopies(view.Concealed, trigger, 3)
		nextShanten := Shanten16(after, len(view.OwnMelds)+1)
		if nextShanten <= baseShanten {
			return (baseShanten-nextShanten)*80 + 15
		}
		return 0
	case rules.ClaimChow:
		return evaluateChowClaimGain(view, trigger, baseShanten, act.Chow)
	case rules.ClaimUnknown, rules.ClaimPass, rules.ClaimWin:
		return 0
	default:
		return 0
	}
}

func isRedundantPongFromTriplet(concealed []rules.Tile, trigger rules.Tile) bool {
	return trigger.Valid() && countTileCopies(concealed, trigger) >= 3
}

func evaluatePongClaimGain(view BoardView, trigger rules.Tile, baseShanten int) int {
	if !trigger.Valid() || isRedundantPongFromTriplet(view.Concealed, trigger) {
		return 0
	}
	after := removeTileCopies(view.Concealed, trigger, 2)
	nextShanten, ok := bestDiscardShantenExcluding(after, len(view.OwnMelds)+1, trigger)
	if !ok || nextShanten > baseShanten {
		return 0
	}
	afterMelds := appendOwnMeldCopy(view.OwnMelds, rules.PublicMeld{
		Kind:  rules.MeldPong,
		Tiles: []rules.Tile{trigger, trigger, trigger},
	})
	afterFan := EvaluateHandPotential(view, after, afterMelds)
	valHonor := isValueHonor(trigger, view.RoundWind, view.SeatWind)

	// Protect concealed hand against early/mid-game zero-fan non-value pongs that do not reach tenpai.
	if isConcealedOwnMelds(view.OwnMelds) && isEarlyMidGame(view) && nextShanten > 0 && !valHonor && !afterFan.IsBigHand {
		return 0
	}

	improvement := baseShanten - nextShanten
	bonus := 0
	if valHonor {
		bonus += 60
	}
	if afterFan.IsBigHand {
		bonus += 80
	}
	if nextShanten == 0 {
		bonus += 60
	}
	if improvement > 0 {
		return improvement*100 + bonus
	}
	return bonus
}

func evaluateChowClaimGain(view BoardView, trigger rules.Tile, baseShanten int, chow rules.ChowOption) int {
	if !trigger.Valid() || chow == (rules.ChowOption{}) {
		return 0
	}
	after := removeChowFromConcealed(view.Concealed, chow, trigger)
	nextShanten, ok := bestDiscardShantenExcluding(after, len(view.OwnMelds)+1, trigger)
	if !ok {
		return 0
	}
	improvement := baseShanten - nextShanten
	if improvement <= 0 {
		return 0
	}
	afterMelds := appendOwnMeldCopy(view.OwnMelds, rules.PublicMeld{
		Kind:  rules.MeldChow,
		Tiles: slices.Clone(chow.Tiles[:]),
	})
	afterFan := EvaluateHandPotential(view, after, afterMelds)

	// Protect concealed hand against early/mid-game zero-fan chows that neither reach tenpai nor build a big hand.
	if isConcealedOwnMelds(view.OwnMelds) && isEarlyMidGame(view) && nextShanten > 0 && !afterFan.IsBigHand && afterFan.Potential < 2 {
		return 0
	}

	gain := improvement * 70
	if afterFan.IsBigHand {
		gain += 60
	}
	if nextShanten == 0 {
		gain += 50
	}
	return gain
}

func appendOwnMeldCopy(melds []rules.PublicMeld, extra rules.PublicMeld) []rules.PublicMeld {
	out := make([]rules.PublicMeld, len(melds)+1)
	copy(out, melds)
	out[len(melds)] = extra
	return out
}

func (p *HeuristicPolicy) decideChowChoice(req DecisionRequest) rules.PlayerAction {
	trigger := req.TriggerTile
	if !trigger.Valid() {
		trigger = lastRiverTile(req.State)
	}
	bestOpt := req.Options[0]
	bestShanten := 99
	for _, opt := range req.Options {
		after := removeChowFromConcealed(req.State.Concealed, opt.Action.Chow, trigger)
		sh, ok := bestDiscardShantenExcluding(after, len(req.State.OwnMelds)+1, trigger)
		if !ok {
			sh = bestDiscardShanten(after, len(req.State.OwnMelds)+1)
		}
		if sh < bestShanten {
			bestShanten = sh
			bestOpt = opt
		}
	}
	return bestOpt.Action
}

func findPassClaim(options []CandidateOption) CandidateOption {
	for _, opt := range options {
		if opt.Action.Claim == rules.ClaimPass {
			return opt
		}
	}
	return options[0]
}

func bestDiscardShanten(concealed []rules.Tile, meldCount int) int {
	sh, ok := bestDiscardShantenExcluding(concealed, meldCount, rules.TileInvalid)
	if !ok {
		return Shanten16(concealed, meldCount)
	}
	return sh
}

func bestDiscardShantenExcluding(concealed []rules.Tile, meldCount int, excluded rules.Tile) (int, bool) {
	if len(concealed) == 0 {
		return Shanten16(concealed, meldCount), false
	}
	best := 99
	found := false
	seen := make(map[rules.Tile]bool, len(concealed))
	for _, t := range concealed {
		if (excluded.Valid() && t == excluded) || seen[t] {
			continue
		}
		seen[t] = true
		found = true
		after := removeTileCopies(concealed, t, 1)
		if sh := Shanten16(after, meldCount); sh < best {
			best = sh
		}
	}
	return best, found
}

func hasOpponentRiichi(view BoardView) bool {
	for seat, r := range view.OpponentRiichi {
		if r && seat != view.Seat {
			return true
		}
	}
	return false
}

func isValueHonor(tile rules.Tile, roundWind, seatWind rules.Wind) bool {
	if tile.Suit() == rules.SuitDragon {
		return true
	}
	return tile == roundWind.Tile() || tile == seatWind.Tile()
}

func lastRiverTile(view BoardView) rules.Tile {
	if len(view.River) == 0 {
		return rules.TileInvalid
	}
	return view.River[len(view.River)-1].Tile
}

func removeTileCopies(src []rules.Tile, tile rules.Tile, count int) []rules.Tile {
	out := make([]rules.Tile, 0, len(src))
	removed := 0
	for _, t := range src {
		if t == tile && removed < count {
			removed++
			continue
		}
		out = append(out, t)
	}
	return out
}

func removeChowFromConcealed(src []rules.Tile, chow rules.ChowOption, trigger rules.Tile) []rules.Tile {
	out := slices.Clone(src)
	skippedTrigger := false
	for _, t := range chow.Tiles {
		if !skippedTrigger && t == trigger {
			skippedTrigger = true
			continue
		}
		out = removeTileCopies(out, t, 1)
	}
	return out
}

// BuildDiscardRequest builds a closed-set DecisionRequest for discarding a tile on the bot's turn.
func BuildDiscardRequest(view BoardView, includeHints bool) DecisionRequest {
	req := DecisionRequest{
		Kind:       DecisionDiscard,
		Seat:       view.Seat,
		State:      view,
		PromptText: formatBoardContext(view, "請選擇打出一張手牌"),
	}

	// Riichi locks discard strictly to the last drawn tile.
	if view.SelfRiichi && view.LastDrawn.Valid() && !view.LastDrawn.IsFlower() {
		opt := CandidateOption{
			Key:   "discard_" + tileASCIIKey(view.LastDrawn),
			Label: fmt.Sprintf("打出%s（立直鎖定）", view.LastDrawn),
			Action: rules.PlayerAction{
				Seat: view.Seat,
				Kind: rules.ActionDiscard,
				Tile: view.LastDrawn,
			},
		}
		if includeHints {
			opt.Hint = EvaluateDiscard(view, view.LastDrawn).FormatHint()
		}
		req.Options = []CandidateOption{opt}
		return req
	}

	var eval discardBaseEvaluator
	if includeHints {
		eval = newDiscardBaseEvaluator(view)
	}
	avoidTile := rules.TileInvalid
	if view.JustClaimedTile.Valid() && hasAlternativeDiscard(view.Concealed, view.JustClaimedTile) {
		avoidTile = view.JustClaimedTile
	}
	seen := make(map[rules.Tile]bool, len(view.Concealed))
	opts := make([]CandidateOption, 0, len(view.Concealed))
	for _, t := range view.Concealed {
		if !t.Valid() || t.IsFlower() || seen[t] || (avoidTile.Valid() && t == avoidTile) {
			continue
		}
		seen[t] = true
		opt := CandidateOption{
			Key:   "discard_" + tileASCIIKey(t),
			Label: fmt.Sprintf("打出%s", t),
			Action: rules.PlayerAction{
				Seat: view.Seat,
				Kind: rules.ActionDiscard,
				Tile: t,
			},
		}
		if includeHints {
			opt.Hint = eval.evaluate(t).FormatHint()
		}
		opts = append(opts, opt)
	}
	opts = appendRiichiDiscardOptions(opts, view, &eval, includeHints)
	req.Options = opts
	return req
}

func hasAlternativeDiscard(concealed []rules.Tile, excluded rules.Tile) bool {
	for _, t := range concealed {
		if t.Valid() && !t.IsFlower() && t != excluded {
			return true
		}
	}
	return false
}

func appendRiichiDiscardOptions(opts []CandidateOption, view BoardView, eval *discardBaseEvaluator, includeHints bool) []CandidateOption {
	if view.SelfRiichi || view.PassedWin || view.DrawableRemaining <= 0 || !isConcealedOwnMelds(view.OwnMelds) {
		return opts
	}
	firstRound := isFirstRoundUnbroken(view)
	for _, t := range rules.FindRiichiDiscardTiles(view.Concealed, ownMeldsToRules(view.OwnMelds)) {
		opt := CandidateOption{
			Key:   "riichi_" + tileASCIIKey(t),
			Label: fmt.Sprintf("打出%s並宣告聽牌", t),
			Action: rules.PlayerAction{
				Seat:          view.Seat,
				Kind:          rules.ActionDiscard,
				Tile:          t,
				DeclareRiichi: true,
			},
		}
		if includeHints {
			feat := eval.evaluate(t)
			feat.Fan = EvaluateTenpaiFan(view, removeTileCopies(view.Concealed, t, 1), true)
			riichiTag := "報聽+1台(鎖手牌)"
			if firstRound {
				riichiTag = "天聽+8台"
			}
			opt.Hint = feat.FormatHint() + ", " + riichiTag
		}
		opts = append(opts, opt)
	}
	return opts
}

func isConcealedOwnMelds(melds []rules.PublicMeld) bool {
	for _, m := range melds {
		if m.Kind.BreaksConcealed() {
			return false
		}
	}
	return true
}

func ownMeldsToRules(melds []rules.PublicMeld) []rules.Meld {
	if len(melds) == 0 {
		return nil
	}
	out := make([]rules.Meld, len(melds))
	for i, m := range melds {
		out[i] = rules.Meld(m)
	}
	return out
}

// BuildSelfDeclareRequest builds a closed-set DecisionRequest for SelfDeclarePromptEvent.
func BuildSelfDeclareRequest(view BoardView, prompt rules.SelfDeclarePromptEvent, includeHints bool) DecisionRequest {
	baseShanten := Shanten16(view.Concealed, len(view.OwnMelds))
	opts := make([]CandidateOption, 0, 4+len(prompt.ConcealedKongTiles)+len(prompt.AddedKongTiles))

	if prompt.CanSelfWin {
		opt := CandidateOption{
			Key:   "self_win",
			Label: "宣告自摸胡牌",
			Action: rules.PlayerAction{
				Seat:        view.Seat,
				Kind:        rules.ActionSelfDeclare,
				SelfDeclare: rules.SelfDeclareSelfWin,
			},
		}
		if includeHints {
			opt.Hint = "立即胡牌得分"
		}
		opts = append(opts, opt)
	}

	for _, t := range prompt.ConcealedKongTiles {
		opt := CandidateOption{
			Key:   "self_ckong_" + tileASCIIKey(t),
			Label: fmt.Sprintf("宣告暗槓%s", t),
			Action: rules.PlayerAction{
				Seat:        view.Seat,
				Kind:        rules.ActionSelfDeclare,
				SelfDeclare: rules.SelfDeclareConcealedKong,
				Tile:        t,
			},
		}
		if includeHints {
			after := removeTileCopies(view.Concealed, t, 4)
			opt.Hint = fmt.Sprintf("暗槓後向聽%d", Shanten16(after, len(view.OwnMelds)+1))
		}
		opts = append(opts, opt)
	}

	for _, t := range prompt.AddedKongTiles {
		opt := CandidateOption{
			Key:   "self_akong_" + tileASCIIKey(t),
			Label: fmt.Sprintf("宣告加槓%s", t),
			Action: rules.PlayerAction{
				Seat:        view.Seat,
				Kind:        rules.ActionSelfDeclare,
				SelfDeclare: rules.SelfDeclareAddedKong,
				Tile:        t,
			},
		}
		if includeHints {
			opt.Hint = "加槓補摸一張（注意他家搶槓風險）"
		}
		opts = append(opts, opt)
	}

	if prompt.CanNineTerminals {
		opt := CandidateOption{
			Key:   "self_nine_terminals",
			Label: "宣告九種九牌流局",
			Action: rules.PlayerAction{
				Seat:        view.Seat,
				Kind:        rules.ActionSelfDeclare,
				SelfDeclare: rules.SelfDeclareNineTerminals,
			},
		}
		if includeHints {
			opt.Hint = fmt.Sprintf("目前向聽%d", baseShanten)
		}
		opts = append(opts, opt)
	}

	passOpt := CandidateOption{
		Key:   "self_pass",
		Label: "跳過自宣告，進入出牌",
		Action: rules.PlayerAction{
			Seat:        view.Seat,
			Kind:        rules.ActionSelfDeclare,
			SelfDeclare: rules.SelfDeclarePass,
		},
	}
	if includeHints {
		passOpt.Hint = fmt.Sprintf("維持手牌向聽%d", baseShanten)
	}
	opts = append(opts, passOpt)

	return DecisionRequest{
		Kind:       DecisionSelfDeclare,
		Seat:       view.Seat,
		State:      view,
		Options:    opts,
		PromptText: formatBoardContext(view, "請選擇自摸／立直／暗槓／加槓或跳過"),
	}
}

// BuildClaimRequest builds a closed-set DecisionRequest for ClaimPromptEvent.
func BuildClaimRequest(view BoardView, prompt rules.ClaimPromptEvent, includeHints bool) DecisionRequest {
	baseShanten := Shanten16(view.Concealed, len(view.OwnMelds))
	opts := make([]CandidateOption, 0, len(prompt.Options)+len(prompt.ChowOptions))

	for _, ck := range prompt.Options {
		switch ck {
		case rules.ClaimWin:
			opt := CandidateOption{
				Key:   "claim_win",
				Label: fmt.Sprintf("胡牌（%s）", prompt.TriggerTile),
				Action: rules.PlayerAction{
					Seat:  view.Seat,
					Kind:  rules.ActionClaim,
					Claim: rules.ClaimWin,
				},
			}
			if includeHints {
				opt.Hint = "立即胡牌得分"
			}
			opts = append(opts, opt)
		case rules.ClaimKong:
			opt := CandidateOption{
				Key:   "claim_kong",
				Label: fmt.Sprintf("明槓%s", prompt.TriggerTile),
				Action: rules.PlayerAction{
					Seat:  view.Seat,
					Kind:  rules.ActionClaim,
					Claim: rules.ClaimKong,
				},
			}
			if includeHints {
				after := removeTileCopies(view.Concealed, prompt.TriggerTile, 3)
				opt.Hint = fmt.Sprintf("明槓後向聽%d", Shanten16(after, len(view.OwnMelds)+1))
			}
			opts = append(opts, opt)
		case rules.ClaimPong:
			if isRedundantPongFromTriplet(view.Concealed, prompt.TriggerTile) {
				continue
			}
			opt := CandidateOption{
				Key:   "claim_pong",
				Label: fmt.Sprintf("碰%s", prompt.TriggerTile),
				Action: rules.PlayerAction{
					Seat:  view.Seat,
					Kind:  rules.ActionClaim,
					Claim: rules.ClaimPong,
				},
			}
			if includeHints {
				after := removeTileCopies(view.Concealed, prompt.TriggerTile, 2)
				nextShanten, ok := bestDiscardShantenExcluding(after, len(view.OwnMelds)+1, prompt.TriggerTile)
				if !ok {
					nextShanten = bestDiscardShanten(after, len(view.OwnMelds)+1)
				}
				afterMelds := appendOwnMeldCopy(view.OwnMelds, rules.PublicMeld{
					Kind:  rules.MeldPong,
					Tiles: []rules.Tile{prompt.TriggerTile, prompt.TriggerTile, prompt.TriggerTile},
				})
				opt.Hint = formatClaimActionHint("碰牌後", baseShanten, nextShanten, view, prompt.TriggerTile, true, after, afterMelds)
			}
			opts = append(opts, opt)
		case rules.ClaimChow:
			opts = append(opts, buildClaimChowOptions(view, prompt, baseShanten, includeHints)...)
		case rules.ClaimPass:
			opts = append(opts, newClaimPassOption(view, baseShanten, includeHints))
		case rules.ClaimUnknown:
		}
	}

	if !hasClaimPass(opts) {
		opts = append(opts, newClaimPassOption(view, baseShanten, includeHints))
	}

	return DecisionRequest{
		Kind:        DecisionClaim,
		Seat:        view.Seat,
		TriggerTile: prompt.TriggerTile,
		State:       view,
		Options:     opts,
		PromptText:  formatBoardContext(view, fmt.Sprintf("他家打出/觸發 %s，請選擇是否鳴牌或胡牌", prompt.TriggerTile)),
	}
}

func newClaimPassOption(view BoardView, baseShanten int, includeHints bool) CandidateOption {
	opt := CandidateOption{
		Key:   "claim_pass",
		Label: "放棄鳴牌（過）",
		Action: rules.PlayerAction{
			Seat:  view.Seat,
			Kind:  rules.ActionClaim,
			Claim: rules.ClaimPass,
		},
	}
	if includeHints {
		hint := fmt.Sprintf("現狀向聽%d", baseShanten)
		if pot := EvaluateHandPotential(view, view.Concealed, view.OwnMelds); pot.IsBigHand {
			if potHint := pot.FormatPotentialHint(); potHint != "" {
				hint += ", " + potHint
			}
		}
		opt.Hint = hint
	}
	return opt
}

func formatClaimActionHint(
	prefix string,
	baseShanten, nextShanten int,
	view BoardView,
	trigger rules.Tile,
	isPong bool,
	after []rules.Tile,
	afterMelds []rules.PublicMeld,
) string {
	hint := fmt.Sprintf("%s向聽%d→%d", prefix, baseShanten, nextShanten)
	if nextShanten == 0 {
		hint += ", 聽牌"
	}
	if isPong && isValueHonor(trigger, view.RoundWind, view.SeatWind) {
		hint += ", 役牌"
	}
	if pot := EvaluateHandPotential(view, after, afterMelds); pot.IsBigHand {
		if potHint := pot.FormatPotentialHint(); potHint != "" {
			hint += ", " + potHint
		}
	}
	return hint
}

func buildClaimChowOptions(
	view BoardView,
	prompt rules.ClaimPromptEvent,
	baseShanten int,
	includeHints bool,
) []CandidateOption {
	if len(prompt.ChowOptions) == 0 {
		return []CandidateOption{{
			Key:   "claim_chow",
			Label: fmt.Sprintf("吃%s", prompt.TriggerTile),
			Action: rules.PlayerAction{
				Seat:  view.Seat,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimChow,
			},
		}}
	}
	opts := make([]CandidateOption, 0, len(prompt.ChowOptions))
	for i, ch := range prompt.ChowOptions {
		after := removeChowFromConcealed(view.Concealed, ch, prompt.TriggerTile)
		nextShanten, ok := bestDiscardShantenExcluding(after, len(view.OwnMelds)+1, prompt.TriggerTile)
		if countTileCopies(after, prompt.TriggerTile) > 0 && (!ok || nextShanten >= baseShanten) {
			continue
		}
		opt := CandidateOption{
			Key:   fmt.Sprintf("claim_chow_%d", i),
			Label: fmt.Sprintf("吃%s（%s%s%s）", prompt.TriggerTile, ch.Tiles[0], ch.Tiles[1], ch.Tiles[2]),
			Action: rules.PlayerAction{
				Seat:  view.Seat,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimChow,
				Chow:  ch,
			},
		}
		if includeHints {
			if !ok {
				nextShanten = bestDiscardShanten(after, len(view.OwnMelds)+1)
			}
			afterMelds := appendOwnMeldCopy(view.OwnMelds, rules.PublicMeld{
				Kind:  rules.MeldChow,
				Tiles: slices.Clone(ch.Tiles[:]),
			})
			opt.Hint = formatClaimActionHint("吃牌後", baseShanten, nextShanten, view, prompt.TriggerTile, false, after, afterMelds)
		}
		opts = append(opts, opt)
	}
	return opts
}

func hasClaimPass(opts []CandidateOption) bool {
	for _, o := range opts {
		if o.Action.Claim == rules.ClaimPass {
			return true
		}
	}
	return false
}

// BuildChowChoiceRequest builds a closed-set DecisionRequest for ChowChoicePromptEvent.
func BuildChowChoiceRequest(view BoardView, prompt rules.ChowChoicePromptEvent, includeHints bool) DecisionRequest {
	baseShanten := Shanten16(view.Concealed, len(view.OwnMelds))
	opts := make([]CandidateOption, 0, len(prompt.Choices))
	for i, ch := range prompt.Choices {
		opt := CandidateOption{
			Key:   fmt.Sprintf("chow_%d", i),
			Label: fmt.Sprintf("選擇吃牌組合 %s%s%s", ch.Tiles[0], ch.Tiles[1], ch.Tiles[2]),
			Action: rules.PlayerAction{
				Seat:  view.Seat,
				Kind:  rules.ActionClaim,
				Claim: rules.ClaimChow,
				Chow:  ch,
			},
		}
		if includeHints {
			after := removeChowFromConcealed(view.Concealed, ch, prompt.TriggerTile)
			opt.Hint = fmt.Sprintf("吃牌後向聽%d→%d", baseShanten, bestDiscardShanten(after, len(view.OwnMelds)+1))
		}
		opts = append(opts, opt)
	}
	return DecisionRequest{
		Kind:        DecisionChowChoice,
		Seat:        view.Seat,
		TriggerTile: prompt.TriggerTile,
		State:       view,
		Options:     opts,
		PromptText:  formatBoardContext(view, fmt.Sprintf("請選擇吃 %s 的順子組合", prompt.TriggerTile)),
	}
}

func formatBoardContext(view BoardView, task string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "台灣16張麻將｜%s風圈｜自風%s｜剩餘%d張｜連莊%d\n",
		view.RoundWind, view.SeatWind, view.DrawableRemaining, view.DealerStreak)
	b.WriteString("自己手牌：")
	for i, t := range view.Concealed {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(t.String())
	}
	fmt.Fprintf(&b, "（副露%d組）\n", len(view.OwnMelds))
	appendOpponentMelds(&b, view)
	if hasOpponentRiichi(view) {
		b.WriteString("警告：有他家已宣告立直\n")
	}
	if len(view.River) > 0 {
		b.WriteString("已捨牌：")
		for i, rec := range view.River {
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(rec.Tile.String())
		}
		b.WriteByte('\n')
	}
	b.WriteString("任務：")
	b.WriteString(task)
	b.WriteByte('\n')
	return b.String()
}

func appendOpponentMelds(b *strings.Builder, view BoardView) {
	if !view.Seat.Valid() || len(view.PublicMelds) == 0 {
		return
	}
	opponents := [3]struct {
		seat  rules.Seat
		label string
	}{
		{seat: view.Seat.Next(), label: "下家"},
		{seat: view.Seat.Opposite(), label: "對家"},
		{seat: view.Seat.Prev(), label: "上家"},
	}
	parts := make([]string, 0, len(opponents))
	for _, opp := range opponents {
		melds := view.PublicMelds[opp.seat]
		if len(melds) == 0 {
			continue
		}
		formatted := make([]string, 0, len(melds))
		for _, m := range melds {
			if s := formatPublicMeldForDecision(m); s != "" {
				formatted = append(formatted, s)
			}
		}
		if len(formatted) > 0 {
			parts = append(parts, opp.label+"："+strings.Join(formatted, "、"))
		}
	}
	if len(parts) == 0 {
		return
	}
	b.WriteString("他家副露：")
	b.WriteString(strings.Join(parts, "；"))
	b.WriteByte('\n')
}

func formatPublicMeldForDecision(m rules.PublicMeld) string {
	switch m.Kind {
	case rules.MeldConcealedKong:
		// Never inspect or reveal concealed kong tile faces in decision context.
		return "暗槓"
	case rules.MeldChow:
		return "吃" + joinValidTileNames(m.Tiles)
	case rules.MeldPong:
		return "碰" + joinValidTileNames(m.Tiles)
	case rules.MeldExposedKong:
		return "明槓" + joinValidTileNames(m.Tiles)
	case rules.MeldAddedKong:
		return "加槓" + joinValidTileNames(m.Tiles)
	case rules.MeldUnknown:
		return ""
	default:
		return ""
	}
}

func tileASCIIKey(t rules.Tile) string {
	switch t.Suit() {
	case rules.SuitWan:
		return fmt.Sprintf("w%d", t.Rank())
	case rules.SuitSuo:
		return fmt.Sprintf("s%d", t.Rank())
	case rules.SuitTong:
		return fmt.Sprintf("t%d", t.Rank())
	case rules.SuitWind, rules.SuitDragon:
		return honorASCIIKey(t)
	case rules.SuitFlower, rules.SuitUnknown:
		return fmt.Sprintf("tile_%d", t)
	default:
		return fmt.Sprintf("tile_%d", t)
	}
}

func honorASCIIKey(t rules.Tile) string {
	switch t {
	case rules.EastWind:
		return "east"
	case rules.SouthWind:
		return "south"
	case rules.WestWind:
		return "west"
	case rules.NorthWind:
		return "north"
	case rules.RedDragon:
		return "red"
	case rules.WhiteDragon:
		return "white"
	case rules.GreenDragon:
		return "green"
	default:
		return fmt.Sprintf("honor_%d", t)
	}
}
