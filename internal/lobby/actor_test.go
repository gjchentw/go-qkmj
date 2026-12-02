package lobby

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

func TestNewLobby_ValidationAndShutdown(t *testing.T) {
	t.Parallel()

	st := newFakeAccountStore()
	//nolint:staticcheck // Intentionally testing nil context validation.
	if _, err := NewLobby(nil, st); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewLobby(nil ctx) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewLobby(t.Context(), nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewLobby(nil store) err = %v, want ErrInvalidConfig", err)
	}
	if _, err := NewLobby(t.Context(), st, WithMaxOnline(0)); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewLobby(maxOnline=0) err = %v, want ErrInvalidConfig", err)
	}

	lb, err := NewLobby(
		t.Context(),
		st,
		WithNodeName("calm-otter"),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby() err = %v", err)
	}
	if lb.NodeName() != "calm-otter" {
		t.Fatalf("NodeName() = %q, want calm-otter", lb.NodeName())
	}

	lb.Close()
	lb.Close() // idempotent
	<-lb.Done()

	if _, err := lb.Summary(t.Context()); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("Summary after Close err = %v, want ErrLobbyClosed", err)
	}
}

func TestLobby_AuthDuplicateLoginMaxOnlineAndParallelIsolation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	st.seedAccount("Bob", "password123", RolePlayer)
	st.seedAccount("Carol", "password123", RolePlayer)

	lb, err := NewLobby(
		ctx,
		st,
		WithNodeName("brisk-falcon"),
		WithMaxOnline(2),
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	// LookupAccount checks existence without mutating online state.
	if acc, err := lb.LookupAccount(ctx, "alice"); err != nil || acc.Username != "Alice" {
		t.Fatalf("LookupAccount(alice) = (%+v, %v), want Alice", acc, err)
	}
	if _, err := lb.LookupAccount(ctx, "Ghost"); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("LookupAccount(Ghost) err = %v, want ErrAccountNotFound", err)
	}

	// Register a brand new user -> logs in immediately.
	daveSess, daveAcc, err := lb.Register(ctx, "Dave", "password123")
	if err != nil || daveSess.Username() != "Dave" || daveAcc.Username != "Dave" {
		t.Fatalf("Register(Dave) = (%v, %+v, %v)", daveSess, daveAcc, err)
	}

	// Login Alice (case-insensitive) -> fills capacity (2/2).
	alice1, auth1, err := lb.Login(ctx, "alice", "password123", false)
	if err != nil || alice1.Username() != "Alice" || auth1.Account.LoginCount != 1 {
		t.Fatalf("Login(alice) = (%v, %+v, %v)", alice1, auth1, err)
	}

	// MaxOnline=2 blocks Carol.
	if _, _, err := lb.Login(ctx, "Carol", "password123", false); !errors.Is(err, ErrServerFull) {
		t.Fatalf("Login(Carol) over capacity err = %v, want ErrServerFull", err)
	}

	// Duplicate login without force returns ErrAlreadyOnline without disturbing alice1.
	if _, _, err := lb.Login(ctx, "Alice", "password123", false); !errors.Is(err, ErrAlreadyOnline) {
		t.Fatalf("duplicate Login err = %v, want ErrAlreadyOnline", err)
	}

	// Duplicate login WITH force succeeds even at capacity=2 and evicts alice1 cleanly!
	alice2, _, err := lb.Login(ctx, "Alice", "password123", true)
	if err != nil || alice2.ID() == alice1.ID() {
		t.Fatalf("force duplicate Login = (%v, %v)", alice2, err)
	}
	ev := expectEvent[DisconnectedEvent](t, alice1.Events())
	if ev.Reason != DisconnectDuplicateLogin {
		t.Fatalf("alice1 disconnect reason = %v, want DisconnectDuplicateLogin", ev.Reason)
	}
	assertChannelClosed(t, alice1.Events())

	// ChangePassword updates credentials through Lobby.
	if err := lb.ChangePassword(ctx, alice2.ID(), "password123", "newpass12345"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if err := lb.Disconnect(ctx, alice2.ID(), DisconnectClientClosed); err != nil {
		t.Fatalf("Disconnect(alice2): %v", err)
	}
	assertChannelClosed(t, alice2.Events())

	// Old password fails, new password works.
	if _, _, err := lb.Login(ctx, "Alice", "password123", false); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := lb.Login(ctx, "Alice", "newpass12345", false); err != nil {
		t.Fatalf("new password login failed: %v", err)
	}

	// Summary reports accurate online count & node name.
	sum, err := lb.Summary(ctx)
	if err != nil || sum.NodeName != "brisk-falcon" || sum.OnlineCount != 2 {
		t.Fatalf("Summary = (%+v, %v), want node=brisk-falcon online=2", sum, err)
	}
}

