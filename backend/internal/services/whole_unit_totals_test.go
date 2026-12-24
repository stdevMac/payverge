package services

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A guest order in a whole-unit currency must produce a bill that can be paid
// online: 10% tax, 12.5% service and a 15% offer on 1,005 yen all have fractions.
func TestGuestCheckout_WholeUnitCurrencyTotalsAreChargeable(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	require.NoError(t, service.db.Model(&database.Business{}).Where("id = ?", table.BusinessID).
		Updates(map[string]any{"default_currency": "JPY", "service_fee_rate": 12.5}).Error)
	raw, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{{ID: "burger", Name: "Burger", Price: 1005, IsAvailable: true}}}})
	require.NoError(t, err)
	require.NoError(t, service.db.Model(&database.Menu{}).Where("business_id = ?", table.BusinessID).Update("categories", string(raw)).Error)
	require.NoError(t, service.db.Create(&database.Offer{BusinessID: table.BusinessID, Name: "15%", DiscountType: "percentage", DiscountValue: 15, ApplicableTo: "all", IsActive: true}).Error)
	ResetPricingCache()

	first, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "yen-1"))
	require.NoError(t, err)
	// 1005 - 151 (150.75) = 854; tax 85 (85.4); service 107 (106.75).
	assertOrderSettlement(t, first.Quote, 85400, 8500, 10700, 0, 104600)
	assert.EqualValues(t, 85400, first.Bill.Subtotal)
	assert.EqualValues(t, 8500, first.Bill.TaxAmount)
	assert.EqualValues(t, 10700, first.Bill.ServiceFeeAmount)
	assert.EqualValues(t, 104600, first.Bill.TotalAmount)

	quote, err := service.QuoteForBusiness(context.Background(), table.BusinessID, checkoutInput(table.TableCode, "q").Items, "")
	require.NoError(t, err)
	assert.Equal(t, first.Quote.FinalTotalCents, quote.Quote.FinalTotalCents, "the quote shown must be the amount billed")

	replay, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "yen-1"))
	require.NoError(t, err)
	assert.True(t, replay.Replay)
	assert.Equal(t, first.Quote.FinalTotalCents, replay.Quote.FinalTotalCents)

	second, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "yen-2"))
	require.NoError(t, err)
	assert.EqualValues(t, 170800, second.Bill.Subtotal)
	assert.EqualValues(t, 17100, second.Bill.TaxAmount) // 170.8 on the whole bill
	assert.EqualValues(t, 21400, second.Bill.ServiceFeeAmount)
	assert.EqualValues(t, 209300, second.Bill.TotalAmount)
}

func TestGuestDeliveryCheckout_WholeUnitCurrencyTotalsAreChargeable(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := seedCappedDeliveryBusiness(t, db, "yen-delivery", 0)
	require.NoError(t, db.Model(&database.Business{}).Where("id = ?", business.ID).
		Updates(map[string]any{"default_currency": "COP", "tax_rate": 8.33, "service_fee_rate": 4.5}).Error)
	ResetPricingCache()

	_, err := NewDeliveryService(db, nil).GuestDeliveryCheckout(business.ID, tipCheckoutRequest(2.5))
	require.NoError(t, err)

	var bill database.Bill
	require.NoError(t, db.Where("business_id = ?", business.ID).First(&bill).Error)
	var delivery database.DeliveryOrder
	require.NoError(t, db.Where("business_id = ?", business.ID).First(&delivery).Error)
	assert.EqualValues(t, 100, bill.TaxAmount)        // 0.9996 of 12
	assert.EqualValues(t, 100, bill.ServiceFeeAmount) // 0.54 of 12
	assert.EqualValues(t, 300, delivery.DriverTip, "the tip is part of the bill total")
	assert.Equal(t, bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount+delivery.DeliveryFee+delivery.DriverTip, bill.TotalAmount)
	assert.Zero(t, bill.TotalAmount%100)
}
