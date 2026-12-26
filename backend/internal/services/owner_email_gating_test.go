package services

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/structs"
)

// The email says its preferences are on the account page, so "Reports &
// analytics" there must stop it.
func TestDirectorDigestHonoursTheReportsSwitch(t *testing.T) {
	allOn := structs.NewAccountNotificationPreferences()
	reportsOff := allOn
	reportsOff.ReportsEnabled = false
	uid, missing := uint(5), uint(99)

	for _, tc := range []struct {
		name  string
		prefs structs.NotificationPreferences
		venue database.Business
		sent  bool
	}{
		{"reports on", allOn, database.Business{UserID: &uid}, true},
		{"reports off", reportsOff, database.Business{UserID: &uid}, false},
		{"reports off, owner found by wallet", reportsOff, database.Business{OwnerAddress: "0xABC"}, false},
		{"reports off, owner found by email", reportsOff, database.Business{Email: "Owner@example.com"}, false},
		// Accounts created before preferences had defaults have everything off.
		{"never chosen", structs.NotificationPreferences{}, database.Business{UserID: &uid}, true},
		// What the account page and the unsubscribe page save for such an account.
		{"never chosen, then turned off", structs.NotificationPreferences{SecurityEnabled: true}, database.Business{UserID: &uid}, false},
		{"no owner account", reportsOff, database.Business{UserID: &missing}, true},
		{"no owner account, address unsubscribed", reportsOff, database.Business{UserID: &missing, Email: "gone@example.com"}, false},
		{"reports on again after an unsubscribe", allOn, database.Business{UserID: &uid, Email: "gone@example.com"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTestDB(t)
			require.NoError(t, db.AutoMigrate(&database.User{}, &emails.EmailDeliveryEvent{}))
			require.NoError(t, emails.RecordMarketingOptOut(db, "gone@example.com"))
			provider := installCaptureEmailServer(t)
			require.NoError(t, db.Create(&database.User{
				ID: uid, Email: "owner@example.com", Address: "0xabc", NotificationPreferences: tc.prefs,
			}).Error)
			venue := tc.venue
			venue.BusinessId, venue.Name, venue.Timezone = "digest", "Digest", "UTC"
			if venue.Email == "" {
				venue.Email = "venue@example.com"
			}
			require.NoError(t, db.Create(&venue).Error)

			s := NewDirectorDigestScheduler(db, emails.EmailServerInstance, nil)
			loaded, err := s.loadActiveBusinesses()
			require.NoError(t, err)
			require.Len(t, loaded, 1)
			s.maybeDispatch(&loaded[0], time.Date(2026, 12, 1, digestHourDefault, 5, 0, 0, time.UTC))

			require.Equal(t, tc.sent, len(provider.sent) == 1, "sent %d", len(provider.sent))
		})
	}
}

// Switching the briefing off for one venue leaves the owner's other venues alone.
func TestDirectorDigestHonoursTheVenueSwitch(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.User{}, &emails.EmailDeliveryEvent{}))
	provider := installCaptureEmailServer(t)
	uid := uint(5)
	require.NoError(t, db.Create(&database.User{
		ID: uid, Email: "owner@example.com", Address: "0xabc", NotificationPreferences: structs.NewAccountNotificationPreferences(),
	}).Error)
	for id := uint(1); id <= 2; id++ {
		require.NoError(t, db.Create(&database.Business{
			ID: id, BusinessId: fmt.Sprintf("venue-%d", id), Name: fmt.Sprintf("Venue %d", id), Timezone: "UTC",
			Email: fmt.Sprintf("venue%d@example.com", id), UserID: &uid,
		}).Error)
	}
	require.NoError(t, db.Model(&database.Business{}).Where("id = 2").Update("daily_briefing_enabled", false).Error)

	s := NewDirectorDigestScheduler(db, emails.EmailServerInstance, nil)
	loaded, err := s.loadActiveBusinesses()
	require.NoError(t, err)
	require.Len(t, loaded, 2)
	for i := range loaded {
		s.maybeDispatch(&loaded[i], time.Date(2026, 12, 1, digestHourDefault, 5, 0, 0, time.UTC))
	}
	require.Len(t, provider.sent, 1)

	var off database.Business
	require.NoError(t, db.First(&off, 2).Error)
	require.Nil(t, off.DirectorDigestLastSentAt)
}

