package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/gjchentw/go-qkmj/internal/store"
)

const (
	mjrecTempPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	mjrecTempPasswordLength   = 12
)

type mjrecStoreConfig struct {
	driver      string
	dsn         string
	consistency string
}

func defaultMJRecStoreConfig(lookupEnv envLookupFunc) mjrecStoreConfig {
	getenv := func(k string) string { return lookupEnvString(lookupEnv, k) }
	return mjrecStoreConfig{
		driver:      strings.ToLower(cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DRIVER")), "sqlite")),
		dsn:         cmp.Or(strings.TrimSpace(getenv("QKMJ_STORE_DSN")), "qkmj.db"),
		consistency: strings.ToLower(cmp.Or(strings.TrimSpace(getenv("QKMJ_RQLITE_CONSISTENCY")), "weak")),
	}
}

func registerMJRecStoreFlags(fs *flag.FlagSet, sc *mjrecStoreConfig) {
	fs.StringVar(&sc.driver, "store-driver", sc.driver, "storage backend driver: sqlite or rqlite")
	fs.StringVar(&sc.dsn, "store-dsn", sc.dsn, "sqlite path/:memory: or comma-separated rqlite URLs")
	fs.StringVar(&sc.consistency, "rqlite-consistency", sc.consistency, "rqlite read consistency: none, weak, or strong")
}

func openMJRecStore(ctx context.Context, sc mjrecStoreConfig) (*store.Store, error) {
	return openStore(ctx, appConfig{
		storeDriver:       strings.ToLower(strings.TrimSpace(sc.driver)),
		storeDSN:          strings.TrimSpace(sc.dsn),
		rqliteConsistency: strings.ToLower(strings.TrimSpace(sc.consistency)),
	})
}

type mjrecSubHandler func(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error

func runMJRec(ctx context.Context, args []string, lookupEnv envLookupFunc, stdout io.Writer) error {
	if stdout == nil {
		stdout = io.Discard
	}
	sc := defaultMJRecStoreConfig(lookupEnv)
	globalFS := flag.NewFlagSet("mjrec", flag.ContinueOnError)
	globalFS.SetOutput(io.Discard)
	registerMJRecStoreFlags(globalFS, &sc)

	if err := globalFS.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return writeMJRecUsage(stdout)
		}
		return fmt.Errorf("mjrec parse flags: %w", err)
	}
	rest := globalFS.Args()
	if len(rest) == 0 {
		return writeMJRecUsage(stdout)
	}

	subcmd := strings.ToLower(strings.TrimSpace(rest[0]))
	if subcmd == "help" || subcmd == "-h" || subcmd == "--help" {
		return writeMJRecUsage(stdout)
	}
	handlers := map[string]mjrecSubHandler{
		"list":     runMJRecList,
		"show":     runMJRecShow,
		"resetpw":  runMJRecResetPW,
		"setmoney": runMJRecSetMoney,
		"setexp":   runMJRecSetExp,
		"role":     runMJRecRole,
		"ban":      runMJRecBan,
		"unban":    runMJRecUnban,
		"delete":   runMJRecDelete,
		"logs":     runMJRecLogs,
	}
	handler, ok := handlers[subcmd]
	if !ok {
		return fmt.Errorf("未知的 mjrec 子指令 %q（執行 `qkmj mjrec help` 查看用法）", subcmd)
	}
	return handler(ctx, sc, rest[1:], stdout)
}

