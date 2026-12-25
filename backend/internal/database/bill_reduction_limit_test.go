package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

var limitedStaff = map[string]BillReductionLimit{"waiter": ReductionBeforeKitchen, "cook": ReductionByKitchen}

// adjustAs changes the only line of a bill; quantity 0 voids it.
func adjustAs(limit BillReductionLimit, billID uint, quantity int) error {
	var bill Bill
	if err := db.First(&bill, billID).Error; err != nil {
		return err
	}
	lines, err := allBillLinesTx(db, &bill)
	if err != nil {
		return err
	}
	line := lines[0].ID
	if quantity == 0 {
		_, _, _, err := AdjustBillItemWithOrderChange(billID, line, "staff:1", nil, true, "mistake", limit)
		return err
	}
	_, _, _, err = AdjustBillItemWithOrderChange(billID, line, "staff:1", &quantity, false, "mistake", limit)
	return err
}

func setOrderStatus(t *testing.T, order *Order, status OrderStatus) {
	t.Helper()
	require.NoError(t, db.Model(&Order{}).Where("id = ?", order.ID).Update("status", status).Error)
}

func TestLimitedStaffRemoveADishOnlyBeforeTheKitchenAcceptsIt(t *testing.T) {
	for name, limit := range limitedStaff {
		t.Run(name+", waiting order", func(t *testing.T) {
			bill, _ := seedGuestOpenedBill(t)
			require.NoError(t, adjustAs(limit, bill.ID, 0))
			require.Zero(t, billNow(t, bill.ID).TotalAmount)
		})
		for _, status := range []OrderStatus{OrderStatusApproved, OrderStatusInKitchen, OrderStatusOrderReady, OrderStatusOrderDelivered} {
			t.Run(name+", "+string(status), func(t *testing.T) {
				bill, order := seedGuestOpenedBill(t)
				setOrderStatus(t, order, status)
				require.ErrorIs(t, adjustAs(limit, bill.ID, 0), ErrReductionNeedsManager)
				require.EqualValues(t, 500, billNow(t, bill.ID).TotalAmount)
				require.NoError(t, adjustAs(ReductionUnlimited, bill.ID, 0), "a manager still can")
			})
		}
		t.Run(name+", something paid", func(t *testing.T) {
			bill, _ := seedGuestOpenedBill(t)
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("paid_amount", 100).Error)
			require.ErrorIs(t, adjustAs(limit, bill.ID, 0), ErrReductionNeedsManager)
		})
		t.Run(name+", line without an order", func(t *testing.T) {
			setupOrderTestDB(t)
			bill := helperBill(t, helperBusiness(t, 0, 0), []BillItem{{ID: "own", Name: "Tea", Price: 3, Quantity: 2, Subtotal: 6}}, 6)
			require.ErrorIs(t, adjustAs(limit, bill.ID, 0), ErrReductionNeedsManager)
			require.ErrorIs(t, adjustAs(limit, bill.ID, 1), ErrReductionNeedsManager)
			require.NoError(t, adjustAs(limit, bill.ID, 3), "adding is not a reduction")
			require.ErrorIs(t, adjustAs(limit, bill.ID, 2), ErrReductionNeedsManager)
		})
	}
}

func TestLimitedStaffCancelAnOrder(t *testing.T) {
	cancel := func(order *Order, limit BillReductionLimit) error {
		return UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "sold out", limit)
	}
	for name, limit := range limitedStaff {
		t.Run(name, func(t *testing.T) {
			bill, order := seedGuestOpenedBill(t)
			require.NoError(t, cancel(order, limit))
			requireFreedBill(t, bill.ID, "staff:1")

			bill, order = seedGuestOpenedBill(t)
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("paid_amount", 100).Error)
			require.ErrorIs(t, cancel(order, limit), ErrReductionNeedsManager)
		})
	}
	t.Run("accepted order", func(t *testing.T) {
		_, order := seedGuestOpenedBill(t)
		setOrderStatus(t, order, OrderStatusApproved)
		require.ErrorIs(t, cancel(order, ReductionBeforeKitchen), ErrReductionNeedsManager)
		require.NoError(t, cancel(order, ReductionByKitchen), "the kitchen can refuse what ran out")
	})
	t.Run("a waiting order the bill does not charge", func(t *testing.T) {
		setupOrderTestDB(t)
		require.NoError(t, db.AutoMigrate(&Payment{}, &AlternativePayment{}, &BillSplitShare{}, &CryptoPaymentQuote{}, &TableReservation{}))
		business := helperBusiness(t, 0, 0)
		bill := helperBill(t, business, nil, 0)
		first := addGuestOrderToBill(t, business, bill, "line-1")
		setOrderStatus(t, first, OrderStatusApproved)
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("paid_amount", 100).Error)
		waiting := helperOrder(t, business, bill, []OrderItem{{ID: "later", MenuItemName: "Tea", Quantity: 1, Price: 3, Subtotal: 3}})
		require.NoError(t, cancel(waiting, ReductionBeforeKitchen))
		require.EqualValues(t, 500, billNow(t, bill.ID).TotalAmount)
	})
	t.Run("other changes of status are not limited", func(t *testing.T) {
		_, order := seedGuestOpenedBill(t)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff:1", "", ReductionBeforeKitchen))
	})
}

