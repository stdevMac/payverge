package emails

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func TestOutboxWorker_PostgresRetriesReclaimsAndExpires(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL email outbox test in short mode")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	provider := &outboxProviderStub{failTimes: 1, failErr: errors.New("503 service unavailable")}
	server, store := newOutboxTestServer(t, pg.DB, provider)
	clock := time.Now().UTC().Add(time.Second)
	worker := NewOutboxWorker(store, server)
	worker.Now = func() time.Time { return clock }
	tick := func() EmailOutbox {
		_, err := worker.ProcessDue(ctx)
		require.NoError(t, err)
		var row EmailOutbox
		require.NoError(t, pg.DB.Order("id DESC").First(&row).Error)
		return row
	}

	require.NoError(t, sendBookingMail(server))
	row := tick()
	require.Equal(t, 1, provider.calls)
	require.Equal(t, OutboxStatusPending, row.Status)

	// The worker died in its eighth attempt.
	require.NoError(t, pg.DB.Model(&row).Updates(map[string]interface{}{
		"status": OutboxStatusProcessing, "attempt_count": 8, "last_attempt_at": clock,
	}).Error)
	clock = clock.Add(5 * time.Minute)
	row = tick()
	require.Equal(t, OutboxStatusPending, row.Status)
	require.WithinDuration(t, clock.Add(time.Hour), row.NextAttemptAt, time.Second)
	clock = clock.Add(time.Hour + time.Second)
	require.Equal(t, OutboxStatusSent, tick().Status)

	require.NoError(t, server.SendPasswordResetEmail([]string{"guest@example.test"}, "https://example.test/reset", "en"))
	row = tick()
	require.Equal(t, OutboxStatusDropped, row.Status)
	require.Equal(t, "expired", row.LastErrorCode)
	require.Equal(t, 2, provider.calls)
}