func writeMJRecUsage(w io.Writer) error {
	const usage = `qkmj mjrec — QKMJ 帳號與維運管理工具（致敬原版 mjrec）

用法：
  qkmj mjrec [資料庫旗標] <子指令> [參數...]

資料庫旗標（可置於子指令前或後，預設讀取 QKMJ_STORE_* 環境變數）：
  --store-driver <sqlite|rqlite>      儲存後端（預設 sqlite）
  --store-dsn <path|urls>             SQLite 路徑或逗號分隔 rqlite URL
  --rqlite-consistency <none|weak|strong>

子指令：
  list [--min-balance N] [--max-balance N] [--min-games N] [--banned] [--include-bots] [--limit N]
      查詢帳號清單（預設不含內建 AI 機器人）
  show <user>
      檢視指定帳號完整戰績、VIP 等級、封鎖狀態與近期稽核日誌
  resetpw <user> [--password <newpass>]
      重設帳號密碼（未指定 --password 時自動產生 12 字元隨機臨時密碼）
  setmoney <user> <amount> [--reason <text>]
      調整帳號籌碼金額並寫入稽核紀錄
  setexp <user> <exp> [--reason <text>]
      調整帳號 VIP 經驗值（>= 0）並寫入稽核紀錄
  role <add|del> <user> <player|moderator|admin> [--reason <text>]
      指派或撤銷帳號角色
  ban <user> [--duration <30m|2h|7d|perm>] [--reason <text>]
      封鎖帳號（預設永久封鎖）
  unban <user> [--reason <text>]
      解除帳號封鎖
  delete <user> --yes
      刪除真人帳號與其關聯資料（強制 --yes；禁止刪除內建機器人）
  logs [user] [--limit N]
      檢視指定帳號或全站近期稽核日誌
`
	_, err := io.WriteString(w, usage)
	return err
}

func parseMJRecSubFlags(
	name string,
	args []string,
	sc *mjrecStoreConfig,
	setup func(*flag.FlagSet),
) ([]string, error) {
	fs := flag.NewFlagSet("mjrec "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerMJRecStoreFlags(fs, sc)
	if setup != nil {
		setup(fs)
	}
	boolFlags := collectBoolFlagNames(fs)
	reordered := reorderFlagsBeforePositionals(args, boolFlags)
	if err := fs.Parse(reordered); err != nil {
		return nil, fmt.Errorf("mjrec %s: %w", name, err)
	}
	return fs.Args(), nil
}

func collectBoolFlagNames(fs *flag.FlagSet) map[string]bool {
	type boolFlag interface {
		IsBoolFlag() bool
	}
	out := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
			out[f.Name] = true
		}
	})
	return out
}

func isFlagToken(arg string) bool {
	if !strings.HasPrefix(arg, "-") || len(arg) < 2 {
		return false
	}
	// Treat negative integers like -5 or -1000 as positional values, not flags.
	if arg[1] >= '0' && arg[1] <= '9' {
		return false
	}
	return true
}

func reorderFlagsBeforePositionals(args []string, boolFlags map[string]bool) []string {
	flags := make([]string, 0, len(args))
	pos := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !isFlagToken(arg) {
			pos = append(pos, arg)
			continue
		}
		flags = append(flags, arg)
		if strings.Contains(arg, "=") {
			continue
		}
		name := strings.TrimLeft(arg, "-")
		if !boolFlags[name] && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, pos...)
}

func runMJRecList(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var (
		minBalRaw   string
		maxBalRaw   string
		minGamesRaw string
		onlyBanned  bool
		includeBots bool
		limit       int
	)
	if _, err := parseMJRecSubFlags("list", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&minBalRaw, "min-balance", "", "minimum balance filter")
		fs.StringVar(&maxBalRaw, "max-balance", "", "maximum balance filter")
		fs.StringVar(&minGamesRaw, "min-games", "", "minimum games played filter")
		fs.BoolVar(&onlyBanned, "banned", false, "only list currently banned accounts")
		fs.BoolVar(&includeBots, "include-bots", false, "include built-in QKMJ0..QKMJ9 bot accounts")
		fs.IntVar(&limit, "limit", 100, "maximum accounts to return (max 1000)")
	}); err != nil {
		return err
	}

	filter := store.AccountFilter{
		OnlyBanned:  onlyBanned,
		IncludeBots: includeBots,
		Limit:       limit,
	}
	if err := parseOptionalInt64Flag("--min-balance", minBalRaw, &filter.MinBalance); err != nil {
		return err
	}
	if err := parseOptionalInt64Flag("--max-balance", maxBalRaw, &filter.MaxBalance); err != nil {
		return err
	}
	if err := parseOptionalInt64Flag("--min-games", minGamesRaw, &filter.MinGames); err != nil {
		return err
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	accounts, err := st.ListAccounts(ctx, filter)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\t帳號\t籌碼\t經驗/等級\t局數\t角色\t狀態\t最後登入")
	now := time.Now().UTC()
	for _, acc := range accounts {
		vip := formatAccountVIP(acc)
		status := "正常"
		if isAccountBanned(acc, now) {
			status = "封鎖中"
		}
		lastLogin := "-"
		if acc.LastLoginAt != nil {
			lastLogin = acc.LastLoginAt.UTC().Format("2006-01-02 15:04")
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%d\t%d (%s)\t%d\t%s\t%s\t%s\n",
			acc.ID, acc.Username, acc.Balance, acc.Exp, vip, acc.GamesPlayed,
			formatRoles(acc.Roles), status, lastLogin)
	}
	if flushErr := tw.Flush(); flushErr != nil {
		return flushErr
	}
	_, err = fmt.Fprintf(stdout, "共 %d 筆帳號\n", len(accounts))
	return err
}