func TestReplacingBillLinesFollowsTheSameRule(t *testing.T) {
	bill, order := seedGuestOpenedBill(t)
	bill.PaidAmount = 0
	line := BillItem{ID: "line-1", OrderID: &order.ID, Name: "Lemonade", Quantity: 2, Price: 5, Subtotal: 10}
	lower, cheaper, loose, extra := line, line, line, line
	lower.Quantity, lower.Subtotal = 1, 5
	cheaper.Subtotal = 1
	loose.OrderID = nil
	extra.ID, extra.OrderID = "new", nil
	negative := extra
	negative.Subtotal = -4

	check := func(limit BillReductionLimit, next ...BillItem) error {
		return limit.CheckLinesReplaced(db, bill, []BillItem{line}, next)
	}
	reductions := map[string][]BillItem{
		"gone": nil, "lower": {lower}, "cheaper": {cheaper}, "loose from its order": {loose}, "listed twice": {lower, line},
	}
	for name, next := range reductions {
		t.Run(name, func(t *testing.T) {
			setOrderStatus(t, order, OrderStatusApproved)
			require.ErrorIs(t, check(ReductionBeforeKitchen, next...), ErrReductionNeedsManager)
			require.NoError(t, check(ReductionUnlimited, next...))
		})
	}
	require.ErrorIs(t, check(ReductionBeforeKitchen, line, negative), ErrReductionNeedsManager)
	require.NoError(t, check(ReductionBeforeKitchen, line, extra), "adding a dish stays possible")
	setOrderStatus(t, order, OrderStatusPending)
	require.NoError(t, check(ReductionBeforeKitchen), "the order still waits")
}

func TestSetMenuItemAvailabilityChangesNothingElse(t *testing.T) {
	setupOrderTestDB(t)
	business := helperBusiness(t, 0, 0)
	before := []MenuCategory{{ID: "c", Name: "Mains", Items: []MenuItem{
		{ID: "a", Name: "Soup", Price: 9.5, Description: "Hot", IsAvailable: true}, {ID: "b", Name: "Pie", Price: 4, IsAvailable: true},
	}}}
	require.NoError(t, CreateMenu(&Menu{BusinessID: business.ID, IsActive: true}, before))
	_, stored, err := GetMenuByBusinessID(business.ID)
	require.NoError(t, err)

	_, err = SetMenuItemAvailability(business.ID, "a", false)
	require.NoError(t, err)
	_, after, err := GetMenuByBusinessID(business.ID)
	require.NoError(t, err)
	stored[0].Items[0].IsAvailable = false
	require.Equal(t, stored, after)

	_, err = SetMenuItemAvailability(business.ID, "missing", false)
	require.ErrorIs(t, err, ErrItemNotFound)
}

// Managers pay nothing for the check; everybody else one narrow locked read of
// the order for a dish, or of the bill's paid amount for an order.
func TestReductionLimitAccessShape(t *testing.T) {
	count := func(change func(bill *Bill, order *Order) error) int {
		bill, order := seedGuestOpenedBill(t)
		return countQueries(t, func() { require.NoError(t, change(bill, order)) })
	}
	for name, change := range map[string]func(limit BillReductionLimit) func(*Bill, *Order) error{
		"dish": func(limit BillReductionLimit) func(*Bill, *Order) error {
			return func(bill *Bill, _ *Order) error { return adjustAs(limit, bill.ID, 0) }
		},
		"order": func(limit BillReductionLimit) func(*Bill, *Order) error {
			return func(_ *Bill, order *Order) error {
				return UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "sold out", limit)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			manager := count(change(ReductionUnlimited))
			require.Equal(t, manager+1, count(change(ReductionBeforeKitchen)))
		})
	}
}

func BenchmarkBillReductionLimit(b *testing.B) {
	for _, who := range []struct {
		name  string
		limit BillReductionLimit
	}{{"manager", ReductionUnlimited}, {"waiter", ReductionBeforeKitchen}} {
		b.Run(who.name, func(b *testing.B) {
			setupOrderTestDB(b)
			db.Logger = logger.Discard
			require.NoError(b, db.AutoMigrate(&Payment{}, &AlternativePayment{}, &BillSplitShare{}, &CryptoPaymentQuote{}, &TableReservation{}))
			business := helperBusiness(b, 0, 0)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				b.StopTimer()
				bill := helperBill(b, business, nil, 0)
				order := helperOrder(b, business, bill, []OrderItem{{ID: fmt.Sprint("o", i), MenuItemName: "Tea", Quantity: 1, Price: 5, Subtotal: 5}})
				bill.Subtotal, bill.TotalAmount = 500, 500
				require.NoError(b, UpdateBillTx(db, bill, []BillItem{{ID: fmt.Sprint("o", i), BillID: bill.ID, OrderID: &order.ID, Name: "Tea", Quantity: 1, Price: 5, Subtotal: 5}}))
				b.StartTimer()
				if err := adjustAs(who.limit, bill.ID, 0); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
