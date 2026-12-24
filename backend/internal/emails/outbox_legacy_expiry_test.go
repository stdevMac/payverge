package emails

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 1.0.3 queued messages without an expiry. After an upgrade they are sent only
// while the code or link in them still works.
func TestOutboxExpiresMessagesQueuedWithoutAnExpiry(t *testing.T) {
	code := func(s *EmailServer) error {
		return s.SendStaffLoginCodeEmail([]string{"staff@example.test"}, "Cafe", "Ana", "123456", "en", 10)
	}
	reset := func(s *EmailServer) error {
		return s.SendPasswordResetEmail([]string{"guest@example.test"}, "https://example.test/reset", "en")
	}
	verify := func(s *EmailServer) error {
		return s.SendEmailVerificationEmail([]string{"guest@example.test"}, "Ana", "https://example.test/verify", "en")
	}
	for name, tc := range map[string]struct {
		send func(*EmailServer) error
		age  time.Duration
		sent bool
	}{
		"login code still valid":     {code, 5 * time.Minute, true},
		"login code expired":         {code, 11 * time.Minute, false},
		"password reset still valid": {reset, 50 * time.Minute, true},
		"password reset expired":     {reset, 61 * time.Minute, false},
		"verification still valid":   {verify, 23 * time.Hour, true},
		"other mail within the TTL":  {sendBookingMail, 23 * time.Hour, true},
		"other mail past the TTL":    {sendBookingMail, 25 * time.Hour, false},
	} {
		// A row 1.0.3 was sending when it was stopped comes back as pending.
		for _, status := range []string{OutboxStatusPending, OutboxStatusProcessing} {
			t.Run(name+" "+status, func(t *testing.T) {
				db := outboxTestDB(t)
				provider := &outboxProviderStub{}
				server, store := newOutboxTestServer(t, db, provider)
				require.NoError(t, tc.send(server))
				var row EmailOutbox
				require.NoError(t, db.First(&row).Error)
				row.Payload.ExpiresAt = nil
				row.Status = status
				row.CreatedAt = time.Now().Add(-tc.age)
				row.LastAttemptAt = &row.CreatedAt
				require.NoError(t, db.Save(&row).Error)

				_, err := NewOutboxWorker(store, server).ProcessDue(context.Background())
				require.NoError(t, err)
				row = loadOutboxRow(t, db, row.ID)
				if tc.sent {
					require.Equal(t, OutboxStatusSent, row.Status)
					require.Equal(t, 1, provider.calls)
					return
				}
				require.Zero(t, provider.calls)
				require.Equal(t, OutboxStatusDropped, row.Status)
				require.Equal(t, "expired", row.LastErrorCode)
				require.Empty(t, row.Payload.HTMLBody)
			})
		}
	}
}
