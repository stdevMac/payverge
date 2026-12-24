package services

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func setupWebPushTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	g, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, g.AutoMigrate(&database.PushSubscription{}))
	return g
}

// browserSubscriptionKeys generates a valid P-256 public point + 16-byte auth
// secret, base64url-encoded the way a real browser PushSubscription does, so
// webpush-go's payload encryption succeeds and the HTTP request actually fires.
func browserSubscriptionKeys(t *testing.T) (string, string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	pub := elliptic.Marshal(elliptic.P256(), priv.PublicKey.X, priv.PublicKey.Y)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	require.NoError(t, err)
	return base64.RawURLEncoding.EncodeToString(pub), base64.RawURLEncoding.EncodeToString(auth)
}

// A 404 from the push service means the subscription no longer exists — it
// must be pruned exactly like a 410 Gone. Other non-2xx statuses must NOT
// prune (they may be transient) but must not be silently ignored either.
func TestDeliverToSubscriptions_PrunesGoneEndpointsAndKeepsTransient(t *testing.T) {
	g := setupWebPushTestDB(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone-404":
			w.WriteHeader(http.StatusNotFound)
		case "/gone-410":
			w.WriteHeader(http.StatusGone)
		case "/transient-400":
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer server.Close()

	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, "mailto:test@payverge.io")
	// httptest serves plain http on 127.0.0.1, which the production allowlist
	// rejects; this test is about status handling, not endpoint policy.
	svc.validateEndpoint = func(string) error { return nil }

	p256dh, auth := browserSubscriptionKeys(t)
	userID := uint(42)
	for _, path := range []string{"/gone-404", "/gone-410", "/transient-400", "/ok"} {
		require.NoError(t, g.Create(&database.PushSubscription{
			UserID:     userID,
			BusinessID: 1,
			Endpoint:   server.URL + path,
			P256dhKey:  p256dh,
			AuthKey:    auth,
		}).Error)
	}

	require.NoError(t, svc.SendStaffPushes(1, []StaffPush{{UserID: userID, Title: "title", Body: "body"}}, "/url"))

	var remaining []database.PushSubscription
	require.NoError(t, g.Find(&remaining).Error)
	paths := map[string]bool{}
	for _, sub := range remaining {
		paths[sub.Endpoint[len(server.URL):]] = true
	}
	require.False(t, paths["/gone-404"], "404 endpoint must be pruned")
	require.False(t, paths["/gone-410"], "410 endpoint must be pruned")
	require.True(t, paths["/transient-400"], "non-gone failure must NOT be pruned")
	require.True(t, paths["/ok"], "healthy endpoint must survive")
}

func TestEndpointHostOmitsSubscriptionToken(t *testing.T) {
	got := endpointHost("https://fcm.googleapis.com/fcm/send/very-secret-token")
	require.Equal(t, "fcm.googleapis.com", got)
	require.Equal(t, "invalid", endpointHost("not-a-url"))
}

// capturePushHeaders returns a service whose sends land on a test push service,
// a subscription for account 7, and the headers of every push it received.
func capturePushHeaders(t *testing.T, subject string) (*WebPushService, database.PushSubscription, *[]http.Header) {
	t.Helper()
	g := setupWebPushTestDB(t)
	var got []http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Clone())
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)
	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, subject)
	svc.validateEndpoint = func(string) error { return nil }
	p256dh, auth := browserSubscriptionKeys(t)
	sub := database.PushSubscription{UserID: 7, BusinessID: 1, Endpoint: server.URL + "/ok", P256dhKey: p256dh, AuthKey: auth}
	require.NoError(t, g.Create(&sub).Error)
	return svc, sub, &got
}

