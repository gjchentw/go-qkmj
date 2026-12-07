package lobby

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gjchentw/go-qkmj/internal/rules"
)

// MaxCommandInputRunes bounds a single user input line accepted at the lobby boundary.
const MaxCommandInputRunes = 512

// Command is the sealed strongly typed representation of a parsed user input line.
type Command interface {
	lobbyCommand()
}

// EmptyCommand represents a blank or whitespace-only line (no-op).
type EmptyCommand struct{}

func (EmptyCommand) lobbyCommand() {}

// InvalidCommand represents a line rejected at boundary validation (length or control chars).
type InvalidCommand struct{ Reason string }

func (InvalidCommand) lobbyCommand() {}

// UnknownCommand represents an unrecognized or deprecated slash command.
type UnknownCommand struct{ Name string }

func (UnknownCommand) lobbyCommand() {}

// ChatCommand represents non-slash plain text entered by the user.
type ChatCommand struct{ Text string }

func (ChatCommand) lobbyCommand() {}

// HelpCommand handles /help and /h.
type HelpCommand struct{}

func (HelpCommand) lobbyCommand() {}

// PlayerListCommand handles /player, /p, and /list.
type PlayerListCommand struct{}

func (PlayerListCommand) lobbyCommand() {}

// TableListCommand handles /table (/t) and /free.
type TableListCommand struct{ FreeOnly bool }

func (TableListCommand) lobbyCommand() {}

// LurkerCommand handles /lurker.
type LurkerCommand struct{}

func (LurkerCommand) lobbyCommand() {}

// FindCommand handles /find <username>.
type FindCommand struct{ Target string }

func (FindCommand) lobbyCommand() {}

// StatCommand handles /stat [username].
type StatCommand struct{ Target string }

func (StatCommand) lobbyCommand() {}

// WhoCommand handles /who [host] and /w [host].
type WhoCommand struct{ Host string }

func (WhoCommand) lobbyCommand() {}

// ServCommand handles /serv [base/perFan | base perFan] [password], /s, and /open.
type ServCommand struct {
	Base            int
	PerFan          int
	HasCustomStakes bool
	Password        string
	InvalidStakes   string
}

func (ServCommand) lobbyCommand() {}

// JoinCommand handles /join <host> [password] and /j.
type JoinCommand struct {
	Host     string
	Password string
}

func (JoinCommand) lobbyCommand() {}

// LeaveCommand handles /leave and /l.
type LeaveCommand struct{}

func (LeaveCommand) lobbyCommand() {}

// KickCommand handles /kick <username>.
type KickCommand struct{ Target string }

func (KickCommand) lobbyCommand() {}

// InviteCommand handles /invite <username>.
type InviteCommand struct{ Target string }

func (InviteCommand) lobbyCommand() {}

// NoteCommand handles /note <text>.
type NoteCommand struct{ Text string }

func (NoteCommand) lobbyCommand() {}

// MuteCommand handles /mute [on|off].
type MuteCommand struct {
	Mode       ToggleMode
	InvalidArg string
}

func (MuteCommand) lobbyCommand() {}

// AddBotCommand handles /ai and /addbot.
type AddBotCommand struct{}

func (AddBotCommand) lobbyCommand() {}

// RemoveBotCommand handles /delbot <seat>.
type RemoveBotCommand struct {
	Seat    rules.Seat
	RawSeat string
}

func (RemoveBotCommand) lobbyCommand() {}

// MsgCommand handles /msg <username> <message>.
type MsgCommand struct {
	Target string
	Text   string
}

func (MsgCommand) lobbyCommand() {}

// BeepCommand handles /beep [on|off].
type BeepCommand struct {
	Mode       ToggleMode
	InvalidArg string
}

func (BeepCommand) lobbyCommand() {}

// PasswdCommand handles /passwd.
type PasswdCommand struct{}

func (PasswdCommand) lobbyCommand() {}

// QuitCommand handles /quit, /q, and /exit.
type QuitCommand struct{}

func (QuitCommand) lobbyCommand() {}

// BlockCommand handles /block <username>.
type BlockCommand struct{ Target string }

func (BlockCommand) lobbyCommand() {}

// UnblockCommand handles /unblock <username>.
type UnblockCommand struct{ Target string }

func (UnblockCommand) lobbyCommand() {}

// BlockListCommand handles /blocks.
type BlockListCommand struct{}

func (BlockListCommand) lobbyCommand() {}

// BroadcastCommand handles /broadcast <message>.
type BroadcastCommand struct{ Text string }

func (BroadcastCommand) lobbyCommand() {}

// KillCommand handles /kill <username>.
type KillCommand struct{ Target string }

func (KillCommand) lobbyCommand() {}

// BanCommand handles /ban <username> [duration|perm] [reason].
type BanCommand struct {
	Target          string
	Duration        *time.Duration
	Permanent       bool
	Reason          string
	InvalidDuration string
}

