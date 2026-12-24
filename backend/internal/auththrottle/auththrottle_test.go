package auththrottle

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// dbSeq gives each newThrottle call a unique DSN so named shared-cache
// in-memory databases do not bleed across test re-runs (-count > 1).
var dbSeq atomic.Int64

func newThrottle(t *testing.T) *Throttle {
	t.Helper()
	seq := dbSeq.Add(1)
	dsn := fmt.Sprintf("file:auththrottle_%d?mode=memory&cache=shared", seq)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	// One connection: an attempt that held it while comparing or waiting would
	// deadlock the tests below.
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&database.AuthAttempt{}))
	return New(db, Config{MaxAttempts: 3, Window: time.Minute, BaseLockout: time.Minute})
}

var errWrong = errors.New("wrong secret")

func fail(t *testing.T, th *Throttle) {
	t.Helper()
	require.ErrorIs(t, th.Attempt(t.Context(), "user@x.com", "password_login", errWrong,
		func() error { return errWrong }), errWrong)
}

func TestAttempt_locksAfterMaxAttempts(t *testing.T) {
	th := newThrottle(t)
	for i := 0; i < 2; i++ {
		fail(t, th)
		locked, _, err := th.IsLocked("user@x.com", "password_login")
		require.NoError(t, err)
		require.False(t, locked, "must not lock before MaxAttempts")
	}
	fail(t, th) // 3rd -> lock
	locked, until, err := th.IsLocked("user@x.com", "password_login")
	require.NoError(t, err)
	require.True(t, locked)
	require.True(t, until.After(time.Now()))
}

func TestClear_resetsCounter(t *testing.T) {
	th := newThrottle(t)
	for i := 0; i < 3; i++ {
		fail(t, th)
	}
	require.NoError(t, th.Clear("user@x.com", "password_login"))
	locked, _, err := th.IsLocked("user@x.com", "password_login")
	require.NoError(t, err)
	require.False(t, locked, "Clear must drop the lock")
}

func TestAttempt_exponentialBackoffGrowsLockout(t *testing.T) {
	th := newThrottle(t)
	for i := 0; i < 3; i++ {
		fail(t, th)
	}
	_, until1, _ := th.IsLocked("user@x.com", "password_login")
	d1 := time.Until(until1)
	require.NoError(t, th.db.Model(&database.AuthAttempt{}).Where("1 = 1").
		Update("locked_until", time.Now().Add(-time.Second)).Error)
	fail(t, th)
	_, until2, _ := th.IsLocked("user@x.com", "password_login")
	d2 := time.Until(until2)
	require.Greater(t, d2, d1, "lockout must grow with repeated failures")
}

// Guesses sent together are compared one at a time and stop at the limit, also
// when they reach two processes that share only the database.
func TestAttempt_parallelGuessesStopAtTheLimit(t *testing.T) {
	th := newThrottle(t)
	for name, throttles := range map[string][]*Throttle{
		"one process":   {th},
		"two processes": {th, New(th.db, th.cfg)},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, th.Clear("user@x.com", "pin"))
			var compared, refused atomic.Int64
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := range 60 {
				wg.Go(func() {
					<-start
					err := throttles[i%len(throttles)].Attempt(t.Context(), "user@x.com", "pin", errWrong, func() error {
						compared.Add(1)
						time.Sleep(5 * time.Millisecond)
						return errWrong
					})
					var locked *LockedError
					if errors.As(err, &locked) {
						refused.Add(1)
					}
				})
			}
			close(start)
			wg.Wait()
			require.EqualValues(t, 3, compared.Load())
			require.EqualValues(t, 57, refused.Load())
		})
	}
	require.Empty(t, th.turns.entries, "finished attempts must not stay in memory")
}

func TestAttempt_doesNotBlockOthersAndWaitersGiveUp(t *testing.T) {
	th := newThrottle(t)
	comparing, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- th.Attempt(context.Background(), "a", "pin", errWrong, func() error {
			close(comparing)
			<-finish
			return nil
		})
	}()
	<-comparing

	// Another principal, and the same one under another kind, go ahead.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ok := func() error { return nil }
	require.NoError(t, th.Attempt(ctx, "b", "pin", errWrong, ok))
	require.NoError(t, th.Attempt(ctx, "a", "other", errWrong, ok))

	// The same principal waits, and gives up with its context.
	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()
	err := th.Attempt(short, "a", "pin", errWrong, func() error {
		t.Error("compared a secret after giving up")
		return nil
	})
	require.ErrorIs(t, err, ErrUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, th.Check(short, "a", "pin"), ErrUnavailable)

	close(finish)
	require.NoError(t, <-done)
	require.NoError(t, th.Check(t.Context(), "a", "pin"))
	require.Empty(t, th.turns.entries)
}

// The last allowed guess holds the lock while it is compared, so its result has
// to lift it again unless the secret was wrong.
func TestAttempt_lastAllowedGuess(t *testing.T) {
	th := newThrottle(t)
	try := func(result error) error {
		return th.Attempt(t.Context(), "user@x.com", "password_login", errWrong, func() error { return result })
	}
	fail(t, th)
	fail(t, th)
	fault := errors.New("database down")
	for range 5 {
		require.ErrorIs(t, try(fault), fault, "a fault must not count or lock")
	}
	require.NoError(t, try(nil))
	fail(t, th)
	fail(t, th)
	require.NoError(t, th.Check(t.Context(), "user@x.com", "password_login"), "the correct secret must reset the count")
	fail(t, th)
	var locked *LockedError
	require.ErrorAs(t, try(nil), &locked)
	require.ErrorAs(t, th.Check(t.Context(), "user@x.com", "password_login"), &locked)
}

// A client that hangs up during the comparison still has its result saved.
func TestAttempt_savesResultAfterContextEnds(t *testing.T) {
	th := newThrottle(t)
	fail(t, th)
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, th.Attempt(ctx, "user@x.com", "password_login", errWrong, func() error { cancel(); return nil }))
	var rows int64
	require.NoError(t, th.db.Model(&database.AuthAttempt{}).Count(&rows).Error)
	require.Zero(t, rows)
}

func BenchmarkAttempt(b *testing.B) {
	db, err := gorm.Open(sqlite.Open("file:auththrottle_bench?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(b, err)
	require.NoError(b, db.AutoMigrate(&database.AuthAttempt{}))
	th := New(db, Config{})
	b.ReportAllocs()
	for b.Loop() {
		if err := th.Attempt(b.Context(), "user@x.com", "pin", errWrong, func() error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}
