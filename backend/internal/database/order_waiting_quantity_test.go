package database

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitingGuestOrder is a pending order whose lines are already on the bill, as
// guest checkout leaves it: 2x Dish A and 1x Dish B at 10.00 each.
func waitingGuestOrder(t *testing.T) (*Bill, *Order) {
	t.Helper()
	setupOrderTestDB(t)
	require.NoError(t, db.AutoMigrate(&OperationalAlert{}, &OperationalAlertEvent{}))
	business := helperBusiness(t, 0, 0)
	bill := helperBill(t, business, []BillItem{
		{ID: voidLineIDA, MenuItemID: "a", Name: "Dish A", Price: 10, Quantity: 2, Subtotal: 20, ItemType: "menu_item"},
		{ID: voidLineIDB, MenuItemID: "b", Name: "Dish B", Price: 10, Quantity: 1, Subtotal: 10, ItemType: "menu_item"},
	}, 30)
	order := helperOrder(t, business, bill, []OrderItem{
		{ID: voidLineIDA, MenuItemID: "a", MenuItemName: "Dish A", Price: 10, Quantity: 2, Subtotal: 20},
		{ID: voidLineIDB, MenuItemID: "b", MenuItemName: "Dish B", Price: 10, Quantity: 1, Subtotal: 10},
	})
	var saved Bill
	require.NoError(t, db.First(&saved, bill.ID).Error)
	lines, err := billItemsForBillSnapshot(bill.ID, saved.Items)
	require.NoError(t, err)
	require.NoError(t, linkBillLinesTx(db, bill.ID, order.ID, lines, lines))
	return bill, order
}

func savedOrderItems(t *testing.T, orderID uint) map[string]OrderItem {
	t.Helper()
	var order Order
	require.NoError(t, db.First(&order, orderID).Error)
	items, err := parseOrderItemsSnapshot(order.Items)
	require.NoError(t, err)
	byName := map[string]OrderItem{}
	for _, item := range items {
		byName[item.MenuItemName] = item
	}
	return byName
}

func TestQuantityChangeReachesTheOrderUntilItIsServed(t *testing.T) {
	bill, order := waitingGuestOrder(t)
	setQuantity := func(quantity int) {
		_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "staff", &quantity, false, "")
		require.NoError(t, err)
	}

	setQuantity(5)
	items := savedOrderItems(t, order.ID)
	assert.Equal(t, 5, items["Dish A"].Quantity)
	assert.Equal(t, 50.0, items["Dish A"].Subtotal)
	assert.Equal(t, 1, items["Dish B"].Quantity)

	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))
	setQuantity(4)
	items = savedOrderItems(t, order.ID)
	assert.Equal(t, 4, items["Dish A"].Quantity, "the kitchen has to cook less")
	assert.Equal(t, 40.0, items["Dish A"].Subtotal)
	six := 6
	_, _, err := AdjustBillItem(bill.ID, voidLineIDA, "staff", &six, false, "")
	require.ErrorIs(t, err, ErrOrderAlreadySent, "more of a dish is a new order")
	assert.Equal(t, 4, savedOrderItems(t, order.ID)["Dish A"].Quantity)
	var charged Bill
	require.NoError(t, db.First(&charged, bill.ID).Error)
	assert.Equal(t, int64(5000), charged.TotalAmount, "nobody pays for what is not cooked")

	require.NoError(t, db.Model(&Order{}).Where("id = ?", order.ID).Update("status", OrderStatusOrderDelivered).Error)
	setQuantity(1)
	assert.Equal(t, 4, savedOrderItems(t, order.ID)["Dish A"].Quantity, "served food stays on its order")
	var saved Bill
	require.NoError(t, db.First(&saved, bill.ID).Error)
	assert.Equal(t, int64(2000), saved.TotalAmount)
}

