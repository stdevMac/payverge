//go:build integration_postgres

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// Guests order, waiters open bills, the kitchen approves and guests pay, all at
// the same moment. Postgres ends one side of a lock cycle with "deadlock
// detected", so nothing here may fail. The order of locks is written down in
// docs/architecture/money-flow.md.

type lockVenue struct {
	business   database.Business
	categories []database.MenuCategory
	stock      []database.InventoryItem
	round      int
}

func newLockVenue(t *testing.T) *lockVenue {
	t.Helper()
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() {
		database.SetTestDB(previous)
		_ = pg.Terminate(ctx)
	})
	v := &lockVenue{
		business: database.Business{BusinessId: "lock-venue", Name: "Locks", OwnerAddress: "0xowner", IsActive: true,
			KitchenEnabled: true, OrdersEnabled: true, DefaultCurrency: "USD", Timezone: "UTC"},
		categories: []database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{
			{ID: "burger", Name: "Burger", Price: 10, IsAvailable: true},
			{ID: "soup", Name: "Soup", Price: 5, IsAvailable: true},
		}}},
	}
	require.NoError(t, pg.DB.Create(&v.business).Error)
	raw, err := json.Marshal(v.categories)
	require.NoError(t, err)
	require.NoError(t, pg.DB.Create(&database.Menu{BusinessID: v.business.ID, Categories: string(raw), IsActive: true}).Error)
	require.NoError(t, pg.DB.Create(&database.InventorySettings{BusinessID: v.business.ID, InventoryEnabled: true,
		AutoDeductOnOrderApproval: true, AvailabilitySyncMode: database.InventoryAvailabilityModeWarn}).Error)
	for _, name := range []string{"Beef", "Onion"} {
		item := database.InventoryItem{BusinessID: v.business.ID, Name: name, Unit: "g", CurrentQuantity: 100000, IsActive: true}
		require.NoError(t, pg.DB.Create(&item).Error)
		v.stock = append(v.stock, item)
	}
	return v
}

// driftRecipes stores recipes under ids the menu no longer has, as after a menu
// that was imported again. The next order puts them right.
func (v *lockVenue) driftRecipes(t *testing.T) {
	t.Helper()
	require.NoError(t, database.GetDB().Where("business_id = ?", v.business.ID).Delete(&database.InventoryRecipe{}).Error)
	for i, item := range v.stock {
		for _, dish := range v.categories[0].Items {
			require.NoError(t, database.GetDB().Create(&database.InventoryRecipe{BusinessID: v.business.ID, InventoryItemID: item.ID,
				MenuItemID: fmt.Sprintf("old-%s-%d-%d", dish.ID, v.round, i), MenuItemName: dish.Name, QuantityRequired: 1}).Error)
		}
	}
}

func (v *lockVenue) table(t *testing.T) database.Table {
	t.Helper()
	v.round++
	table := database.Table{BusinessID: v.business.ID, Name: fmt.Sprint("T", v.round), TableCode: fmt.Sprint("LOCK-", v.round), Capacity: 4, IsActive: true}
	require.NoError(t, database.GetDB().Create(&table).Error)
	return table
}

func (v *lockVenue) guestOrders(table database.Table, request string) func() error {
	return func() error {
		_, err := NewGuestCheckoutService(database.GetDB()).Checkout(context.Background(), checkoutInput(table.TableCode, request))
		return err
	}
}

// staffOpensBill is what POST /bills does with a dish on it.
func (v *lockVenue) staffOpensBill(tableID uint) func() error {
	return func() error {
		lines := []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 5, Subtotal: 5, ItemType: "menu_item"}}
		bill := &database.Bill{BusinessID: v.business.ID, TableID: tableID, Status: database.BillStatusOpen, Subtotal: 500, TotalAmount: 500}
		err := database.GetDB().Transaction(func(tx *gorm.DB) error {
			if err := database.LockTableForNewBillTx(tx, tableID); err != nil {
				return err
			}
			if err := ValidateOperatorOrderableLinesTx(tx, &v.business, v.categories, lines); err != nil {
				return err
			}
			items := PromotionLinesToBillItems(lines)
			if err := database.CreateBillWithHistoryTx(tx, bill, items, nil); err != nil {
				return err
			}
			return database.CreateOrderForBilledLinesTx(tx, &database.Order{BillID: bill.ID, BusinessID: v.business.ID,
				Status: database.OrderStatusPending, CreatedBy: "staff"}, lines)
		})
		if errors.Is(err, database.ErrActiveBillExists) {
			return nil // the guest was first, and the waiter is told
		}
		return err
	}
}

