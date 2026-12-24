package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/session"
	"github.com/stdevmac/payverge/backend/internal/structs"
)

// A rewards member who is already signed in when the first order opens the bill
// must be linked to it, or paying at the counter records no visit and no points.
func TestCreateGuestOrderLinksSignedInMember(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPublicGuestTableHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Order{}, &session.UserSession{}, &database.Customer{}, &database.CustomerBusiness{}))
	services.ResetPricingCache()
	services.ResetTelegramNotificationEligibilityCache()
	session.GlobalStore = session.NewStore(db)
	structs.SecretKey = []byte("test-secret-key-for-guest-order-member")
	t.Cleanup(func() { session.GlobalStore = nil })

	business := createSensitiveGuestTableBusiness(t, "MEMBER00")
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"id":"cat1","name":"Drinks","items":[{"id":"item1","name":"Coffee","price":3.5,"is_available":true}]}]`,
	}).Error)
	signIn := func(email string, member, active bool) (uint, string) {
		customer := &database.Customer{Email: email, Name: email, IsActive: true}
		require.NoError(t, db.Create(customer).Error)
		if member {
			connection := &database.CustomerBusiness{CustomerID: customer.ID, BusinessID: business.ID, IsActive: true}
			require.NoError(t, db.Create(connection).Error)
			require.NoError(t, db.Model(connection).Update("is_active", active).Error)
		}
		return customer.ID, validOptionalCustomerToken(t, customer)
	}
	memberID, memberToken := signIn("member@example.com", true, true)
	_, otherToken := signIn("other@example.com", true, true)
	_, strangerToken := signIn("stranger@example.com", false, false)
	_, leftToken := signIn("left@example.com", true, false)

	order := func(tableCode, requestID, token string) {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "code", Value: tableCode}}
		c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/"+tableCode+"/order",
			strings.NewReader(`{"items":[{"menu_item_id":"item1","menu_item_name":"Coffee","quantity":1,"price":3.5}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Request-Id", requestID)
		if token != "" {
			c.Request.AddCookie(&http.Cookie{Name: "customer_token", Value: token})
		}
		CreateGuestOrder(c)
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	}

	tests := []struct {
		name   string
		tokens []string
		want   *uint
	}{
		{"member opens the bill", []string{memberToken}, &memberID},
		{"member orders on an open bill", []string{"", memberToken}, &memberID},
		{"the first member keeps the bill", []string{memberToken, otherToken}, &memberID},
		{"anonymous guest", []string{""}, nil},
		{"signed in but not a member here", []string{strangerToken}, nil},
		{"left the venue's list", []string{leftToken}, nil},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := createGuestPublicTable(t, business.ID, fmt.Sprintf("MEMBER1%d", i))
			for n, token := range tt.tokens {
				order(table.TableCode, fmt.Sprintf("member-%d-%d", i, n), token)
			}
			var bill database.Bill
			require.NoError(t, db.Where("table_id = ?", table.ID).First(&bill).Error)
			require.Equal(t, tt.want, bill.CRMCustomerID)
		})
	}
	var connections int64
	require.NoError(t, db.Model(&database.CustomerBusiness{}).Count(&connections).Error)
	require.EqualValues(t, 3, connections, "ordering must not join anyone to the venue")
}
