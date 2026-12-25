package database

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

func seedCounterBill(t testing.TB, business *Business, name string, number int) (*Counter, *Bill) {
	t.Helper()
	counter := &Counter{BusinessID: business.ID, CounterNumber: number, Name: name, IsActive: true}
	require.NoError(t, db.Create(counter).Error)
	bill := helperBill(t.(*testing.T), business, nil, 0)
	require.NoError(t, db.Model(bill).Update("counter_id", counter.ID).Error)
	bill.CounterID = &counter.ID
	return counter, bill
}

func countCounterReads(statements []string) (n int) {
	for _, statement := range statements {
		lower := strings.ToLower(statement)
		if strings.Contains(lower, "from `counters`") || strings.Contains(lower, `from "counters"`) {
			n++
		}
	}
	return n
}

// Two takeaway orders at two counters must not look the same to the staff.
func TestStaffListsNameTheCounter(t *testing.T) {
	setupOrderTestDB(t)
	recorder := &orderListSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	db.Logger = recorder
	business := helperBusiness(t, 0, 0)
	_, first := seedCounterBill(t, business, "Pickup window", 1)
	_, second := seedCounterBill(t, business, "Bar", 2)
	line := []OrderItem{{ID: "l", MenuItemName: "Lemonade", Quantity: 1, Price: 5, Subtotal: 5}}
	order := helperOrder(t, business, first, line)
	helperOrder(t, business, second, line)
	page := PaginationParams{Page: 1, PageSize: 10}

	recorder.statements = nil
	orders, err := GetOrdersByBusinessIDPaginated(business.ID, "", page, OrderListOptions{})
	require.NoError(t, err)
	names := map[uint]string{}
	for _, o := range orders.Data {
		names[o.BillID] = o.Bill.CounterName
	}
	require.Equal(t, map[uint]string{first.ID: "Pickup window", second.ID: "Bar"}, names)
	require.Equal(t, 1, countCounterReads(recorder.statements), "one read for the whole page")
	body, err := json.Marshal(orders.Data[0])
	require.NoError(t, err)
	require.Contains(t, string(body), `"counter_name":"`)

	recorder.statements = nil
	bills, err := GetBillListRowsByBusinessIDFilteredPaginated(business.ID, BillListFilters{}, page)
	require.NoError(t, err)
	names = map[uint]string{}
	for _, b := range bills.Data {
		names[b.ID] = b.CounterName
	}
	require.Equal(t, map[uint]string{first.ID: "Pickup window", second.ID: "Bar"}, names)
	require.Equal(t, 1, countCounterReads(recorder.statements), "one read for the whole page")

	one, _, err := GetOrderByID(order.ID)
	require.NoError(t, err)
	require.Equal(t, "Pickup window", one.Bill.CounterName)
}