func atOnce(steps ...func() error) []error {
	start := make(chan struct{})
	results := make([]chan error, len(steps))
	for i, step := range steps {
		results[i] = make(chan error, 1)
		go func() {
			<-start
			results[i] <- step()
		}()
	}
	close(start)
	errs := make([]error, len(steps))
	for i := range steps {
		errs[i] = <-results[i]
	}
	return errs
}

// The waiter opens the bill of a table at the moment its guest orders.
func TestWaiterOpensBillWhileItsGuestOrders_Postgres(t *testing.T) {
	v := newLockVenue(t)
	for round := range 60 {
		table := v.table(t)
		for i, err := range atOnce(v.staffOpensBill(table.ID), v.guestOrders(table, fmt.Sprint("r", round))) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
	}
}

// Orders at several tables find the same recipes under old dish ids, while the
// kitchen approves an order that uses them and guests pay.
func TestOrdersWithOldRecipeIDs_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	for round := range 40 {
		waiting := v.table(t)
		require.NoError(t, v.guestOrders(waiting, fmt.Sprint("waiting", round))())
		var order database.Order
		require.NoError(t, db.Where("client_request_id = ?", fmt.Sprint("waiting", round)).First(&order).Error)
		payer := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, Subtotal: 1000, TotalAmount: 1000}
		require.NoError(t, database.CreateBill(payer, []database.BillItem{}))
		v.driftRecipes(t)

		steps := []func() error{
			v.staffOpensBill(0),
			v.guestOrders(v.table(t), fmt.Sprint("a", round)),
			v.guestOrders(v.table(t), fmt.Sprint("b", round)),
			v.staffOpensBill(0),
			v.guestOrders(waiting, fmt.Sprint("c", round)),
			func() error {
				return database.UpdateOrderStatus(order.ID, database.OrderStatusApproved, "chef", "")
			},
			func() error {
				_, _, err := database.ApplyConfirmedPayment(database.ConfirmedPaymentInput{BillID: payer.ID, PayerAddr: "p", Amount: 1000,
					TxHash: fmt.Sprint("plugin_lock_", round), Status: database.PaymentStatusConfirmed, PaymentMethod: "stripe"}, nil)
				return err
			},
			func() error { _, err := database.OutOfStockMenuItemIDs(v.business.ID); return err },
		}
		for i, err := range atOnce(steps...) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
		var used int64
		require.NoError(t, db.Model(&database.InventoryMovement{}).Where("reference_order_id = ?", order.ID).Count(&used).Error)
		require.EqualValues(t, len(v.stock), used, "stock of the approved order")
	}
}

// The kitchen accepts a delivery at the moment it is cancelled.
func TestDeliveryAcceptedWhileCancelled_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	for round := range 40 {
		bill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen, Subtotal: 1000, TotalAmount: 1000}
		require.NoError(t, database.CreateBill(bill, []database.BillItem{}))
		order := &database.Order{BillID: bill.ID, BusinessID: v.business.ID, Status: database.OrderStatusPending, CreatedBy: "guest_delivery"}
		require.NoError(t, database.CreateOrderTx(db, order, []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 10, Subtotal: 10}}))
		delivery := &database.DeliveryOrder{BusinessID: v.business.ID, BillID: bill.ID, OrderID: &order.ID, DeliveryNumber: fmt.Sprint("D-", round),
			DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusPending, Priority: database.PriorityNormal,
			CustomerName: "G", CustomerPhone: "1", QuoteMetadata: []byte("{}"), CreatedAt: time.Now()}
		require.NoError(t, db.Create(delivery).Error)
		for i, err := range atOnce(
			func() error { return database.ApproveDeliveryLinkedOrder(order.ID, "chef") },
			func() error { return database.CancelDeliveryLinkedOrder(order.ID, "staff", "closed") },
			func() error {
				return service.cancelDeliveryLinked(delivery.ID, "closed", "staff", "cancelled", database.DeliveryStatusCancelled)
			},
		) {
			if !errors.Is(err, database.ErrInvalidStatusTransition) {
				require.NoError(t, err, "round %d step %d", round, i)
			}
		}
	}
}
