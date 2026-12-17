package main

import (
	"bytes"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gjchentw/go-qkmj/internal/store"
)

func TestMJRecCLI_EndToEnd(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "mjrec.db")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Seed two human accounts in SQLite.
	st, err := store.OpenSQLite(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	if _, err := st.CreateAccount(ctx, "Alice", "oldpass123"); err != nil {
		t.Fatalf("CreateAccount(Alice): %v", err)
	}
	if _, err := st.CreateAccount(ctx, "Bob", "bobpass123"); err != nil {
		t.Fatalf("CreateAccount(Bob): %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close seed store: %v", err)
	}

	env := mapLookupEnv(map[string]string{
		"QKMJ_STORE_DRIVER": "sqlite",
		"QKMJ_STORE_DSN":    dbPath,
	})

	runCLI := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(ctx, args, env, &out, logger)
		return out.String(), err
	}

	// 1. Help and unknown subcommand.
	if out, err := runCLI("mjrec", "help"); err != nil || !strings.Contains(out, "resetpw") {
		t.Fatalf("mjrec help = (%q, %v), want usage containing resetpw", out, err)
	}
	if _, err := runCLI("mjrec", "nonexistent"); err == nil {
		t.Fatal("mjrec nonexistent succeeded, want error")
	}

	// 2. setmoney & setexp (including flag after positional args).
	if out, err := runCLI("mjrec", "setmoney", "Alice", "88000", "--reason", "活動獎勵"); err != nil || !strings.Contains(out, "88000") {
		t.Fatalf("mjrec setmoney = (%q, %v)", out, err)
	}
	if out, err := runCLI("mjrec", "setexp", "Alice", "25000", "--reason", "校正"); err != nil || !strings.Contains(out, "25000") {
		t.Fatalf("mjrec setexp = (%q, %v)", out, err)
	}
	if _, err := runCLI("mjrec", "setexp", "Alice", "-5"); err == nil {
		t.Fatal("mjrec setexp -5 succeeded, want error")
	}

	// 3. list with global --store-dsn before subcommand and --min-balance after subcommand.
	outList, err := runCLI("mjrec", "--store-dsn", dbPath, "list", "--min-balance", "50000")
	if err != nil {
		t.Fatalf("mjrec list --min-balance: %v", err)
	}
	if !strings.Contains(outList, "Alice") || strings.Contains(outList, "Bob") || strings.Contains(outList, "QKMJ0") {
		t.Fatalf("mjrec list --min-balance output = %q, want only Alice", outList)
	}

	outAll, err := runCLI("mjrec", "list", "--include-bots")
	if err != nil {
		t.Fatalf("mjrec list --include-bots: %v", err)
	}
	if !strings.Contains(outAll, "QKMJ0") {
		t.Fatalf("mjrec list --include-bots missing QKMJ0: %q", outAll)
	}

	// 4. resetpw without --password generates a 12-char random temp password that works for login.
	outResetAuto, err := runCLI("mjrec", "resetpw", "Alice")
	if err != nil {
		t.Fatalf("mjrec resetpw Alice: %v", err)
	}
	var tempPW string
	for line := range strings.SplitSeq(outResetAuto, "\n") {
		if _, after, ok := strings.Cut(line, "臨時密碼："); ok {
			tempPW = strings.TrimSpace(after)
			break
		}
	}
	if len(tempPW) != 12 {
		t.Fatalf("generated temp password = %q (len=%d), want len 12; full output:\n%s", tempPW, len(tempPW), outResetAuto)
	}

	// Verify generated temp password authenticates against DB.
	stVerify, err := store.OpenSQLite(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite(verify): %v", err)
	}
	if _, err := stVerify.Authenticate(ctx, "Alice", tempPW, "test-node"); err != nil {
		_ = stVerify.Close()
		t.Fatalf("Authenticate(tempPW): %v", err)
	}
	_ = stVerify.Close()

	// 5. resetpw with explicit --password.
	if _, err := runCLI("mjrec", "resetpw", "Alice", "--password", "explicitPass99"); err != nil {
		t.Fatalf("mjrec resetpw --password: %v", err)
	}

	// 6. role add/del, ban/unban, show, logs.
	if _, err := runCLI("mjrec", "role", "add", "Bob", "moderator", "--reason", "值班"); err != nil {
		t.Fatalf("mjrec role add: %v", err)
	}
	if _, err := runCLI("mjrec", "role", "del", "Bob", "moderator"); err != nil {
		t.Fatalf("mjrec role del: %v", err)
	}
	if _, err := runCLI("mjrec", "ban", "Bob", "--duration", "2h", "--reason", "洗版測試"); err != nil {
		t.Fatalf("mjrec ban: %v", err)
	}
	outBanned, err := runCLI("mjrec", "list", "--banned")
	if err != nil || !strings.Contains(outBanned, "Bob") || strings.Contains(outBanned, "Alice") {
		t.Fatalf("mjrec list --banned = (%q, %v), want only Bob", outBanned, err)
	}
	outShow, err := runCLI("mjrec", "show", "Alice")
	if err != nil {
		t.Fatalf("mjrec show Alice: %v", err)
	}
	if !strings.Contains(outShow, "88000") || !strings.Contains(outShow, "25000") || !strings.Contains(outShow, "reset_password") {
		t.Fatalf("mjrec show Alice missing expected fields:\n%s", outShow)
	}
	outLogs, err := runCLI("mjrec", "logs", "--limit", "10")
	if err != nil || !strings.Contains(outLogs, "Alice") || !strings.Contains(outLogs, "Bob") {
		t.Fatalf("mjrec logs = (%q, %v), want Alice and Bob audit entries", outLogs, err)
	}
	if _, err := runCLI("mjrec", "unban", "Bob", "--reason", "解封"); err != nil {
		t.Fatalf("mjrec unban: %v", err)
	}

	// 7. delete requires --yes and refuses built-in bots.
	if _, err := runCLI("mjrec", "delete", "Bob"); err == nil {
		t.Fatal("mjrec delete Bob without --yes succeeded, want error")
	}
	if _, err := runCLI("mjrec", "delete", "QKMJ0", "--yes"); err == nil {
		t.Fatal("mjrec delete QKMJ0 --yes succeeded, want error")
	}
	if outDel, err := runCLI("mjrec", "delete", "Bob", "--yes"); err != nil || !strings.Contains(outDel, "Bob") {
		t.Fatalf("mjrec delete Bob --yes = (%q, %v)", outDel, err)
	}
	if _, err := runCLI("mjrec", "show", "Bob"); err == nil {
		t.Fatal("mjrec show Bob after delete succeeded, want not-found error")
	}
}
