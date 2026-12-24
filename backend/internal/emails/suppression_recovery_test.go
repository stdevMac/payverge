package emails

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func postResendEvent(t *testing.T, db *gorm.DB, id, eventType, to, bounceType string, at time.Time) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	secret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("webhook-secret"))
	data := map[string]interface{}{"email_id": "email-" + id, "to": []string{to}}
	if bounceType != "" {
		data["bounce"] = map[string]interface{}{"type": bounceType, "subType": "MailboxFull"}
	}
	payload, err := json.Marshal(map[string]interface{}{
		"type": eventType, "created_at": at.UTC().Format(time.RFC3339Nano), "data": data,
	})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = signedResendWebhookRequest(t, secret, id, payload)
	NewResendWebhookHandler(db, secret).Handle(ctx)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
}

func suppressionReasonOf(t *testing.T, db *gorm.DB, email string) SuppressionReason {
	t.Helper()
	row, err := NewGormSuppressionStore(db).Lookup(t.Context(), email)
	require.NoError(t, err)
	if row == nil {
		return ""
	}
	return row.Reason
}

// Resend's bounce types are Permanent, Transient and Undetermined.
func TestResendWebhookSuppressesOnlyPermanentBounces(t *testing.T) {
	db := suppressionTestDB(t)
	now := time.Now()
	for _, tc := range []struct {
		bounceType string
		want       SuppressionReason
	}{
		{"Permanent", SuppressionReasonBounce},
		{"permanent", SuppressionReasonBounce},
		{"", SuppressionReasonBounce},
		{"Transient", ""},
		{"Undetermined", ""},
	} {
		to := "guest-" + tc.bounceType + "@example.com"
		postResendEvent(t, db, "evt-"+tc.bounceType, "email.bounced", to, tc.bounceType, now)
		require.Equal(t, tc.want, suppressionReasonOf(t, db, to), "bounce type %q", tc.bounceType)
	}
	var events int64
	require.NoError(t, db.Model(&EmailDeliveryEvent{}).Count(&events).Error)
	require.EqualValues(t, 5, events, "every bounce is still recorded")
}

// Releases up to 1.1.0 stored temporary bounces as blocks.
func TestStoredTemporaryBounceNoLongerBlocks(t *testing.T) {
	db := suppressionTestDB(t)
	store := NewGormSuppressionStore(db)
	for detail, want := range map[string]SuppressionReason{
		"Transient:MailboxFull": "",
		"Undetermined":          "",
		"Permanent:General":     SuppressionReasonBounce,
		"":                      SuppressionReasonBounce,
	} {
		require.NoError(t, store.Suppress(t.Context(), EmailSuppression{
			Email: "waiter@example.com", Reason: SuppressionReasonBounce, Provider: "resend", Detail: detail,
		}))
		require.Equal(t, want, suppressionReasonOf(t, db, "waiter@example.com"), detail)
	}
}

func TestAccountMailIsRetriedADayAfterTheLastBounce(t *testing.T) {
	db := suppressionTestDB(t)
	for _, tc := range []struct {
		reason    SuppressionReason
		age       time.Duration
		wantReset bool
	}{
		{SuppressionReasonBounce, time.Hour, false},
		{SuppressionReasonBounce, 25 * time.Hour, true},
		{SuppressionReasonComplaint, 25 * time.Hour, true},
		{SuppressionReasonProvider, 25 * time.Hour, true},
		{SuppressionReasonManual, 1000 * time.Hour, false},
	} {
		require.NoError(t, db.Exec("DELETE FROM email_suppressions").Error)
		store := NewGormSuppressionStore(db)
		at := time.Now().UTC().Add(-tc.age)
		require.NoError(t, store.Suppress(context.Background(), EmailSuppression{
			Email: "owner@example.com", Reason: tc.reason, Provider: "resend", SuppressedAt: at, LastEventAt: at,
		}))
		provider := &suppressionProviderStub{}
		server, err := NewEmailServer(provider, "noreply@example.org", "updates@example.org", resolveTemplatesRoot(t))
		require.NoError(t, err)
		server.SetSuppressionStore(store)
		to := []string{"owner@example.com"}

		for name, send := range map[string]func() error{
			"reset":       func() error { return server.SendPasswordResetEmail(to, "https://example.org/reset", "en") },
			"admin reset": func() error { return server.SendCustomPasswordResetEmail(to, "Reset", "<p>x</p>", "x") },
		} {
			if err := send(); tc.wantReset {
				require.NoError(t, err, "%s after %s %s", name, tc.reason, tc.age)
			} else {
				require.ErrorIs(t, err, ErrRecipientSuppressed, "%s after %s %s", name, tc.reason, tc.age)
			}
		}
		require.ErrorIs(t, server.SendPayvergeUpdateEmail(to, "O", "T", "I", "B", "https://example.org", "en"), ErrRecipientSuppressed)
		require.ErrorIs(t, server.SendThankYouGuestEmail(to, "Cafe", "en"), ErrRecipientSuppressed)
	}
}

func TestDeliveryLiftsABounceButNotAComplaint(t *testing.T) {
	db := suppressionTestDB(t)
	now := time.Now()
	postResendEvent(t, db, "b1", "email.bounced", "back@example.com", "Permanent", now)
	postResendEvent(t, db, "d0", "email.delivered", "back@example.com", "", now.Add(-time.Hour))
	require.Equal(t, SuppressionReasonBounce, suppressionReasonOf(t, db, "back@example.com"), "a delivery from before the bounce proves nothing")
	postResendEvent(t, db, "d1", "email.delivered", "back@example.com", "", now.Add(time.Hour))
	require.Empty(t, suppressionReasonOf(t, db, "back@example.com"))

	postResendEvent(t, db, "c1", "email.complained", "angry@example.com", "", now)
	postResendEvent(t, db, "c2", "email.suppressed", "angry@example.com", "", now)
	postResendEvent(t, db, "d2", "email.delivered", "angry@example.com", "", now.Add(time.Hour))
	require.Equal(t, SuppressionReasonComplaint, suppressionReasonOf(t, db, "angry@example.com"))
}

func TestAdminAlertReachesTheOtherAdminsWhenOneIsSuppressed(t *testing.T) {
	db := suppressionTestDB(t)
	store := NewGormSuppressionStore(db)
	require.NoError(t, store.Suppress(t.Context(), EmailSuppression{
		Email: "gone@example.com", Reason: SuppressionReasonBounce, Provider: "resend",
	}))
	provider := &captureProvider{}
	server, err := NewEmailServer(provider, "noreply@example.org", "updates@example.org", resolveTemplatesRoot(t))
	require.NoError(t, err)
	server.SetSuppressionStore(store)
	original := AdminsEmails
	t.Cleanup(func() { AdminsEmails = original })

	AdminsEmails = []string{"gone@example.com", "here@example.com"}
	require.NoError(t, server.SendAdminNewSignupEmail(AdminNewSignupInfo{BusinessName: "Cafe"}))
	require.NoError(t, server.SendCustomAdminEmail("Escalation", "<p>x</p>", "x"))
	require.Len(t, provider.sent, 2)
	for _, msg := range provider.sent {
		require.Equal(t, []string{"here@example.com"}, msg.To)
	}
	require.NotEqual(t, provider.sent[0].IdempotencyKey, provider.sent[1].IdempotencyKey)

	AdminsEmails = []string{"gone@example.com"}
	require.ErrorIs(t, server.SendAdminNewSignupEmail(AdminNewSignupInfo{BusinessName: "Cafe"}), ErrRecipientSuppressed)
}
