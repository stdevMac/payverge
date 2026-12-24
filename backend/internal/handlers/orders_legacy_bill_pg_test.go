//go:build integration_postgres

package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/handlers"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

const legacyOrderStaff = "staff@example.test"

// legacyOrderVenue is a restaurant on the production schema: a 10.00 burger
// with 2.00 cheese, a 9.00 wine and a 15.00 combo of both dishes, no taxes.
type legacyOrderVenue struct {
	t        *testing.T
	db       *gorm.DB
	bizID    uint
	bundleID uint
	seq      int
}

func newLegacyOrderVenue(t *testing.T) *legacyOrderVenue {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })

	biz := database.Business{
		BusinessId: "legacy-orders", Name: "Legacy Orders", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3",
		KitchenEnabled: true, OrdersEnabled: true, IsActive: true, DefaultCurrency: "USD", Timezone: "UTC",
	}
	require.NoError(t, pg.DB.Create(&biz).Error)
	menu, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{
		{ID: "burger", Name: "Burger", Price: 10, IsAvailable: true, Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese", PriceChange: 2}}},
		{ID: "wine", Name: "Wine", Price: 9, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, pg.DB.Create(&database.Menu{BusinessID: biz.ID, Categories: string(menu), IsActive: true}).Error)
	require.NoError(t, pg.DB.Create(&database.InventorySettings{BusinessID: biz.ID}).Error)
	bundle := database.Bundle{
		BusinessID: biz.ID, Name: "Combo", Price: 15, IsActive: true,
		Items: `[{"menu_item_id":"burger","name":"Burger","quantity":1},{"menu_item_id":"wine","name":"Wine","quantity":1}]`,
	}
	require.NoError(t, pg.DB.Create(&bundle).Error)
	services.InvalidatePricingCache(biz.ID)
	return &legacyOrderVenue{t: t, db: pg.DB, bizID: biz.ID, bundleID: bundle.ID}
}

func (v *legacyOrderVenue) price(lines ...services.PromotionInputLine) []database.OrderItem {
	v.t.Helper()
	priced, _, err := services.PriceOrderInputsByBusinessID(v.bizID, lines)
	require.NoError(v.t, err)
	return priced.Lines
}

func burger(quantity int) services.PromotionInputLine {
	return services.PromotionInputLine{Name: "Burger", MenuItemID: "burger", Quantity: quantity,
		Options: []database.MenuItemOption{{ID: "cheese", Name: "Cheese"}}}
}

func wine(quantity int) services.PromotionInputLine {
	return services.PromotionInputLine{Name: "Wine", MenuItemID: "wine", Quantity: quantity}
}

func (v *legacyOrderVenue) combo() services.PromotionInputLine {
	return services.PromotionInputLine{Name: "Combo", ItemType: "bundle", BundleID: &v.bundleID, Quantity: 1}
}

// staffBill is "Create bill". upgraded leaves the row as 1.0.3 wrote it: the
// snapshot keeps the pricing run's text ids while bill_items has UUIDs.
func (v *legacyOrderVenue) staffBill(upgraded bool, lines ...services.PromotionInputLine) *database.Bill {
	v.t.Helper()
	priced := v.price(lines...)
	items := services.PromotionLinesToBillItems(priced)
	total := int64(0)
	for _, item := range items {
		total += int64(item.Subtotal*100 + 0.5)
	}
	if total < 0 {
		total = 0
	}
	bill := &database.Bill{
		BusinessID: v.bizID, Status: database.BillStatusOpen, Subtotal: total, TotalAmount: total,
		SettlementAddr: "0x2", TippingAddr: "0x3",
	}
	require.NoError(v.t, database.CreateBill(bill, items))
	if upgraded {
		v.useTextIDs(priced)
		for i := range items {
			items[i].ID = priced[i].ID
		}
		raw, err := json.Marshal(items)
		require.NoError(v.t, err)
		require.NoError(v.t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("items", string(raw)).Error)
	}
	return bill
}

// pendingOrder is a waiting order row as 1.0.3 stored it: never linked.
func (v *legacyOrderVenue) pendingOrder(billID uint, createdBy string, after time.Duration, lines ...services.PromotionInputLine) *database.Order {
	v.t.Helper()
	v.seq++
	order := &database.Order{
		BillID: billID, BusinessID: v.bizID, OrderNumber: fmt.Sprintf("O-%d", v.seq),
		Status: database.OrderStatusPending, CreatedBy: createdBy, CreatedAt: time.Now().Add(after),
	}
	priced := v.price(lines...)
	v.useTextIDs(priced)
	require.NoError(v.t, database.CreateOrderTx(v.db, order, priced))
	return order
}

// useTextIDs gives lines the ids 1.0.3 made up when it priced them.
func (v *legacyOrderVenue) useTextIDs(lines []database.OrderItem) {
	for i := range lines {
		v.seq++
		lines[i].ID = fmt.Sprintf("item-%s-17%d", lines[i].MenuItemID, v.seq)
	}
}

func (v *legacyOrderVenue) approve(orderID uint) {
	v.t.Helper()
	require.NoError(v.t, database.UpdateOrderStatus(orderID, database.OrderStatusApproved, legacyOrderStaff, ""))
}

// requireBill checks the total and that the snapshot and bill_items agree on
// every line's id and order.
func (v *legacyOrderVenue) requireBill(billID uint, wantCents int64, wantLines int) []database.BillItem {
	v.t.Helper()
	bill, rows := billAndLines(v.t, billID)
	assert.Equal(v.t, wantCents, bill.TotalAmount, "bill total")
	require.Len(v.t, rows, wantLines)
	var snapshot []database.BillItem
	require.NoError(v.t, json.Unmarshal([]byte(bill.Items), &snapshot))
	inSnapshot := map[string]*uint{}
	for _, line := range snapshot {
		inSnapshot[line.ID] = line.OrderID
	}
	for _, row := range rows {
		orderID, ok := inSnapshot[row.ID]
		require.True(v.t, ok, "line %s is missing from the snapshot", row.Name)
		assert.Equal(v.t, row.OrderID, orderID)
	}
	return rows
}

func (v *legacyOrderVenue) orderItems(orderID uint) []database.OrderItem {
	v.t.Helper()
	var order database.Order
	require.NoError(v.t, v.db.First(&order, orderID).Error)
	var items []database.OrderItem
	require.NoError(v.t, json.Unmarshal([]byte(order.Items), &items))
	return items
}

func (v *legacyOrderVenue) orderedQuantity(orderID uint, name string) int {
	v.t.Helper()
	for _, item := range v.orderItems(orderID) {
		if item.MenuItemName == name {
			return item.Quantity
		}
	}
	require.Failf(v.t, "dish not on the order", "%s on order %d", name, orderID)
	return 0
}

// oldTabOrder posts the order request of the 1.0.3 dashboard.
func (v *legacyOrderVenue) oldTabOrder(billID uint, items string) uint {
	v.t.Helper()
	return v.postOrder(billID, "", items)
}

// postOrder posts an order; flag is the items_on_bill field, or empty.
func (v *legacyOrderVenue) postOrder(billID uint, flag, items string) uint {
	v.t.Helper()
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("staff_email", legacyOrderStaff); c.Next() })
	r.POST("/businesses/:id/orders", handlers.NewOrderHandler(nil).CreateOrder)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/businesses/%d/orders", v.bizID),
		strings.NewReader(fmt.Sprintf(`{"bill_id":%d,%s"notes":"Order for T1","items":[%s]}`, billID, flag, items)))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(v.t, http.StatusCreated, w.Code, w.Body.String())
	var body struct {
		Order struct {
			ID uint `json:"id"`
		} `json:"order"`
	}
	require.NoError(v.t, json.Unmarshal(w.Body.Bytes(), &body))
	return body.Order.ID
}

