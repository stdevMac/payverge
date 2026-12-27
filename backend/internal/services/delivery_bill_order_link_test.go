package services

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// deliveryOfTwoDishes is a guest delivery of 3 burgers and 2 colas, paid at the
// door.
func deliveryOfTwoDishes(t *testing.T, slug string) (*gorm.DB, *DeliveryService, *GuestDeliveryCheckoutDTO) {
	t.Helper()
	db := setupHospitalityServiceTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{},
		&database.AlternativePayment{}, &database.BillSplitShare{}, &database.CryptoPaymentQuote{}))
	service := NewDeliveryService(db, nil)
	business := setupTipValidationBusiness(t, db, slug, 12)
	request := tipCheckoutRequest(0)
	burger := request.Items[0]
	raw, err := json.Marshal([]database.MenuCategory{{ID: "c", Name: "Mains", Items: []database.MenuItem{
		{ID: burger.MenuItemID, Name: burger.MenuItemName, Price: 12, IsAvailable: true},
		{ID: "cola", Name: "Cola", Price: 3, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.Menu{}).Where("business_id = ?", business.ID).Update("categories", string(raw)).Error)
	InvalidatePricingCache(business.ID)
	request.Items[0].Quantity = 3
	request.Items = append(request.Items, DeliveryCheckoutItemInput{MenuItemID: "cola", MenuItemName: "Cola", Quantity: 2, Price: 3})
	checkout, err := service.GuestDeliveryCheckout(business.ID, request)
	require.NoError(t, err)
	return db, service, checkout
}

// Linking costs one update of the new bill, however many dishes it has.
func TestGuestDeliveryWritesItsBillLinesOnce(t *testing.T) {
	db, service, checkout := deliveryOfTwoDishes(t, "delivery-writes")
	writes := map[string]int{}
	count := func(kind string) func(*gorm.DB) {
		return func(tx *gorm.DB) { writes[kind+" "+tx.Statement.Table]++ }
	}
	require.NoError(t, db.Callback().Create().After("gorm:create").Register("test:count_creates", count("insert")))
	require.NoError(t, db.Callback().Update().After("gorm:update").Register("test:count_updates", count("update")))
	request := tipCheckoutRequest(0)
	request.Items = append(request.Items, DeliveryCheckoutItemInput{MenuItemID: "cola", MenuItemName: "Cola", Quantity: 2, Price: 3})
	_, err := service.GuestDeliveryCheckout(checkout.Bill.BusinessID, request)
	require.NoError(t, err)
	require.Equal(t, 1, writes["insert bill_items"])
	require.Equal(t, 1, writes["update bills"])
	require.Zero(t, writes["update bill_items"])
}

func deliveryLine(t *testing.T, billID uint, menuItemID string) database.BillItem {
	t.Helper()
	_, items, err := database.GetBillByID(billID)
	require.NoError(t, err)
	for _, item := range items {
		if item.MenuItemID == menuItemID {
			return item
		}
	}
	t.Fatalf("no line of %s on the bill", menuItemID)
	return database.BillItem{}
}

func orderQuantities(t *testing.T, orderID uint) map[string]int {
	t.Helper()
	_, items, err := database.GetOrderByID(orderID)
	require.NoError(t, err)
	out := map[string]int{}
	for _, item := range items {
		out[item.MenuItemID] += item.Quantity
	}
	return out
}

func TestGuestDeliveryLinksItsLinesToTheOrder(t *testing.T) {
	db, _, checkout := deliveryOfTwoDishes(t, "delivery-link")
	var rows []database.BillItem
	require.NoError(t, db.Where("bill_id = ?", checkout.Bill.ID).Find(&rows).Error)
	var stored database.Bill
	require.NoError(t, db.First(&stored, checkout.Bill.ID).Error)
	require.Equal(t, stored.Items, checkout.Bill.Items, "the answer is what is stored")
	var snapshot []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(stored.Items), &snapshot))
	require.Len(t, rows, 2)
	require.Len(t, snapshot, 2)
	for _, line := range append(rows, snapshot...) {
		require.NotNil(t, line.OrderID)
		require.Equal(t, checkout.Order.ID, *line.OrderID)
	}
}

// What staff take off the bill of a delivery is not cooked either, also for
// orders from before the lines carried their order.
func TestEditingADeliveryBillReachesTheKitchen(t *testing.T) {
	for _, beforeUpgrade := range []bool{false, true} {
		name := "new order"
		if beforeUpgrade {
			name = "order from before the upgrade"
		}
		t.Run(name, func(t *testing.T) {
			db, _, checkout := deliveryOfTwoDishes(t, "delivery-edit")
			billID, orderID := checkout.Bill.ID, checkout.Order.ID
			if beforeUpgrade {
				unlinkDeliveryLines(t, db, billID)
			}
			burger := tipCheckoutRequest(0).Items[0].MenuItemID
			require.NoError(t, database.ApproveDeliveryLinkedOrder(orderID, "staff"))

			one := 1
			bill, _, change, err := database.AdjustBillItemWithOrderChange(billID, deliveryLine(t, billID, burger).ID, "staff", &one, false, "")
			require.NoError(t, err)
			require.EqualValues(t, 1800, bill.Subtotal)
			require.NotNil(t, change, "the kitchen hears of it")
			require.Equal(t, orderID, change.OrderID)
			require.Equal(t, map[string]int{burger: 1, "cola": 2}, orderQuantities(t, orderID))

			_, _, change, err = database.AdjustBillItemWithOrderChange(billID, deliveryLine(t, billID, "cola").ID, "staff", nil, true, "changed their mind")
			require.NoError(t, err)
			require.NotNil(t, change)
			require.Equal(t, map[string]int{burger: 1}, orderQuantities(t, orderID))

			// Without a dish there is no delivery: that is the delivery's own
			// cancel, which tells the guest and the driver and drops the fee.
			_, _, _, err = database.AdjustBillItemWithOrderChange(billID, deliveryLine(t, billID, burger).ID, "staff", nil, true, "all of it")
			require.ErrorIs(t, err, database.ErrDeliveryLinkedCancel)
			require.Equal(t, map[string]int{burger: 1}, orderQuantities(t, orderID))
		})
	}
}