// The docs tell operators to write VAPID_SUBJECT=mailto:..., and webpush-go adds
// its own "mailto:". The signed contact must carry it exactly once.
func TestWebPushSubjectIsAValidContact(t *testing.T) {
	for subject, want := range map[string]string{
		"mailto:you@example.com":      "mailto:you@example.com",
		" MailTo: you@example.com ":   "mailto:you@example.com",
		"you@example.com":             "mailto:you@example.com",
		"https://example.com/contact": "https://example.com/contact",
	} {
		t.Run(subject, func(t *testing.T) {
			svc, _, got := capturePushHeaders(t, subject)
			require.NoError(t, svc.SendStaffPushes(1, []StaffPush{{UserID: 7, Title: "t", Body: "b"}}, "/u"))
			require.Len(t, *got, 1)

			token, _, _ := strings.Cut(strings.TrimPrefix((*got)[0].Get("Authorization"), "vapid t="), ",")
			parts := strings.Split(token, ".")
			require.Len(t, parts, 3, "Authorization carries a JWT")
			raw, err := base64.RawURLEncoding.DecodeString(parts[1])
			require.NoError(t, err)
			var claims struct {
				Sub string `json:"sub"`
			}
			require.NoError(t, json.Unmarshal(raw, &claims))
			require.Equal(t, want, claims.Sub)
		})
	}
}

// A push service drops a push for an unreachable phone once its TTL passes.
func TestWebPushTTLAndUrgencyFollowTheKind(t *testing.T) {
	svc, sub, got := capturePushHeaders(t, "mailto:you@example.com")
	inThreeHours := time.Now().Add(3 * time.Hour)
	for _, tc := range []struct {
		name     string
		key      PushKey
		startsAt time.Time
		ttl      time.Duration
		urgency  string
	}{
		{"schedule", PushKeySchedulePublished, time.Time{}, 24 * time.Hour, "normal"},
		{"announcement", PushKeyAnnouncement, time.Time{}, 24 * time.Hour, "normal"},
		{"reminder expires with the shift start", PushKeyShiftReminder, inThreeHours, 3 * time.Hour, "high"},
		{"reminder a week ahead is capped", PushKeyShiftReminder, time.Now().Add(168 * time.Hour), 24 * time.Hour, "high"},
		{"late reminder", PushKeyShiftReminder, time.Now().Add(-time.Hour), time.Minute, "high"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*got = nil
			require.NoError(t, svc.SendStaffPushes(1, []StaffPush{
				{UserID: 7, Title: "t", Body: "b", Key: tc.key, ShiftStartsAt: tc.startsAt},
			}, "/u"))
			require.Len(t, *got, 1)
			ttl, err := strconv.Atoi((*got)[0].Get("TTL"))
			require.NoError(t, err)
			require.InDelta(t, tc.ttl.Seconds(), ttl, 30)
			require.Equal(t, tc.urgency, (*got)[0].Get("Urgency"))
		})
	}

	t.Run("a new order is live only", func(t *testing.T) {
		*got = nil
		require.NoError(t, svc.deliverToSubscriptions([]database.PushSubscription{sub}, "t", "b", "/u", PushKeyNewDeliveryOrder, time.Time{}))
		require.Len(t, *got, 1)
		require.Equal(t, "60", (*got)[0].Get("TTL"))
		require.Equal(t, "high", (*got)[0].Get("Urgency"))
	})
}

// The push endpoint path is a per-device secret; a failed send must log the
// host only.
func TestDeliverToSubscriptions_NetworkErrorLogOmitsEndpointToken(t *testing.T) {
	g := setupWebPushTestDB(t)
	server := httptest.NewServer(http.NotFoundHandler())
	endpoint := server.URL + "/fcm/send/very-secret-token"
	server.Close()

	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, "mailto:test@example.com")
	svc.validateEndpoint = func(string) error { return nil }
	p256dh, auth := browserSubscriptionKeys(t)

	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	require.NoError(t, svc.deliverToSubscriptions([]database.PushSubscription{{Endpoint: endpoint, P256dhKey: p256dh, AuthKey: auth}}, "t", "b", "/", PushKeyAnnouncement, time.Time{}))
	require.Contains(t, logs.String(), "send error")
	require.NotContains(t, logs.String(), "very-secret-token")
}
