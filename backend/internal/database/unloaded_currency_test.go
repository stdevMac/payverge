package database

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// Rows read without their business said USD at a yen venue.
func TestMoneyJSONOfRowsReadWithoutTheirBusiness(t *testing.T) {
	setupPaymentLedgerTestDB(t)
	biz := &Business{Name: "Ramen Co", IsActive: true, DefaultCurrency: "JPY"}
	require.NoError(t, db.Create(biz).Error)
	wire := func(v any) string {
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		return string(raw)
	}

	bill := Bill{ID: 5, BusinessID: biz.ID, Items: "[]"}
	require.NoError(t, HydrateBillSnapshotForWire(&bill))
	require.Contains(t, wire(bill), `"currency":"JPY"`)

	order := Order{ID: 6, BusinessID: biz.ID, Items: "[]", Bill: Bill{ID: 5, BusinessID: biz.ID, Items: "[]"}}
	require.NoError(t, HydrateOrderSnapshotForWire(&order))
	require.NotContains(t, wire(order), "USD")

	// A payment without its bill has no nested one, instead of a made-up bill 0.
	require.NotContains(t, wire(AlternativePayment{ID: 7, BillID: 5}), `"bill":`)
	require.NotContains(t, wire(Payment{ID: 8, BillID: 5}), `"bill":`)
	require.Contains(t, wire(AlternativePayment{ID: 7, BillID: 5, Bill: bill}), `"bill":{`)
}
