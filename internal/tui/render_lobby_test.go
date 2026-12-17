package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/lobby"
	"github.com/gjchentw/go-qkmj/internal/rules"
	"github.com/gjchentw/go-qkmj/internal/table"
)

func TestLineEditor_ChineseEditingWidthCapAndHistory(t *testing.T) {
	t.Parallel()

	ed := NewLineEditor(60)
	ed.Insert("碰碰胡", 10, GlyphModeNarrow)
	if got := ed.Value(); got != "碰碰胡" {
		t.Fatalf("Value() = %q, want 碰碰胡", got)
	}
	if off := ed.CursorDisplayOffset(GlyphModeNarrow, false); off != 6 {
		t.Fatalf("CursorDisplayOffset = %d, want 6", off)
	}

	// Backspace deletes a complete Chinese rune, never half a UTF-8 byte sequence.
	ed.Backspace()
	if got := ed.Value(); got != "碰碰" {
		t.Fatalf("after Backspace Value() = %q, want 碰碰", got)
	}

	// Move left, insert at cursor, Ctrl-D delete, Home/End, width cap.
	ed.MoveLeft()
	ed.Insert("A", 10, GlyphModeNarrow)
	if got := ed.Value(); got != "碰A碰" {
		t.Fatalf("after mid-insert Value() = %q, want 碰A碰", got)
	}
	ed.Home()
	ed.Delete()
	if got := ed.Value(); got != "A碰" {
		t.Fatalf("after Home+Delete Value() = %q, want A碰", got)
	}
	ed.End()
	// Remaining width out of 10 is 7; inserting "一二三四" (8 cols) should only fit "一二三" (6 cols).
	ed.Insert("一二三四", 10, GlyphModeNarrow)
	if got := ed.Value(); got != "A碰一二三" {
		t.Fatalf("width-capped Value() = %q, want A碰一二三", got)
	}
	if got := ed.Masked(); got != "*****" {
		t.Fatalf("Masked() = %q, want *****", got)
	}

	// Submit populates history (>=50 entries retained) and clears buffer.
	for i := range 55 {
		ed.Clear()
		ed.Insert("/free", LobbyInputW, GlyphModeNarrow)
		if i == 54 {
			ed.Clear()
			ed.Insert("/who", LobbyInputW, GlyphModeNarrow)
		}
		_ = ed.Submit()
	}
	if ed.HistoryLen() < 50 {
		t.Fatalf("expected >=50 history entries, got %d", ed.HistoryLen())
	}
	ed.Insert("draft", LobbyInputW, GlyphModeNarrow)
	ed.HistoryPrev()
	if ed.Value() != "/who" {
		t.Fatalf("HistoryPrev() = %q, want /who", ed.Value())
	}
	ed.HistoryPrev()
	if ed.Value() != "/free" {
		t.Fatalf("second HistoryPrev() = %q, want /free", ed.Value())
	}
	ed.HistoryNext()
	if ed.Value() != "/who" {
		t.Fatalf("HistoryNext() = %q, want /who", ed.Value())
	}
	ed.HistoryNext()
	if ed.Value() != "draft" {
		t.Fatalf("HistoryNext() should restore draft, got %q", ed.Value())
	}
}

func TestWrapByWidth_PreservesWideRunes(t *testing.T) {
	t.Parallel()

	// 38 Chinese characters = 76 cols -> wraps into 74 cols (37 chars) + 2 cols (1 char).
	long := strings.Repeat("萬", 38)
	lines := WrapByWidth(long, LobbyMsgW, GlyphModeNarrow)
	if len(lines) != 2 {
		t.Fatalf("WrapByWidth len = %d, want 2 (%v)", len(lines), lines)
	}
	if StringDisplayWidth(lines[0], GlyphModeNarrow) != 74 || StringDisplayWidth(lines[1], GlyphModeNarrow) != 2 {
		t.Fatalf("unexpected wrapped widths: %d, %d",
			StringDisplayWidth(lines[0], GlyphModeNarrow),
			StringDisplayWidth(lines[1], GlyphModeNarrow),
		)
	}
}

