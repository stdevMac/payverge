package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// seedGuestOpenedBill is what guest checkout leaves behind: a table bill nobody
// from the staff opened, and one waiting order that charges its line.
func seedGuestOpenedBill(t *testing.T) (*Bill, *Order) {
	t.Helper()
	setupOrderTestDB(t)
	require.NoError(t, db.AutoMigrate(&Payment{}, &AlternativePayment{}, &BillSplitShare{}, &CryptoPaymentQuote{}, &TableReservation{}))
	business := helperBusiness(t, 0, 0)
	bill := helperBill(t, business, nil, 0)
	require.NoError(t, db.Model(bill).Update("table_id", 12).Error)
	bill.TableID = 12
	return bill, addGuestOrderToBill(t, business, bill, "line-1")
}

func addGuestOrderToBill(t *testing.T, business *Business, bill *Bill, lineID string) *Order {
	t.Helper()
	order := helperOrder(t, business, bill, []OrderItem{{ID: lineID, MenuItemName: "Lemonade", Quantity: 1, Price: 5, Subtotal: 5}})
	var current Bill
	require.NoError(t, db.First(&current, bill.ID).Error)
	lines, err := allBillLinesTx(db, &current)
	require.NoError(t, err)
	lines = append(lines, BillItem{ID: lineID, BillID: bill.ID, OrderID: &order.ID, Name: "Lemonade", Quantity: 1, Price: 5, Subtotal: 5})
	current.Subtotal += 500
	current.TotalAmount += 500
	require.NoError(t, UpdateBillTx(db, &current, lines))
	return order
}

func billNow(t *testing.T, id uint) Bill {
	t.Helper()
	var bill Bill
	require.NoError(t, db.First(&bill, id).Error)
	return bill
}

func requireFreedBill(t *testing.T, billID uint, actor string) {
	t.Helper()
	bill := billNow(t, billID)
	// An empty check is voided, as when a host clears the table: "closed" would
	// record a settlement that never happened.
	require.Equal(t, BillStatusVoided, bill.Status)
	require.NotNil(t, bill.ClosedAt)
	require.Nil(t, bill.SettledAt)
	require.Zero(t, bill.TotalAmount)
	var events []BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", billID, BillHistoryEventBillVoided).Find(&events).Error)
	require.Len(t, events, 1)
	require.Equal(t, actor, events[0].Actor)
}

func TestStaffCancelOfOnlyGuestOrderFreesTheTable(t *testing.T) {
	for _, status := range []OrderStatus{OrderStatusPending, OrderStatusApproved} {
		t.Run(string(status), func(t *testing.T) {
			bill, order := seedGuestOpenedBill(t)
			require.NoError(t, db.Model(order).Update("status", status).Error)
			require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "test order"))
			requireFreedBill(t, bill.ID, "staff:1")
		})
	}
}

func TestGuestCancelOfOnlyOrderFreesTheTable(t *testing.T) {
	bill, order := seedGuestOpenedBill(t)
	done, err := CancelPendingGuestOrder(order, "", time.Now())
	require.NoError(t, err)
	require.True(t, done)
	requireFreedBill(t, bill.ID, "guest")
}

