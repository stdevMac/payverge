//go:build integration_postgres

package handlers_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// lineID returns the id the API shows for the line of a dish that belongs to
// orderID (nil: to no order).
func (v *legacyOrderVenue) lineID(billID uint, name string, orderID *uint) string {
	v.t.Helper()
	_, items, err := database.GetBillByID(billID)
	require.NoError(v.t, err)
	for _, item := range items {
		if item.Name == name && (item.OrderID == nil) == (orderID == nil) && (orderID == nil || *item.OrderID == *orderID) {
			return item.ID
		}
	}
	require.Failf(v.t, "line not found", "%s on bill %d", name, billID)
	return ""
}

func (v *legacyOrderVenue) void(billID uint, itemID string) *database.OrderTicketChange {
	v.t.Helper()
	_, _, change, err := database.AdjustBillItemWithOrderChange(billID, itemID, legacyOrderStaff, nil, true, "not wanted")
	require.NoError(v.t, err)
	return change
}

func (v *legacyOrderVenue) setQuantity(billID uint, itemID string, quantity int) {
	v.t.Helper()
	_, _, err := database.AdjustBillItem(billID, itemID, legacyOrderStaff, &quantity, false, "")
	require.NoError(v.t, err)
}

// doubledBill is what 1.0.3 left after approving the order of a staff bill:
// the dishes twice, the second time linked to the order.
func (v *legacyOrderVenue) doubledBill(lines ...services.PromotionInputLine) (*database.Bill, *database.Order) {
	v.t.Helper()
	bill := v.staffBill(true, lines...)
	order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, lines...)
	var saved database.Bill
	require.NoError(v.t, v.db.First(&saved, bill.ID).Error)
	var snapshot []database.BillItem
	require.NoError(v.t, json.Unmarshal([]byte(saved.Items), &snapshot))
	added := services.PromotionLinesToBillItems(v.price(lines...))
	for i := range added {
		added[i].BillID, added[i].OrderID, added[i].CreatedAt = bill.ID, &order.ID, time.Now().UTC()
	}
	require.NoError(v.t, v.db.Create(&added).Error)
	raw, err := json.Marshal(append(snapshot, added...))
	require.NoError(v.t, err)
	require.NoError(v.t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).Updates(map[string]any{
		"items": string(raw), "subtotal": 2 * saved.Subtotal, "total_amount": 2 * saved.TotalAmount,
	}).Error)
	require.NoError(v.t, v.db.Model(&database.Order{}).Where("id = ?", order.ID).Update("status", database.OrderStatusApproved).Error)
	return bill, order
}

