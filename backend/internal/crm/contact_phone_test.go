package crm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func searchTotal(t *testing.T, svc *Service, businessID uint, search string) int64 {
	t.Helper()
	_, total, err := svc.GetBusinessCustomers(businessID, 1, 20, search, "")
	require.NoError(t, err)
	summary, err := svc.GetBusinessCustomerSummary(businessID, search, "", "")
	require.NoError(t, err)
	require.Equal(t, total, summary.TotalCustomers, "the cards count the same guests as the list")
	return total
}

func contactPhoneRouter(svc *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewHandler(svc)
	r := gin.New()
	r.POST("/b/:id/customers", h.AddCustomer)
	r.PUT("/b/:id/customers/:customerBusinessId/phone", h.UpdateCustomerContactPhone)
	r.GET("/b/:id/export", h.ExportCustomers)
	return r
}

func sendCRM(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func contactPhoneOf(t *testing.T, db *gorm.DB, businessID uint) *string {
	t.Helper()
	var link database.CustomerBusiness
	require.NoError(t, db.Where("business_id = ?", businessID).First(&link).Error)
	return link.ContactPhone
}

func TestSearchDoesNotConfirmAHiddenPhone(t *testing.T) {
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	customer, _, venue := richOptedOutCustomer(t, svc)

	require.Zero(t, searchTotal(t, svc, venue.ID, "5555 0001"))
	require.EqualValues(t, 1, searchTotal(t, svc, venue.ID, "optout@"))

	require.NoError(t, db.Model(&database.CustomerPreferences{}).Where("customer_id = ?", customer.ID).
		Update("share_data_with_businesses", true).Error)
	require.EqualValues(t, 1, searchTotal(t, svc, venue.ID, "5555 0001"))

	require.NoError(t, db.Where("customer_id = ?", customer.ID).Delete(&database.CustomerPreferences{}).Error)
	require.Zero(t, searchTotal(t, svc, venue.ID, "5555 0001"), "no preferences means not shared")
}

func TestPhoneEnteredByAVenueIsForThatVenueOnly(t *testing.T) {
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	_, other, venue := richOptedOutCustomer(t, svc)
	r := contactPhoneRouter(svc)

	w := sendCRM(r, http.MethodPost, "/b/"+venue.BusinessId+"/customers", `{"email":"optout@example.com","name":"Ada","phone":" +1 555 999 "}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"contact_phone":"+1 555 999"`)

	rows, _, err := svc.GetBusinessCustomers(venue.ID, 1, 20, "555 999", "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	body, err := json.Marshal(rows[0])
	require.NoError(t, err)
	require.Contains(t, string(body), `"contact_phone":"+1 555 999"`)
	require.NotContains(t, string(body), "5555 0001")
	require.Zero(t, searchTotal(t, svc, other.ID, "555 999"))
	otherRows, _, err := svc.GetBusinessCustomers(other.ID, 1, 20, "", "")
	require.NoError(t, err)
	body, err = json.Marshal(otherRows)
	require.NoError(t, err)
	require.NotContains(t, string(body), "555 999")

	// Only a venue-facing read puts it on the wire.
	body, err = json.Marshal(database.CustomerBusiness{ContactPhone: contactPhoneOf(t, db, venue.ID)})
	require.NoError(t, err)
	require.NotContains(t, string(body), "555 999")

	require.Contains(t, sendCRM(r, http.MethodGet, "/b/"+venue.BusinessId+"/export", "").Body.String(), "555 999")
	require.NotContains(t, sendCRM(r, http.MethodGet, "/b/"+other.BusinessId+"/export", "").Body.String(), "555 999")
}

func TestAddCustomerKeepsTheTypedPhoneOutOfTheGuestAccount(t *testing.T) {
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	venue := createCRMTestBusiness(t, db, "phone-new", "0xPhoneNew", "Phone New")
	r := contactPhoneRouter(svc)
	add := "/b/" + venue.BusinessId + "/customers"

	require.Equal(t, http.StatusCreated, sendCRM(r, http.MethodPost, add, `{"email":"n@example.com","name":"N","phone":"600 111"}`).Code)
	var guest database.Customer
	require.NoError(t, db.Where("email = ?", "n@example.com").First(&guest).Error)
	require.Empty(t, guest.Phone)
	require.Equal(t, "600 111", *contactPhoneOf(t, db, venue.ID))

	// Added again without a number: the known one stays.
	w := sendCRM(r, http.MethodPost, add, `{"email":"n@example.com","name":"N"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	require.Contains(t, w.Body.String(), `"contact_phone":"600 111"`)
	require.Equal(t, "600 111", *contactPhoneOf(t, db, venue.ID))
}

func TestUpdateCustomerContactPhone(t *testing.T) {
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	_, other, venue := richOptedOutCustomer(t, svc)
	r := contactPhoneRouter(svc)
	var link database.CustomerBusiness
	require.NoError(t, db.Where("business_id = ?", venue.ID).First(&link).Error)
	path := func(b *database.Business) string {
		return fmt.Sprintf("/b/%s/customers/%d/phone", b.BusinessId, link.ID)
	}

	require.Equal(t, http.StatusOK, sendCRM(r, http.MethodPut, path(venue), `{"contact_phone":" 600 222 "}`).Code)
	require.Equal(t, "600 222", *contactPhoneOf(t, db, venue.ID))
	require.Equal(t, http.StatusForbidden, sendCRM(r, http.MethodPut, path(other), `{"contact_phone":"1"}`).Code)
	require.Equal(t, http.StatusBadRequest, sendCRM(r, http.MethodPut, path(venue), `{}`).Code)
	require.Equal(t, "600 222", *contactPhoneOf(t, db, venue.ID))
	require.Equal(t, http.StatusOK, sendCRM(r, http.MethodPut, path(venue), `{"contact_phone":""}`).Code)
	require.Nil(t, contactPhoneOf(t, db, venue.ID))
}

func TestDeletedAccountLosesTheVenuePhone(t *testing.T) {
	db, svc := setupDeleteAccountDB(t)
	guest := database.Customer{Email: "gone@example.com", IsActive: true}
	require.NoError(t, db.Create(&guest).Error)
	phone := "600 333"
	require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: guest.ID, BusinessID: 1, ContactPhone: &phone}).Error)
	require.NoError(t, svc.DeleteCustomerAccount(guest.ID))
	require.Nil(t, contactPhoneOf(t, db, 1))
}
