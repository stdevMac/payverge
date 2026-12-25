package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// A price that went up while the cart was open must be shown before it is billed.
func TestCreateGuestOrderAsksAgainWhenTheTotalWentUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPublicGuestTableHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Order{}))
	services.ResetPricingCache()
	services.ResetTelegramNotificationEligibilityCache()
	business := createSensitiveGuestTableBusiness(t, "PRICE000")
	require.NoError(t, db.Model(business).Updates(map[string]any{"tax_rate": 0, "service_fee_rate": 0}).Error)
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"id":"cat1","name":"Drinks","items":[{"id":"item1","name":"Lemonade","price":9.9,"is_available":true}]}]`,
	}).Error)
	table := createGuestPublicTable(t, business.ID, "PRICE001")

	order := func(extra string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "code", Value: table.TableCode}}
		c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/"+table.TableCode+"/order",
			strings.NewReader(`{"items":[{"menu_item_id":"item1","menu_item_name":"Lemonade","quantity":1,"price":6.1}]`+extra+`}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Request-Id", "price-1")
		CreateGuestOrder(c)
		return w
	}

	refused := order(`,"expected_total":6.1`)
	require.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
	var body struct {
		Code  string `json:"code"`
		Quote struct {
			Total float64 `json:"total"`
		} `json:"quote"`
	}
	require.NoError(t, json.Unmarshal(refused.Body.Bytes(), &body))
	require.Equal(t, "price_changed", body.Code)
	require.InDelta(t, 9.9, body.Quote.Total, 0.001)

	accepted := order(`,"expected_total":9.9`)
	require.Equal(t, http.StatusCreated, accepted.Code, accepted.Body.String())
}
