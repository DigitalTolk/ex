package service

import (
	"context"
	"errors"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
	"golang.org/x/crypto/bcrypt"
)

const guestExpiryTestWindow = 30 * 24 * time.Hour

var guestExpiryNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func daysAgo(d int) *time.Time {
	t := guestExpiryNow.Add(-time.Duration(d) * 24 * time.Hour)
	return &t
}

// expiryGuest is a guest holding a password, created 100 days ago and last
// seen lastSeen days ago (nil: never signed in).
func expiryGuest(id string, lastSeen *time.Time) *model.User {
	return &model.User{
		ID: id, Email: id + "@example.com", SystemRole: model.SystemRoleGuest,
		AuthProvider: model.AuthProviderGuest, PasswordHash: "hash-" + id,
		Status: "active", CreatedAt: *daysAgo(100), LastSeenAt: lastSeen,
	}
}

type guestExpiryEnv struct {
	*authTestEnv
	runners *rtFakeRevoker
}

func setupGuestExpiry(users ...*model.User) *guestExpiryEnv {
	env := setupAuthService()
	runners := &rtFakeRevoker{}
	env.svc.SetRunnerRevoker(runners)
	env.svc.SetGuestPasswordExpiry(guestExpiryTestWindow, &fakeSyncLocker{acquired: true})
	for _, u := range users {
		env.users.users[u.ID] = u
		env.users.emailIndex[u.Email] = u
		env.cache.users[u.ID] = u
	}
	return &guestExpiryEnv{authTestEnv: env, runners: runners}
}

func TestExpireIdleGuestPasswords_ClearsOnlyIdleGuests(t *testing.T) {
	never := expiryGuest("never", nil) // created 100 days ago, never signed in
	newcomer := expiryGuest("newcomer", nil)
	newcomer.CreatedAt = *daysAgo(10)
	legacy := expiryGuest("legacy", daysAgo(45))
	legacy.AuthProvider = "" // a row written before AuthProvider existed
	env := setupGuestExpiry(
		expiryGuest("idle", daysAgo(31)),
		expiryGuest("active", daysAgo(29)),
		never, newcomer, legacy,
		&model.User{ID: "sso", AuthProvider: model.AuthProviderOIDC, CreatedAt: *daysAgo(100)},
		&model.User{ID: "sso-hash", AuthProvider: model.AuthProviderOIDC, PasswordHash: "x", CreatedAt: *daysAgo(100)},
		&model.User{ID: "bot", IsBot: true, PasswordHash: "x", CreatedAt: *daysAgo(100)},
		expiryGuest("cleared", daysAgo(60)),
	)
	env.users.users["cleared"].PasswordHash = ""
	for _, id := range []string{"idle", "active", "cleared"} {
		env.tokens.tokens["rt-"+id] = &model.RefreshToken{TokenHash: "rt-" + id, UserID: id}
	}

	expired, err := env.svc.ExpireIdleGuestPasswords(context.Background(), guestExpiryNow)
	if err != nil {
		t.Fatalf("ExpireIdleGuestPasswords = %v", err)
	}
	if expired != 3 {
		t.Errorf("expired = %d, want 3 (idle, never, legacy)", expired)
	}
	for _, id := range []string{"idle", "never", "legacy"} {
		u := env.users.users[id]
		if u.PasswordHash != "" {
			t.Errorf("%s: password kept, want it cleared", id)
		}
		// Pinned, so a cleared legacy row is still a guest and can reset.
		if u.AuthProvider != model.AuthProviderGuest || !supportsPasswordReset(u) {
			t.Errorf("%s: AuthProvider = %q, want guest (password reset must still work)", id, u.AuthProvider)
		}
		if _, cached := env.cache.users[id]; cached {
			t.Errorf("%s: cached copy (with the old hash) not evicted", id)
		}
	}
	for _, id := range []string{"active", "newcomer", "sso-hash", "bot"} {
		if env.users.users[id].PasswordHash == "" {
			t.Errorf("%s: password cleared, want it kept", id)
		}
	}
	if _, ok := env.tokens.tokens["rt-idle"]; ok {
		t.Error("the idle guest's session survived")
	}
	for _, id := range []string{"active", "cleared"} {
		if _, ok := env.tokens.tokens["rt-"+id]; !ok {
			t.Errorf("%s: session revoked, want it kept", id)
		}
	}
	if got := len(env.runners.revoked); got != 3 {
		t.Errorf("runner revocations = %v, want the 3 expired guests", env.runners.revoked)
	}
}

