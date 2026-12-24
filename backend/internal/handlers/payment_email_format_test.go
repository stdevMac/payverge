package handlers

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestReceiptEmailDate_ByLanguageFamily(t *testing.T) {
	ts := time.Date(2026, 7, 8, 15, 4, 0, 0, time.UTC)
	require.Equal(t, "July 8, 2026 at 3:04 PM", receiptEmailDate(ts, "en"))
	require.Equal(t, "July 8, 2026 at 3:04 PM", receiptEmailDate(ts, ""))
	require.Equal(t, "July 8, 2026 at 3:04 PM", receiptEmailDate(ts, "fr"))
	require.Equal(t, "8 de julio de 2026, 15:04", receiptEmailDate(ts, "es"))
	require.Equal(t, "8 de julio de 2026, 15:04", receiptEmailDate(ts, "es-AR"))
	require.Equal(t, "8 de julio de 2026, 15:04", receiptEmailDate(ts, "es_ar"))

	jan := time.Date(2026, 1, 2, 9, 30, 0, 0, time.UTC)
	require.Equal(t, "2 de enero de 2026, 09:30", receiptEmailDate(jan, "es"))
}

func TestReceiptEmailMoney_UsesBusinessCurrency(t *testing.T) {
	require.Equal(t, "USD 12.34", receiptEmailMoney(1234, "USD"))
	require.Equal(t, "ARS 1500.00", receiptEmailMoney(150000, "ARS"))
	require.Equal(t, "AED 99.90", receiptEmailMoney(9990, "AED"))
	// Zero-decimal currency: no fake cents (money.MajorUnitString contract).
	require.Equal(t, "JPY 1000", receiptEmailMoney(100000, "JPY"))
	// Empty currency defaults to USD.
	require.Equal(t, "USD 12.34", receiptEmailMoney(1234, ""))
}

func TestReceiptEmailItems_AddUpToTheBill(t *testing.T) {
	cheese := []database.MenuItemOption{{Name: "Extra cheese", PriceChange: 2}}
	lines := receiptEmailItems([]database.BillItem{
		{Name: "Burger", Price: 10, Quantity: 2, Options: cheese, Subtotal: 24},
		{Name: "Old burger", Price: 10, Quantity: 2, Options: cheese},
		{Name: "Combo", ItemType: "bundle", Price: 15, Quantity: 1, Subtotal: 15},
		{Name: "Pizza", ItemType: "bundle_item", Price: 12, Quantity: 1},
		{Name: "Promo", ItemType: "discount", Price: -5, Quantity: 1, Subtotal: -5},
	}, "USD")
	got := make([]string, 0, len(lines))
	for _, line := range lines {
		got = append(got, line["name"].(string)+" "+line["line_total"].(string))
	}
	require.Equal(t, []string{
		"Burger USD 24.00", "Old burger USD 24.00", "Combo USD 15.00", "Promo USD -5.00",
	}, got)
}

func TestReceiptEmailRows_AddUpToTheTotalPaid(t *testing.T) {
	db, _ := setupEmailReceiptTest(t)
	require.NoError(t, db.Migrator().DropTable(&database.DeliveryOrder{}))
	require.NoError(t, db.AutoMigrate(&database.DeliveryOrder{}))
	require.NoError(t, db.Create(&database.DeliveryOrder{
		BillID: 5, BusinessID: 9, DeliveryNumber: "D-1", DeliveryFee: 300, DriverTip: 150,
	}).Error)
	// Bill 6 is a merged check with two live deliveries and one called off before
	// the payment; bill 7 was paid before its delivery was called off.
	for i, d := range []database.DeliveryOrder{
		{BillID: 6, DeliveryFee: 300, DriverTip: 150, Status: database.DeliveryStatusPreparing},
		{BillID: 6, DeliveryFee: 200, DriverTip: 50, Status: database.DeliveryStatusPreparing},
		{BillID: 6, DeliveryFee: 900, DriverTip: 900, Status: database.DeliveryStatusCancelled},
		{BillID: 7, DeliveryFee: 300, DriverTip: 150, Status: database.DeliveryStatusCancelled},
	} {
		d.BusinessID, d.DeliveryNumber = 9, fmt.Sprintf("D-%d", i+2)
		require.NoError(t, db.Create(&d).Error)
	}
	burger := []database.BillItem{
		{Name: "Burger", Price: 10, Quantity: 2, Subtotal: 20},
		{Name: "Promo", ItemType: "discount", Price: -5, Quantity: 1, Subtotal: -5},
	}
	for name, tc := range map[string]struct {
		bill  database.Bill
		items []database.BillItem
		want  []string
		total string
	}{
		"plain bill": {
			database.Bill{ID: 1, Subtotal: 1500, TotalAmount: 1500}, burger, nil, "USD 15.00",
		},
		"dine in": {
			database.Bill{ID: 1, Subtotal: 1500, TaxAmount: 150, ServiceFeeAmount: 75, LoyaltyDiscountCents: 200, TotalAmount: 1525, TipAmount: 300}, burger,
			[]string{"tax USD 1.50", "service_fee USD 0.75", "loyalty_discount USD -2.00", "tip USD 3.00"}, "USD 18.25",
		},
		"delivery": {
			database.Bill{ID: 5, Subtotal: 1500, TaxAmount: 150, TotalAmount: 2100}, burger,
			[]string{"tax USD 1.50", "delivery_fee USD 3.00", "driver_tip USD 1.50"}, "USD 21.00",
		},
		"merged check with two deliveries": {
			database.Bill{ID: 6, Subtotal: 1500, TotalAmount: 2200}, burger,
			[]string{"delivery_fee USD 5.00", "driver_tip USD 2.00"}, "USD 22.00",
		},
		"delivery called off after the payment": {
			database.Bill{ID: 7, Subtotal: 1500, TotalAmount: 1950}, burger,
			[]string{"delivery_fee USD 3.00", "driver_tip USD 1.50"}, "USD 19.50",
		},
		"discount above the bill": {
			database.Bill{ID: 1, Subtotal: 1500, LoyaltyDiscountCents: 9000}, burger,
			[]string{"loyalty_discount USD -15.00"}, "USD 0.00",
		},
		"items not loaded": {
			database.Bill{ID: 1, Subtotal: 1500, TaxAmount: 150, TotalAmount: 1650}, nil,
			[]string{"subtotal USD 15.00", "tax USD 1.50"}, "USD 16.50",
		},
	} {
		t.Run(name, func(t *testing.T) {
			rows, total := receiptEmailRows(db, &tc.bill, tc.items, "USD")
			var got []string
			for _, row := range rows {
				if row["charge"] != nil {
					got = append(got, row["charge"].(string)+" "+row["amount"].(string))
				}
			}
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.total, total)
		})
	}
}
