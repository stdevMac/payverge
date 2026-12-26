package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Lowering the tax while a bill is part-paid used to reprice the whole bill, so
// it cost less than what guests had paid.
func TestGuestCheckoutKeepsTheRatesOfTheBill(t *testing.T) {
	ctx := context.Background()
	service, table := setupGuestCheckoutTest(t)
	require.NoError(t, service.db.AutoMigrate(&database.AlternativePayment{}, &database.BillSplitShare{}))
	setRates := func(tax, fee float64) {
		require.NoError(t, service.db.Model(&database.Business{}).Where("id = ?", table.BusinessID).
			Updates(map[string]any{"tax_rate": tax, "service_fee_rate": fee}).Error)
	}
	setRates(21, 10)
	first, err := service.Checkout(ctx, checkoutInput(table.TableCode, "rates-1"))
	require.NoError(t, err)
	require.EqualValues(t, 999+210+100, first.Bill.TotalAmount)
	require.NoError(t, service.db.Model(&database.Bill{}).Where("id = ?", first.Bill.ID).
		Updates(map[string]any{"status": database.BillStatusPartial, "paid_amount": 1300}).Error)
	setRates(0, 0)

	// The guest sees and accepts what the bill will charge.
	input := checkoutInput(table.TableCode, "rates-2")
	quoted, err := service.QuoteForTable(ctx, table.TableCode, input.Items, "")
	require.NoError(t, err)
	require.EqualValues(t, 999+210+100, quoted.Quote.FinalTotalCents)
	input.ExpectedTotalCents = &quoted.Quote.FinalTotalCents

	second, err := service.Checkout(ctx, input)
	require.NoError(t, err)
	require.Equal(t, first.Bill.ID, second.Bill.ID)
	require.EqualValues(t, 1998+420+200, second.Bill.TotalAmount)
	require.Equal(t, database.BillStatusPartial, second.Bill.Status)

	// The next bill takes the new rates.
	require.NoError(t, service.db.Model(&database.Bill{}).Where("id = ?", first.Bill.ID).Update("status", database.BillStatusClosed).Error)
	quoted, err = service.QuoteForTable(ctx, table.TableCode, input.Items, "")
	require.NoError(t, err)
	require.EqualValues(t, 999, quoted.Quote.FinalTotalCents)
	third, err := service.Checkout(ctx, checkoutInput(table.TableCode, "rates-3"))
	require.NoError(t, err)
	require.EqualValues(t, 999, third.Bill.TotalAmount)
	require.Equal(t, 0.0, *third.Bill.TaxRate)
}

func TestGuestCheckoutStoresTheTermsOfItsOffer(t *testing.T) {
	ctx := context.Background()
	service, table := setupGuestCheckoutTest(t)
	offer := &database.Offer{BusinessID: table.BusinessID, Name: "Half", DiscountType: "percentage", DiscountValue: 50, ApplicableTo: "all", IsActive: true}
	require.NoError(t, service.db.Create(offer).Error)
	result, err := service.Checkout(ctx, checkoutInput(table.TableCode, "terms-1"))
	require.NoError(t, err)

	want := database.DiscountTerms{DiscountType: "percentage", DiscountValue: 50, ApplicableTo: "all"}
	var line database.BillItem
	require.NoError(t, service.db.Where("bill_id = ? AND item_type = ?", result.Bill.ID, "discount").First(&line).Error)
	require.Equal(t, &want, line.DiscountTerms)
	require.Contains(t, result.Order.Items, `"discount_terms":{"discount_type":"percentage","discount_value":50`)
}
