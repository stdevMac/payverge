// Package auththrottle is a DB-backed failed-attempt counter with lockout and
// exponential backoff, keyed by (principal, kind). State lives in auth_attempts
// so it survives restarts and is shared across replicas —
// unlike the in-memory auth.RateLimiter.
//
// Attempt is the only way to check a secret under the lockout: it counts the
// guess before the secret is compared, so guesses sent at the same moment
// cannot all pass a lock that none of them has set yet.
package auththrottle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
)

// settleTimeout bounds the write after a comparison. It does not follow the
// request, because a client that hangs up must not leave its result unsaved.
const settleTimeout = 5 * time.Second

// ErrUnavailable means the attempt could not be counted, because the database
// failed or the caller's context ended while it waited. The secret was not
// compared, and callers must refuse the request.
var ErrUnavailable = errors.New("auth throttle unavailable")

// LockedError means the principal is locked out. The secret was not compared.
type LockedError struct{ Until time.Time }

func (e *LockedError) Error() string {
	return "too many failed attempts, locked until " + e.Until.Format(time.RFC3339)
}

// Config tunes the throttle. MaxAttempts failures within Window trip a lock for
// BaseLockout; each additional failure past the lock doubles the lockout up to
// MaxLockout.
type Config struct {
	MaxAttempts int
	Window      time.Duration
	BaseLockout time.Duration
	MaxLockout  time.Duration
}

func (c Config) withDefaults() Config {
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 5
	}
	if c.Window <= 0 {
		c.Window = 15 * time.Minute
	}
	if c.BaseLockout <= 0 {
		c.BaseLockout = time.Minute
	}
	if c.MaxLockout <= 0 {
		c.MaxLockout = time.Hour
	}
	return c
}

// Throttle records failures and reports lockout state.
type Throttle struct {
	db    *gorm.DB
	cfg   Config
	turns keyedLock
}

// New binds a Throttle to db with cfg (zero fields fall back to safe defaults).
func New(db *gorm.DB, cfg Config) *Throttle {
	return &Throttle{db: db, cfg: cfg.withDefaults()}
}

func norm(principal string) string { return strings.ToLower(strings.TrimSpace(principal)) }

// Attempt runs check, which compares one secret, under the lockout of
// (principal, kind).
//
// Attempts on one (principal, kind) take turns within this process. Each is
// counted in the database before check runs, so other processes sharing the
// database cannot exceed MaxAttempts either. No transaction or connection is
// held while an attempt waits or while check runs.
//
// The result of check decides what happens to the count, and is returned:
//   - nil clears the counter
//   - an error matching wrong keeps the guess counted
//   - any other error says nothing about the secret, so the guess is uncounted
//
// check does not run when Attempt returns a *LockedError or an error matching
// ErrUnavailable. A nil Throttle only runs check.
func (t *Throttle) Attempt(ctx context.Context, principal, kind string, wrong error, check func() error) error {
	if t == nil {
		return check()
	}
	principal = norm(principal)
	unlock, err := t.turns.lock(ctx, lockKey{principal, kind})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer unlock()

	count, err := t.reserve(ctx, principal, kind)
	if err != nil {
		return err
	}
	result := check()
	if result != nil && errors.Is(result, wrong) {
		return result
	}

	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	settle := t.clear
	if result != nil {
		settle = func(ctx context.Context, principal, kind string) error {
			return t.release(ctx, principal, kind, count)
		}
	}
	if err := settle(settleCtx, principal, kind); err != nil {
		// The guess stays counted, which can only lock sooner.
		logger.Logger.Errorf("[AuthThrottle] failed to settle a %s attempt: %v", kind, err)
	}
	return result
}

