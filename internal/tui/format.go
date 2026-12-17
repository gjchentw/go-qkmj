package tui

import (
	"fmt"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

const classicRuleSep = "--------------------------------------------------"

// ChatLine represents one styled line in the lobby or table message viewport.
type ChatLine struct {
	Text    string
	IsError bool
	IsHint  bool
}

// WrapByWidth wraps text strictly by display width without splitting multi-column runes.
func WrapByWidth(text string, maxCols int, mode GlyphMode) []string {
	if maxCols <= 0 {
		return []string{text}
	}
	if text == "" {
		return []string{""}
	}
	rawLines := strings.Split(text, "\n")
	out := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		if raw == "" {
			out = append(out, "")
			continue
		}
		var (
			buf strings.Builder
			w   int
		)
		for _, r := range raw {
			rw := RuneDisplayWidth(r, mode)
			if w > 0 && w+rw > maxCols {
				out = append(out, buf.String())
				buf.Reset()
				w = 0
			}
			buf.WriteRune(r)
			w += rw
		}
		out = append(out, buf.String())
	}
	return out
}

// PadRightWidth pads s on the right with ASCII spaces to reach targetCols display width.
func PadRightWidth(s string, targetCols int, mode GlyphMode) string {
	w := StringDisplayWidth(s, mode)
	if w >= targetCols {
		return s
	}
	return s + strings.Repeat(" ", targetCols-w)
}

// FormatWelcomeBanner returns the startup lines shown in the lobby message area before login.
func FormatWelcomeBanner(version, nodeName string) []string {
	return []string{
		fmt.Sprintf("連往 go-qkmj 節點 [%s]  (%s)", nodeName, version),
		"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
	}
}

// FormatLoginGreeting formats the post-login greeting banner, VIP/admin welcome, optional 0.95p4 relief/demotion notice, and prompt hint.
func FormatLoginGreeting(outcome lobby.AuthOutcome, onlineCount int, gs GlyphSet) []string {
	acc := outcome.Account
	stars := strings.Repeat(gs.Star, 3)
	isAdmin := acc.HasRole(lobby.RoleAdmin)
	tier := acc.VIPLevel.Tier()
	maxBase, maxPerFan := rules.ServeStakesCap(acc.VIPLevel, isAdmin)

	var vipLine string
	switch {
	case isAdmin:
		vipLine = gs.Bullet + "親愛的 QKMJ 系統管理者，歡迎光臨！"
	case tier.Level > rules.VIPLevelGeneral:
		vipLine = fmt.Sprintf("%s親愛的%s VIP 使用者，歡迎光臨！", gs.Bullet, tier.Name)
	default:
		vipLine = gs.Bullet + "本站設有 VIP 等級制度，累積經驗值與籌碼即可獲得 VIP 卡！"
	}

	lines := []string{
		fmt.Sprintf("%s 歡迎 %s 來到ＱＫ麻將 %s", stars, acc.Username, stars),
		vipLine,
		fmt.Sprintf("%s目前上線人數: %d 人", gs.Bullet, onlineCount),
		fmt.Sprintf("%s名稱:%s  等級:%s（底/台上限 %d/%d）", gs.Bullet, acc.Username, accountTierLabel(acc), maxBase, maxPerFan),
		fmt.Sprintf("%s金額:%d 經驗值:%d 上線次數:%d 已玩局數:%d", gs.Bullet, acc.Balance, acc.Exp, acc.LoginCount, acc.GamesPlayed),
	}
	if outcome.ReliefGranted {
		lines = append(lines, fmt.Sprintf("%s系統已為您補足救濟金至 %d 元（扣除經驗值 %d）！", gs.Bullet, acc.Balance, outcome.ExpPenalty))
		if outcome.NewVIPLevel < outcome.OldVIPLevel {
			lines = append(lines, fmt.Sprintf("%s因經驗值不足，您的等級已由 %s 降為 %s。", gs.Bullet, outcome.OldVIPLevel.Name(), outcome.NewVIPLevel.Name()))
		}
	}
	lines = append(lines, "請打 /HELP 查看簡單指令說明，/QUIT 離開")
	return lines
}