func (BanCommand) lobbyCommand() {}

// UnbanCommand handles /unban <username> [reason].
type UnbanCommand struct {
	Target string
	Reason string
}

func (UnbanCommand) lobbyCommand() {}

// RoleCommand handles /role <add|del> <username> <role>.
type RoleCommand struct {
	Action  string
	Target  string
	Role    Role
	RawRole string
}

func (RoleCommand) lobbyCommand() {}

// ShutdownCommand handles /shutdown.
type ShutdownCommand struct{}

func (ShutdownCommand) lobbyCommand() {}

// ParseCommand is a pure function that validates boundary constraints and converts a raw
// user input line into a strongly typed Command without side effects.
func ParseCommand(raw string) Command {
	cleaned := strings.TrimRight(raw, "\r\n")
	if utf8.RuneCountInString(cleaned) > MaxCommandInputRunes {
		return InvalidCommand{Reason: "輸入內容過長，請精簡後再試"}
	}
	if hasForbiddenControlRune(cleaned) {
		return InvalidCommand{Reason: "輸入包含不合法的控制字元"}
	}

	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return EmptyCommand{}
	}
	if !strings.HasPrefix(trimmed, "/") {
		return ChatCommand{Text: trimmed}
	}

	name, rest := splitFirstToken(trimmed[1:])
	lower := strings.ToLower(name)
	if lower == "" {
		return UnknownCommand{Name: "/"}
	}
	if cmd, ok := parseQueryOrTableCommand(lower, rest); ok {
		return cmd
	}
	if cmd, ok := parseCommOrModCommand(lower, rest); ok {
		return cmd
	}
	return UnknownCommand{Name: "/" + name}
}

func parseQueryOrTableCommand(lower, rest string) (Command, bool) {
	switch lower {
	case "help", "h":
		return HelpCommand{}, true
	case "player", "p", "list":
		return PlayerListCommand{}, true
	case "table", "t":
		return TableListCommand{FreeOnly: false}, true
	case "free":
		return TableListCommand{FreeOnly: true}, true
	case "lurker":
		return LurkerCommand{}, true
	case "find":
		target, _ := splitFirstToken(rest)
		return FindCommand{Target: target}, true
	case "stat":
		target, _ := splitFirstToken(rest)
		return StatCommand{Target: target}, true
	case "who", "w":
		host, _ := splitFirstToken(rest)
		return WhoCommand{Host: host}, true
	case "serv", "s", "open":
		return parseServCommand(rest), true
	case "join", "j":
		host, pwRest := splitFirstToken(rest)
		pw, _ := splitFirstToken(pwRest)
		return JoinCommand{Host: host, Password: pw}, true
	case "leave", "l":
		return LeaveCommand{}, true
	case "kick":
		target, _ := splitFirstToken(rest)
		return KickCommand{Target: target}, true
	case "invite":
		target, _ := splitFirstToken(rest)
		return InviteCommand{Target: target}, true
	case "note":
		return NoteCommand{Text: strings.TrimSpace(rest)}, true
	default:
		return nil, false
	}
}

func parseCommOrModCommand(lower, rest string) (Command, bool) {
	if cmd, ok := parseCommCommand(lower, rest); ok {
		return cmd, true
	}
	return parseModCommand(lower, rest)
}

func parseCommCommand(lower, rest string) (Command, bool) {
	switch lower {
	case "mute":
		mode, bad := parseToggleArg(rest)
		return MuteCommand{Mode: mode, InvalidArg: bad}, true
	case "ai", "addbot":
		return AddBotCommand{}, true
	case "delbot":
		return parseRemoveBotCommand(rest), true
	case "msg":
		target, msg := splitFirstToken(rest)
		return MsgCommand{Target: target, Text: strings.TrimSpace(msg)}, true
	case "beep":
		mode, bad := parseToggleArg(rest)
		return BeepCommand{Mode: mode, InvalidArg: bad}, true
	case "passwd":
		return PasswdCommand{}, true
	case "quit", "q", "exit":
		return QuitCommand{}, true
	case "block":
		target, _ := splitFirstToken(rest)
		return BlockCommand{Target: target}, true
	case "unblock":
		target, _ := splitFirstToken(rest)
		return UnblockCommand{Target: target}, true
	case "blocks":
		return BlockListCommand{}, true
	default:
		return nil, false
	}
}

func parseModCommand(lower, rest string) (Command, bool) {
	switch lower {
	case "broadcast":
		return BroadcastCommand{Text: strings.TrimSpace(rest)}, true
	case "kill":
		target, _ := splitFirstToken(rest)
		return KillCommand{Target: target}, true
	case "ban":
		return parseBanCommand(rest), true
	case "unban":
		target, reason := splitFirstToken(rest)
		return UnbanCommand{Target: target, Reason: strings.TrimSpace(reason)}, true
	case "role":
		return parseRoleCommand(rest), true
	case "shutdown":
		return ShutdownCommand{}, true
	default:
		return nil, false
	}
}