// Check reports a lock without attempting anything: nil, a *LockedError, or an
// error matching ErrUnavailable. It waits for a running attempt, which looks
// locked until its result is known. A nil Throttle is never locked.
func (t *Throttle) Check(ctx context.Context, principal, kind string) error {
	if t == nil {
		return nil
	}
	unlock, err := t.turns.lock(ctx, lockKey{norm(principal), kind})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer unlock()
	locked, until, err := t.isLocked(ctx, norm(principal), kind)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if locked {
		return &LockedError{Until: until}
	}
	return nil
}

// reserve counts one attempt as failed and returns the new count, or a
// *LockedError without counting. If the rolling window has expired the counter
// restarts; once it reaches MaxAttempts a lock is set, with exponential backoff
// based on how far the count exceeds MaxAttempts.
func (t *Throttle) reserve(ctx context.Context, principal, kind string) (int, error) {
	now := time.Now()
	a := database.AuthAttempt{Principal: principal, Kind: kind, WindowStartedAt: now}
	var locked *LockedError
	err := t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Creates the row or takes the lock on the existing one, and reads it.
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "principal"}, {Name: "kind"}},
			DoUpdates: clause.AssignmentColumns([]string{"updated_at"}),
		}, clause.Returning{}).Create(&a).Error; err != nil {
			return err
		}
		if a.LockedUntil != nil && a.LockedUntil.After(now) {
			locked = &LockedError{Until: *a.LockedUntil}
			return locked
		}
		if now.Sub(a.WindowStartedAt) > t.cfg.Window {
			a.Count = 0
			a.WindowStartedAt = now
			a.LockedUntil = nil
		}
		a.Count++
		if a.Count >= t.cfg.MaxAttempts {
			over := a.Count - t.cfg.MaxAttempts // 0 on first lock, grows after
			lockout := t.cfg.BaseLockout << uint(over)
			if lockout <= 0 || lockout > t.cfg.MaxLockout {
				lockout = t.cfg.MaxLockout
			}
			until := now.Add(lockout)
			a.LockedUntil = &until
		}
		return tx.Model(&database.AuthAttempt{}).Where("id = ?", a.ID).Updates(map[string]any{
			"count":             a.Count,
			"window_started_at": a.WindowStartedAt,
			"locked_until":      a.LockedUntil,
		}).Error
	})
	if locked != nil {
		return 0, locked
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return a.Count, nil
}

// release takes back a reserved attempt, and the lock if this attempt set it.
func (t *Throttle) release(ctx context.Context, principal, kind string, reserved int) error {
	return t.db.WithContext(ctx).Model(&database.AuthAttempt{}).
		Where("principal = ? AND kind = ? AND count > 0", principal, kind).
		Updates(map[string]any{
			"count":        gorm.Expr("count - 1"),
			"locked_until": gorm.Expr("CASE WHEN count = ? THEN NULL ELSE locked_until END", reserved),
		}).Error
}

// IsLocked reports whether (principal, kind) is currently locked and, if so,
// the time the lock lifts. It is a snapshot for display and tests: deciding on
// it before comparing a secret lets parallel guesses through, so use Attempt.
func (t *Throttle) IsLocked(principal, kind string) (bool, time.Time, error) {
	return t.isLocked(context.Background(), norm(principal), kind)
}

func (t *Throttle) isLocked(ctx context.Context, principal, kind string) (bool, time.Time, error) {
	var a database.AuthAttempt
	err := t.db.WithContext(ctx).Where("principal = ? AND kind = ?", principal, kind).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	if a.LockedUntil != nil && a.LockedUntil.After(time.Now()) {
		return true, *a.LockedUntil, nil
	}
	return false, time.Time{}, nil
}

// Clear removes the counter for (principal, kind). Call when the secret was
// replaced; a successful Attempt clears it by itself.
func (t *Throttle) Clear(principal, kind string) error {
	return t.clear(context.Background(), norm(principal), kind)
}

func (t *Throttle) clear(ctx context.Context, principal, kind string) error {
	return t.db.WithContext(ctx).Where("principal = ? AND kind = ?", principal, kind).
		Delete(&database.AuthAttempt{}).Error
}