func runMJRecShow(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var logLimit int
	pos, err := parseMJRecSubFlags("show", args, &sc, func(fs *flag.FlagSet) {
		fs.IntVar(&logLimit, "logs", 10, "recent moderation log entries to show")
	})
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("用法：qkmj mjrec show <user>")
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	acc, err := st.GetAccount(ctx, pos[0])
	if err != nil {
		return err
	}
	logs, err := st.ListModerationLogs(ctx, acc.Username, logLimit)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	banStatus := "正常"
	if isAccountBanned(acc, now) {
		banStatus = fmt.Sprintf("封鎖至 %s（原因：%s）", acc.BannedUntil.UTC().Format(time.RFC3339), acc.BannedReason)
	}
	lastLogin := "從未登入"
	if acc.LastLoginAt != nil {
		lastLogin = fmt.Sprintf("%s（節點：%s）", acc.LastLoginAt.UTC().Format(time.RFC3339), acc.LastNodeName)
	}

	_, _ = fmt.Fprintf(stdout, "帳號：%s (ID=%d)\n", acc.Username, acc.ID)
	_, _ = fmt.Fprintf(stdout, "角色：%s\n", formatRoles(acc.Roles))
	_, _ = fmt.Fprintf(stdout, "籌碼：%d\n", acc.Balance)
	_, _ = fmt.Fprintf(stdout, "經驗：%d（%s）\n", acc.Exp, formatAccountVIP(acc))
	_, _ = fmt.Fprintf(stdout, "戰績：總局數 %d｜自摸 %d｜胡牌 %d｜放槍 %d｜流局 %d｜逃跑 %d\n",
		acc.GamesPlayed, acc.SelfDrawWins, acc.DiscardWins, acc.DealIns, acc.Draws, acc.AbandonedHands)
	_, _ = fmt.Fprintf(stdout, "登入：累計 %d 次｜最後登入 %s\n", acc.LoginCount, lastLogin)
	_, _ = fmt.Fprintf(stdout, "狀態：%s\n", banStatus)
	_, _ = fmt.Fprintf(stdout, "註冊：%s\n", acc.CreatedAt.UTC().Format(time.RFC3339))

	if len(logs) > 0 {
		_, _ = fmt.Fprintln(stdout, "\n近期稽核紀錄：")
		return writeModerationLogs(stdout, logs)
	}
	return nil
}

func runMJRecResetPW(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var newPassword string
	pos, err := parseMJRecSubFlags("resetpw", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&newPassword, "password", "", "explicit new password (if empty, generates a 12-char random temporary password)")
	})
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("用法：qkmj mjrec resetpw <user> [--password <newpass>]")
	}

	generated := false
	if newPassword == "" {
		var genErr error
		newPassword, genErr = generateTempPassword(mjrecTempPasswordLength)
		if genErr != nil {
			return fmt.Errorf("generate temporary password: %w", genErr)
		}
		generated = true
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminResetPassword(ctx, pos[0], newPassword); opErr != nil {
		return opErr
	}
	if generated {
		_, err = fmt.Fprintf(stdout, "已重設帳號 %s 的密碼\n臨時密碼：%s\n（請立即轉交玩家並提醒使用 /passwd 變更）\n", pos[0], newPassword)
		return err
	}
	_, err = fmt.Fprintf(stdout, "已重設帳號 %s 的密碼\n", pos[0])
	return err
}

