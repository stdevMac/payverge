package handlers

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// placePricedOrder places and approves an order the way every order route does:
// lines come out of ApplyPromotionsToOrder, are stored with CreateOrderTx, and
// reach the bill on approval. A printed kitchen ticket is added on top.
func placePricedOrder(t *testing.T, db *gorm.DB, business *database.Business, input ...services.PromotionInputLine) (*database.Bill, *database.Order) {
	t.Helper()
	categories := []database.MenuCategory{{ID: "cat-main", Name: "Mains", Items: []database.MenuItem{
		{ID: "dish-burger", Name: "Burger", Price: 12, IsAvailable: true},
		{ID: "dish-cola", Name: "Cola", Price: 4, IsAvailable: true},
	}}}
	combo, err := json.Marshal([]database.BundleItemRef{
		{MenuItemID: "dish-burger", Quantity: 1}, {MenuItemID: "dish-cola", Quantity: 1},
	})
	require.NoError(t, err)
	offer := database.Offer{
		BusinessID: business.ID, Name: "All 10%", DiscountType: "percentage", DiscountValue: 10,
		ApplicableTo: "all", IsActive: true,
	}
	require.NoError(t, db.Create(&offer).Error)
	result, err := services.ApplyPromotionsToOrder(categories,
		[]database.Bundle{{ID: 10, Name: "Combo", Price: 15, IsActive: true, Items: string(combo)}},
		[]database.Offer{offer}, input)
	require.NoError(t, err)

	table := &database.Table{BusinessID: business.ID, TableCode: "tbl-priced", Name: "Table 4"}
	require.NoError(t, db.Create(table).Error)
	bill := &database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "B-priced", Status: database.BillStatusOpen,
		SettlementAddr: "0xsettle", TippingAddr: "0xtip", Items: "[]",
	}
	require.NoError(t, db.Create(bill).Error)
	order := &database.Order{
		BillID: bill.ID, BusinessID: business.ID, OrderNumber: "O-priced", Status: database.OrderStatusPending,
	}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return database.CreateOrderTx(tx, order, result.Lines)
	}))
	require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "staff@example.com", ""))
	require.NoError(t, db.Create(&database.PrintJob{
		BusinessID: business.ID, OrderID: &order.ID, Kind: database.PrintJobKindKitchen,
		SourceType: "order", SourceID: order.ID, Status: database.PrintJobStatusPrinted, MaxAttempts: 6,
	}).Error)
	return bill, order
}

func pricedBillLines(t *testing.T, db *gorm.DB, billID uint) []database.BillItem {
	t.Helper()
	var bill database.Bill
	require.NoError(t, db.First(&bill, billID).Error)
	var items []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(bill.Items), &items))
	return items
}

func voidPricedLine(t *testing.T, db *gorm.DB, billID uint, name string) {
	t.Helper()
	for _, item := range pricedBillLines(t, db, billID) {
		if item.Name == name {
			_, _, err := database.AdjustBillItem(billID, item.ID, "staff@example.com", nil, true, "wrong dish")
			require.NoError(t, err)
			return
		}
	}
	t.Fatalf("no bill line named %q", name)
}

func pricedOrderStatus(t *testing.T, db *gorm.DB, orderID uint) database.OrderStatus {
	t.Helper()
	var order database.Order
	require.NoError(t, db.First(&order, orderID).Error)
	return order.Status
}

func TestPricedOrder_BillLinesKeepTheOrderLineIDs(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	bill, order := placePricedOrder(t, db, business,
		services.PromotionInputLine{MenuItemID: "dish-burger", Name: "Burger", Quantity: 2},
		services.PromotionInputLine{Name: "Combo", Quantity: 1, ItemType: services.OrderItemTypeBundle, BundleID: uintPtrForTicket(10)})

	var stored database.Order
	require.NoError(t, db.First(&stored, order.ID).Error)
	var lines []database.OrderItem
	require.NoError(t, json.Unmarshal([]byte(stored.Items), &lines))
	orderIDs := map[string]bool{}
	for _, line := range lines {
		_, err := uuid.Parse(line.ID)
		require.NoError(t, err, "order line %q needs a real UUID", line.MenuItemName)
		orderIDs[line.ID] = true
	}
	require.Len(t, orderIDs, len(lines), "ids are unique")
	billLines := pricedBillLines(t, db, bill.ID)
	require.Len(t, billLines, len(lines))
	for _, line := range billLines {
		require.True(t, orderIDs[line.ID], "bill line %q must reuse its order line id", line.Name)
	}
}

func TestPricedOrder_VoidingLinesReachesTheKitchen(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	bill, order := placePricedOrder(t, db, business,
		services.PromotionInputLine{MenuItemID: "dish-burger", Name: "Burger", Quantity: 2},
		services.PromotionInputLine{MenuItemID: "dish-cola", Name: "Cola", Quantity: 1})

	voidPricedLine(t, db, bill.ID, "Burger")
	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobKindModify, jobs[0].Kind)
	require.Contains(t, *jobs[0].PayloadHTML, "2x Burger")
	require.Contains(t, *jobs[0].PayloadHTML, "1x Cola")
	require.Equal(t, database.OrderStatusApproved, pricedOrderStatus(t, db, order.ID))

	// Only the discount row is left on the order after this one.
	voidPricedLine(t, db, bill.ID, "Cola")
	require.Equal(t, database.OrderStatusOrderCancelled, pricedOrderStatus(t, db, order.ID))
	jobs = changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 2)
	require.Equal(t, database.PrintJobKindVoid, jobs[1].Kind)
	require.Contains(t, *jobs[1].PayloadHTML, "1x Cola")
}

func TestPricedOrder_VoidingABundleTakesItsDishesOff(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	bill, order := placePricedOrder(t, db, business,
		services.PromotionInputLine{Name: "Combo", Quantity: 1, ItemType: services.OrderItemTypeBundle, BundleID: uintPtrForTicket(10)},
		services.PromotionInputLine{MenuItemID: "dish-cola", Name: "Cola", Quantity: 3})

	voidPricedLine(t, db, bill.ID, "Combo")

	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobKindModify, jobs[0].Kind)
	require.Contains(t, *jobs[0].PayloadHTML, "1x Burger")
	require.Contains(t, *jobs[0].PayloadHTML, "1x Cola")
	require.Contains(t, *jobs[0].PayloadHTML, "3x Cola")
	for _, item := range pricedBillLines(t, db, bill.ID) {
		require.NotEqual(t, services.OrderItemTypeBundleItem, item.ItemType, "the bundle's dishes leave the check with it")
	}

	voidPricedLine(t, db, bill.ID, "Cola")
	require.Equal(t, database.OrderStatusOrderCancelled, pricedOrderStatus(t, db, order.ID))
}

func uintPtrForTicket(v uint) *uint { return &v }
