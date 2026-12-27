package services

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The card shows how many dishes the driver picks up. The number of the first
// quote is wrong as soon as staff change the bill.
func TestDeliveryItemCountFollowsTheBill(t *testing.T) {
	recorder := &deliverySQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	db := setupDeliveryPerfTestDB(t, recorder)
	require.NoError(t, db.AutoMigrate(&database.DeliveryStatusHistory{}, &database.Customer{}))
	businessID := seedDeliveryListData(t, db, 4)
	var rows []database.DeliveryOrder
	require.NoError(t, db.Order("id").Find(&rows).Error)

	// 1 steak, 1 of 2 empanadas, a bundle with its two dishes and a discount.
	require.NoError(t, db.Where("bill_id IN ?", []uint{rows[0].BillID, rows[1].BillID, rows[2].BillID}).Delete(&database.BillItem{}).Error)
	parent := uint(7)
	require.NoError(t, db.Create(&[]database.BillItem{
		{ID: "a", BillID: rows[0].BillID, Name: "Steak", Quantity: 1},
		{ID: "b", BillID: rows[0].BillID, Name: "Empanada", Quantity: 2},
		{ID: "c", BillID: rows[0].BillID, Name: "Lunch", Quantity: 1, ItemType: "bundle", BundleID: &parent},
		{ID: "d", BillID: rows[0].BillID, Name: "Soup", Quantity: 1, ItemType: "bundle_item", ParentBundleID: &parent},
		{ID: "e", BillID: rows[0].BillID, Name: "Pie", Quantity: 1, ItemType: "bundle_item", ParentBundleID: &parent},
		{ID: "f", BillID: rows[0].BillID, Name: "10% off", Quantity: 1, ItemType: "discount", Price: -1, Subtotal: -1},
	}).Error)
	// Everything was taken off the second bill. The third is from before lines
	// had their own rows, so nobody counted it.
	require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", rows[1].BillID).Update("items", "[]").Error)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", rows[2].BillID).Update("items", `[{"id":"x","quantity":2}]`).Error)

	svc := NewDeliveryService(db, nil)
	recorder.statements = nil
	list, err := svc.GetBusinessDeliveries(businessID, DeliveryListParams{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, 1, recorder.countStatements("bill_items"), "the count must not cost a query per delivery")
	require.Equal(t, 1, recorder.countStatements("left join bills"), "it comes with the money of the bill")

	want := map[uint]any{rows[0].ID: 4.0, rows[1].ID: 0.0, rows[2].ID: nil, rows[3].ID: 3.0}
	for i := range list.Deliveries {
		detail, err := svc.GetDeliveryOrder(list.Deliveries[i].ID)
		require.NoError(t, err)
		for name, order := range map[string]*database.DeliveryOrder{"list": &list.Deliveries[i], "detail": detail} {
			raw, err := json.Marshal(order)
			require.NoError(t, err)
			var wire map[string]any
			require.NoError(t, json.Unmarshal(raw, &wire))
			require.Equal(t, want[order.ID], wire["item_count"], "%s of delivery %d", name, order.ID)
		}
	}
}