// The whole flow: an expired guest can no longer sign in, "Forgot your
// password?" still works, and the new password survives the next sweep.
func TestExpireIdleGuestPasswords_ResetRestoresAccess(t *testing.T) {
	env := setupPasswordReset(t)
	env.svc.SetRunnerRevoker(&rtFakeRevoker{})
	env.svc.SetGuestPasswordExpiry(guestExpiryTestWindow, &fakeSyncLocker{acquired: true})
	ctx := context.Background()
	guest := env.users.users["u-guest"]
	hashed, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	guest.PasswordHash = string(hashed)
	lastSeen := time.Now().Add(-31 * 24 * time.Hour)
	guest.CreatedAt, guest.LastSeenAt = time.Now().Add(-100*24*time.Hour), &lastSeen

	if n, err := env.svc.ExpireIdleGuestPasswords(ctx, time.Now()); err != nil || n != 1 {
		t.Fatalf("ExpireIdleGuestPasswords = %d, %v; want 1, nil", n, err)
	}
	if _, _, _, err := env.svc.GuestLogin(ctx, "guest@example.com", "old-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("GuestLogin after expiry = %v, want ErrInvalidCredentials", err)
	}

	if err := env.svc.RequestPasswordReset(ctx, "guest@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset = %v", err)
	}
	link := regexp.MustCompile(`https://ex\.example\.com/reset-password/\S+`).FindString(env.mailer.last().Text)
	if err := env.svc.ResetPassword(ctx, tokenFromURL(t, link), "brand-new-password"); err != nil {
		t.Fatalf("ResetPassword = %v", err)
	}
	// Not signed in yet: the reset alone restarts the window.
	if n, err := env.svc.ExpireIdleGuestPasswords(ctx, time.Now()); err != nil || n != 0 {
		t.Fatalf("sweep after reset = %d, %v; want 0, nil", n, err)
	}
	if _, _, _, err := env.svc.GuestLogin(ctx, "guest@example.com", "brand-new-password"); err != nil {
		t.Fatalf("GuestLogin with the new password = %v", err)
	}
}

func TestGuestLogin_RestartsIdleWindow(t *testing.T) {
	env := setupPasswordReset(t)
	guest := env.users.users["u-guest"]
	hashed, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	guest.PasswordHash, guest.LastSeenAt = string(hashed), daysAgo(31)
	before := time.Now()
	if _, _, _, err := env.svc.GuestLogin(context.Background(), "guest@example.com", "old-password"); err != nil {
		t.Fatalf("GuestLogin = %v", err)
	}
	if guest.LastSeenAt == nil || guest.LastSeenAt.Before(before) {
		t.Errorf("LastSeenAt = %v, want stamped by the sign-in", guest.LastSeenAt)
	}
}

// A guest who signed in after the listing keeps its password: the sweep
// judges the account as it is right before the write.
func TestExpireIdleGuestPasswords_RechecksBeforeClearing(t *testing.T) {
	fresh := expiryGuest("g", daysAgo(0))
	env := setupGuestExpiry(fresh)
	paged := &pagedUserStore{mockUserStore: env.users, pages: [][]*model.User{{expiryGuest("g", daysAgo(40))}}}
	env.svc.users = paged

	if n, err := env.svc.ExpireIdleGuestPasswords(context.Background(), guestExpiryNow); err != nil || n != 0 {
		t.Fatalf("ExpireIdleGuestPasswords = %d, %v; want 0, nil", n, err)
	}
	if fresh.PasswordHash == "" {
		t.Error("a guest active since the listing lost its password")
	}
}

func TestExpireIdleGuestPasswords_Pages(t *testing.T) {
	a, b := expiryGuest("a", daysAgo(40)), expiryGuest("b", daysAgo(40))
	env := setupGuestExpiry(a, b)
	env.svc.users = &pagedUserStore{mockUserStore: env.users, pages: [][]*model.User{{a}, {b}}}
	if n, err := env.svc.ExpireIdleGuestPasswords(context.Background(), guestExpiryNow); err != nil || n != 2 {
		t.Fatalf("ExpireIdleGuestPasswords = %d, %v; want 2, nil", n, err)
	}
}

