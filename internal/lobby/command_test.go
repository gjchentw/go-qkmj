package lobby

import (
	"strings"
	"testing"
	"time"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

func TestParseCommand_ClassicAliasesModernAndDeprecated(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		check func(t *testing.T, cmd Command)
	}{
		{
			name:  "blank input",
			input: "   \t  ",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(EmptyCommand); !ok {
					t.Fatalf("got %T, want EmptyCommand", cmd)
				}
			},
		},
		{
			name:  "plain text chat",
			input: "大家好，開打嗎？",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(ChatCommand)
				if !ok || got.Text != "大家好，開打嗎？" {
					t.Fatalf("got %#v, want ChatCommand", cmd)
				}
			},
		},
		{
			name:  "help alias case-insensitive",
			input: "/H",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(HelpCommand); !ok {
					t.Fatalf("got %T, want HelpCommand", cmd)
				}
			},
		},
		{
			name:  "player aliases /list and /P",
			input: "/list",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(PlayerListCommand); !ok {
					t.Fatalf("got %T, want PlayerListCommand", cmd)
				}
			},
		},
		{
			name:  "free command",
			input: "/Free",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(TableListCommand)
				if !ok || !got.FreeOnly {
					t.Fatalf("got %#v, want TableListCommand{FreeOnly:true}", cmd)
				}
			},
		},
		{
			name:  "table alias /t",
			input: "/t",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(TableListCommand)
				if !ok || got.FreeOnly {
					t.Fatalf("got %#v, want TableListCommand{FreeOnly:false}", cmd)
				}
			},
		},
		{
			name:  "lurker",
			input: "/LURKER",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(LurkerCommand); !ok {
					t.Fatalf("got %T, want LurkerCommand", cmd)
				}
			},
		},
		{
			name:  "find target",
			input: "/find Bob",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(FindCommand)
				if !ok || got.Target != "Bob" {
					t.Fatalf("got %#v, want FindCommand{Target:Bob}", cmd)
				}
			},
		},
		{
			name:  "stat optional target",
			input: "/stat QKMJ0",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(StatCommand)
				if !ok || got.Target != "QKMJ0" {
					t.Fatalf("got %#v, want StatCommand{Target:QKMJ0}", cmd)
				}
			},
		},
		{
			name:  "who alias",
			input: "/w Alice",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(WhoCommand)
				if !ok || got.Host != "Alice" {
					t.Fatalf("got %#v, want WhoCommand{Host:Alice}", cmd)
				}
			},
		},
		{
			name:  "serv aliases /open with password",
			input: "/open secret99",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(ServCommand)
				if !ok || got.Password != "secret99" {
					t.Fatalf("got %#v, want ServCommand{Password:secret99}", cmd)
				}
			},
		},
		{
			name:  "join alias /J with host and password",
			input: "/J Alice secret",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(JoinCommand)
				if !ok || got.Host != "Alice" || got.Password != "secret" {
					t.Fatalf("got %#v, want JoinCommand{Alice, secret}", cmd)
				}
			},
		},
		{
			name:  "leave alias /l",
			input: "/l",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(LeaveCommand); !ok {
					t.Fatalf("got %T, want LeaveCommand", cmd)
				}
			},
		},
		{
			name:  "kick target",
			input: "/kick Bob",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(KickCommand)
				if !ok || got.Target != "Bob" {
					t.Fatalf("got %#v, want KickCommand{Bob}", cmd)
				}
			},
		},
		{
			name:  "invite target",
			input: "/invite Carol",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(InviteCommand)
				if !ok || got.Target != "Carol" {
					t.Fatalf("got %#v, want InviteCommand{Carol}", cmd)
				}
			},
		},
		{
			name:  "note preserves spaces",
			input: "/note 新手歡迎 三缺一",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(NoteCommand)
				if !ok || got.Text != "新手歡迎 三缺一" {
					t.Fatalf("got %#v, want NoteCommand{新手歡迎 三缺一}", cmd)
				}
			},
		},
		{
			name:  "msg preserves multi-word message",
			input: "/msg Bob 等等開桌 快來",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(MsgCommand)
				if !ok || got.Target != "Bob" || got.Text != "等等開桌 快來" {
					t.Fatalf("got %#v, want MsgCommand{Bob, 等等開桌 快來}", cmd)
				}
			},
		},
		{
			name:  "ai and addbot aliases",
			input: "/addbot",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(AddBotCommand); !ok {
					t.Fatalf("got %T, want AddBotCommand", cmd)
				}
			},
		},
		{
			name:  "delbot valid seat",
			input: "/delbot 3",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(RemoveBotCommand)
				if !ok || got.Seat != rules.Seat3 {
					t.Fatalf("got %#v, want RemoveBotCommand{Seat3}", cmd)
				}
			},
		},
		{
			name:  "delbot invalid seat preserved in RawSeat",
			input: "/delbot 9",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(RemoveBotCommand)
				if !ok || got.Seat.Valid() || got.RawSeat != "9" {
					t.Fatalf("got %#v, want invalid seat with RawSeat=9", cmd)
				}
			},
		},
		{
			name:  "mute on/off/status/invalid",
			input: "/mute on",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(MuteCommand)
				if !ok || got.Mode != ToggleOn {
					t.Fatalf("got %#v, want MuteCommand{ToggleOn}", cmd)
				}
			},
		},
		{
			name:  "beep off",
			input: "/beep OFF",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BeepCommand)
				if !ok || got.Mode != ToggleOff {
					t.Fatalf("got %#v, want BeepCommand{ToggleOff}", cmd)
				}
			},
		},
		{
			name:  "passwd",
			input: "/passwd",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(PasswdCommand); !ok {
					t.Fatalf("got %T, want PasswdCommand", cmd)
				}
			},
		},
		{
			name:  "quit alias /exit",
			input: "/exit",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(QuitCommand); !ok {
					t.Fatalf("got %T, want QuitCommand", cmd)
				}
			},
		},
		{
			name:  "block unblock blocks",
			input: "/block BadUser",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BlockCommand)
				if !ok || got.Target != "BadUser" {
					t.Fatalf("got %#v, want BlockCommand{BadUser}", cmd)
				}
			},
		},
		{
			name:  "unblock",
			input: "/unblock BadUser",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(UnblockCommand)
				if !ok || got.Target != "BadUser" {
					t.Fatalf("got %#v, want UnblockCommand{BadUser}", cmd)
				}
			},
		},
		{
			name:  "blocks",
			input: "/blocks",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(BlockListCommand); !ok {
					t.Fatalf("got %T, want BlockListCommand", cmd)
				}
			},
		},
		{
			name:  "broadcast",
			input: "/broadcast 系統維護通知",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BroadcastCommand)
				if !ok || got.Text != "系統維護通知" {
					t.Fatalf("got %#v, want BroadcastCommand", cmd)
				}
			},
		},
		{
			name:  "kill",
			input: "/kill BadUser",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(KillCommand)
				if !ok || got.Target != "BadUser" {
					t.Fatalf("got %#v, want KillCommand", cmd)
				}
			},
		},
		{
			name:  "ban with duration and reason",
			input: "/ban BadUser 2h 惡意洗版",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BanCommand)
				if !ok || got.Target != "BadUser" || got.Permanent || got.Duration == nil || *got.Duration != 2*time.Hour || got.Reason != "惡意洗版" {
					t.Fatalf("got %#v, want BanCommand{BadUser, 2h, 惡意洗版}", cmd)
				}
			},
		},
		{
			name:  "ban with day shorthand",
			input: "/ban BadUser 7d 違規",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BanCommand)
				if !ok || got.Duration == nil || *got.Duration != 7*24*time.Hour || got.Reason != "違規" {
					t.Fatalf("got %#v, want 7d ban", cmd)
				}
			},
		},
		{
			name:  "ban permanent explicit",
			input: "/ban BadUser perm 嚴重違規",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BanCommand)
				if !ok || !got.Permanent || got.Duration != nil || got.Reason != "嚴重違規" {
					t.Fatalf("got %#v, want permanent ban", cmd)
				}
			},
		},
		{
			name:  "ban permanent default when only target given",
			input: "/ban BadUser",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BanCommand)
				if !ok || got.Target != "BadUser" || !got.Permanent {
					t.Fatalf("got %#v, want default permanent ban", cmd)
				}
			},
		},
		{
			name:  "ban invalid duration captured",
			input: "/ban BadUser bogus reason",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(BanCommand)
				if !ok || got.InvalidDuration != "bogus" {
					t.Fatalf("got %#v, want InvalidDuration=bogus", cmd)
				}
			},
		},
		{
			name:  "unban with reason",
			input: "/unban BadUser 申訴通過",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(UnbanCommand)
				if !ok || got.Target != "BadUser" || got.Reason != "申訴通過" {
					t.Fatalf("got %#v, want UnbanCommand", cmd)
				}
			},
		},
		{
			name:  "role add moderator",
			input: "/role add Bob moderator",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				got, ok := cmd.(RoleCommand)
				if !ok || got.Action != "add" || got.Target != "Bob" || got.Role != RoleModerator {
					t.Fatalf("got %#v, want RoleCommand{add, Bob, moderator}", cmd)
				}
			},
		},
		{
			name:  "shutdown",
			input: "/shutdown",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(ShutdownCommand); !ok {
					t.Fatalf("got %T, want ShutdownCommand", cmd)
				}
			},
		},
		{
			name:  "control character rejected",
			input: "hello\x07world",
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(InvalidCommand); !ok {
					t.Fatalf("got %T, want InvalidCommand", cmd)
				}
			},
		},
		{
			name:  "over-length input rejected",
			input: strings.Repeat("a", MaxCommandInputRunes+1),
			check: func(t *testing.T, cmd Command) {
				t.Helper()
				if _, ok := cmd.(InvalidCommand); !ok {
					t.Fatalf("got %T, want InvalidCommand", cmd)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.check(t, ParseCommand(tc.input))
		})
	}

	// Deprecated legacy commands MUST all parse as UnknownCommand.
	for _, legacy := range []string{"/num 4", "/new", "/show", "/exec ls", "/login", "/sit", "/preserve1", "/dance", "/"} {
		t.Run("deprecated_or_unknown/"+legacy, func(t *testing.T) {
			t.Parallel()
			if _, ok := ParseCommand(legacy).(UnknownCommand); !ok {
				t.Fatalf("ParseCommand(%q) = %T, want UnknownCommand", legacy, ParseCommand(legacy))
			}
		})
	}
}