func TestFormatLobbyEvents_AllQueryFormats(t *testing.T) {
	t.Parallel()

	gs := GlyphSetFor(GlyphModeNarrow)
	if lines := FormatWelcomeBanner("v1.0.0", "calm-otter"); len(lines) != 2 || !strings.Contains(strings.Join(lines, "\n"), "calm-otter") {
		t.Fatalf("welcome banner = %v, want 2 lines containing node name", lines)
	}

	if lines := FormatHelpLines([]lobby.HelpEntry{{Command: "/help", Aliases: "/h", Description: "說明"}}); len(lines) < 3 {
		t.Fatalf("help lines too short: %v", lines)
	}

	if lines := FormatPlayerListLines(lobby.PlayerListEvent{Usernames: []string{"Alice", "Bob"}}); !strings.Contains(strings.Join(lines, "\n"), "共 2 人") {
		t.Fatalf("player list = %v", lines)
	}
	if lines := FormatPlayerListLines(lobby.PlayerListEvent{LurkersOnly: true, Usernames: []string{"Carol"}}); !strings.Contains(strings.Join(lines, "\n"), "閒置") {
		t.Fatalf("lurker list = %v", lines)
	}

	tables := FormatTableListLines(lobby.TableListEvent{
		Tables: []lobby.TableListing{
			{HostUsername: "Alice", SeatedCount: 2, Base: 1000, PerFan: 500, Note: "三缺一", HasPassword: true},
			{HostUsername: "Bob", SeatedCount: 1, Note: "預設桌"},
		},
	})
	joinedTables := strings.Join(tables, "\n")
	if !strings.Contains(joinedTables, "底/台") || !strings.Contains(joinedTables, "1000/500") ||
		!strings.Contains(joinedTables, "500/200") || !strings.Contains(joinedTables, "Alice") ||
		!strings.Contains(joinedTables, "２") || !strings.Contains(joinedTables, "共 2 桌") {
		t.Fatalf("table list = %v", tables)
	}

	who := FormatWhoLines(lobby.WhoEvent{
		HostUsername: "Alice",
		Seats: []table.SeatSummary{
			{Seat: rules.Seat1, Username: "Alice", IsHost: true},
			{Seat: rules.Seat2, Username: "QKMJ0", IsBot: true},
		},
	})
	if !strings.Contains(strings.Join(who, "\n"), "Alice") || !strings.Contains(strings.Join(who, "\n"), "QKMJ0") {
		t.Fatalf("who lines = %v", who)
	}

	ts := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	findOffline := FormatFindLines(lobby.FindEvent{Target: "Bob", Found: true, Online: false, LastLoginAt: &ts}, gs)
	if len(findOffline) != 2 || !strings.Contains(findOffline[0], "不在線上") {
		t.Fatalf("find offline = %v", findOffline)
	}
	findSeated := FormatFindLines(lobby.FindEvent{Target: "Alice", Found: true, Online: true, HostUsername: "Alice"}, gs)
	if len(findSeated) != 1 || !strings.Contains(findSeated[0], "Alice 桌內") {
		t.Fatalf("find seated = %v", findSeated)
	}

	stat := FormatStatLines(lobby.StatEvent{
		Account:      lobby.AccountInfo{Username: "Alice", Balance: 25000, Exp: 10000, VIPLevel: rules.VIPLevelIron, LoginCount: 5, GamesPlayed: 20},
		Rank:         lobby.AccountRank{Qualified: true, Rank: 1, Total: 10},
		OnlineCount:  3,
		Online:       true,
		HostUsername: "Alice",
	}, gs)
	if joined := strings.Join(stat, "\n"); !strings.Contains(joined, "1/10") ||
		!strings.Contains(joined, "25000") || !strings.Contains(joined, "經驗值:10000") ||
		!strings.Contains(joined, "等級:鐵卡(1000/500)") || !strings.Contains(joined, "在 Alice 桌內") {
		t.Fatalf("stat seated = %v", stat)
	}
	statIdle := FormatStatLines(lobby.StatEvent{
		Account: lobby.AccountInfo{Username: "Bob", Exp: 0},
		Online:  true,
	}, gs)
	if joined := strings.Join(statIdle, "\n"); !strings.Contains(joined, "閒置中") || !strings.Contains(joined, "等級:一般(500/200)") {
		t.Fatalf("stat idle = %v", statIdle)
	}
	statOffline := FormatStatLines(lobby.StatEvent{
		Account: lobby.AccountInfo{Username: "Carol", Exp: 0},
		Online:  false,
	}, gs)
	if joined := strings.Join(statOffline, "\n"); !strings.Contains(joined, "不在線上") {
		t.Fatalf("stat offline = %v", statOffline)
	}

	// VIP login greetings: General, Bronze VIP, Admin, and tiered relief with demotion.
	greetGeneral := strings.Join(FormatLoginGreeting(lobby.AuthOutcome{
		Account: lobby.AccountInfo{Username: "Newbie", Exp: 0, VIPLevel: rules.VIPLevelGeneral},
	}, 2, gs), "\n")
	if !strings.Contains(greetGeneral, "VIP 等級制度") || !strings.Contains(greetGeneral, "等級:一般（底/台上限 500/200）") {
		t.Fatalf("general greeting = %s", greetGeneral)
	}
	greetBronze := strings.Join(FormatLoginGreeting(lobby.AuthOutcome{
		Account: lobby.AccountInfo{Username: "Vet", Exp: 20000, VIPLevel: rules.VIPLevelBronze},
	}, 2, gs), "\n")
	if !strings.Contains(greetBronze, "親愛的銅卡 VIP 使用者，歡迎光臨！") || !strings.Contains(greetBronze, "經驗值:20000") {
		t.Fatalf("bronze greeting = %s", greetBronze)
	}
	greetAdmin := strings.Join(FormatLoginGreeting(lobby.AuthOutcome{
		Account: lobby.AccountInfo{Username: "Root", Exp: 0, Roles: []lobby.Role{lobby.RoleAdmin}},
	}, 2, gs), "\n")
	if !strings.Contains(greetAdmin, "親愛的 QKMJ 系統管理者，歡迎光臨！") || !strings.Contains(greetAdmin, "3000/1500") {
		t.Fatalf("admin greeting = %s", greetAdmin)
	}
	greetDemoted := strings.Join(FormatLoginGreeting(lobby.AuthOutcome{
		Account:       lobby.AccountInfo{Username: "Fallen", Balance: 50000, Exp: 9200, VIPLevel: rules.VIPLevelTin},
		ReliefGranted: true,
		ExpPenalty:    1000,
		OldVIPLevel:   rules.VIPLevelIron,
		NewVIPLevel:   rules.VIPLevelTin,
	}, 2, gs), "\n")
	if !strings.Contains(greetDemoted, "50000") || !strings.Contains(greetDemoted, "扣除經驗值 1000") ||
		!strings.Contains(greetDemoted, "由 鐵卡 降為 錫卡") {
		t.Fatalf("demoted relief greeting = %s", greetDemoted)
	}

	if got := FormatBotReliefNotice(table.BotReliefEvent{
		Username: "QKMJ0", NewBalance: 20000, ExpPenalty: 2300,
	}); !strings.Contains(got, "20000") || !strings.Contains(got, "扣除經驗值 2300") {
		t.Fatalf("FormatBotReliefNotice(penalty) = %q", got)
	}
	if got := FormatBotReliefNotice(table.BotReliefEvent{
		Username: "QKMJ1", NewBalance: 50000, ExpPenalty: 1000, OldLevel: rules.VIPLevelIron, NewLevel: rules.VIPLevelTin,
	}); !strings.Contains(got, "50000") || !strings.Contains(got, "扣除經驗值 1000") || !strings.Contains(got, "等級降為 錫卡") {
		t.Fatalf("FormatBotReliefNotice(demote) = %q", got)
	}

	levelUpLines := FormatLevelUpLines(table.LevelUpEvent{
		Seat:     rules.Seat1,
		Username: "Alice",
		OldLevel: rules.VIPLevelGeneral,
		NewLevel: rules.VIPLevelTin,
		NewExp:   5000,
	}, gs)
	if joined := strings.Join(levelUpLines, "\n"); !strings.Contains(joined, "Alice") || !strings.Contains(joined, "錫卡") || !strings.Contains(joined, "600/300") {
		t.Fatalf("level-up lines = %v", levelUpLines)
	}

	blocks := FormatBlockListLines(lobby.BlockListEvent{Blocked: []string{"BadUser"}}, gs)
	if !strings.Contains(strings.Join(blocks, "\n"), "BadUser") {
		t.Fatalf("blocks = %v", blocks)
	}
}

