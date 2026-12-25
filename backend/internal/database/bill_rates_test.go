package database

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func setVenueTax(t *testing.T, biz *Business, rate float64) {
	t.Helper()
	require.NoError(t, db.Model(&Business{}).Where("id = ?", biz.ID).Update("tax_rate", rate).Error)
}

func TestBillKeepsItsRatesWhenTheVenueChangesThem(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 21, 10)
	bill := &Bill{BusinessID: biz.ID, Status: BillStatusOpen}
	require.NoError(t, CreateBill(bill, nil))
	require.Equal(t, 21.0, *bill.TaxRate)
	require.Equal(t, 10.0, *bill.ServiceFeeRate)
	setVenueTax(t, biz, 0)

	order := &Order{BillID: bill.ID, BusinessID: biz.ID, OrderNumber: "R-1", Status: OrderStatusPending,
		Items: `[{"id":"` + uuid.NewString() + `","menu_item_name":"Milanesa","price":100,"quantity":2,"subtotal":200}]`}
	require.NoError(t, db.Create(order).Error)
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
	require.NoError(t, db.AutoMigrate(&Payment{}))
	approved, items, err := GetBillByID(bill.ID)
	require.NoError(t, err)
	require.Equal(t, int64(26200), approved.TotalAmount)

	changed, _, err := AdjustBillItem(bill.ID, items[0].ID, "s", intPtr(1), false, "")
	require.NoError(t, err)
	require.Equal(t, int64(13100), changed.TotalAmount)

	raw, err := json.Marshal(approved)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"tax_rate":21`)
	require.Contains(t, string(raw), `"service_fee_rate":10`)
	raw, err = json.Marshal(Bill{ID: 1, PublicToken: "x"})
	require.NoError(t, err)
	require.NotContains(t, string(raw), `_rate"`)
}

// The merged check is the target's: its guests agreed to its rates.
func TestMergedBillKeepsTheRatesOfTheTarget(t *testing.T) {
	biz, source, target := setupFloorLoyaltyDB(t)
	require.NoError(t, db.First(biz, biz.ID).Error)
	open := func(table *Table) {
		require.NoError(t, db.First(biz, biz.ID).Error)
		items := []BillItem{{ID: uuid.NewString(), MenuItemID: "d", Name: "Dish", ItemType: "menu_item", Price: 100, Quantity: 1, Subtotal: 100}}
		bill := &Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: table.Name, Status: BillStatusOpen}
		bill.KeepRates(biz)
		applyBillTotals(bill, items, biz)
		require.NoError(t, CreateBill(bill, items))
	}
	setVenueTax(t, biz, 21)
	open(target)
	setVenueTax(t, biz, 5)
	open(source)

	merged, _, err := MergeTableChecks(MergeTablesInput{BusinessID: biz.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host"})
	require.NoError(t, err)
	require.Equal(t, int64(24200), merged.TotalAmount)
}

func TestRepricedBillBelowWhatIsPaidAsksForARefund(t *testing.T) {
	setupOrderTestDB(t)
	require.NoError(t, db.AutoMigrate(&OperationalAlert{}))
	biz := helperBusiness(t, 0, 0)
	bill := helperBill(t, biz, []BillItem{{Name: "Steak", Price: 100, Quantity: 1, Subtotal: 100, ItemType: "menu_item"}}, 100)
	require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"status": BillStatusPartial, "paid_amount": 12100, "settled_at": nil}).Error)
	bill.Status, bill.PaidAmount = BillStatusPartial, 12100

	require.NoError(t, SettleCoveredBillTx(db, bill))
	require.NoError(t, alertOverpaidBillTx(db, bill), "again changes nothing")
	require.Equal(t, BillStatusPaid, bill.Status)
	var alerts []OperationalAlert
	require.NoError(t, db.Find(&alerts).Error)
	require.Len(t, alerts, 1)
	require.Equal(t, OperationalAlertTypePaymentRefundReview, alerts[0].AlertType)
	require.Contains(t, string(alerts[0].Metadata), `"overpaid_cents":2100`)
	require.Contains(t, alerts[0].Body, "Refund the guest 2100¢")
}