func parseToggleArg(rest string) (mode ToggleMode, invalidArg string) {
	arg, _ := splitFirstToken(rest)
	switch strings.ToLower(arg) {
	case "":
		return ToggleStatus, ""
	case "on":
		return ToggleOn, ""
	case "off":
		return ToggleOff, ""
	default:
		return ToggleUnknown, arg
	}
}

func parseRemoveBotCommand(rest string) RemoveBotCommand {
	raw, _ := splitFirstToken(rest)
	if raw == "" {
		return RemoveBotCommand{}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < int(rules.Seat1) || n > int(rules.Seat4) {
		return RemoveBotCommand{RawSeat: raw}
	}
	return RemoveBotCommand{Seat: rules.Seat(n), RawSeat: raw}
}

func parseBanCommand(rest string) BanCommand {
	target, afterTarget := splitFirstToken(rest)
	if target == "" {
		return BanCommand{}
	}
	durToken, reason := splitFirstToken(afterTarget)
	if durToken == "" {
		return BanCommand{Target: target, Permanent: true}
	}
	if strings.EqualFold(durToken, "perm") || strings.EqualFold(durToken, "permanent") {
		return BanCommand{Target: target, Permanent: true, Reason: strings.TrimSpace(reason)}
	}
	dur, ok := parseBanDuration(durToken)
	if !ok {
		return BanCommand{Target: target, InvalidDuration: durToken, Reason: strings.TrimSpace(reason)}
	}
	return BanCommand{
		Target:   target,
		Duration: new(dur),
		Reason:   strings.TrimSpace(reason),
	}
}

func parseBanDuration(raw string) (time.Duration, bool) {
	if daysRaw, ok := strings.CutSuffix(strings.ToLower(raw), "d"); ok && daysRaw != "" {
		days, err := strconv.Atoi(daysRaw)
		if err != nil || days <= 0 {
			return 0, false
		}
		return time.Duration(days) * 24 * time.Hour, true
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

func parseRoleCommand(rest string) RoleCommand {
	action, afterAction := splitFirstToken(rest)
	target, afterTarget := splitFirstToken(afterAction)
	rawRole, _ := splitFirstToken(afterTarget)
	role, err := ParseRole(rawRole)
	if err != nil {
		role = RoleUnknown
	}
	return RoleCommand{
		Action:  strings.ToLower(action),
		Target:  target,
		Role:    role,
		RawRole: rawRole,
	}
}

func splitFirstToken(s string) (first, rest string) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", ""
	}
	for i, r := range trimmed {
		if r == ' ' || r == '\t' {
			return trimmed[:i], strings.TrimSpace(trimmed[i:])
		}
	}
	return trimmed, ""
}

func hasForbiddenControlRune(s string) bool {
	for _, r := range s {
		if r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func parseServCommand(rest string) ServCommand {
	fields := strings.Fields(rest)
	switch len(fields) {
	case 0:
		return ServCommand{}
	case 1:
		if strings.Contains(fields[0], "/") {
			base, perFan, ok := parseSlashStakes(fields[0])
			if !ok {
				return ServCommand{InvalidStakes: fields[0]}
			}
			return ServCommand{Base: base, PerFan: perFan, HasCustomStakes: true}
		}
		return ServCommand{Password: fields[0]}
	case 2:
		if strings.Contains(fields[0], "/") {
			base, perFan, ok := parseSlashStakes(fields[0])
			if !ok {
				return ServCommand{InvalidStakes: fields[0]}
			}
			return ServCommand{Base: base, PerFan: perFan, HasCustomStakes: true, Password: fields[1]}
		}
		base, err1 := strconv.Atoi(fields[0])
		perFan, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			return ServCommand{InvalidStakes: strings.TrimSpace(rest)}
		}
		return ServCommand{Base: base, PerFan: perFan, HasCustomStakes: true}
	case 3:
		base, err1 := strconv.Atoi(fields[0])
		perFan, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			return ServCommand{InvalidStakes: strings.TrimSpace(rest)}
		}
		return ServCommand{Base: base, PerFan: perFan, HasCustomStakes: true, Password: fields[2]}
	default:
		return ServCommand{InvalidStakes: strings.TrimSpace(rest)}
	}
}

func parseSlashStakes(tok string) (base, perFan int, ok bool) {
	bStr, pStr, found := strings.Cut(tok, "/")
	if !found || bStr == "" || pStr == "" || strings.Contains(pStr, "/") {
		return 0, 0, false
	}
	b, err1 := strconv.Atoi(bStr)
	p, err2 := strconv.Atoi(pStr)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return b, p, true
}
