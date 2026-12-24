package services

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// setupPricedDelivery is a venue with a 20% offer on everything, a $25
// minimum, free delivery from $30 and a $5 fee.
func setupPricedDelivery(t testing.TB, db *gorm.DB) *database.Business {
	t.Helper()
	business := &database.Business{
		BusinessId: "biz_priced", OwnerAddress: "owner_priced", Name: "Priced", Timezone: "UTC",
		IsActive: true, BusinessPageEnabled: true, TaxRate: 10, ServiceFeeRate: 5, DefaultCurrency: "USD",
	}
	require.NoError(t, db.Create(business).Error)
	require.NoError(t, db.Create(&database.Menu{BusinessID: business.ID, IsActive: true, Categories: `[{"id":"m","name":"Mains","items":[
		{"id":"burger","name":"Burger","price":14,"is_available":true},
		{"id":"gone","name":"Zone minimum capacity pie","price":14,"is_available":false}]}]`}).Error)
	require.NoError(t, db.Create(&database.Offer{
		BusinessID: business.ID, Name: "Auto 20", DiscountType: "percentage", DiscountValue: 20,
		IsActive: true, ApplicableTo: "all", WeekdayMask: 127,
	}).Error)
	require.NoError(t, db.Create(&database.DeliverySettings{
		BusinessID: business.ID, DeliveryEnabled: true, InHouseDeliveryEnabled: true,
		FlatDeliveryFee: 500, FreeDeliveryMinimum: 3000, MinimumOrderAmount: 2500, EstimatedPrepTime: 20,
		DeliveryStartTime: "00:00", DeliveryEndTime: "00:00", ExternalPartnerLinks: database.JSONRawMessage(`[]`),
	}).Error)
	InvalidatePricingCache(business.ID)
	return business
}

func pricedDeliveryItems(id string, quantity int) []DeliveryCheckoutItemInput {
	return []DeliveryCheckoutItemInput{{MenuItemID: id, MenuItemName: id, Quantity: quantity, Price: 14}}
}

// An automatic offer must not push an order below the minimum or out of free
// delivery, and the quote must state exactly what checkout bills.
func TestDeliveryQuoteAndCheckoutAgreeUnderAutomaticOffer(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := setupPricedDelivery(t, db)
	svc := NewDeliveryService(db, nil)
	address := tipCheckoutRequest(0).DeliveryAddress

	for _, tc := range []struct {
		quantity      int
		pricing       DeliveryPricingDTO
		meets         bool
		fee           float64
		billCents     int64
		checkoutFails bool
	}{
		// $14 is below the $25 minimum with or without the offer.
		{1, DeliveryPricingDTO{14, 2.8, 11.2, 1.12, 0.56}, false, 5, 0, true},
		// $28 meets it although $22.40 is charged.
		{2, DeliveryPricingDTO{28, 5.6, 22.4, 2.24, 1.12}, true, 5, 3076, false},
		// $42 earns free delivery from $30.
		{3, DeliveryPricingDTO{42, 8.4, 33.6, 3.36, 1.68}, true, 0, 3864, false},
	} {
		items := pricedDeliveryItems("burger", tc.quantity)
		// A client-sent subtotal is ignored once there are items.
		quote, err := svc.QuoteDelivery(business.ID, DeliveryQuoteRequest{OrderSubtotal: 9999, DeliveryAddress: address, Items: items})
		require.NoError(t, err)
		require.NotNil(t, quote.Pricing)
		require.Equal(t, tc.pricing, *quote.Pricing)
		require.Equal(t, tc.meets, quote.MeetsMinimum)
		require.Equal(t, tc.fee, quote.DeliveryFee)

		request := tipCheckoutRequest(0)
		request.Items = items
		checkout, err := svc.GuestDeliveryCheckout(business.ID, request)
		if tc.checkoutFails {
			require.ErrorIs(t, err, ErrDeliveryValidation)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.billCents, checkout.Bill.TotalAmount)
		require.Equal(t, int64(tc.fee*100), checkout.DeliveryOrder.DeliveryFee)
		require.Contains(t, string(checkout.DeliveryOrder.QuoteMetadata), "order_subtotal")
	}

	quote, err := svc.QuoteDelivery(business.ID, DeliveryQuoteRequest{OrderSubtotal: 28, DeliveryAddress: address})
	require.NoError(t, err)
	require.Nil(t, quote.Pricing, "an address-only quote has nothing to price")
	require.True(t, quote.MeetsMinimum)
}

func TestDeliveryPricingErrorKeepsItsCode(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := setupPricedDelivery(t, db)
	svc := NewDeliveryService(db, nil)
	request := tipCheckoutRequest(0)
	request.Items = pricedDeliveryItems("gone", 2)

	_, checkoutErr := svc.GuestDeliveryCheckout(business.ID, request)
	_, quoteErr := svc.QuoteDelivery(business.ID, DeliveryQuoteRequest{DeliveryAddress: request.DeliveryAddress, Items: request.Items})
	for _, err := range []error{checkoutErr, quoteErr} {
		require.ErrorIs(t, err, ErrDeliveryValidation)
		var orderErr *OrderValidationError
		require.ErrorAs(t, err, &orderErr)
		require.Equal(t, OrderErrCodeItemUnavailable, orderErr.Code)
	}
}

func BenchmarkQuoteDeliverySQLite(b *testing.B) {
	db := setupHospitalityServiceTestDB(b)
	business := setupPricedDelivery(b, db)
	svc := NewDeliveryService(db, nil)
	b.Run("address only", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := svc.QuoteDelivery(business.ID, DeliveryQuoteRequest{OrderSubtotal: 28}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("with items", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := svc.QuoteDelivery(business.ID, DeliveryQuoteRequest{Items: pricedDeliveryItems("burger", 2)}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
