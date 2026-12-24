package crm

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func savePreferences(t *testing.T, h *Handler, customerID uint, body string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("customer_id", customerID)
	h.UpdateCustomerPreferences(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func loadLink(t *testing.T, db *gorm.DB, id uint) database.CustomerBusiness {
	t.Helper()
	var link database.CustomerBusiness
	require.NoError(t, db.First(&link, id).Error)
	return link
}

// Nobody asked the guest when staff add them or when they sign up, so neither
// the venue link nor the guest's own switches may start as opted in.
func TestNewCustomersStartWithoutEmailConsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	h := NewHandler(NewService(db))
	business := createCRMTestBusiness(t, db, "consent-new", "0xConsentNew", "Consent New")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"email":"ana@example.com","name":"Ana"}`)))
	c.Request.Header.Set("Content-Type", "application/json")
	h.AddCustomer(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var link database.CustomerBusiness
	require.NoError(t, db.Where("business_id = ?", business.ID).First(&link).Error)
	require.False(t, link.OptInEmail)
	require.False(t, link.OptInMarketing)
	require.False(t, link.OptInSMS)

	var prefs database.CustomerPreferences
	require.NoError(t, db.Where("customer_id = ?", link.CustomerID).First(&prefs).Error)
	require.False(t, prefs.ReceivePromotions)
	require.False(t, prefs.ReceiveNewsletters)
	require.False(t, prefs.ReceiveBirthdayOffers)
	require.False(t, prefs.ShareDataWithBusinesses)
}

func TestGuestPreferencesDriveVenueEmailConsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	h := NewHandler(NewService(db))
	business := createCRMTestBusiness(t, db, "consent-sync", "0xConsentSync", "Consent Sync")
	customer := createCRMTestCustomer(t, db, "sync@example.com")
	other := createCRMTestCustomer(t, db, "other@example.com")
	link, err := database.EnsureActiveCustomerBusinessConnection(db, customer.ID, business.ID, true)
	require.NoError(t, err)
	otherLink, err := database.EnsureActiveCustomerBusinessConnection(db, other.ID, business.ID, true)
	require.NoError(t, err)

	savePreferences(t, h, customer.ID, `{"receive_promotions":true}`)
	require.True(t, loadLink(t, db, link.ID).OptInEmail, "turning the switch on is consent")

	savePreferences(t, h, customer.ID, `{"preferred_language":"es"}`)
	require.True(t, loadLink(t, db, link.ID).OptInEmail, "an unrelated save changes nothing")

	savePreferences(t, h, customer.ID, `{"receive_promotions":false,"receive_newsletters":true}`)
	got := loadLink(t, db, link.ID)
	require.True(t, got.OptInEmail)
	require.False(t, got.OptInMarketing)

	savePreferences(t, h, customer.ID, `{"receive_newsletters":false}`)
	got = loadLink(t, db, link.ID)
	require.False(t, got.OptInEmail)
	require.False(t, got.OptInSMS)

	untouched := loadLink(t, db, otherLink.ID)
	require.False(t, untouched.OptInEmail)
	require.True(t, untouched.OptInMarketing, "another guest's consent is not touched")
}

// Accounts created before consent was opt-in have the switches on by default.
// Saving that form for another reason must not count as consent.
func TestSavingUntouchedOldDefaultsIsNotConsent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	h := NewHandler(NewService(db))
	business := createCRMTestBusiness(t, db, "consent-old", "0xConsentOld", "Consent Old")
	customer := createCRMTestCustomer(t, db, "old@example.com")
	require.NoError(t, db.Create(&database.CustomerPreferences{
		CustomerID: customer.ID, ReceivePromotions: true, ReceiveNewsletters: true, ReceiveBirthdayOffers: true,
	}).Error)
	link, err := database.EnsureActiveCustomerBusinessConnection(db, customer.ID, business.ID, false)
	require.NoError(t, err)

	savePreferences(t, h, customer.ID,
		`{"receive_promotions":true,"receive_newsletters":true,"receive_birthday_offers":true,"share_data_with_businesses":true}`)
	require.False(t, loadLink(t, db, link.ID).OptInEmail)
}

// Links written by older versions say opted in even after the guest opted out.
// The list, the detail and the CSV must follow the guest.
func TestOperatorViewsHonourGuestOptOutOnOldLinks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	h := NewHandler(svc)
	business := createCRMTestBusiness(t, db, "consent-view", "0xConsentView", "Consent View")

	want := map[string]bool{"in@example.com": true, "out@example.com": false, "unknown@example.com": false}
	prefs := map[string]*database.CustomerPreferences{
		"in@example.com":  {ReceiveNewsletters: true},
		"out@example.com": {},
	}
	for email := range want {
		customer := createCRMTestCustomer(t, db, email)
		if p := prefs[email]; p != nil {
			p.CustomerID = customer.ID
			require.NoError(t, db.Create(p).Error)
		}
		require.NoError(t, db.Create(&database.CustomerBusiness{
			CustomerID: customer.ID, BusinessID: business.ID, OptInEmail: true, IsActive: true,
		}).Error)
	}

	rows, total, err := svc.GetBusinessCustomers(business.ID, 1, 20, "", "")
	require.NoError(t, err)
	require.EqualValues(t, len(want), total)
	for _, row := range rows {
		require.Equal(t, want[row.Customer.Email], row.OptInEmail, "list: %s", row.Customer.Email)
		detail, err := svc.GetCustomerBusinessDetails(row.ID)
		require.NoError(t, err)
		require.Equal(t, want[row.Customer.Email], detail.OptInEmail, "detail: %s", row.Customer.Email)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	h.ExportCustomers(c)
	records, err := csv.NewReader(w.Body).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 1+len(want))
	for _, record := range records[1:] {
		require.Equal(t, fmt.Sprint(want[record[0]]), record[11], "csv: %s", record[0])
	}
}