func TestCancelKeepsBillThatIsStillInUse(t *testing.T) {
	// Each name says what still ties the bill to the table.
	cases := map[string]func(t *testing.T, bill *Bill, order *Order){
		"a second live order": func(t *testing.T, bill *Bill, order *Order) {
			addGuestOrderToBill(t, &Business{ID: bill.BusinessID}, bill, "line-2")
		},
		"a delivered order without lines": func(t *testing.T, bill *Bill, order *Order) {
			other := helperOrder(t, &Business{ID: bill.BusinessID}, bill, nil)
			require.NoError(t, db.Model(other).Update("status", OrderStatusOrderDelivered).Error)
		},
		"a line staff added": func(t *testing.T, bill *Bill, order *Order) {
			current := billNow(t, bill.ID)
			lines, err := allBillLinesTx(db, &current)
			require.NoError(t, err)
			lines = append(lines, BillItem{ID: "staff-line", BillID: bill.ID, Name: "Bread", Quantity: 1})
			require.NoError(t, UpdateBillTx(db, &current, lines))
		},
		"a waiting cash request": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, Amount: 500, PaymentMethod: "cash", Status: AltPaymentStatusPending}).Error)
		},
		"a checkout that lapsed but may still pay": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, Amount: 500, PaymentMethod: "stripe", Status: AltPaymentStatusExpired}).Error)
		},
		"a payment on the way": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&Payment{BillID: bill.ID, Amount: 500, TxHash: "0x1", Status: PaymentStatusPending}).Error)
		},
		"a refunded payment": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&Payment{BillID: bill.ID, Amount: 500, TxHash: "0x2", Status: PaymentStatusRefunded}).Error)
		},
		"money collected": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]any{"paid_amount": 200, "status": BillStatusPartial}).Error)
		},
		"a held split share": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&BillSplitShare{BillID: bill.ID, GuestSessionID: "g", Mode: BillSplitModeEqual, AmountCents: 250, Status: BillSplitShareStatusHeld}).Error)
		},
		"a USDC transfer that may be under way": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&CryptoPaymentQuote{BillID: bill.ID, BusinessID: bill.BusinessID, Status: CryptoPaymentQuoteStatusActive,
				IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(time.Minute)}).Error)
		},
		"a table that staff seated": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Create(&BillHistoryEvent{BillID: bill.ID, BusinessID: bill.BusinessID, EventType: BillHistoryEventBillCreated, Actor: "owner:1"}).Error)
		},
		"a reservation seated on a new bill": func(t *testing.T, bill *Bill, order *Order) {
			seatReservation(t, bill, bill.CreatedAt.Add(-2*time.Second))
		},
		"a reservation seated on the guests' bill": func(t *testing.T, bill *Bill, order *Order) {
			seatReservation(t, bill, bill.CreatedAt.Add(20*time.Minute))
		},
		"a bill opened by a staff member": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("created_by_staff_id", 3).Error)
		},
		"a bill without a table": func(t *testing.T, bill *Bill, order *Order) {
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("table_id", 0).Error)
		},
	}
	for name, keepInUse := range cases {
		t.Run(name, func(t *testing.T) {
			bill, order := seedGuestOpenedBill(t)
			keepInUse(t, bill, order)
			require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "test order"))
			require.NotEqual(t, BillStatusVoided, billNow(t, bill.ID).Status)
		})
	}
}

func seatReservation(t *testing.T, bill *Bill, at time.Time) {
	t.Helper()
	require.NoError(t, db.Create(&TableReservation{BusinessID: bill.BusinessID, TableID: &bill.TableID, CustomerName: "Ana",
		PartySize: 2, ReservationTime: at, Status: "seated", SeatedAt: &at}).Error)
}

// Nobody has to complete a reservation, so an old one may stay "seated".
func TestAnEarlierSeatedReservationDoesNotKeepTheTable(t *testing.T) {
	bill, order := seedGuestOpenedBill(t)
	seatReservation(t, bill, bill.CreatedAt.Add(-3*time.Hour))
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "no"))
	requireFreedBill(t, bill.ID, "staff:1")
}

func TestCancellingTheLastOfTwoGuestOrdersFreesTheTable(t *testing.T) {
	bill, first := seedGuestOpenedBill(t)
	second := addGuestOrderToBill(t, &Business{ID: bill.BusinessID}, bill, "line-2")
	require.NoError(t, UpdateOrderStatus(first.ID, OrderStatusOrderCancelled, "staff:1", "no"))
	require.Equal(t, BillStatusOpen, billNow(t, bill.ID).Status)
	require.EqualValues(t, 500, billNow(t, bill.ID).TotalAmount)
	require.NoError(t, UpdateOrderStatus(second.ID, OrderStatusOrderCancelled, "staff:1", "no"))
	requireFreedBill(t, bill.ID, "staff:1")
}