// An edit before the order is accepted reaches the order as well.
func TestAcceptingADeliveryTakesTheQuantitiesOfItsBill(t *testing.T) {
	db, _, checkout := deliveryOfTwoDishes(t, "delivery-accept")
	billID, orderID := checkout.Bill.ID, checkout.Order.ID
	burger := tipCheckoutRequest(0).Items[0].MenuItemID
	unlinkDeliveryLines(t, db, billID)
	// 1.3.1 lowered the bill only.
	var stored database.Bill
	require.NoError(t, db.First(&stored, billID).Error)
	var lines []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(stored.Items), &lines))
	for i := range lines {
		if lines[i].MenuItemID == burger {
			lines[i].Quantity, lines[i].Subtotal = 1, 12
		}
	}
	require.NoError(t, database.UpdateBillTx(db, &stored, lines))

	require.NoError(t, database.ApproveDeliveryLinkedOrder(orderID, "staff"))
	require.Equal(t, map[string]int{burger: 1, "cola": 2}, orderQuantities(t, orderID))
}

// A delivery that nobody paid is abandoned with its lines and its total.
func TestCancellingAnUnpaidDeliveryKeepsWhatWasOrdered(t *testing.T) {
	db, service, checkout := deliveryOfTwoDishes(t, "delivery-cancel")
	require.NoError(t, service.CancelDeliveryOrder(checkout.DeliveryOrder.ID, "guest called", "staff"))
	var bill database.Bill
	require.NoError(t, db.First(&bill, checkout.Bill.ID).Error)
	require.Equal(t, database.BillStatusAbandoned, bill.Status)
	require.EqualValues(t, checkout.Bill.TotalAmount, bill.TotalAmount)
	var lines int64
	require.NoError(t, db.Model(&database.BillItem{}).Where("bill_id = ?", bill.ID).Count(&lines).Error)
	require.EqualValues(t, 2, lines)
}

func unlinkDeliveryLines(t *testing.T, db *gorm.DB, billID uint) {
	t.Helper()
	require.NoError(t, db.Model(&database.BillItem{}).Where("bill_id = ?", billID).Update("order_id", nil).Error)
	var stored database.Bill
	require.NoError(t, db.First(&stored, billID).Error)
	var lines []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(stored.Items), &lines))
	for i := range lines {
		lines[i].OrderID = nil
	}
	raw, err := json.Marshal(lines)
	require.NoError(t, err)
	require.NoError(t, db.Model(&stored).Update("items", string(raw)).Error)
}

// BenchmarkGuestDeliveryCheckoutSQLite is a whole checkout of one dish.
func BenchmarkGuestDeliveryCheckoutSQLite(b *testing.B) {
	t := &testing.T{}
	db := setupHospitalityServiceTestDB(t)
	service := NewDeliveryService(db, nil)
	business := setupTipValidationBusiness(t, db, "delivery-checkout-bench", 12)
	if err := db.Model(&database.DeliverySettings{}).Where("business_id = ?", business.ID).
		Update("max_concurrent_deliveries", 0).Error; err != nil {
		b.Fatal(err)
	}
	request := tipCheckoutRequest(0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := service.GuestDeliveryCheckout(business.ID, request); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkAcceptAndCancelDeliverySQLite accepts a guest's delivery of one dish,
// paid at the door, and calls it off.
func BenchmarkAcceptAndCancelDeliverySQLite(b *testing.B) {
	t := &testing.T{}
	db := setupHospitalityServiceTestDB(t)
	if err := db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{},
		&database.AlternativePayment{}, &database.BillSplitShare{}, &database.CryptoPaymentQuote{}); err != nil {
		b.Fatal(err)
	}
	service := NewDeliveryService(db, nil)
	business := setupTipValidationBusiness(t, db, "delivery-cancel-bench", 12)
	if err := db.Model(&database.DeliverySettings{}).Where("business_id = ?", business.ID).
		Update("max_concurrent_deliveries", 0).Error; err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for range b.N {
		b.StopTimer()
		checkout, err := service.GuestDeliveryCheckout(business.ID, tipCheckoutRequest(0))
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, err := service.AcceptDeliveryByOrder(business.ID, checkout.Order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery); err != nil {
			b.Fatal(err)
		}
		if err := service.CancelDeliveryOrder(checkout.DeliveryOrder.ID, "closed", "staff:1"); err != nil {
			b.Fatal(err)
		}
	}
}
