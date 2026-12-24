package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
)

func TestGuestFeedbackSchedulerSendGuestFeedbackEmail_SkipsWhenEmailServerUnavailable(t *testing.T) {
	setupTestDB(t)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	scheduler := NewGuestFeedbackScheduler(database.GetDBWrapper())
	bill := &database.Bill{
		Business: database.Business{
			Name:            "Feedback Bistro",
			BusinessId:      "feedback-bistro",
			DefaultLanguage: "es",
		},
	}

	require.NoError(t, scheduler.sendGuestFeedbackEmail(bill, "guest@example.com", "https://reviews.example.com/bistro"))
}

// TestGuestFeedbackSchedulerCatchUpAfterDowntime is the downtime regression: the
// candidate window used to be closed_at in [30h-ago, 24h-ago] against a 6h tick,
// so any scheduler gap longer than ~6h silently dropped that stretch of bills'
// feedback emails forever. The window must be wide enough (24h..48h ago) that a
// long gap self-heals; the feedback_email_sent_at claim column dedups, so a
// wider window can never double-send.
func TestGuestFeedbackSchedulerCatchUpAfterDowntime(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	biz := createTestHospitalityBusiness(t, db, "feedback-catchup")
	enableGoogleReviews(t, db, biz)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil // send = no-op success; the claim must stick
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	cust := &database.Customer{Email: "catchup-guest@example.com", Name: "Catchup Guest"}
	require.NoError(t, db.Create(cust).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{
		CustomerID: cust.ID, BusinessID: biz.ID, OptInEmail: true,
	}).Error)
	require.NoError(t, db.Create(&database.CustomerPreferences{CustomerID: cust.ID, ReceivePromotions: true}).Error)

	mkBill := func(hoursAgo int) *database.Bill {
		closedAt := time.Now().Add(-time.Duration(hoursAgo) * time.Hour)
		b := &database.Bill{
			BusinessID: biz.ID, Status: database.BillStatusPaid, ClosedAt: &closedAt,
			CRMCustomerID: &cust.ID, SettlementAddr: "0xsettlement", TippingAddr: "0xtipping",
			BillNumber: fmt.Sprintf("FB-CATCHUP-%d", hoursAgo),
		}
		require.NoError(t, db.Create(b).Error)
		return b
	}

	// Closed 36h ago: the old 24-30h window elapsed during a >6h scheduler gap —
	// this bill MUST still get its feedback email on the next tick.
	missed := mkBill(36)
	// Closed 50h ago: beyond the 48h upper bound — too stale, never emailed.
	stale := mkBill(50)
	// Closed 12h ago: not yet due (the 24h courtesy delay still applies).
	early := mkBill(12)

	gfs := NewGuestFeedbackScheduler(database.GetDBWrapper())
	gfs.checkFeedbackEmails()

	var b database.Bill
	require.NoError(t, db.First(&b, missed.ID).Error)
	require.NotNil(t, b.FeedbackEmailSentAt, "a bill whose window elapsed during downtime must still be emailed")
	b = database.Bill{}
	require.NoError(t, db.First(&b, stale.ID).Error)
	require.Nil(t, b.FeedbackEmailSentAt, "bills older than the 48h bound must not be emailed")
	b = database.Bill{}
	require.NoError(t, db.First(&b, early.ID).Error)
	require.Nil(t, b.FeedbackEmailSentAt, "bills closed <24h ago are not yet due")

	// Second tick: the claim column dedups — no double-send/state change.
	gfs.checkFeedbackEmails()
	b = database.Bill{}
	require.NoError(t, db.First(&b, missed.ID).Error)
	require.NotNil(t, b.FeedbackEmailSentAt)
}

