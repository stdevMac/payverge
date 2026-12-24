package crm

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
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
	require.True(t, loadLink(t, db, link.ID).OptInMarketing)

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

	savePreferences(t, h, customer.ID, `{"receive_newsletters":true}`)
	require.False(t, loadLink(t, db, link.ID).OptInMarketing, "newsletters are not promotions")
	savePreferences(t, h, customer.ID, `{"receive_promotions":true}`)
	got = loadLink(t, db, link.ID)
	require.True(t, got.OptInEmail)
	require.True(t, got.OptInMarketing, "promotions turned off and on again")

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

	later := createCRMTestBusiness(t, db, "consent-old-later", "0xConsentOldLater", "Consent Old Later")
	laterLink, err := database.EnsureActiveCustomerBusinessConnection(db, customer.ID, later.ID, false)
	require.NoError(t, err)
	require.False(t, laterLink.OptInEmail, "an old default does not carry over to a new venue")
	require.False(t, laterLink.OptInMarketing)
}

// The switches cover every venue, so a choice the guest made also counts at the
// venues they join afterwards, until they take it back.
func TestGuestChoiceCountsAtVenuesJoinedLater(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	h := NewHandler(NewService(db))
	customer := createCRMTestCustomer(t, db, "later@example.com")
	join := func(slug string) *database.CustomerBusiness {
		business := createCRMTestBusiness(t, db, slug, "0x"+slug, slug)
		link, err := database.EnsureActiveCustomerBusinessConnection(db, customer.ID, business.ID, false)
		require.NoError(t, err)
		stored := loadLink(t, db, link.ID)
		require.Equal(t, stored.OptInEmail, link.OptInEmail)
		return &stored
	}

	link := join("never-chose")
	require.False(t, link.OptInEmail)

	savePreferences(t, h, customer.ID, `{"receive_newsletters":true}`)
	link = join("newsletters-only")
	require.True(t, link.OptInEmail)
	require.False(t, link.OptInMarketing)
	require.False(t, link.OptInSMS)

	savePreferences(t, h, customer.ID, `{"receive_promotions":true}`)
	savePreferences(t, h, customer.ID, `{"receive_promotions":true,"receive_newsletters":true}`)
	link = join("both-on")
	require.True(t, link.OptInEmail)
	require.True(t, link.OptInMarketing)

	savePreferences(t, h, customer.ID, `{"receive_promotions":false,"receive_newsletters":false}`)
	link = join("both-off")
	require.False(t, link.OptInEmail)
	require.False(t, link.OptInMarketing)
}

// The profile page shows the switches from the login response.
func TestLoginReturnsSavedPreferences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	h := NewHandler(NewService(db))
	customer, err := h.service.RegisterCustomer("login-prefs@example.com", "password123", "Ana")
	require.NoError(t, err)
	savePreferences(t, h, customer.ID, `{"receive_promotions":true}`)

	authed, err := h.service.AuthenticateCustomer("login-prefs@example.com", "password123")
	require.NoError(t, err)
	require.NotNil(t, authed.Preferences)
	require.True(t, authed.Preferences.ReceivePromotions)
	require.False(t, authed.Preferences.ReceiveNewsletters)
}

// Links written by older versions say opted in even after the guest opted out.
// The list, the detail and the CSV must follow the guest.
func TestOperatorViewsHonourGuestOptOutOnOldLinks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	h := NewHandler(svc)
	business := createCRMTestBusiness(t, db, "consent-view", "0xConsentView", "Consent View")

	type flags struct{ marketing, email, sms bool }
	want := map[string]flags{
		"promo@example.com":   {marketing: true, email: true, sms: true},
		"news@example.com":    {email: true, sms: true},
		"out@example.com":     {},
		"unknown@example.com": {},
	}
	prefs := map[string]*database.CustomerPreferences{
		"promo@example.com": {ReceivePromotions: true},
		"news@example.com":  {ReceiveNewsletters: true},
		"out@example.com":   {},
	}
	flagsOf := func(cb *database.CustomerBusiness) flags {
		return flags{marketing: cb.OptInMarketing, email: cb.OptInEmail, sms: cb.OptInSMS}
	}
	for email := range want {
		customer := createCRMTestCustomer(t, db, email)
		if p := prefs[email]; p != nil {
			p.CustomerID = customer.ID
			require.NoError(t, db.Create(p).Error)
		}
		require.NoError(t, db.Create(&database.CustomerBusiness{
			CustomerID: customer.ID, BusinessID: business.ID, OptInMarketing: true, OptInEmail: true, OptInSMS: true, IsActive: true,
		}).Error)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"email":"`+email+`","name":"Ana"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h.AddCustomer(c)
		var added struct {
			Connection database.CustomerBusiness `json:"connection"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &added))
		require.NotZero(t, added.Connection.ID, w.Body.String())
		require.Equal(t, want[email], flagsOf(&added.Connection), "add: %s", email)
	}

	rows, total, err := svc.GetBusinessCustomers(business.ID, 1, 20, "", "")
	require.NoError(t, err)
	require.EqualValues(t, len(want), total)
	for _, row := range rows {
		require.Equal(t, want[row.Customer.Email], flagsOf(&row), "list: %s", row.Customer.Email)
		detail, err := svc.GetCustomerBusinessDetails(row.ID)
		require.NoError(t, err)
		require.Equal(t, want[row.Customer.Email], flagsOf(detail), "detail: %s", row.Customer.Email)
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
		w := want[record[0]]
		require.Equal(t, []string{fmt.Sprint(w.marketing), fmt.Sprint(w.email), fmt.Sprint(w.sms)}, record[10:13], "csv: %s", record[0])
	}
}