func TestStaffListsWithoutCountersReadNone(t *testing.T) {
	recorder := &orderListSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	setupOrderTestDB(t)
	db.Logger = recorder
	business := helperBusiness(t, 0, 0)
	helperOrder(t, business, helperBill(t, business, nil, 0), nil)
	recorder.statements = nil
	_, err := GetOrdersByBusinessIDPaginated(business.ID, "", PaginationParams{Page: 1, PageSize: 10}, OrderListOptions{})
	require.NoError(t, err)
	_, err = GetBillListRowsByBusinessIDFilteredPaginated(business.ID, BillListFilters{}, PaginationParams{Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Zero(t, countCounterReads(recorder.statements))
}

// The new-bill form shows a busy counter with its bill instead of hiding it.
func TestGetBusyCounters(t *testing.T) {
	setupOrderTestDB(t)
	business := helperBusiness(t, 0, 0)
	counter, bill := seedCounterBill(t, business, "Pickup window", 1)
	require.NoError(t, db.Create(&Counter{BusinessID: business.ID, CounterNumber: 2, Name: "Free", IsActive: true}).Error)

	busy, err := GetBusyCounters(business.ID)
	require.NoError(t, err)
	require.Len(t, busy, 1)
	require.Equal(t, counter.ID, busy[0].ID)
	require.Equal(t, "Pickup window", busy[0].Name)
	require.Equal(t, bill.ID, busy[0].ActiveBillID)

	require.NoError(t, db.Model(bill).Update("status", BillStatusClosed).Error)
	busy, err = GetBusyCounters(business.ID)
	require.NoError(t, err)
	require.Empty(t, busy)
}

// A counter bill whose only takeaway order staff cancelled blocks the counter
// for the next customer, so it goes. Money on it, or another order, keeps it.
func TestStaffCancelOfOnlyCounterOrderFreesTheCounter(t *testing.T) {
	seed := func(t *testing.T) (*Business, *Bill, *Order) {
		setupOrderTestDB(t)
		require.NoError(t, db.AutoMigrate(&Payment{}, &AlternativePayment{}, &BillSplitShare{}, &CryptoPaymentQuote{}, &TableReservation{}))
		business := helperBusiness(t, 0, 0)
		_, bill := seedCounterBill(t, business, "Pickup window", 1)
		require.NoError(t, db.Create(&BillHistoryEvent{BillID: bill.ID, BusinessID: business.ID, EventType: BillHistoryEventBillCreated, Actor: "staff:1"}).Error)
		require.NoError(t, db.Model(bill).Update("created_by_staff_id", 1).Error)
		order := addGuestOrderToBill(t, business, bill, "line-1")
		require.NoError(t, db.Model(order).Update("created_by", "staff:1").Error)
		return business, bill, order
	}
	t.Run("freed", func(t *testing.T) {
		business, bill, order := seed(t)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "customer left"))
		requireFreedBill(t, bill.ID, "staff:1")
		busy, err := GetBusyCounters(business.ID)
		require.NoError(t, err)
		require.Empty(t, busy)
	})
	for name, use := range map[string]func(t *testing.T, business *Business, bill *Bill){
		"another order": func(t *testing.T, business *Business, bill *Bill) { addGuestOrderToBill(t, business, bill, "line-2") },
		"a waiting cash request": func(t *testing.T, _ *Business, bill *Bill) {
			require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, Amount: 500, PaymentMethod: "cash", Status: AltPaymentStatusPending}).Error)
		},
		"money collected": func(t *testing.T, _ *Business, bill *Bill) {
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]any{"paid_amount": 200, "status": BillStatusPartial}).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			business, bill, order := seed(t)
			use(t, business, bill)
			require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "customer left"))
			require.NotEqual(t, BillStatusVoided, billNow(t, bill.ID).Status)
		})
	}
}

// The total of a delivery bill is more than its lines; the detail names the rest.
func TestBillDeliveryChargeLines(t *testing.T) {
	setupOrderTestDB(t)
	recorder := &orderListSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	business := helperBusiness(t, 0, 0)
	bill := helperBill(t, business, nil, 0)
	db.Logger = recorder
	bill.Subtotal, bill.TaxAmount, bill.ServiceFeeAmount, bill.TotalAmount = 1000, 0, 0, 1000
	fee, tip, err := BillDeliveryChargeLines(db, bill)
	require.NoError(t, err)
	require.Zero(t, fee+tip)
	require.Empty(t, recorder.statements, "a bill without extra charges costs no query")

	bill.TotalAmount = 1500
	require.NoError(t, db.Create(&DeliveryOrder{BusinessID: business.ID, BillID: bill.ID, DeliveryNumber: "D1",
		Status: DeliveryStatusPending, DeliveryFee: 300, DriverTip: 200, CreatedAt: time.Now()}).Error)
	fee, tip, err = BillDeliveryChargeLines(db, bill)
	require.NoError(t, err)
	require.EqualValues(t, 300, fee)
	require.EqualValues(t, 200, tip)
}