// Demo seed data uses special-use addresses (demo+...@payverge.local) that the
// mailer drops. The scheduler must neither count nor log those as sent, and
// must settle the bill so it is not retried every tick.
func TestGuestFeedbackSchedulerSkipsSpecialUseRecipients(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	biz := createTestHospitalityBusiness(t, db, "feedback-reserved")
	enableGoogleReviews(t, db, biz)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	cust := &database.Customer{Email: "demo+guest1@payverge.local", Name: "Demo Guest"}
	require.NoError(t, db.Create(cust).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{
		CustomerID: cust.ID, BusinessID: biz.ID, OptInEmail: true,
	}).Error)
	require.NoError(t, db.Create(&database.CustomerPreferences{CustomerID: cust.ID, ReceivePromotions: true}).Error)
	closedAt := time.Now().Add(-30 * time.Hour)
	bill := &database.Bill{
		BusinessID: biz.ID, Status: database.BillStatusPaid, ClosedAt: &closedAt,
		CRMCustomerID: &cust.ID, SettlementAddr: "0xsettlement", TippingAddr: "0xtipping",
		BillNumber: "FB-RESERVED-1",
	}
	require.NoError(t, db.Create(bill).Error)

	sent, skipped := NewGuestFeedbackScheduler(database.GetDBWrapper()).checkFeedbackEmails()
	require.Equal(t, 0, sent)
	require.Equal(t, 1, skipped)
	var b database.Bill
	require.NoError(t, db.First(&b, bill.ID).Error)
	require.NotNil(t, b.FeedbackEmailSentAt, "a skipped bill leaves the candidate set")
}

// The email goes only to guests who said yes: the venue link and the guest's own
// preferences must both allow it, and a guest who was never asked gets nothing.
func TestGuestFeedbackSchedulerRequiresGuestConsent(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	biz := createTestHospitalityBusiness(t, db, "feedback-consent")
	enableGoogleReviews(t, db, biz)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	for i, tc := range []struct {
		name  string
		link  bool
		prefs *database.CustomerPreferences
		want  int
	}{
		{"opted in", true, &database.CustomerPreferences{ReceiveNewsletters: true}, 1},
		{"opted out in the profile, old link still on", true, &database.CustomerPreferences{}, 0},
		{"no stored preferences", true, nil, 0},
		{"link never opted in", false, &database.CustomerPreferences{ReceivePromotions: true}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cust := &database.Customer{Email: fmt.Sprintf("consent-%d@example.com", i), Name: "Guest"}
			require.NoError(t, db.Create(cust).Error)
			require.NoError(t, db.Create(&database.CustomerBusiness{
				CustomerID: cust.ID, BusinessID: biz.ID, OptInEmail: tc.link,
			}).Error)
			if tc.prefs != nil {
				tc.prefs.CustomerID = cust.ID
				require.NoError(t, db.Create(tc.prefs).Error)
			}
			closedAt := time.Now().Add(-30 * time.Hour)
			bill := &database.Bill{
				BusinessID: biz.ID, Status: database.BillStatusPaid, ClosedAt: &closedAt,
				CRMCustomerID: &cust.ID, SettlementAddr: "0xsettlement", TippingAddr: "0xtipping",
				BillNumber: fmt.Sprintf("FB-CONSENT-%d", i),
			}
			require.NoError(t, db.Create(bill).Error)

			sent, _ := NewGuestFeedbackScheduler(database.GetDBWrapper()).checkFeedbackEmails()
			require.Equal(t, tc.want, sent)
			var b database.Bill
			require.NoError(t, db.First(&b, bill.ID).Error)
			require.NotNil(t, b.FeedbackEmailSentAt, "the bill is settled either way")
		})
	}
}

const testGoogleReviewLink = "https://search.google.com/local/writereview?placeid=test"

func enableGoogleReviews(t *testing.T, db *gorm.DB, biz *database.Business) {
	t.Helper()
	require.NoError(t, db.Model(biz).Updates(map[string]interface{}{
		"google_reviews_enabled": true, "google_review_link": testGoogleReviewLink,
	}).Error)
}

type feedbackCaptureProvider struct{ bodies []string }