func TestRenderLobbyCanvas_FrameNodeBadgeMessagesAndPromptCursor(t *testing.T) {
	t.Parallel()

	pal := NewPalette(ColorLevelTrueColor, lobby.TileColorPrefs{})
	state := LobbyRenderState{
		GlyphMode: GlyphModeNarrow,
		Palette:   pal,
		NodeName:  "calm-otter",
		Messages: []ChatLine{
			{Text: "歡迎來到 go-qkmj"},
			{Text: strings.Repeat("中", 38)}, // 76 cols -> wraps cleanly across 2 rows
		},
		PromptText:   "請輸入你的名字：",
		PromptAnswer: "小明",
		PromptCursor: 4,
	}

	canvas, cx, cy := RenderLobbyCanvas(state)
	// Every row preserves exact 78-col width invariant.
	for r := range ScreenRows {
		if w := canvas.RowWidth(r, FrameCols); w != FrameCols {
			t.Fatalf("lobby row %d width = %d, want %d", r, w, FrameCols)
		}
	}
	// Row 22 embeds NodeName badge cleanly and closes seamlessly with ─┤ at cols 76..77.
	if row22 := canvas.PlainRow(22, FrameCols); !strings.Contains(row22, "calm-otter") {
		t.Fatalf("row 22 missing NodeName badge: %q", row22)
	}
	if canvas.CellAt(0, 0).Rune != '│' || canvas.CellAt(0, 1).Rune != ' ' ||
		canvas.CellAt(0, 76).Rune != ' ' || canvas.CellAt(0, 77).Rune != '│' {
		t.Fatalf("lobby Narrow outer walls asymmetric: col0=%q col1=%q col76=%q col77=%q",
			canvas.CellAt(0, 0).Rune, canvas.CellAt(0, 1).Rune, canvas.CellAt(0, 76).Rune, canvas.CellAt(0, 77).Rune)
	}
	if canvas.CellAt(22, 76).Rune != '─' || canvas.CellAt(22, 77).Rune != '┤' {
		t.Fatalf("lobby row 22 right tee = %q%q, want ─┤", canvas.CellAt(22, 76).Rune, canvas.CellAt(22, 77).Rune)
	}
	// Row 23 has 【對話】 at col 2 and prompt at col 11; cursor at (23, 11 + 16 + 4 = 31).
	if canvas.CellAt(23, 2).Rune != '【' || canvas.CellAt(23, 11).Rune != '請' {
		t.Fatalf("row 23 layout mismatch: %q", canvas.PlainRow(23, FrameCols))
	}
	if cx != 31 || cy != 23 {
		t.Fatalf("prompt cursor = (%d,%d), want (31,23)", cx, cy)
	}
	// First message starts on row 1 (row 0 blank per classic spec).
	if strings.TrimSpace(canvas.PlainRow(0, FrameCols)) != "││" && !strings.Contains(canvas.PlainRow(1, FrameCols), "歡迎來到") {
		t.Fatalf("expected first message on row 1, got row0=%q row1=%q", canvas.PlainRow(0, FrameCols), canvas.PlainRow(1, FrameCols))
	}

	// Test Pager overlay (30 lines -> page 0 shows 22 lines + next page prompt).
	pagerLines := make([]string, 30)
	for i := range pagerLines {
		pagerLines[i] = "公告列"
	}
	state.PagerLines = pagerLines
	state.PagerPage = 0
	state.PromptText = ""
	pagerCanvas, _, pcy := RenderLobbyCanvas(state)
	if pcy != 23 || !strings.Contains(pagerCanvas.PlainRow(23, FrameCols), "下一頁") {
		t.Fatalf("pager row 23 = %q (cy=%d)", pagerCanvas.PlainRow(23, FrameCols), pcy)
	}
}

