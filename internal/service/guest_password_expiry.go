package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/safe"
	"github.com/DigitalTolk/ex/internal/store"
)

// Idle guest passwords. Guests are the only accounts holding a local
// password, and one nobody has used in weeks is a standing credential nobody
// watches. A daily sweep clears the password of every guest not seen within
// the configured window (GUEST_PASSWORD_EXPIRY); the account, its messages
// and memberships stay, and "Forgot your password?" sets a new one.

const (
	guestPasswordExpiryLockKey  = "guestpwexpiry:lock"
	guestPasswordExpiryPageSize = 200
)

// SetGuestPasswordExpiry wires the idle-guest sweep: how long a guest may go
// unseen before its password is cleared, and the single-runner election
// (RedisCache) so N instances sweep once per window.
func (s *AuthService) SetGuestPasswordExpiry(maxIdle time.Duration, locker DirectorySyncLocker) {
	s.guestPasswordMaxIdle, s.guestExpiryLocker = maxIdle, locker
}

// RunGuestPasswordExpiry sweeps at boot and then once per interval until the
// context is cancelled. Mirrors DirectorySyncService.RunStatus.
func (s *AuthService) RunGuestPasswordExpiry(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	s.guestExpirySweepIsolated(ctx, interval)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.guestExpirySweepIsolated(ctx, interval)
		}
	}
}

// guestExpirySweepIsolated runs one sweep with its panics confined to it (the
// loop lives on a detached goroutine), if this instance wins the window. The
// lock TTL stays under the interval so the next window's winner can acquire it.
func (s *AuthService) guestExpirySweepIsolated(ctx context.Context, interval time.Duration) {
	defer safe.Recover()
	ok, err := s.guestExpiryLocker.AcquireLock(ctx, guestPasswordExpiryLockKey, store.NewID(), interval-interval/10)
	if err != nil {
		slog.WarnContext(ctx, "guest password expiry: lock acquire failed; skipping sweep", "error", err)
		return
	}
	if !ok {
		return // another instance owns this window
	}
	expired, err := s.ExpireIdleGuestPasswords(ctx, time.Now())
	if err != nil {
		slog.WarnContext(ctx, "guest password expiry: sweep aborted", "expired", expired, "error", err)
		return
	}
	slog.InfoContext(ctx, "guest password expiry: sweep complete", "expired", expired)
}

// ExpireIdleGuestPasswords clears the password of every guest last seen
// before now minus the idle window and returns how many it cleared. A guest
// that fails is logged and retried on the next sweep.
func (s *AuthService) ExpireIdleGuestPasswords(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.Add(-s.guestPasswordMaxIdle)
	expired := 0
	cursor := ""
	for {
		users, next, err := s.users.ListUsers(ctx, guestPasswordExpiryPageSize, cursor)
		if err != nil {
			return expired, fmt.Errorf("auth: list users for guest password expiry: %w", err)
		}
		for _, u := range users {
			if !guestPasswordIdle(u, cutoff) {
				continue
			}
			done, err := s.expireGuestPassword(ctx, u.ID, cutoff)
			if err != nil {
				slog.WarnContext(ctx, "guest password expiry: user failed", "userID", u.ID, "error", err)
				continue
			}
			if done {
				expired++
			}
		}
		if next == "" {
			return expired, nil
		}
		cursor = next
	}
}

// guestPasswordIdle reports whether u is a guest holding a password and not
// seen since cutoff (never seen: judged by when it was created). A row with a
// password but no provider predates AuthProvider and is a guest
// (backfillAuthProvider). Bots, SSO accounts and agents hold no password.
func guestPasswordIdle(u *model.User, cutoff time.Time) bool {
	if u.IsBot || u.PasswordHash == "" {
		return false
	}
	if u.AuthProvider != model.AuthProviderGuest && u.AuthProvider != "" {
		return false
	}
	seen := u.CreatedAt
	if u.LastSeenAt != nil && u.LastSeenAt.After(seen) {
		seen = *u.LastSeenAt
	}
	return seen.Before(cutoff)
}

// expireGuestPassword ends the guest's sessions and runners, then clears its
// password. Sessions go first: a guest whose revocation fails keeps its
// password and is retried on the next sweep, instead of ending up
// password-less with a live session nobody would retry.
func (s *AuthService) expireGuestPassword(ctx context.Context, userID string, cutoff time.Time) (bool, error) {
	// Re-read right before the write: a sign-in or reset since the listing
	// must not lose its fresh password to the listed copy.
	user, err := s.users.GetUser(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("get user: %w", err)
	}
	if !guestPasswordIdle(user, cutoff) {
		return false, nil
	}
	if err := s.tokens.DeleteAllRefreshTokensForUser(ctx, user.ID); err != nil {
		return false, fmt.Errorf("revoke sessions: %w", err)
	}
	if err := s.runners.RevokeAllForUser(ctx, user.ID); err != nil {
		return false, fmt.Errorf("revoke runners: %w", err)
	}
	// The provider is pinned with the clear: a password-less row without one
	// reads as SSO (backfillAuthProvider), and password reset would refuse it.
	noPassword := ""
	guest := model.AuthProviderGuest
	if err := s.users.PatchUser(ctx, user.ID, store.UserPatch{PasswordHash: &noPassword, AuthProvider: &guest}); err != nil {
		return false, fmt.Errorf("clear password: %w", err)
	}
	forgetCachedUser(ctx, s.cache, user.ID)
	slog.InfoContext(ctx, "guest password expiry: password cleared for idle guest", "userID", user.ID)
	return true, nil
}
