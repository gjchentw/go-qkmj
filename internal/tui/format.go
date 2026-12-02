package tui

import (
	"fmt"
	"strings"

	"github.com/gjchentw/go-qkmj/internal/lobby"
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
		fmt.Sprintf("連往 go-qkmj 節點 [%s]", nodeName),
		"歡迎來到 go-qkmj 台灣十六張麻將 " + version,
		"致敬原作者 sywu (吳先祐 Shian-Yow Wu) QKMJ",
		"專案原始碼：https://github.com/gjchentw/go-qkmj",
	}
}

// FormatLoginGreeting formats the post-login greeting banner, optional relief notice, and prompt hint.
func FormatLoginGreeting(acc lobby.AccountInfo, onlineCount int, relief bool, gs GlyphSet) []string {
	stars := strings.Repeat(gs.Star, 3)
	lines := []string{
		fmt.Sprintf("%s 歡迎 %s 來到ＱＫ麻將 %s", stars, acc.Username, stars),
		fmt.Sprintf("%s目前上線人數: %d 人", gs.Bullet, onlineCount),
		fmt.Sprintf("%s名稱:%s", gs.Bullet, acc.Username),
		fmt.Sprintf("%s金額:%d 上線次數:%d 已玩局數:%d", gs.Bullet, acc.Balance, acc.LoginCount, acc.GamesPlayed),
	}
	if relief {
		lines = append(lines, gs.Bullet+"系統已為您補足救濟金至 20000 元！")
	}
	lines = append(lines, "請打 /HELP 查看簡單指令說明，/QUIT 離開")
	return lines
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

// FormatTableListLines formats /table and /free output using full-width seat counts.
func FormatTableListLines(ev lobby.TableListEvent) []string {
	lines := make([]string, 0, 4+len(ev.Tables))
	lines = append(lines,
		"   桌長       人數  附註",
		classicRuleSep,
	)
	for _, tbl := range ev.Tables {
		host := PadRightWidth(tbl.HostUsername, 10, GlyphModeNarrow)
		cnt := PadRightWidth(FormatFullWidthNumber(tbl.SeatedCount, 1), 4, GlyphModeNarrow)
		note := tbl.Note
		if tbl.HasPassword {
			note = "[密碼] " + note
		}
		lines = append(lines, fmt.Sprintf("   %s %s  %s", host, cnt, note))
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

// FormatStatLines formats /stat output for players and built-in bots.
func FormatStatLines(ev lobby.StatEvent, gs GlyphSet) []string {
	rankStr := "無"
	if ev.Rank.Qualified {
		rankStr = fmt.Sprintf("%d/%d", ev.Rank.Rank, ev.Rank.Total)
	}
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
