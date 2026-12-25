package database

import (
	"context"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/testdb"
)

func TestDetachedOutlivesTheCallerButNotItsLimit(t *testing.T) {
	caller, hangUp := context.WithCancel(context.Background())
	ctx, cancel := Detached(caller, 50*time.Millisecond)
	defer cancel()
	hangUp()
	require.NoError(t, ctx.Err())
	select {
	case <-ctx.Done():
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("detached work has no end")
	}
}

// A step inside detached work shares its time instead of adding to it.
func TestDetachedKeepsAnEarlierDeadline(t *testing.T) {
	outer, cancelOuter := context.WithTimeout(context.Background(), time.Second)
	defer cancelOuter()
	inner, cancel := Detached(outer, time.Hour)
	defer cancel()
	want, _ := outer.Deadline()
	got, ok := inner.Deadline()
	require.True(t, ok)
	require.Equal(t, want, got)
}

func TestDetachedLeavesBackgroundWorkAlone(t *testing.T) {
	ctx, cancel := Detached(context.Background(), time.Nanosecond)
	defer cancel()
	require.Equal(t, context.Background(), ctx)
}

// Many phones hang up while the database answers nobody: all of them give up
// their place in the queue at the limit, and the pool works again afterwards.
func TestDetachedWorkDoesNotPileUpOnABusyPool(t *testing.T) {
	pool := testdb.OpenSQLite(t, &gorm.Config{})
	sqlDB, err := pool.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(2)
	var busy []interface{ Close() error }
	for range 2 {
		conn, err := sqlDB.Conn(context.Background())
		require.NoError(t, err)
		busy = append(busy, conn)
	}

	errs := make(chan error, 100)
	var phones sync.WaitGroup
	for range 100 {
		phones.Go(func() {
			phone, hangUp := context.WithCancel(context.Background())
			ctx, cancel := Detached(phone, 100*time.Millisecond)
			defer cancel()
			hangUp()
			errs <- pool.WithContext(ctx).Transaction(func(*gorm.DB) error { return nil })
		})
	}
	done := make(chan struct{})
	go func() { phones.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("hung-up requests still wait for a connection")
	}
	close(errs)
	for err := range errs {
		require.ErrorIs(t, err, context.DeadlineExceeded)
	}

	for _, conn := range busy {
		require.NoError(t, conn.Close())
	}
	require.NoError(t, pool.Exec("SELECT 1").Error)
	require.Zero(t, sqlDB.Stats().InUse)
	require.LessOrEqual(t, sqlDB.Stats().OpenConnections, 2)
}

// A shutdown waits for work whose client is gone, and the limits leave it time.
func TestShutdownWaitsForDetachedWork(t *testing.T) {
	require.Less(t, DetachedTxLimit+2*DetachedStepLimit, 30*time.Second)

	started, finished := make(chan struct{}), make(chan error, 1)
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx, cancel := Detached(r.Context(), DetachedStepLimit)
		defer cancel()
		close(started)
		<-r.Context().Done() // the phone hangs up
		time.Sleep(100 * time.Millisecond)
		finished <- ctx.Err()
	})}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(listener) }()

	phone, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	req, err := http.NewRequestWithContext(phone, http.MethodPost, "http://"+listener.Addr().String(), nil)
	require.NoError(t, err)
	go func() {
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-started
	hangUp()
	require.NoError(t, srv.Shutdown(context.Background()))
	select {
	case err := <-finished:
		require.NoError(t, err, "the work was not cut")
	default:
		t.Fatal("shutdown left the work behind")
	}
}