func TestExpireIdleGuestPasswords_ListError(t *testing.T) {
	env := setupGuestExpiry()
	env.users.listErr = errors.New("dynamo down")
	if _, err := env.svc.ExpireIdleGuestPasswords(context.Background(), guestExpiryNow); err == nil {
		t.Fatal("ExpireIdleGuestPasswords = nil, want the list error")
	}
}

// A guest whose expiry fails part-way keeps its password (and is retried on
// the next sweep) — never password-less with a session still alive.
func TestExpireIdleGuestPasswords_FailuresKeepThePassword(t *testing.T) {
	cases := map[string]func(*guestExpiryEnv){
		"get user": func(e *guestExpiryEnv) {
			e.svc.users = &pagedUserStore{mockUserStore: newMockUserStore(), pages: [][]*model.User{{expiryGuest("g", daysAgo(40))}}}
		},
		"sessions": func(e *guestExpiryEnv) { e.tokens.deleteAllErr = errors.New("dynamo down") },
		"runners":  func(e *guestExpiryEnv) { e.runners.err = errRevokeFake },
		"patch":    func(e *guestExpiryEnv) { e.users.updateErr = errors.New("dynamo down") },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			g := expiryGuest("g", daysAgo(40))
			env := setupGuestExpiry(g)
			breakIt(env)
			n, err := env.svc.ExpireIdleGuestPasswords(context.Background(), guestExpiryNow)
			if err != nil || n != 0 {
				t.Fatalf("ExpireIdleGuestPasswords = %d, %v; want 0, nil", n, err)
			}
			if g.PasswordHash == "" {
				t.Error("password cleared despite the failure")
			}
		})
	}
}

func TestRunGuestPasswordExpiry_Election(t *testing.T) {
	cases := map[string]struct {
		locker  *fakeSyncLocker
		listErr error
		cleared bool
	}{
		"winner sweeps":         {locker: &fakeSyncLocker{acquired: true}, cleared: true},
		"loser skips":           {locker: &fakeSyncLocker{}},
		"lock error skips":      {locker: &fakeSyncLocker{err: errors.New("redis down")}},
		"sweep error is logged": {locker: &fakeSyncLocker{acquired: true}, listErr: errors.New("dynamo down")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := expiryGuest("g", daysAgo(400))
			env := setupGuestExpiry(g)
			env.users.listErr = tc.listErr
			env.svc.SetGuestPasswordExpiry(guestExpiryTestWindow, tc.locker)
			env.svc.guestExpirySweepIsolated(context.Background(), 24*time.Hour)
			if cleared := g.PasswordHash == ""; cleared != tc.cleared {
				t.Errorf("cleared = %v, want %v", cleared, tc.cleared)
			}
			if tc.locker.gotTTL >= 24*time.Hour {
				t.Errorf("lock TTL %v must stay under the interval", tc.locker.gotTTL)
			}
		})
	}
}

// panicOnceLocker panics on its first election and counts every attempt.
type panicOnceLocker struct{ n atomic.Int64 }

func (l *panicOnceLocker) AcquireLock(context.Context, string, string, time.Duration) (bool, error) {
	if l.n.Add(1) == 1 {
		panic("redis exploded")
	}
	return false, nil
}

// The loop sweeps at boot and on every tick, and a panicking sweep is
// confined to that sweep.
func TestRunGuestPasswordExpiry_Loop(t *testing.T) {
	env := setupGuestExpiry()
	locker := &panicOnceLocker{}
	env.svc.SetGuestPasswordExpiry(guestExpiryTestWindow, locker)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		env.svc.RunGuestPasswordExpiry(ctx, 5*time.Millisecond)
		close(done)
	}()
	waitFor(t, func() bool { return locker.n.Load() >= 2 }) // panicked boot sweep, then a tick
	cancel()
	<-done

	// interval <= 0 falls back to daily; the boot sweep still runs.
	env2 := setupGuestExpiry()
	var attempts atomic.Int64
	env2.svc.SetGuestPasswordExpiry(guestExpiryTestWindow, &lockCounter{n: &attempts})
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan struct{})
	go func() {
		env2.svc.RunGuestPasswordExpiry(ctx2, 0)
		close(done2)
	}()
	waitFor(t, func() bool { return attempts.Load() >= 1 })
	cancel2()
	<-done2
}
