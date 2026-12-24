package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// The approval card is drawn from the live event, so the event itself must say
// which table and bill the order is for, in the venue's currency.
func TestCreateGuestOrderEventCarriesBillAndTable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPublicGuestTableHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Order{}))
	services.ResetPricingCache()
	services.ResetTelegramNotificationEligibilityCache()

	business := createSensitiveGuestTableBusiness(t, "EVENTBILL")
	require.NoError(t, db.Model(business).Update("default_currency", "ARS").Error)
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"id":"cat1","name":"Drinks","items":[{"id":"item1","name":"Coffee","price":3.5,"is_available":true}]}]`,
	}).Error)
	table := createGuestPublicTable(t, business.ID, "EVENTBILL1")

	ch, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0)
	defer cancel()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "code", Value: table.TableCode}}
	c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/"+table.TableCode+"/order",
		strings.NewReader(`{"items":[{"menu_item_id":"item1","menu_item_name":"Coffee","quantity":2,"price":3.5}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Request-Id", "event-bill-1")
	CreateGuestOrder(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var bill database.Bill
	require.NoError(t, db.Where("table_id = ?", table.ID).First(&bill).Error)

	for {
		select {
		case event := <-ch:
			if event.Type != "order.created" {
				continue
			}
			var order struct {
				BillID   uint           `json:"bill_id"`
				Currency string         `json:"currency"`
				Bill     map[string]any `json:"bill"`
			}
			require.NoError(t, json.Unmarshal(event.Data, &order))
			require.Equal(t, bill.ID, order.BillID)
			require.Equal(t, "ARS", order.Currency)
			require.EqualValues(t, bill.ID, order.Bill["id"])
			require.Equal(t, bill.BillNumber, order.Bill["bill_number"])
			require.EqualValues(t, table.ID, order.Bill["table_id"])
			require.Positive(t, bill.TotalAmount)
			require.InDelta(t, float64(bill.TotalAmount)/100, order.Bill["total_amount"], 0.001, "dollars, not a zero-money placeholder")
			require.Equal(t, "ARS", order.Bill["currency"])
			require.Equal(t, table.Name, order.Bill["table"].(map[string]any)["name"])
			return
		case <-time.After(2 * time.Second):
			t.Fatal("no order.created event")
		}
	}
}