func accountTierLabel(acc lobby.AccountInfo) string {
	if acc.HasRole(lobby.RoleAdmin) {
		return "管理者"
	}
	return acc.VIPLevel.Name()
}

// FormatHelpLines formats HelpEvent entries aligned to classic QKMJ columns.
func FormatHelpLines(entries []lobby.HelpEntry) []string {
	lines := make([]string, 0, len(entries)+2)
	lines = append(lines, "-----------------   使用說明   -------------------")
	for _, e := range entries {
		cmdCol := PadRightWidth(e.Command, 19, GlyphModeNarrow)
		aliasCol := PadRightWidth(e.Aliases, 11, GlyphModeNarrow)
		lines = append(lines, cmdCol+" "+aliasCol+" "+e.Description)
	}
	lines = append(lines, classicRuleSep)
	return lines
}

// FormatPlayerListLines formats /player and /lurker output matching classic QKMJ style.
func FormatPlayerListLines(ev lobby.PlayerListEvent) []string {
	title := "-------------    目前上線使用者    ---------------"
	wrapAt := 50
	if ev.LurkersOnly {
		title = "-------------   目前閒置之使用者   ---------------"
		wrapAt = 53
	}
	lines := []string{title}
	var cur strings.Builder
	for _, name := range ev.Usernames {
		entry := name + "  "
		if cur.Len() > 0 && StringDisplayWidth(cur.String()+entry, GlyphModeNarrow) > wrapAt {
			lines = append(lines, cur.String())
			cur.Reset()
		}
		cur.WriteString(entry)
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	lines = append(lines, classicRuleSep, fmt.Sprintf("共 %d 人", len(ev.Usernames)))
	return lines
}

// FormatTableListLines formats /table and /free output using full-width seat counts and stakes column.
func FormatTableListLines(ev lobby.TableListEvent) []string {
	lines := make([]string, 0, 4+len(ev.Tables))
	lines = append(lines,
		"   桌長       人數  底/台      附註",
		classicRuleSep,
	)
	for _, tbl := range ev.Tables {
		host := PadRightWidth(tbl.HostUsername, 10, GlyphModeNarrow)
		cnt := PadRightWidth(FormatFullWidthNumber(tbl.SeatedCount, 1), 4, GlyphModeNarrow)
		base, perFan := tbl.Base, tbl.PerFan
		if base <= 0 {
			base = rules.MinTableBase
		}
		if perFan <= 0 {
			perFan = rules.MinTablePerFan
		}
		stakes := PadRightWidth(fmt.Sprintf("%d/%d", base, perFan), 10, GlyphModeNarrow)
		note := tbl.Note
		if tbl.HasPassword {
			note = "[密碼] " + note
		}
		lines = append(lines, fmt.Sprintf("   %s %s  %s %s", host, cnt, stakes, note))
	}
	lines = append(lines, classicRuleSep, fmt.Sprintf("共 %d 桌", len(ev.Tables)))
	return lines
}

// FormatWhoLines formats /who output showing seated members of a table.
func FormatWhoLines(ev lobby.WhoEvent) []string {
	lines := []string{"----------------   此桌使用者   ------------------"}
	var cur strings.Builder
	for _, seat := range ev.Seats {
		label := seat.Username
		if seat.IsBot {
			label += "[AI]"
		}
		entry := label + "   "
		if cur.Len() > 0 && StringDisplayWidth(cur.String()+entry, GlyphModeNarrow) > 53 {
			lines = append(lines, cur.String())
			cur.Reset()
		}
		cur.WriteString(entry)
	}
	if cur.Len() > 0 {
		lines = append(lines, cur.String())
	}
	lines = append(lines, classicRuleSep)
	return lines
}

// FormatFindLines formats /find output for seated, idle, offline, or unknown users.
func FormatFindLines(ev lobby.FindEvent, gs GlyphSet) []string {
	if !ev.Found {
		return []string{fmt.Sprintf("%s沒有 %s 這個人", gs.Bullet, ev.Target)}
	}
	if ev.Online {
		if ev.HostUsername != "" {
			return []string{fmt.Sprintf("%s%s 在 %s 桌內", gs.Bullet, ev.Target, ev.HostUsername)}
		}
		return []string{fmt.Sprintf("%s%s 閒置中", gs.Bullet, ev.Target)}
	}
	lines := []string{fmt.Sprintf("%s%s 不在線上", gs.Bullet, ev.Target)}
	if ev.LastLoginAt != nil {
		lines = append(lines, fmt.Sprintf("%s上次連線時間: %s", gs.Bullet, ev.LastLoginAt.Local().Format("2006-01-02 15:04:05")))
	}
	return lines
}

// FormatStatLines formats /stat output for players and built-in bots including VIP tier, EXP, and online status.
func FormatStatLines(ev lobby.StatEvent, gs GlyphSet) []string {
	rankStr := "無"
	if ev.Rank.Qualified {
		rankStr = fmt.Sprintf("%d/%d", ev.Rank.Rank, ev.Rank.Total)
	}
	status := "不在線上"
	if ev.Online {
		if ev.HostUsername != "" {
			status = fmt.Sprintf("在 %s 桌內", ev.HostUsername)
		} else {
			status = "閒置中"
		}
	}
	maxBase, maxPerFan := rules.ServeStakesCap(ev.Account.VIPLevel, ev.Account.HasRole(lobby.RoleAdmin))
	return []string{
		fmt.Sprintf("%s目前上線人數: %d 人", gs.Bullet, ev.OnlineCount),
		fmt.Sprintf("%s名稱:%s", gs.Bullet, ev.Account.Username),
		fmt.Sprintf("%s金額:%d 排名:%s 上線次數:%d 已玩局數:%d",
			gs.Bullet,
			ev.Account.Balance,
			rankStr,
			ev.Account.LoginCount,
			ev.Account.GamesPlayed,
		),
		fmt.Sprintf("%s經驗值:%d 等級:%s(%d/%d) 狀態:%s",
			gs.Bullet,
			ev.Account.Exp,
			accountTierLabel(ev.Account),
			maxBase,
			maxPerFan,
			status,
		),
	}
}

// FormatLevelUpLines formats an in-table VIP level-up celebration notice.
func FormatLevelUpLines(ev table.LevelUpEvent, gs GlyphSet) []string {
	stars := strings.Repeat(gs.Star, 3)
	tier := ev.NewLevel.Tier()
	return []string{
		fmt.Sprintf("%s 感謝你對 QKMJ 的愛用，%s 已升等為「%s」（底/台上限 %d/%d） %s",
			stars, ev.Username, tier.Name, tier.MaxBase, tier.MaxPerFan, stars),
	}
}

// FormatBotReliefNotice formats an in-table system notice when an AI bot receives QKMJ 0.95p4 tiered bankruptcy relief.
func FormatBotReliefNotice(ev table.BotReliefEvent) string {
	switch {
	case ev.ExpPenalty > 0 && ev.NewLevel < ev.OldLevel:
		return fmt.Sprintf("【系統】%s 獲得救濟金，賭幣補回 %d（扣除經驗值 %d，等級降為 %s）！",
			ev.Username, ev.NewBalance, ev.ExpPenalty, ev.NewLevel.Name())
	case ev.ExpPenalty > 0:
		return fmt.Sprintf("【系統】%s 獲得救濟金，賭幣補回 %d（扣除經驗值 %d）！",
			ev.Username, ev.NewBalance, ev.ExpPenalty)
	default:
		return fmt.Sprintf("【系統】%s 獲得救濟金，賭幣補回 %d！", ev.Username, ev.NewBalance)
	}
}

// FormatBlockListLines formats /blocks output.
func FormatBlockListLines(ev lobby.BlockListEvent, gs GlyphSet) []string {
	if len(ev.Blocked) == 0 {
		return []string{gs.Bullet + "您的個人黑名單目前為空"}
	}
	return []string{
		gs.Bullet + "個人黑名單：" + strings.Join(ev.Blocked, ", "),
	}
}