func TestLobby_LoginAndSessionPreferences(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	st := newFakeAccountStore()
	st.seedAccount("Alice", "password123", RolePlayer)
	wantPrefs := UserPreferences{
		DefaultNote: "偏好測試桌",
		Beep:        BeepPrefs{Turn: true, Chat: false, Invite: true, Prompt: true, Claim: true},
		TileColors:  TileColorPrefs{Wan: "#ff0000", Suo: "#00ff00"},
		Display:     DisplayPrefs{ColorLevel: "truecolor", AmbiguousWidth: "narrow", ASCIIBorders: true},
		FunctionKeys: map[string]string{
			"F1": "/free",
			"F2": "/who",
		},
	}
	if err := st.SavePreferences(ctx, "Alice", wantPrefs); err != nil {
		t.Fatalf("SavePreferences: %v", err)
	}

	lb, err := NewLobby(ctx, st, WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	if err != nil {
		t.Fatalf("NewLobby: %v", err)
	}
	defer lb.Close()

	sess, outcome, err := lb.Login(ctx, "Alice", "password123", false)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if outcome.Preferences.DefaultNote != "偏好測試桌" || !outcome.Preferences.Display.ASCIIBorders || outcome.Preferences.FunctionKeys["F2"] != "/who" {
		t.Fatalf("Login outcome.Preferences = %+v, want %+v", outcome.Preferences, wantPrefs)
	}

	gotPrefs, err := lb.SessionPreferences(ctx, sess.ID())
	if err != nil {
		t.Fatalf("SessionPreferences: %v", err)
	}
	if gotPrefs.DefaultNote != "偏好測試桌" || gotPrefs.TileColors.Wan != "#ff0000" {
		t.Fatalf("SessionPreferences = %+v, want %+v", gotPrefs, wantPrefs)
	}

	if _, err := lb.SessionPreferences(ctx, "no-such-session"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("SessionPreferences(unknown) err = %v, want ErrSessionNotFound", err)
	}

	lb.Close()
	if _, err := lb.SessionPreferences(ctx, sess.ID()); !errors.Is(err, ErrLobbyClosed) {
		t.Fatalf("SessionPreferences(closed) err = %v, want ErrLobbyClosed", err)
	}
}

func TestLobby_ConcurrentDuplicateLoginsAndSlowConsumerEviction(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	t.Run("concurrent non-force logins allow only one winner", func(t *testing.T) {
		t.Parallel()
		st := newFakeAccountStore()
		st.seedAccount("Alice", "password123", RolePlayer)
		lb, err := NewLobby(ctx, st, WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
		if err != nil {
			t.Fatalf("NewLobby: %v", err)
		}
		defer lb.Close()

		var (
			wg        sync.WaitGroup
			mu        sync.Mutex
			succeeded int
			already   int
		)
		for range 8 {
			wg.Go(func() {
				_, _, err := lb.Login(ctx, "Alice", "password123", false)
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					succeeded++
				} else if errors.Is(err, ErrAlreadyOnline) {
					already++
				}
			})
		}
		wg.Wait()
		if succeeded != 1 || already != 7 {
			t.Fatalf("concurrent login results: succeeded=%d already=%d, want 1/7", succeeded, already)
		}
	})

	t.Run("slow consumer gets evicted without blocking healthy sessions", func(t *testing.T) {
		t.Parallel()
		st := newFakeAccountStore()
		st.seedAccount("Admin", "password123", RoleAdmin)
		st.seedAccount("Slow", "password123", RolePlayer)
		st.seedAccount("Fast", "password123", RolePlayer)

		lb, err := NewLobby(
			ctx,
			st,
			WithEventBuffer(2),
			WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		)
		if err != nil {
			t.Fatalf("NewLobby: %v", err)
		}
		defer lb.Close()

		adminSess, _, err := lb.Login(ctx, "Admin", "password123", false)
		if err != nil {
			t.Fatalf("login Admin: %v", err)
		}
		slowSess, _, err := lb.Login(ctx, "Slow", "password123", false)
		if err != nil {
			t.Fatalf("login Slow: %v", err)
		}
		fastSess, _, err := lb.Login(ctx, "Fast", "password123", false)
		if err != nil {
			t.Fatalf("login Fast: %v", err)
		}

		// Pump notices to Slow without draining it -> buffer=2 overflows -> Slow evicted!
		for range 5 {
			if err := lb.ExecuteLine(ctx, adminSess.ID(), "/broadcast 系統公告"); err != nil {
				t.Fatalf("broadcast: %v", err)
			}
			_ = expectEvent[BroadcastEvent](t, fastSess.Events())
			_ = expectEvent[BroadcastEvent](t, adminSess.Events())
		}

		// Drain slowSess buffered events and verify its channel is closed.
		deadline := time.After(2 * time.Second)
		closed := false
		for !closed {
			select {
			case _, ok := <-slowSess.Events():
				if !ok {
					closed = true
				}
			case <-deadline:
				t.Fatal("expected slow consumer event channel to be closed")
			}
		}

		sum, err := lb.Summary(ctx)
		if err != nil || sum.OnlineCount != 2 {
			t.Fatalf("Summary after slow eviction = (%+v, %v), want OnlineCount=2", sum, err)
		}
	})
}