func runMJRecSetMoney(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var reason string
	pos, err := parseMJRecSubFlags("setmoney", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "audit reason")
	})
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return errors.New("用法：qkmj mjrec setmoney <user> <amount> [--reason <text>]")
	}
	amount, err := strconv.ParseInt(pos[1], 10, 64)
	if err != nil {
		return fmt.Errorf("無效的金額 %q: %w", pos[1], err)
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminSetBalance(ctx, pos[0], amount, reason); opErr != nil {
		return opErr
	}
	_, err = fmt.Fprintf(stdout, "已將帳號 %s 的籌碼調整為 %d\n", pos[0], amount)
	return err
}

func runMJRecSetExp(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var reason string
	pos, err := parseMJRecSubFlags("setexp", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "audit reason")
	})
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return errors.New("用法：qkmj mjrec setexp <user> <exp> [--reason <text>]")
	}
	exp, err := strconv.ParseInt(pos[1], 10, 64)
	if err != nil {
		return fmt.Errorf("無效的經驗值 %q: %w", pos[1], err)
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminSetExp(ctx, pos[0], exp, reason); opErr != nil {
		return opErr
	}
	acc, err := st.GetAccount(ctx, pos[0])
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "已將帳號 %s 的經驗值調整為 %d（%s）\n", pos[0], exp, toRulesVIPLevel(acc.VIPLevel).Name())
	return err
}

func runMJRecRole(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var reason string
	pos, err := parseMJRecSubFlags("role", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "audit reason")
	})
	if err != nil {
		return err
	}
	if len(pos) < 3 {
		return errors.New("用法：qkmj mjrec role <add|del> <user> <player|moderator|admin> [--reason <text>]")
	}
	action := strings.ToLower(strings.TrimSpace(pos[0]))
	user := pos[1]
	role, err := store.ParseRole(pos[2])
	if err != nil {
		return fmt.Errorf("無效的角色 %q: %w", pos[2], err)
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	switch action {
	case "add":
		if opErr := st.AdminAssignRole(ctx, user, role, reason); opErr != nil {
			return opErr
		}
		_, err = fmt.Fprintf(stdout, "已為帳號 %s 指派角色 %s\n", user, role)
		return err
	case "del":
		if opErr := st.AdminRevokeRole(ctx, user, role, reason); opErr != nil {
			return opErr
		}
		_, err = fmt.Fprintf(stdout, "已撤銷帳號 %s 的角色 %s\n", user, role)
		return err
	default:
		return fmt.Errorf("無效的操作 %q（請使用 add 或 del）", action)
	}
}

func runMJRecBan(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var (
		durationRaw string
		reason      string
	)
	pos, err := parseMJRecSubFlags("ban", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&durationRaw, "duration", "perm", "ban duration (e.g. 30m, 2h, 7d, perm)")
		fs.StringVar(&reason, "reason", "", "ban reason")
	})
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("用法：qkmj mjrec ban <user> [--duration <30m|2h|7d|perm>] [--reason <text>]")
	}
	untilTime, permanent, err := parseMJRecBanUntil(durationRaw, time.Now().UTC())
	if err != nil {
		return err
	}
	var until *time.Time
	if !permanent {
		until = &untilTime
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminBanAccount(ctx, pos[0], reason, until); opErr != nil {
		return opErr
	}
	if permanent {
		_, err = fmt.Fprintf(stdout, "已永久封鎖帳號 %s\n", pos[0])
		return err
	}
	_, err = fmt.Fprintf(stdout, "已封鎖帳號 %s 至 %s\n", pos[0], untilTime.Format(time.RFC3339))
	return err
}

func runMJRecUnban(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var reason string
	pos, err := parseMJRecSubFlags("unban", args, &sc, func(fs *flag.FlagSet) {
		fs.StringVar(&reason, "reason", "", "unban reason")
	})
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("用法：qkmj mjrec unban <user> [--reason <text>]")
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminUnbanAccount(ctx, pos[0], reason); opErr != nil {
		return opErr
	}
	_, err = fmt.Fprintf(stdout, "已解除帳號 %s 的封鎖\n", pos[0])
	return err
}