// A quantity 1.0.3 changed on the bill of a guest order never reached the order.
func TestApprovalTakesQuantitiesFromTheBill(t *testing.T) {
	bill, order := waitingGuestOrder(t)
	var saved Bill
	require.NoError(t, db.First(&saved, bill.ID).Error)
	lines, err := parseBillSnapshotTx(db, bill.ID, saved.Items)
	require.NoError(t, err)
	for i := range lines {
		if lines[i].ID == voidLineIDA {
			lines[i].Quantity, lines[i].Subtotal = 3, 30
		}
	}
	saved.Subtotal, saved.TotalAmount = 4000, 4000
	require.NoError(t, updateBillTx(db, &saved, lines))

	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))
	assert.Equal(t, 3, savedOrderItems(t, order.ID)["Dish A"].Quantity)
}

func TestTakeBillQuantitiesScalesBundles(t *testing.T) {
	items := []OrderItem{
		{ID: "11111111-1111-4111-8111-111111111111", ItemType: "bundle", BundleOccurrenceID: "x", Quantity: 2, Subtotal: 30},
		{ID: "22222222-2222-4222-8222-222222222222", ItemType: "bundle_item", BundleOccurrenceID: "x", Quantity: 4},
		{ID: "33333333-3333-4333-8333-333333333333", ItemType: "bundle_item", BundleOccurrenceID: "y", Quantity: 4},
	}
	line := BillItem{ID: items[0].ID, ItemType: "bundle", BundleOccurrenceID: "x", Quantity: 3, Subtotal: 45}
	require.True(t, takeBillQuantities(items, []BillItem{line}))
	assert.Equal(t, []int{3, 6, 4}, []int{items[0].Quantity, items[1].Quantity, items[2].Quantity})
	require.False(t, takeBillQuantities(items, []BillItem{line}))
}

