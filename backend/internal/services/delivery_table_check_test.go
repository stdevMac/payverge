package services

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// seedTableCheck opens a check at a new table with one dish on it.
func seedTableCheck(t *testing.T, svc *DeliveryService, businessID uint, code string, cents int64) (*database.Table, *database.Bill) {
	t.Helper()
	table := createTestTable(t, svc.db, businessID, code, 4)
	bill, err := database.SeatWalkIn(database.SeatWalkInInput{BusinessID: businessID, TableID: table.ID, Actor: "host"})
	require.NoError(t, err)
	require.NoError(t, svc.db.Exec(
		`INSERT INTO bill_items (id, bill_id, name, price, quantity, subtotal) VALUES (?,?,?,?,1,?)`,
		"dish-"+code, bill.ID, "Dish "+code, float64(cents)/100, float64(cents)/100).Error)
	require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
		Updates(map[string]interface{}{"subtotal": cents, "total_amount": cents}).Error)
	return table, bill
}

func newTableCheckTestService(t *testing.T) (*DeliveryService, uint) {
	t.Helper()
	svc, businessID := newDeliveryTestService(t)
	migrateOperationalAlerts(t, svc)
	require.NoError(t, svc.db.AutoMigrate(&database.AlternativePayment{}, &database.BillSplitShare{}))
	require.NoError(t, svc.db.Model(&database.Business{}).Where("id = ?", businessID).
		Updates(map[string]interface{}{"tax_rate": 0, "service_fee_rate": 0}).Error)
	return svc, businessID
}

func sendFromCheck(t *testing.T, svc *DeliveryService, bill *database.Bill, fee float64) *database.DeliveryOrder {
	t.Helper()
	delivery, err := svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{
		BusinessID: bill.BusinessID, BillID: bill.ID, CustomerName: "Guest", CustomerPhone: "1", DeliveryFee: fee,
	})
	require.NoError(t, err)
	return delivery
}

func loadTestBill(t *testing.T, db *gorm.DB, id uint) database.Bill {
	t.Helper()
	var bill database.Bill
	require.NoError(t, db.First(&bill, id).Error)
	return bill
}

// The guests of a table still owe their food when a delivery sent from the
// check is called off, also when that check was merged into theirs.
func TestCallingOffDeliveryKeepsMergedTableCheckOpen(t *testing.T) {
	for _, status := range []database.DeliveryStatus{database.DeliveryStatusCancelled, database.DeliveryStatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			svc, businessID := newTableCheckTestService(t)
			source, srcBill := seedTableCheck(t, svc, businessID, "A", 2000)
			target, _ := seedTableCheck(t, svc, businessID, "B", 12000)
			delivery := sendFromCheck(t, svc, srcBill, 5)
			merged, _, err := database.MergeTableChecks(database.MergeTablesInput{
				BusinessID: businessID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host",
			})
			require.NoError(t, err)
			require.EqualValues(t, 14500, merged.TotalAmount)

			require.NoError(t, svc.cancelDeliveryLinked(delivery.ID, "no driver", "staff:1", string(status), status))
			bill := loadTestBill(t, svc.db, merged.ID)
			require.Equal(t, database.BillStatusOpen, bill.Status)
			require.EqualValues(t, 14000, bill.TotalAmount)
			var event database.BillHistoryEvent
			require.NoError(t, svc.db.Where("bill_id = ? AND reason = ?", merged.ID, "Delivery called off").First(&event).Error)
			require.EqualValues(t, 14000, event.Details["total_after"])

			// Paying for the food afterwards is no reason to review a refund.
			require.NoError(t, svc.db.Model(&bill).Updates(map[string]interface{}{
				"paid_amount": 14000, "status": database.BillStatusPaid,
			}).Error)
			require.NoError(t, svc.HandleDeliveryBillPaid(bill.ID))
			require.Empty(t, findRefundReviewAlerts(t, svc, businessID))
		})
	}
}

func TestCallingOffDeliveryOfTableCheck(t *testing.T) {
	cancel := func(t *testing.T, svc *DeliveryService, delivery *database.DeliveryOrder) {
		t.Helper()
		require.NoError(t, svc.cancelDeliveryLinked(delivery.ID, "no driver", "staff:1", "cancelled", database.DeliveryStatusCancelled))
	}
	t.Run("another delivery keeps its fee", func(t *testing.T) {
		svc, businessID := newTableCheckTestService(t)
		_, bill := seedTableCheck(t, svc, businessID, "A", 2000)
		first, second := sendFromCheck(t, svc, bill, 5), sendFromCheck(t, svc, bill, 3)
		cancel(t, svc, first)
		require.EqualValues(t, 2300, loadTestBill(t, svc.db, bill.ID).TotalAmount)
		cancel(t, svc, second)
		require.EqualValues(t, 2000, loadTestBill(t, svc.db, bill.ID).TotalAmount)
	})
	t.Run("a fee that is no longer charged is not taken off", func(t *testing.T) {
		svc, businessID := newTableCheckTestService(t)
		_, bill := seedTableCheck(t, svc, businessID, "A", 2000)
		delivery := sendFromCheck(t, svc, bill, 5)
		require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("total_amount", 2000).Error)
		cancel(t, svc, delivery)
		require.EqualValues(t, 2000, loadTestBill(t, svc.db, bill.ID).TotalAmount)
	})
	t.Run("a check with nothing on it yet stays open", func(t *testing.T) {
		svc, businessID := newTableCheckTestService(t)
		_, bill := seedTableCheck(t, svc, businessID, "A", 0)
		cancel(t, svc, sendFromCheck(t, svc, bill, 0))
		require.Equal(t, database.BillStatusOpen, loadTestBill(t, svc.db, bill.ID).Status)
	})
	t.Run("a share already paid that covers the food settles it", func(t *testing.T) {
		svc, businessID := newTableCheckTestService(t)
		_, bill := seedTableCheck(t, svc, businessID, "A", 2000)
		delivery := sendFromCheck(t, svc, bill, 5)
		require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]interface{}{"paid_amount": 2000, "status": database.BillStatusPartial}).Error)
		cancel(t, svc, delivery)
		stored := loadTestBill(t, svc.db, bill.ID)
		require.EqualValues(t, 2000, stored.TotalAmount)
		require.Equal(t, database.BillStatusPaid, stored.Status)
	})
	t.Run("the check of a counter stays open", func(t *testing.T) {
		svc, businessID := newTableCheckTestService(t)
		_, bill := seedTableCheck(t, svc, businessID, "A", 2000)
		require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]interface{}{"table_id": 0, "counter_id": 7}).Error)
		cancel(t, svc, sendFromCheck(t, svc, bill, 5))
		stored := loadTestBill(t, svc.db, bill.ID)
		require.Equal(t, database.BillStatusOpen, stored.Status)
		require.EqualValues(t, 2000, stored.TotalAmount)
	})
}