func (p *feedbackCaptureProvider) Send(_ context.Context, m emails.EmailMessage) error {
	p.bodies = append(p.bodies, m.HTMLBody)
	return nil
}

// The email's only button must open a page that exists: the venue's own review
// page. There is no feedback page in the app, so without one nothing is sent.
func TestGuestFeedbackEmailLinksToTheVenueReviewPage(t *testing.T) {
	const trustpilotURL = "https://www.trustpilot.com/review/bistro.example"
	for _, tc := range []struct {
		name       string
		google     map[string]interface{}
		trustpilot bool
		enabled    bool
		want       string
	}{
		{name: "google", google: map[string]interface{}{"google_reviews_enabled": true, "google_review_link": testGoogleReviewLink}, want: "search.google.com/local/writereview"},
		{name: "google wins over trustpilot", google: map[string]interface{}{"google_reviews_enabled": true, "google_review_link": testGoogleReviewLink}, trustpilot: true, enabled: true, want: "search.google.com/local/writereview"},
		{name: "google switched off, trustpilot on", google: map[string]interface{}{"google_reviews_enabled": false, "google_review_link": testGoogleReviewLink}, trustpilot: true, enabled: true, want: trustpilotURL},
		{name: "google link is not a web address", google: map[string]interface{}{"google_reviews_enabled": true, "google_review_link": "javascript:alert(1)"}},
		{name: "trustpilot disabled", trustpilot: true},
		{name: "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			biz := createTestHospitalityBusiness(t, db, "feedback-link")
			if tc.google != nil {
				require.NoError(t, db.Model(biz).Updates(tc.google).Error)
			}
			if tc.trustpilot {
				plugin := &database.Plugin{Name: "trustpilot", DisplayName: "Trustpilot", Category: "integration", IsActive: true}
				require.NoError(t, db.Create(plugin).Error)
				require.NoError(t, db.Create(&database.BusinessPlugin{
					BusinessID: biz.ID, PluginID: plugin.ID, IsEnabled: tc.enabled,
					Config: `{"business_name":"Bistro","trustpilot_url":"` + trustpilotURL + `"}`,
				}).Error)
			}

			provider := &feedbackCaptureProvider{}
			originalEmailServer := emails.EmailServerInstance
			defer func() { emails.EmailServerInstance = originalEmailServer }()
			_, err := emails.NewEmailServer(provider, "noreply@example.com", "updates@example.com", guestFeedbackTemplatesRoot(t))
			require.NoError(t, err)

			cust := &database.Customer{Email: "guest@example.com", Name: "Guest"}
			require.NoError(t, db.Create(cust).Error)
			require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: cust.ID, BusinessID: biz.ID, OptInEmail: true}).Error)
			require.NoError(t, db.Create(&database.CustomerPreferences{CustomerID: cust.ID, ReceivePromotions: true}).Error)
			closedAt := time.Now().Add(-30 * time.Hour)
			bill := &database.Bill{
				BusinessID: biz.ID, Status: database.BillStatusPaid, ClosedAt: &closedAt,
				CRMCustomerID: &cust.ID, SettlementAddr: "0xsettlement", TippingAddr: "0xtipping", BillNumber: "FB-LINK-1",
			}
			require.NoError(t, db.Create(bill).Error)

			sent, _ := NewGuestFeedbackScheduler(database.GetDBWrapper()).checkFeedbackEmails()

			if tc.want == "" {
				require.Zero(t, sent)
				require.Empty(t, provider.bodies)
			} else {
				require.Equal(t, 1, sent)
				require.Len(t, provider.bodies, 1)
				require.Contains(t, provider.bodies[0], tc.want)
				require.NotContains(t, provider.bodies[0], "/feedback/")
			}
			var b database.Bill
			require.NoError(t, db.First(&b, bill.ID).Error)
			require.NotNil(t, b.FeedbackEmailSentAt, "the bill leaves the candidate set either way")
		})
	}
}
