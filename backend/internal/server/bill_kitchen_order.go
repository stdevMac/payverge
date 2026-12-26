package server

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
	operational_alerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// CreateBillItemRequest is a line of a new bill. The kitchen's note is on the
// order, never on the bill.
type CreateBillItemRequest struct {
	database.BillItem
	SpecialRequests string `json:"special_requests"`
}

// newBillOrder is the kitchen order that is created together with its bill, so
// that no bill charges dishes the kitchen never got. announce it after the
// transaction.
type newBillOrder struct {
	order          database.Order
	business       *database.Business
	placeName      string
	notifyTelegram bool
}

// mayCreateOrders is the permission of the route that creates orders. The route
// that creates bills does not ask for it.
func mayCreateOrders(c *gin.Context) bool {
	allowed, all := ResolveContextEventPermissions(c)
	return all || (allowed != nil && allowed(string(PermOrdersCreate)))
}

func prepareNewBillOrder(c *gin.Context, business *database.Business, placeName, notes, clientKey string) *newBillOrder {
	createdBy := getBusinessActionActor(c)
	if createdBy == "" {
		createdBy = "staff"
	}
	var requestID *string
	if clientKey != "" && len(clientKey) <= services.MaxGuestCheckoutRequestIDLen { // the column's size
		requestID = &clientKey
	}
	now := time.Now()
	return &newBillOrder{
		order: database.Order{
			BusinessID:      business.ID,
			OrderNumber:     fmt.Sprintf("O%d-%d", business.ID, now.UnixNano()%100000000),
			Status:          database.OrderStatusPending,
			CreatedBy:       createdBy,
			ClientRequestID: requestID,
			Notes:           notes,
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		business:  business,
		placeName: placeName,
		// Read before the transaction takes its connection.
		notifyTelegram: services.ShouldEnqueueTelegramNotification(business.ID, services.PluginEventOrderCreated),
	}
}

// createTx creates the order for every line of the bill created by the same
// transaction, and links the lines to it.
func (o *newBillOrder) createTx(tx *gorm.DB, bill *database.Bill, billItems []database.BillItem, lines []database.OrderItem) error {
	o.order.BillID = bill.ID
	if err := database.CreateOrderForBilledLinesTx(tx, &o.order, lines); err != nil {
		return err
	}
	for i := range billItems {
		billItems[i].OrderID = &o.order.ID
	}
	snapshot, err := json.Marshal(billItems)
	if err != nil {
		return fmt.Errorf("failed to marshal the lines of a new bill: %w", err)
	}
	bill.Items = string(snapshot)
	if !o.notifyTelegram {
		return nil
	}
	return services.EnqueueStaffOrderCreatedTx(tx, o.order, *bill, o.placeName, o.business, lines, "staff")
}

// announce shows the stored order on the staff screens and raises its alert.
func (o *newBillOrder) announce(c *gin.Context, bill database.Bill) {
	o.order.Bill = bill
	if bill.TableID != 0 {
		// The kitchen has no access to the table list.
		o.order.Bill.Table = database.Table{ID: bill.TableID, Name: o.placeName}
	} else {
		o.order.Bill.CounterName = o.placeName
	}
	o.order.Business = *o.business
	if err := database.HydrateOrderSnapshotForWire(&o.order); err != nil {
		log.Printf("order.created snapshot hydrate failed: order_id=%d error=%v", o.order.ID, err)
		o.order.Items = ""
	}
	events.GetHub().PublishJSON(o.order.BusinessID, "order.created", o.order)
	if err := operational_alerts.NewService(database.GetDB()).CreateOrderNewAlert(c.Request.Context(), o.order); err != nil {
		log.Printf("failed to create order operational alert: business_id=%d order_id=%d error=%v", o.order.BusinessID, o.order.ID, err)
	}
}