func runMJRecDelete(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var confirmed bool
	pos, err := parseMJRecSubFlags("delete", args, &sc, func(fs *flag.FlagSet) {
		fs.BoolVar(&confirmed, "yes", false, "confirm irreversible account deletion")
	})
	if err != nil {
		return err
	}
	if len(pos) < 1 {
		return errors.New("用法：qkmj mjrec delete <user> --yes")
	}
	if !confirmed {
		return fmt.Errorf("刪除帳號 %s 為不可逆操作，請加上 --yes 確認執行", pos[0])
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if opErr := st.AdminDeleteAccount(ctx, pos[0]); opErr != nil {
		return opErr
	}
	_, err = fmt.Fprintf(stdout, "已刪除帳號 %s 及其關聯資料\n", pos[0])
	return err
}

func runMJRecLogs(ctx context.Context, sc mjrecStoreConfig, args []string, stdout io.Writer) error {
	var limit int
	pos, err := parseMJRecSubFlags("logs", args, &sc, func(fs *flag.FlagSet) {
		fs.IntVar(&limit, "limit", 20, "maximum audit log entries to display")
	})
	if err != nil {
		return err
	}

	st, err := openMJRecStore(ctx, sc)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	var logs []store.ModerationLog
	if len(pos) > 0 {
		logs, err = st.ListModerationLogs(ctx, pos[0], limit)
	} else {
		logs, err = st.ListRecentModerationLogs(ctx, limit)
	}
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		_, err = fmt.Fprintln(stdout, "查無稽核紀錄")
		return err
	}
	return writeModerationLogs(stdout, logs)
}

func writeModerationLogs(w io.Writer, logs []store.ModerationLog) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "時間(UTC)\t動作\t操作者\t目標\t原因")
	for _, entry := range logs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			entry.CreatedAt.UTC().Format("2006-01-02 15:04:05"),
			entry.Action.String(),
			entry.ActorUsername,
			entry.TargetUsername,
			entry.Reason,
		)
	}
	return tw.Flush()
}

func parseOptionalInt64Flag(name, raw string, dst **int64) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return fmt.Errorf("parse %s %q: %w", name, trimmed, err)
	}
	*dst = &v
	return nil
}

func parseMJRecBanUntil(raw string, now time.Time) (until time.Time, permanent bool, err error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "perm" || trimmed == "permanent" {
		return time.Time{}, true, nil
	}
	if dayStr, ok := strings.CutSuffix(trimmed, "d"); ok {
		days, convErr := strconv.Atoi(dayStr)
		if convErr != nil || days <= 0 {
			return time.Time{}, false, fmt.Errorf("無效的封鎖時長 %q（範例：30m、2h、7d、perm）", raw)
		}
		return now.Add(time.Duration(days) * 24 * time.Hour), false, nil
	}
	d, parseErr := time.ParseDuration(trimmed)
	if parseErr != nil || d <= 0 {
		return time.Time{}, false, fmt.Errorf("無效的封鎖時長 %q（範例：30m、2h、7d、perm）", raw)
	}
	return now.Add(d), false, nil
}

func generateTempPassword(length int) (string, error) {
	maxIdx := big.NewInt(int64(len(mjrecTempPasswordAlphabet)))
	var sb strings.Builder
	sb.Grow(length)
	for range length {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		sb.WriteByte(mjrecTempPasswordAlphabet[n.Int64()])
	}
	return sb.String(), nil
}

func formatRoles(roles []store.Role) string {
	if len(roles) == 0 {
		return "-"
	}
	names := make([]string, len(roles))
	for i, r := range roles {
		names[i] = r.String()
	}
	return strings.Join(names, ",")
}

func formatAccountVIP(acc store.Account) string {
	lvl := toRulesVIPLevel(acc.VIPLevel).Name()
	if acc.HasRole(store.RoleAdmin) {
		return lvl + "/管理員"
	}
	return lvl
}

func isAccountBanned(acc store.Account, now time.Time) bool {
	return acc.BannedUntil != nil && acc.BannedUntil.After(now)
}