const (
	oldTabBurger = `{"menu_item_name":"Burger","menu_item_id":"burger","quantity":1,"price":12,"item_type":"menu_item","options":[{"id":"cheese","name":"Cheese","price_change":2}]}`
	oldTabWine   = `{"menu_item_name":"Wine","menu_item_id":"wine","quantity":1,"price":9,"item_type":"menu_item","options":[]}`
)

func TestLegacyOrders_Postgres(t *testing.T) {
	v := newLegacyOrderVenue(t)

	t.Run("upgraded bill is charged once and its lines can be voided", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(2), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(2), wine(1))
		v.approve(order.ID)
		rows := v.requireBill(bill.ID, 3300, 2)
		for _, row := range rows {
			require.NotNil(t, row.OrderID)
			assert.Equal(t, order.ID, *row.OrderID)
		}
		for _, row := range rows {
			if row.Name == "Wine" {
				_, _, err := database.AdjustBillItem(bill.ID, row.ID, legacyOrderStaff, nil, true, "guest changed their mind")
				require.NoError(t, err)
			}
		}
		v.requireBill(bill.ID, 2400, 1)
		require.Len(t, v.orderItems(order.ID), 1)
		require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "guest left"))
		v.requireBill(bill.ID, 0, 0)
	})

	t.Run("upgraded bill with a bundle keeps its components together", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, v.combo(), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, v.combo(), wine(1))
		v.approve(order.ID)
		for _, row := range v.requireBill(bill.ID, 2400, 4) {
			if row.ItemType == "bundle" {
				_, _, err := database.AdjustBillItem(bill.ID, row.ID, legacyOrderStaff, nil, true, "no combo")
				require.NoError(t, err)
			}
		}
		v.requireBill(bill.ID, 900, 1)
	})

	t.Run("old tab", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, burger(1), wine(1))
		orderID := v.oldTabOrder(bill.ID, oldTabBurger+","+oldTabWine)
		for _, row := range v.requireBill(bill.ID, 2100, 2) {
			require.NotNil(t, row.OrderID, "linked when the order arrives")
		}
		v.approve(orderID)
		v.requireBill(bill.ID, 2100, 2)
	})

	t.Run("a second identical staff order is charged", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, wine(1))
		first := v.oldTabOrder(bill.ID, oldTabWine)
		second := v.oldTabOrder(bill.ID, oldTabWine)
		v.approve(second)
		v.approve(first)
		v.requireBill(bill.ID, 1800, 2)
	})

	t.Run("an order the caller calls extra is charged", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, burger(1), wine(1))
		extra := v.postOrder(bill.ID, `"items_on_bill":false,`, oldTabBurger+","+oldTabWine)
		for _, row := range v.requireBill(bill.ID, 2100, 2) {
			require.Nil(t, row.OrderID, "the bill's own lines stay free")
		}
		// The order for the bill's own lines can still follow.
		own := v.postOrder(bill.ID, `"items_on_bill":true,`, oldTabBurger+","+oldTabWine)
		v.approve(extra)
		v.approve(own)
		v.requireBill(bill.ID, 4200, 4)
	})

	t.Run("an extra order is charged when the bill's own lines are still free", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, wine(1))
		v.approve(v.postOrder(bill.ID, `"items_on_bill":false,`, oldTabWine))
		linked := 0
		for _, row := range v.requireBill(bill.ID, 1800, 2) {
			if row.OrderID != nil {
				linked++
			}
		}
		assert.Equal(t, 1, linked)
	})

	t.Run("a guest order with identical items is charged", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, wine(1))
		staff := v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(1))
		guest := v.pendingOrder(bill.ID, "guest", 0, wine(1))
		v.approve(guest.ID)
		v.requireBill(bill.ID, 1800, 2)
		v.approve(staff.ID)
		v.requireBill(bill.ID, 1800, 2)
	})

	t.Run("orders that only resemble the bill are charged in full", func(t *testing.T) {
		v.t = t
		for name, tc := range map[string]struct {
			after time.Duration
			lines []services.PromotionInputLine
			want  int64
		}{
			"part of the bill":   {0, []services.PromotionInputLine{wine(1)}, 3000},
			"more than the bill": {0, []services.PromotionInputLine{burger(1), wine(2)}, 5100},
			"extra dish":         {0, []services.PromotionInputLine{burger(1), wine(1), wine(1)}, 5100},
			"sent much later":    {10 * time.Minute, []services.PromotionInputLine{burger(1), wine(1)}, 4200},
		} {
			bill := v.staffBill(true, burger(1), wine(1))
			order := v.pendingOrder(bill.ID, legacyOrderStaff, tc.after, tc.lines...)
			v.approve(order.ID)
			saved, _ := billAndLines(t, bill.ID)
			assert.Equal(t, tc.want, saved.TotalAmount, name)
		}
	})

	t.Run("a line voided before approval stays off the bill and the ticket", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, burger(1), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		_, rows := billAndLines(t, bill.ID)
		for _, row := range rows {
			if row.Name == "Wine" {
				_, _, err := database.AdjustBillItem(bill.ID, row.ID, legacyOrderStaff, nil, true, "not wanted")
				require.NoError(t, err)
			}
		}
		v.approve(order.ID)
		v.requireBill(bill.ID, 1200, 1)
		items := v.orderItems(order.ID)
		require.Len(t, items, 1)
		assert.Equal(t, "Burger", items[0].MenuItemName)
	})

	t.Run("voiding every line cancels the order", func(t *testing.T) {
		v.t = t
		for name, lines := range map[string][]services.PromotionInputLine{
			"dishes": {burger(2), wine(1)},
			"bundle": {v.combo()},
			"both":   {v.combo(), wine(1)},
		} {
			bill := v.staffBill(true, lines...)
			order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, lines...)
			var last *database.OrderTicketChange
			for {
				_, rows := billAndLines(t, bill.ID)
				i := slices.IndexFunc(rows, func(row database.BillItem) bool { return row.ItemType != "bundle_item" })
				if i < 0 {
					break
				}
				last = v.void(bill.ID, rows[i].ID)
			}
			require.NotNil(t, last, name)
			assert.True(t, last.OrderCancelled, name)
			v.requireBill(bill.ID, 0, 0)
			err := database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, legacyOrderStaff, "")
			require.ErrorIs(t, err, database.ErrInvalidStatusTransition, name)
			v.requireBill(bill.ID, 0, 0)
		}
	})

	t.Run("cancelling the waiting order takes its dishes off the bill", func(t *testing.T) {
		v.t = t
		for name, lines := range map[string][]services.PromotionInputLine{
			"dishes": {burger(2), wine(1)},
			"bundle": {v.combo(), wine(1)},
		} {
			bill := v.staffBill(true, lines...)
			order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, lines...)
			require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "guest left"), name)
			v.requireBill(bill.ID, 0, 0)

			bill = v.staffBill(true, lines...)
			order = v.pendingOrder(bill.ID, legacyOrderStaff, 0, lines...)
			cancelled, err := database.CancelPendingGuestOrder(order, "changed mind", time.Now())
			require.NoError(t, err, name)
			require.True(t, cancelled, name)
			v.requireBill(bill.ID, 0, 0)
		}
	})

	t.Run("cancelling an order that is not the bill's leaves the bill alone", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		own := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		cancel := func(order *database.Order) {
			require.NoError(t, database.UpdateOrderStatus(order.ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "mistake"))
		}
		cancel(v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(1)))
		cancel(v.pendingOrder(bill.ID, "guest", 0, burger(1), wine(1)))
		cancel(v.pendingOrder(bill.ID, "guest_delivery", 0, burger(1), wine(1)))
		untouched, rows := billAndLines(t, bill.ID)
		require.Equal(t, int64(2100), untouched.TotalAmount)
		require.Len(t, rows, 2)
		v.approve(own.ID)
		v.requireBill(bill.ID, 2100, 2)
		// Its lines are taken, so a repeat of the same dishes has none.
		cancel(v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1)))
		v.requireBill(bill.ID, 2100, 2)
	})

	t.Run("an extra order is still charged after the bill was edited", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		own := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		extra := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		v.void(bill.ID, v.lineID(bill.ID, "Wine", nil))
		v.approve(extra.ID)
		v.approve(own.ID)
		v.requireBill(bill.ID, 3300, 3)
		require.Len(t, v.orderItems(own.ID), 1)
		require.Len(t, v.orderItems(extra.ID), 2)
	})

	t.Run("a merge keeps edits with their order", func(t *testing.T) {
		v.t = t
		tables := make([]database.Table, 2)
		bills := make([]*database.Bill, 2)
		orders := make([]*database.Order, 2)
		for i := range tables {
			v.seq++
			tables[i] = database.Table{BusinessID: v.bizID, TableCode: fmt.Sprintf("legacy-merge-%d", v.seq), Name: fmt.Sprintf("M%d", v.seq), IsActive: true}
			require.NoError(t, v.db.Create(&tables[i]).Error)
			bills[i] = v.staffBill(true, burger(2), wine(1))
			require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bills[i].ID).Update("table_id", tables[i].ID).Error)
			orders[i] = v.pendingOrder(bills[i].ID, legacyOrderStaff, 0, burger(2), wine(1))
		}
		_, _, err := database.MergeTableChecks(database.MergeTablesInput{
			BusinessID: v.bizID, SourceTableID: tables[0].ID, TargetTableID: tables[1].ID, Actor: legacyOrderStaff,
		})
		require.NoError(t, err)
		target := bills[1].ID
		v.requireBill(target, 6600, 4)
		v.setQuantity(target, v.lineID(target, "Burger", &orders[0].ID), 5)
		require.NoError(t, database.UpdateOrderStatus(orders[1].ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "guest left"))
		v.requireBill(target, 6900, 2)
		v.approve(orders[0].ID)
		v.requireBill(target, 6900, 2)
		assert.Equal(t, 5, v.orderedQuantity(orders[0].ID, "Burger"))
	})

	t.Run("a quantity changed before approval is kept", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(false, wine(2))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(2))
		_, rows := billAndLines(t, bill.ID)
		for _, quantity := range []int{4, 3} {
			_, _, err := database.AdjustBillItem(bill.ID, rows[0].ID, legacyOrderStaff, &quantity, false, "")
			require.NoError(t, err)
		}
		assert.Equal(t, 3, v.orderedQuantity(order.ID, "Wine"), "while it waits")
		v.approve(order.ID)
		v.requireBill(bill.ID, 2700, 1)
		assert.Equal(t, 3, v.orderedQuantity(order.ID, "Wine"))
	})

	t.Run("a bundle quantity changes its dishes too", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, v.combo(), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, v.combo(), wine(1))
		v.setQuantity(bill.ID, v.lineID(bill.ID, "Combo", nil), 3)
		v.approve(order.ID)
		for _, row := range v.requireBill(bill.ID, 5400, 4) {
			if row.ItemType == "bundle_item" {
				assert.Equal(t, 3, row.Quantity, row.Name)
			}
		}
		assert.Equal(t, 3, v.orderedQuantity(order.ID, "Combo"))
		assert.Equal(t, 3, v.orderedQuantity(order.ID, "Burger"))
	})

	t.Run("a bill paid first can still send its order to the kitchen", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		extra := v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(1))
		require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]any{"paid_amount": 2100, "status": database.BillStatusPaid}).Error)
		require.ErrorContains(t, database.UpdateOrderStatus(extra.ID, database.OrderStatusApproved, legacyOrderStaff, ""), "bill is not open")
		v.approve(order.ID)
		v.requireBill(bill.ID, 2100, 2)
	})

	t.Run("dishes added to the bill afterwards stay separate", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, wine(1))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(1))
		_, _, err := database.UpdateBillWithHistoryFn(bill.ID, func(tx *gorm.DB, locked *database.Bill, items []database.BillItem) ([]database.BillItem, []database.BillHistoryEvent, error) {
			locked.Subtotal, locked.TotalAmount = 1800, 1800
			return append(items, database.BillItem{MenuItemID: "wine", Name: "Wine", Price: 9, Quantity: 1, Subtotal: 9, ItemType: "menu_item"}), nil, nil
		})
		require.NoError(t, err)
		v.approve(order.ID)
		linked := 0
		for _, row := range v.requireBill(bill.ID, 1800, 2) {
			if row.OrderID != nil {
				linked++
			}
		}
		assert.Equal(t, 1, linked)
	})

	t.Run("an offer on the bill is applied once", func(t *testing.T) {
		v.t = t
		offer := database.Offer{BusinessID: v.bizID, Name: "Ten off", DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "all", IsActive: true}
		require.NoError(t, v.db.Create(&offer).Error)
		services.InvalidatePricingCache(v.bizID)
		defer func() {
			require.NoError(t, v.db.Delete(&offer).Error)
			services.InvalidatePricingCache(v.bizID)
		}()
		bill := v.staffBill(true, wine(2))
		order := v.pendingOrder(bill.ID, legacyOrderStaff, 0, wine(2))
		before, _ := billAndLines(t, bill.ID)
		v.approve(order.ID)
		v.requireBill(bill.ID, before.TotalAmount, 2)
	})

	t.Run("concurrent approvals of the order and of a second one", func(t *testing.T) {
		v.t = t
		bill := v.staffBill(true, burger(1), wine(1))
		own := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		extra := v.pendingOrder(bill.ID, legacyOrderStaff, 0, burger(1), wine(1))
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			id := own.ID
			if i%2 == 1 {
				id = extra.ID
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- database.UpdateOrderStatus(id, database.OrderStatusApproved, legacyOrderStaff, "")
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		perOrder := map[uint]int{}
		for _, row := range v.requireBill(bill.ID, 4200, 4) {
			require.NotNil(t, row.OrderID)
			perOrder[*row.OrderID]++
		}
		assert.Equal(t, map[uint]int{own.ID: 2, extra.ID: 2}, perOrder)
	})
}