// seedStoppedVenues creates venue 1 open, venue 2 suspended and venue 3 closed.
func seedStoppedVenues(t *testing.T) {
	t.Helper()
	db := database.GetDB()
	for id := uint(1); id <= 3; id++ {
		require.NoError(t, db.Create(&database.Business{
			ID: id, BusinessId: fmt.Sprintf("venue-%d", id), Name: "Venue", OwnerName: "Owner",
			Email: fmt.Sprintf("venue%d@example.com", id), DefaultLanguage: "en",
			CreatedAt: time.Now().Add(-36 * time.Hour),
		}).Error)
	}
	require.NoError(t, db.Model(&database.Business{}).Where("id = 2").Update("is_active", false).Error)
	require.NoError(t, db.Model(&database.Business{}).Where("id = 3").Update("closed_at", time.Now()).Error)
}

func TestDirectorDigestSkipsSuspendedAndClosedVenues(t *testing.T) {
	db := setupTestDB(t)
	seedStoppedVenues(t)
	loaded, err := NewDirectorDigestScheduler(db, nil, nil).loadActiveBusinesses()
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	require.Equal(t, uint(1), loaded[0].ID)
}

func TestLifecycleEmailsSkipSuspendedAndClosedVenues(t *testing.T) {
	setupTestDB(t)
	provider := installCaptureEmailServer(t)
	seedStoppedVenues(t)
	NewLifecycleScheduler(database.GetDBWrapper()).checkGettingStartedEmails()
	require.Len(t, provider.sent, 1)
}

// NOW() - INTERVAL is Postgres-only; the rest of the query runs on SQLite too.
func TestLowStockQuerySkipsSuspendedAndClosedVenues(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.InventoryItem{}, &database.InventorySettings{}, &database.InventoryAlertLog{}))
	seedStoppedVenues(t)
	for id := uint(1); id <= 3; id++ {
		require.NoError(t, db.Create(&database.InventorySettings{BusinessID: id, InventoryEnabled: true, LowStockWarningsEnabled: true}).Error)
		require.NoError(t, db.Create(&database.InventoryItem{
			BusinessID: id, Name: "Tomatoes", Unit: "kg", CurrentQuantity: 1, ReorderThreshold: 5, IsActive: true,
		}).Error)
	}
	query := strings.Replace(lowStockQuery, "NOW() - INTERVAL '24 hours'", "datetime('now', '-24 hours')", 1)
	require.NotEqual(t, lowStockQuery, query)
	var rows []struct{ BusinessID uint }
	require.NoError(t, db.Raw(query).Scan(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, uint(1), rows[0].BusinessID)
}

func TestDirectorDigestInsightWording(t *testing.T) {
	digest := func(lang string, insights ...DigestInsight) string {
		s := &DirectorDigestScheduler{insightsFunc: func(uint) []DigestInsight { return insights }}
		return string(s.buildInsightsSummaryHTML(1, lang, "USD"))
	}
	posts := func(n int) DigestInsight {
		return DigestInsight{Type: "marketing_posts", Params: map[string]any{"count": n}}
	}
	require.Contains(t, digest("en", posts(3)), "<strong>3 marketing posts</strong> marked as published")
	require.Contains(t, digest("en", posts(1)), "<strong>1 marketing post</strong> marked as published")
	require.Contains(t, digest("es", posts(3)), "<strong>3 publicaciones de marketing</strong> marcadas como publicadas")
	require.Contains(t, digest("es-AR", posts(1)), "<strong>1 publicación de marketing</strong> marcada como publicada")

	unknown := DigestInsight{Type: "some_new_type", Params: map[string]any{"count": 2}}
	require.NotContains(t, digest("en", posts(1), unknown), "some_new_type")
	require.Contains(t, digest("en", unknown), "Everything looks good", "nothing left to list")
	require.Contains(t, digest("es", unknown), "Todo se ve bien")
}
