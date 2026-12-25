package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// The live card of a new delivery order says so before the list is read again.
func TestDeliveryOrderForStaffCarriesTheDelivery(t *testing.T) {
	setupHandlerTestDB(t)
	checkout := &services.GuestDeliveryCheckoutDTO{
		Bill:  &database.Bill{ID: 5, BusinessID: 1, BillNumber: "B1", TotalAmount: 1500},
		Order: &database.Order{ID: 9, BillID: 5, BusinessID: 1, OrderNumber: "O1-1"},
		DeliveryOrder: &database.DeliveryOrder{ID: 3, DeliveryNumber: "D1", Status: database.DeliveryStatusPending, CustomerName: "Ana",
			DeliveryAddress: database.DeliveryAddress{Street: "Main 1", City: "Rosario"}},
	}
	body, err := json.Marshal(deliveryOrderForStaff(checkout))
	require.NoError(t, err)
	var sent struct {
		BillID   uint `json:"bill_id"`
		Bill     struct{ ID uint }
		Delivery *database.OrderDeliveryMeta
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	require.EqualValues(t, 5, sent.Bill.ID)
	require.NotNil(t, sent.Delivery)
	require.Equal(t, "D1", sent.Delivery.DeliveryNumber)
	require.Equal(t, "Ana", sent.Delivery.CustomerName)
	require.Equal(t, "Main 1", sent.Delivery.Street)
	// The guest's own answer is not touched.
	require.Nil(t, checkout.Order.Delivery)
}

// The event itself, from a guest's checkout.
func TestGuestDeliveryCheckoutAnnouncesTheDelivery(t *testing.T) {
	setupHandlerTestDB(t)
	gdb := database.GetDB()
	require.NoError(t, gdb.AutoMigrate(&database.DeliverySettings{}, &database.DeliveryZone{}))
	business := createActivePublicBusiness(t)
	menu, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{
		{ID: "burger", Name: "Burger", Price: 12, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, gdb.Create(&database.Menu{BusinessID: business.ID, IsActive: true, Categories: string(menu)}).Error)
	require.NoError(t, gdb.Create(&database.DeliverySettings{
		BusinessID: business.ID, DeliveryEnabled: true, InHouseDeliveryEnabled: true, EstimatedPrepTime: 20, MaxConcurrentDeliveries: 5,
		DeliveryStartTime: "00:00", DeliveryEndTime: "00:00",
	}).Error)
	require.NoError(t, gdb.Create(&database.DeliveryZone{
		BusinessID: business.ID, Name: "Everywhere", IsActive: true, Boundaries: `{"postal_codes":["99999"]}`, DeliveryFee: 300,
	}).Error)
	live, _, stop := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	defer stop()

	body, err := json.Marshal(map[string]any{
		"customer_name": "Ana", "customer_phone": "5551112222", "customer_email": "ana@example.com",
		"delivery_address": map[string]any{"street": "Main 1", "city": "Anywhere", "state": "CA", "postal_code": "99999", "country": "US"},
		"items":            []map[string]any{{"menu_item_id": "burger", "menu_item_name": "Burger", "quantity": 1, "price": 12}},
	})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "business_id", Value: jsonNumber(business.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	NewDeliveryHandler(services.NewDeliveryService(gdb, nil)).GuestDeliveryCheckout(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	select {
	case event := <-live:
		var sent struct {
			OrderNumber string `json:"order_number"`
			Delivery    *database.OrderDeliveryMeta
		}
		require.NoError(t, json.Unmarshal(event.Data, &sent))
		require.NotNil(t, sent.Delivery)
		require.Equal(t, "Ana", sent.Delivery.CustomerName)
		require.LessOrEqual(t, len(sent.OrderNumber), len("O1-")+8+len(jsonNumber(business.ID)), "a number people can read")
	case <-time.After(time.Second):
		t.Fatal("the order was not announced")
	}
}

func TestNameDeliveryHistoryActors(t *testing.T) {
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	person := &database.Staff{BusinessID: business.ID, Email: "sam@example.com", Name: "Sam", Role: database.StaffRoleManager, InvitedBy: "owner"}
	require.NoError(t, database.GetDB().Create(person).Error)
	history := []database.DeliveryStatusHistory{{ChangedBy: "staff:" + jsonNumber(person.ID)}, {ChangedBy: "customer"}, {ChangedBy: "staff:999"}}
	require.NoError(t, database.NameDeliveryHistoryActors(business.ID, history))
	require.Equal(t, "Sam", history[0].ChangedByName)
	require.Empty(t, history[1].ChangedByName)
	require.Empty(t, history[2].ChangedByName)
}

func jsonNumber(id uint) string { b, _ := json.Marshal(id); return string(b) }