// Calling off a delivery sent from a table's check asks for a refund only when
// the check holds more than the table owes without it.
func TestCallingOffDeliveryOfTableCheck_RefundReview(t *testing.T) {
	for name, tc := range map[string]struct {
		paid      int64
		status    database.BillStatus
		withOrder bool
		want      []database.OperationalAlertResourceType
	}{
		"partly paid":                       {3000, database.BillStatusPartial, false, nil},
		"food paid":                         {10000, database.BillStatusPartial, false, nil},
		"more than the food paid":           {10300, database.BillStatusPartial, false, []database.OperationalAlertResourceType{database.OperationalAlertResourceTypeDelivery}},
		"paid with the fee":                 {10500, database.BillStatusPaid, false, []database.OperationalAlertResourceType{database.OperationalAlertResourceTypeDelivery}},
		"paid, its order cancelled as well": {10500, database.BillStatusPaid, true, []database.OperationalAlertResourceType{database.OperationalAlertResourceTypeBill}},
	} {
		t.Run(name, func(t *testing.T) {
			svc, businessID := newTableCheckTestService(t)
			_, bill := seedTableCheck(t, svc, businessID, "A", 10000)
			delivery := sendFromCheck(t, svc, bill, 5)
			if tc.withOrder {
				order := database.Order{BusinessID: businessID, BillID: bill.ID, OrderNumber: "T-1", Status: database.OrderStatusPending, Items: "[]"}
				require.NoError(t, svc.db.Create(&order).Error)
				require.NoError(t, svc.db.Exec(`UPDATE bill_items SET order_id = ? WHERE bill_id = ?`, order.ID, bill.ID).Error)
				require.NoError(t, svc.db.Model(delivery).Update("order_id", order.ID).Error)
			}
			require.NoError(t, svc.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
				Updates(map[string]interface{}{"paid_amount": tc.paid, "status": tc.status}).Error)

			require.NoError(t, svc.CancelDeliveryOrder(delivery.ID, "no driver", "staff:1"))

			var got []database.OperationalAlertResourceType
			for _, alert := range findRefundReviewAlerts(t, svc, businessID) {
				got = append(got, alert.ResourceType)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// Paying a merged check starts every delivery that waits for it, and one that
// was left behind by an earlier version is picked up by the paid sweep.
func TestPayingMergedCheckStartsBothDeliveries(t *testing.T) {
	for _, viaSweep := range []bool{false, true} {
		t.Run(map[bool]string{false: "payment", true: "sweep"}[viaSweep], func(t *testing.T) {
			svc, businessID := newTableCheckTestService(t)
			source, srcBill := seedTableCheck(t, svc, businessID, "A", 2000)
			target, tgtBill := seedTableCheck(t, svc, businessID, "B", 3000)
			ids := []uint{sendFromCheck(t, svc, srcBill, 5).ID, sendFromCheck(t, svc, tgtBill, 3).ID}
			merged, _, err := database.MergeTableChecks(database.MergeTablesInput{
				BusinessID: businessID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host",
			})
			require.NoError(t, err)
			require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id IN ?", ids).
				Update("status", database.DeliveryStatusConfirmed).Error)
			require.NoError(t, svc.db.Model(merged).Updates(map[string]interface{}{
				"paid_amount": merged.TotalAmount, "status": database.BillStatusPaid,
			}).Error)

			if viaSweep {
				// 1.1.0 started only the first one.
				require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", ids[0]).
					Update("status", database.DeliveryStatusPreparing).Error)
				advanced, err := svc.ReconcilePaidDeliveries(50)
				require.NoError(t, err)
				require.Equal(t, 1, advanced)
			} else {
				require.NoError(t, svc.HandleDeliveryBillPaid(merged.ID))
			}
			var started int64
			require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).
				Where("id IN ? AND status = ?", ids, database.DeliveryStatusPreparing).Count(&started).Error)
			require.EqualValues(t, 2, started)
		})
	}
}
