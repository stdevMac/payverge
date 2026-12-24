package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestApplyBillTotals_WholeUnitCurrency(t *testing.T) {
	bill := &Bill{LoyaltyDiscountCents: 20000}
	applyBillTotals(bill, []BillItem{{ItemType: "menu_item", Subtotal: 9990}, {ItemType: "discount", Subtotal: -985}},
		&Business{TaxRate: 19, ServiceFeeRate: 10, DefaultCurrency: "CLP"})
	require.EqualValues(t, 900500, bill.Subtotal)
	require.EqualValues(t, 171100, bill.TaxAmount)       // 1710.95
	require.EqualValues(t, 90100, bill.ServiceFeeAmount) // 900.5
	require.EqualValues(t, 900500+171100+90100-20000, bill.TotalAmount)
}

func TestAdjustBillItem_WholeUnitCurrencyRoundsOfferTaxAndService(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 10, 12.5)
	require.NoError(t, db.Model(&Business{}).Where("id = ?", biz.ID).Update("default_currency", "JPY").Error)
	offer := helperOffer(t, biz.ID, "percentage", 15)
	bill := helperBill(t, biz, []BillItem{
		{ID: "00000000-0000-4000-8000-00000000a001", MenuItemID: "burger", Name: "Burger", Price: 335, Quantity: 1, Subtotal: 335, ItemType: "menu_item"},
		offerDiscountLine("00000000-0000-4000-8000-00000000d001", offer.ID, nil, 50.25),
	}, 284.75)

	updated, items, err := AdjustBillItem(bill.ID, "00000000-0000-4000-8000-00000000a001", "manager", intPtr(3), false, "")
	require.NoError(t, err)
	require.InDelta(t, -151, findBillItem(items, "00000000-0000-4000-8000-00000000d001").Subtotal, 0.0001) // 150.75
	require.EqualValues(t, 85400, updated.Subtotal)
	require.EqualValues(t, 8500, updated.TaxAmount)
	require.EqualValues(t, 10700, updated.ServiceFeeAmount)
	require.EqualValues(t, 104600, updated.TotalAmount)
}

func TestRoundOpenBillToWholeUnits(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name               string
		currency           string
		fields             map[string]interface{}
		held, pending      int64
		wantTax, wantTotal int64
	}{
		{"open bill", "JPY", nil, 0, 0, 10100, 110600},
		{"keeps loyalty, delivery and tip in the total", "COP", map[string]interface{}{"total_amount": 150550}, 0, 0, 10100, 150600},
		{"partly paid", "JPY", map[string]interface{}{"status": BillStatusPartial, "paid_amount": 50000}, 0, 0, 10100, 110600},
		{"fraction already paid", "JPY", map[string]interface{}{"status": BillStatusPartial, "paid_amount": 50025}, 0, 0, 10050, 110550},
		{"held shares leave a rest", "JPY", nil, 110500, 0, 10100, 110600},
		{"held shares cover the old total", "JPY", nil, 110550, 0, 10050, 110550},
		{"pending cash leaves a rest", "JPY", nil, 0, 50000, 10100, 110600},
		{"pending cash covers the old total", "JPY", nil, 0, 110550, 10050, 110550},
		{"paid, held and pending cover the old total", "JPY", map[string]interface{}{"status": BillStatusPartial, "paid_amount": 50000}, 30000, 30550, 10050, 110550},
		{"two-decimal currency", "USD", nil, 0, 0, 10050, 110550},
		{"paid bill", "JPY", map[string]interface{}{"status": BillStatusPaid, "paid_amount": 110550}, 0, 0, 10050, 110550},
		{"closed bill", "JPY", map[string]interface{}{"status": BillStatusClosed}, 0, 0, 10050, 110550},
		{"voided bill", "JPY", map[string]interface{}{"status": BillStatusVoided}, 0, 0, 10050, 110550},
		{"rounding down to what is paid", "JPY", map[string]interface{}{"status": BillStatusPartial, "tax_amount": 10040, "total_amount": 110540, "paid_amount": 110500}, 0, 0, 10040, 110540},
		{"held for more than the rounded total", "JPY", map[string]interface{}{"tax_amount": 10040, "total_amount": 110540}, 110540, 0, 10040, 110540},
		{"fractional subtotal", "JPY", map[string]interface{}{"subtotal": 100525, "total_amount": 110575}, 0, 0, 10050, 110575},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupBillSplitTestDB(t, nil)
			bill := createBillSplitBill(t, GetDBWrapper(), "whole", 110550)
			require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]interface{}{"subtotal": 100500, "tax_amount": 10050}).Error)
			if tc.fields != nil {
				require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Updates(tc.fields).Error)
			}
			if tc.held > 0 {
				expires := now.Add(time.Minute)
				require.NoError(t, db.Create(&BillSplitShare{BillID: bill.ID, GuestSessionID: "g", Mode: BillSplitModeCustom, AmountCents: tc.held, Status: BillSplitShareStatusHeld, HoldExpiresAt: &expires}).Error)
			}
			if tc.pending > 0 {
				require.NoError(t, db.AutoMigrate(&AlternativePayment{}))
				require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "guest", Amount: tc.pending, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: now.Add(-time.Minute)}).Error)
			}

			changed, err := RoundOpenBillToWholeUnits(bill, tc.currency, now)
			require.NoError(t, err)
			require.Equal(t, tc.wantTax == 10100, changed)

			var stored Bill
			require.NoError(t, db.First(&stored, bill.ID).Error)
			require.Equal(t, tc.wantTax, stored.TaxAmount)
			require.Equal(t, tc.wantTotal, stored.TotalAmount)
			require.Equal(t, tc.wantTotal, bill.TotalAmount)
			var events int64
			require.NoError(t, db.Model(&BillHistoryEvent{}).Where("bill_id = ?", bill.ID).Count(&events).Error)
			if tc.wantTax == 10100 {
				require.EqualValues(t, 1, events)
			} else {
				require.Zero(t, events)
			}
		})
	}
}