func TestParseCommand_ServStakesAndPassword(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		want  ServCommand
	}{
		{"bare", "/serv", ServCommand{}},
		{"password_only", "/serv secret", ServCommand{Password: "secret"}},
		{"numeric_password_backward_compat", "/serv 1234", ServCommand{Password: "1234"}},
		{"slash_stakes_only", "/serv 1000/500", ServCommand{Base: 1000, PerFan: 500, HasCustomStakes: true}},
		{"slash_stakes_with_password", "/s 1000/500 pass123", ServCommand{Base: 1000, PerFan: 500, HasCustomStakes: true, Password: "pass123"}},
		{"space_stakes_only", "/open 1400 700", ServCommand{Base: 1400, PerFan: 700, HasCustomStakes: true}},
		{"space_stakes_with_password", "/serv 1400 700 pw", ServCommand{Base: 1400, PerFan: 700, HasCustomStakes: true, Password: "pw"}},
		{"invalid_slash_non_int", "/serv 1000/abc", ServCommand{InvalidStakes: "1000/abc"}},
		{"invalid_slash_extra_slash", "/serv 1000/500/1", ServCommand{InvalidStakes: "1000/500/1"}},
		{"invalid_slash_with_pw", "/serv /500 pw", ServCommand{InvalidStakes: "/500"}},
		{"invalid_two_non_int", "/serv foo bar", ServCommand{InvalidStakes: "foo bar"}},
		{"invalid_three_non_int", "/serv foo 500 pw", ServCommand{InvalidStakes: "foo 500 pw"}},
		{"invalid_too_many_args", "/serv 1000 500 pw extra", ServCommand{InvalidStakes: "1000 500 pw extra"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseCommand(tc.input).(ServCommand)
			if !ok {
				t.Fatalf("ParseCommand(%q) = %T, want ServCommand", tc.input, ParseCommand(tc.input))
			}
			if got != tc.want {
				t.Fatalf("ParseCommand(%q) = %+v, want %+v", tc.input, got, tc.want)
			}
		})
	}
}