func TestFormatWelcomeBanner(t *testing.T) {
	t.Parallel()

	lines := FormatWelcomeBanner("v1.2.3", "calm-otter")
	want := []string{
		"連往 go-qkmj 節點 [calm-otter]  (v1.2.3)",
		"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
	}
	if len(lines) != len(want) {
		t.Fatalf("FormatWelcomeBanner len = %d, want %d (%v)", len(lines), len(want), lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line[%d] = %q, want %q", i, lines[i], want[i])
		}
		for _, mode := range []GlyphMode{GlyphModeNarrow, GlyphModeWide} {
			if w := StringDisplayWidth(lines[i], mode); w > LobbyMsgW {
				t.Fatalf("line[%d] display width (%v) = %d, exceeds %d: %q", i, mode, w, LobbyMsgW, lines[i])
			}
		}
	}
	joined := strings.Join(lines, "\n")
	for _, forbidden := range []string{"sywu", "吳先祐", "Shian-Yow"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("welcome banner must not mention %q: %q", forbidden, joined)
		}
	}
}

func TestNewModel_MOTDProvider(t *testing.T) {
	t.Parallel()

	const defaultMOTD = "※ 本站為開源重製作品，原始碼與 QKMJ 發展史：https://github.com/gjchentw/go-qkmj"

	tests := []struct {
		name     string
		opt      Option
		wantMsgs []string
	}{
		{
			name: "unset_provider_has_no_extra_blank_line",
			opt:  nil,
			wantMsgs: []string{
				"連往 go-qkmj 節點 [motd-node]  (v1.0.0)",
				"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
			},
		},
		{
			name: "nil_provider_func_has_no_extra_blank_line",
			opt:  WithMOTDProvider(nil),
			wantMsgs: []string{
				"連往 go-qkmj 節點 [motd-node]  (v1.0.0)",
				"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
			},
		},
		{
			name: "blank_only_motd_skipped_without_blank_separator",
			opt:  WithMOTDProvider(func() []string { return []string{"", "   "} }),
			wantMsgs: []string{
				"連往 go-qkmj 節點 [motd-node]  (v1.0.0)",
				"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
			},
		},
		{
			name: "non_empty_motd_appended_after_blank_separator",
			opt:  WithMOTDProvider(func() []string { return []string{defaultMOTD, "維護公告"} }),
			wantMsgs: []string{
				"連往 go-qkmj 節點 [motd-node]  (v1.0.0)",
				"歡迎來到 go-qkmj — 台灣十六張麻將（QKMJ Remake）",
				"",
				defaultMOTD,
				"維護公告",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			opts := []Option{WithVersion("v1.0.0")}
			if tc.opt != nil {
				opts = append(opts, tc.opt)
			}
			client := newStubLobbyClient()
			client.nodeName = "motd-node"
			m, err := NewModel(client, opts...)
			if err != nil {
				t.Fatalf("NewModel: %v", err)
			}
			if len(m.messages) != len(tc.wantMsgs) {
				t.Fatalf("messages len = %d, want %d (%+v)", len(m.messages), len(tc.wantMsgs), m.messages)
			}
			for i, want := range tc.wantMsgs {
				if m.messages[i].Text != want {
					t.Fatalf("messages[%d] = %q, want %q", i, m.messages[i].Text, want)
				}
			}
		})
	}
}