func TestLegacyBillLines_Postgres(t *testing.T) {
	v := newLegacyOrderVenue(t)

	t.Run("open bill", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(2), wine(1), wine(1))
		wineID, burgerID := v.lineID(bill.ID, "Wine", nil), v.lineID(bill.ID, "Burger", nil)
		v.setQuantity(bill.ID, burgerID, 3)
		v.requireBill(bill.ID, 5400, 3)
		require.Equal(t, burgerID, v.lineID(bill.ID, "Burger", nil), "ids the screen holds stay valid")
		require.Nil(t, v.void(bill.ID, wineID))
		v.requireBill(bill.ID, 4500, 2)
		_, _, err := database.AdjustBillItem(bill.ID, wineID, legacyOrderStaff, nil, true, "again")
		require.ErrorContains(t, err, "not found")
		var event database.BillHistoryEvent
		require.NoError(t, v.db.Where("bill_id = ? AND event_type = ?", bill.ID, database.BillHistoryEventItemVoided).First(&event).Error)
		assert.Equal(t, wineID, event.BillItemID)
	})

	t.Run("the id in the bill list works too", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		var saved database.Bill
		require.NoError(t, v.db.First(&saved, bill.ID).Error)
		var snapshot []database.BillItem
		require.NoError(t, json.Unmarshal([]byte(saved.Items), &snapshot))
		burgerID := v.lineID(bill.ID, "Burger", nil)
		require.Equal(t, "Wine", snapshot[1].Name)
		v.void(bill.ID, snapshot[1].ID)
		rows := v.requireBill(bill.ID, 1200, 1)
		assert.Equal(t, burgerID, rows[0].ID, "the other line keeps its id")
	})

	t.Run("a bundle goes with its components, also after another edit", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, v.combo(), v.combo(), wine(1))
		// Adding a dish rewrites the bill from its rows.
		_, _, err := database.UpdateBillWithHistoryFn(bill.ID, func(tx *gorm.DB, locked *database.Bill, items []database.BillItem) ([]database.BillItem, []database.BillHistoryEvent, error) {
			locked.Subtotal, locked.TotalAmount = 4800, 4800
			return append(items, database.BillItem{MenuItemID: "wine", Name: "Wine", Price: 9, Quantity: 1, Subtotal: 9, ItemType: "menu_item"}), nil, nil
		})
		require.NoError(t, err)
		v.void(bill.ID, v.lineID(bill.ID, "Combo", nil))
		v.requireBill(bill.ID, 3300, 5)

		bill = v.staffBill(true, v.combo(), wine(1))
		v.void(bill.ID, v.lineID(bill.ID, "Combo", nil))
		v.requireBill(bill.ID, 900, 1)
	})

	t.Run("an offer follows the edited lines", func(t *testing.T) {
		v.t = t
		offer := database.Offer{BusinessID: v.bizID, Name: "Ten off", DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "all", IsActive: true}
		require.NoError(t, v.db.Create(&offer).Error)
		services.InvalidatePricingCache(v.bizID)
		defer func() {
			require.NoError(t, v.db.Delete(&offer).Error)
			services.InvalidatePricingCache(v.bizID)
		}()
		bill := v.staffBill(true, burger(1), wine(2))
		v.void(bill.ID, v.lineID(bill.ID, "Burger", nil))
		v.requireBill(bill.ID, 1620, 2)
	})

	t.Run("split share of another line survives the edit", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		burgerID := v.lineID(bill.ID, "Burger", nil)
		hold := func(guest string) error {
			_, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
				BillID: bill.ID, GuestSessionID: guest, Mode: database.BillSplitModeItems, ClaimedItemIDs: []string{burgerID},
			})
			return err
		}
		require.NoError(t, hold("first"))
		v.void(bill.ID, v.lineID(bill.ID, "Wine", nil))
		assert.Equal(t, burgerID, v.requireBill(bill.ID, 1200, 1)[0].ID)
		require.ErrorIs(t, hold("second"), database.ErrSplitItemUnavailable)
	})

	t.Run("edits while the order waits are kept when it is approved", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(2), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(2), wine(1))
		v.setQuantity(bill.ID, v.lineID(bill.ID, "Burger", nil), 1)
		v.void(bill.ID, v.lineID(bill.ID, "Wine", &order.ID))
		v.approve(order.ID)
		rows := v.requireBill(bill.ID, 1200, 1)
		require.NotNil(t, rows[0].OrderID)
		assert.Equal(t, order.ID, *rows[0].OrderID)
		require.Len(t, v.orderItems(order.ID), 1)
		assert.Equal(t, 1, v.orderedQuantity(order.ID, "Burger"))
	})

	t.Run("lines of a doubled bill", func(t *testing.T) {
		v.t = t
		bill, order := v.doubledBill(burger(1), wine(1))
		require.Nil(t, v.void(bill.ID, v.lineID(bill.ID, "Wine", nil)), "the first copy is on no ticket")
		v.requireBill(bill.ID, 3300, 3)
		require.Len(t, v.orderItems(order.ID), 2)
		change := v.void(bill.ID, v.lineID(bill.ID, "Wine", &order.ID))
		require.NotNil(t, change, "the kitchen hears about the ordered copy")
		assert.Equal(t, order.ID, change.OrderID)
		assert.False(t, change.OrderCancelled)
		v.requireBill(bill.ID, 2400, 2)
		require.Len(t, v.orderItems(order.ID), 1)
	})

	t.Run("cancelling the order of a doubled bill leaves the dishes once", func(t *testing.T) {
		v.t = t
		bill, order := v.doubledBill(burger(1), v.combo())
		require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "sent twice"))
		v.requireBill(bill.ID, 2700, 4)
		v.void(bill.ID, v.lineID(bill.ID, "Combo", nil))
		v.requireBill(bill.ID, 1200, 1)
	})

	t.Run("an order for lines already on the bill", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		order := &database.Order{BillID: bill.ID, BusinessID: v.bizID, OrderNumber: "O-billed", Status: database.OrderStatusPending, CreatedBy: legacyOrderStaff}
		require.NoError(t, database.CreateOrderForBilledLinesTx(v.db, order, v.price(burger(1), wine(1))))
		v.approve(order.ID)
		v.requireBill(bill.ID, 2100, 2)
	})
}