// Cancelling what a guest already paid for keeps the bill as it was paid and
// asks for a refund. Postgres allows one active alert per bill, so the second
// cancel has to refresh it.
func TestCancelOrderOnPaidBillKeepsTheBill(t *testing.T) {
	bill, order := waitingGuestOrder(t)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX one_active_alert ON operational_alerts (business_id, alert_type, resource_type, resource_id) WHERE status IN ('open','claimed')`).Error)
	business := &Business{ID: bill.BusinessID}
	second := helperOrder(t, business, bill, []OrderItem{{ID: "44444444-4444-4444-8444-444444444444", MenuItemName: "Dish C", Price: 5, Quantity: 1, Subtotal: 5}})
	require.NoError(t, UpdateOrderStatus(second.ID, OrderStatusApproved, "staff", ""))
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"paid_amount": 3500, "status": BillStatusPaid}).Error)

	// Paid while the order waited: the kitchen can still get it.
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))

	for _, step := range []struct {
		orderID uint
		refund  string
	}{{second.ID, "Refund the guest 500¢."}, {order.ID, "Refund the guest 3500¢."}} {
		require.NoError(t, UpdateOrderStatus(step.orderID, OrderStatusOrderCancelled, "staff", "out of stock"))
		var saved Bill
		require.NoError(t, db.First(&saved, bill.ID).Error)
		assert.Equal(t, int64(3500), saved.TotalAmount)
		assert.Equal(t, BillStatusPaid, saved.Status)
		var lines int64
		require.NoError(t, db.Model(&BillItem{}).Where("bill_id = ?", bill.ID).Count(&lines).Error)
		assert.Equal(t, int64(3), lines)
		var alerts []OperationalAlert
		require.NoError(t, db.Find(&alerts).Error)
		require.Len(t, alerts, 1)
		assert.Contains(t, alerts[0].Body, step.refund)
	}
}

// paidBillWithTwoOrders is a bill of 60.00 paid with one plugin payment, for an
// order of 40.00 and one of 20.00.
func paidBillWithTwoOrders(t *testing.T, txHash string) (*Bill, *Order, *Order) {
	t.Helper()
	setupOrderTestDB(t)
	require.NoError(t, db.AutoMigrate(&Payment{}, &PaymentAdjustment{}, &BillSplitShare{}, &BusinessRevenueAggregate{}, &BusinessMilestoneEvent{}))
	business := helperBusiness(t, 0, 0)
	bill := helperBill(t, business, nil, 0)
	first := helperOrder(t, business, bill, []OrderItem{{ID: voidLineIDA, MenuItemName: "Dish A", Price: 40, Quantity: 1, Subtotal: 40}})
	second := helperOrder(t, business, bill, []OrderItem{{ID: voidLineIDB, MenuItemName: "Dish B", Price: 20, Quantity: 1, Subtotal: 20}})
	for _, order := range []*Order{first, second} {
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))
	}
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"paid_amount": 6000, "status": BillStatusPaid}).Error)
	helperPayment(t, bill, 60, 0, txHash, PaymentStatusConfirmed)
	return bill, first, second
}

// The refund the alert asks for is made at the provider and arrives as a
// webhook. It must not charge the guest for the cancelled dishes again.
func TestProviderRefundAfterCancelledOrder(t *testing.T) {
	refunds := map[string]func(txHash string, cents int64) error{
		"cumulative": func(txHash string, cents int64) error {
			_, err := ApplyPluginRefundCumulative(txHash, cents)
			return err
		},
		"partial": PartialReversePluginPayment,
		"dispute": func(txHash string, cents int64) error {
			_, err := SetPluginDisputedCents(txHash, cents)
			return err
		},
		"full": func(txHash string, _ int64) error { return ReversePluginPayment(txHash) },
		"crypto": func(txHash string, _ int64) error {
			var payment Payment
			if err := db.Where("tx_hash = ?", txHash).First(&payment).Error; err != nil {
				return err
			}
			_, _, err := refundBillPaymentTx(db, payment.BillID, payment.ID, "worker", "cancelled")
			return err
		},
	}
	for _, tc := range []struct {
		name        string
		cancelled   int
		refund      int64
		via         []string
		status      BillStatus
		total, paid int64
		lines       int64
	}{
		{"cancelled order refunded", 1, 2000, []string{"cumulative", "partial", "dispute"}, BillStatusPaid, 4000, 4000, 1},
		{"every order cancelled and refunded", 2, 6000, []string{"cumulative", "partial", "full", "crypto"}, BillStatusPaid, 0, 0, 0},
		{"more refunded than was cancelled", 1, 3000, []string{"cumulative", "partial"}, BillStatusPaid, 4000, 3000, 1},
		{"everything refunded, one order cancelled", 1, 6000, []string{"cumulative", "full", "crypto"}, BillStatusPaid, 4000, 0, 1},
		{"nothing cancelled, part refunded", 0, 2000, []string{"cumulative", "partial"}, BillStatusPaid, 6000, 4000, 2},
		{"nothing cancelled, all refunded", 0, 6000, []string{"full", "crypto"}, BillStatusPaid, 6000, 0, 2},
	} {
		for _, via := range tc.via {
			t.Run(tc.name+"/"+via, func(t *testing.T) {
				bill, first, second := paidBillWithTwoOrders(t, "plugin_cancelled_refund")
				for _, order := range []*Order{second, first}[:tc.cancelled] {
					require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff", "out of stock"))
				}
				require.NoError(t, refunds[via]("plugin_cancelled_refund", tc.refund))

				var saved Bill
				require.NoError(t, db.First(&saved, bill.ID).Error)
				assert.Equal(t, tc.status, saved.Status)
				assert.Equal(t, tc.total, saved.TotalAmount)
				assert.Equal(t, tc.paid, saved.PaidAmount)
				var lines int64
				require.NoError(t, db.Model(&BillItem{}).Where("bill_id = ?", bill.ID).Count(&lines).Error)
				assert.Equal(t, tc.lines, lines)
				snapshot, err := parseBillSnapshotTx(db, bill.ID, saved.Items)
				require.NoError(t, err)
				assert.Len(t, snapshot, int(tc.lines))
				var open int64
				require.NoError(t, db.Model(&OperationalAlert{}).Where("status = ?", OperationalAlertStatusOpen).Count(&open).Error)
				assert.Zero(t, open, "the refund was made")
			})
		}
	}
}

// A closed bill stays closed when a confirmed crypto refund returns what its
// cancelled orders cost.
func TestCryptoRefundOfCancelledOrdersKeepsClosedBill(t *testing.T) {
	bill, first, second := paidBillWithTwoOrders(t, "crypto_closed")
	for _, order := range []*Order{second, first} {
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff", "out of stock"))
	}
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"status": BillStatusClosed, "closed_at": time.Now()}).Error)
	var payment Payment
	require.NoError(t, db.Where("bill_id = ?", bill.ID).First(&payment).Error)
	refunded, _, err := refundBillPaymentTx(db, bill.ID, payment.ID, "worker", "cancelled")
	require.NoError(t, err)
	assert.Equal(t, BillStatusClosed, refunded.Status)
	assert.NotNil(t, refunded.ClosedAt)
	assert.Zero(t, refunded.PaidAmount)
	assert.Zero(t, refunded.TotalAmount)
}

// Until everything is given back, the alert names what is left.
func TestPartOfTheCancelledRefundUpdatesTheAlert(t *testing.T) {
	_, _, second := paidBillWithTwoOrders(t, "plugin_in_parts")
	require.NoError(t, UpdateOrderStatus(second.ID, OrderStatusOrderCancelled, "staff", "out of stock"))
	alert := func() (saved OperationalAlert) {
		require.NoError(t, db.First(&saved).Error)
		return saved
	}
	_, err := ApplyPluginRefundCumulative("plugin_in_parts", 500)
	require.NoError(t, err)
	assert.Equal(t, OperationalAlertStatusOpen, alert().Status)
	assert.Contains(t, alert().Body, "Refund the guest 1500¢.")
	assert.Contains(t, string(alert().Metadata), `"overpaid_cents":1500`)
	_, err = ApplyPluginRefundCumulative("plugin_in_parts", 2000)
	require.NoError(t, err)
	assert.Equal(t, OperationalAlertStatusResolved, alert().Status)
	assert.NotNil(t, alert().ResolvedAt)
}

// An alert about something else keeps its own text and names one amount.
func TestCancelledOrdersNameOneRefundInAnotherAlert(t *testing.T) {
	bill, first, second := paidBillWithTwoOrders(t, "plugin_foreign_alert")
	require.NoError(t, db.Create(&OperationalAlert{
		BusinessID: bill.BusinessID, AlertType: OperationalAlertTypePaymentRefundReview,
		ResourceType: OperationalAlertResourceTypeBill, ResourceID: int64(bill.ID),
		Priority: OperationalAlertPriorityUrgent, Status: OperationalAlertStatusOpen,
		Title: "Crypto payment needs review", Body: "Check the transfer.",
		Metadata: JSONRawMessage(`{"reason":"tx_hash_conflict"}`), LastEventAt: time.Now(),
	}).Error)
	for _, order := range []*Order{second, first} {
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff", "out of stock"))
	}
	var alerts []OperationalAlert
	require.NoError(t, db.Find(&alerts).Error)
	require.Len(t, alerts, 1)
	assert.Equal(t, "Crypto payment needs review", alerts[0].Title)
	assert.JSONEq(t, `{"reason":"tx_hash_conflict"}`, string(alerts[0].Metadata))
	assert.Equal(t, 1, strings.Count(alerts[0].Body, "Check the transfer."))
	assert.Equal(t, 1, strings.Count(alerts[0].Body, "Refund the guest"))
	assert.Contains(t, alerts[0].Body, "Refund the guest 6000¢.")
}
