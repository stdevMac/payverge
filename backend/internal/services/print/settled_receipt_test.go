package print

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A bill that was settled and closed prints its receipt; one closed unpaid
// prints the bill.
func TestPrintBill_ClosedBill(t *testing.T) {
	for name, settled := range map[string]bool{"settled": true, "unpaid": false} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			business := mustCreateBusiness(t, db)
			bill := mustCreateBill(t, db, business.ID)
			updates := map[string]any{"status": database.BillStatusClosed, "closed_at": time.Now()}
			if settled {
				updates["settled_at"], updates["paid_amount"] = time.Now(), 1100
			}
			require.NoError(t, db.Model(bill).Updates(updates).Error)

			_, html, err := NewService(db).PrintBill(context.Background(), EnqueueParams{
				BusinessID: business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: bill.ID, Language: "en",
			}, true)
			require.NoError(t, err)
			if settled {
				require.Contains(t, html, "RECEIPT")
				require.Contains(t, html, "*** PAID ***")
			} else {
				require.Contains(t, html, "PRE-BILL")
			}
		})
	}
}

// The receipt of a refunded bill tells what went back and is not marked as paid.
func TestReceiptOfARefundedBill(t *testing.T) {
	for name, tc := range map[string]struct {
		refunded, left int64
		has, hasNot    []string
	}{
		"in full": {1100, 0,
			[]string{"Reembolsado", "11.00", "Pagado tras el reembolso", "*** REEMBOLSADO ***"},
			[]string{"PAGADO", "Total pagado", "Método"}},
		"in part": {400, 700,
			[]string{"Reembolsado", "4.00", "7.00", "*** REEMBOLSADO EN PARTE ***", "Efectivo"},
			[]string{"PAGADO", "Total pagado"}},
		"not": {0, 1100,
			[]string{"Total pagado", "*** PAGADO ***", "Efectivo"},
			[]string{"eembols", "REEMBOLS"}},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			business := mustCreateBusiness(t, db)
			bill := mustCreateBill(t, db, business.ID)
			now := time.Now()
			require.NoError(t, db.Model(bill).Updates(map[string]any{
				"status": database.BillStatusPaid, "closed_at": now, "settled_at": now, "paid_amount": tc.left,
			}).Error)
			for status, amount := range map[database.AlternativePaymentStatus]int64{
				database.AltPaymentStatusRefunded: tc.refunded, database.AltPaymentStatusConfirmed: tc.left,
			} {
				if amount > 0 {
					require.NoError(t, db.Create(&database.AlternativePayment{
						BillID: bill.ID, PaymentMethod: "cash", Status: status, Amount: amount, ConfirmedAt: &now,
					}).Error)
				}
			}
			for _, lang := range []string{"es", "es-AR"} {
				_, html, err := NewService(db).PrintBill(context.Background(), EnqueueParams{
					BusinessID: business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: bill.ID, Language: lang,
				}, true)
				require.NoError(t, err)
				for _, text := range tc.has {
					require.Contains(t, html, text)
				}
				for _, text := range tc.hasNot {
					require.NotContains(t, html, text)
				}
			}
		})
	}
}

// Money that a provider took back, or that a dispute took, is not "PAID" either.
func TestReceiptOfABillTakenBackAtTheProvider(t *testing.T) {
	for name, payment := range map[string]database.Payment{
		"reversed in full":                           {Status: database.PaymentStatusReversed, Amount: 1100},
		"lost in a dispute":                          {Status: database.PaymentStatusReversed, ProviderDisputedCents: 1100},
		"in part at the provider, the rest by staff": {Status: database.PaymentStatusRefunded, Amount: 700, ProviderRefundedCents: 400},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			business := mustCreateBusiness(t, db)
			bill := mustCreateBill(t, db, business.ID)
			now := time.Now()
			require.NoError(t, db.Model(bill).Updates(map[string]any{
				"status": database.BillStatusPaid, "closed_at": now, "settled_at": now, "paid_amount": 0,
			}).Error)
			payment.BillID, payment.TxHash, payment.PaymentMethod = bill.ID, "plugin_back", "stripe"
			require.NoError(t, db.Create(&payment).Error)
			_, html, err := NewService(db).PrintBill(context.Background(), EnqueueParams{
				BusinessID: business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: bill.ID, Language: "en",
			}, true)
			require.NoError(t, err)
			require.Contains(t, html, "11.00")
			require.Contains(t, html, "*** REFUNDED ***")
			require.NotContains(t, html, "PAID ***")
		})
	}
}

// A bill paid with more than one method lists each with what it paid. A provider
// checkout has a payment and an attempt, and is one tender.
func TestReceiptListsEachPaymentMethod(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)
	now := time.Now()
	require.NoError(t, db.Model(bill).Updates(map[string]any{
		"status": database.BillStatusPaid, "closed_at": now, "settled_at": now, "paid_amount": 3540, "tip_amount": 160,
	}).Error)
	at := func(minutes int) *time.Time { v := now.Add(time.Duration(minutes) * time.Minute); return &v }
	for _, alt := range []database.AlternativePayment{
		{PaymentMethod: "cash", Amount: 1000, BillAmountCents: 1000, TipAmountCents: 100, ConfirmedAt: at(-9)},
		{PaymentMethod: "cash", Amount: 500, BillAmountCents: 500, TipAmountCents: 60, ConfirmedAt: at(-8)},
		{PaymentMethod: "stripe", ParticipantAddr: "pi_1", Amount: 2040, ConfirmedAt: at(-1)},
	} {
		alt.BillID, alt.Status = bill.ID, database.AltPaymentStatusConfirmed
		require.NoError(t, db.Create(&alt).Error)
	}
	require.NoError(t, db.Create(&database.Payment{
		BillID: bill.ID, PayerAddr: "plugin", PaymentMethod: "stripe", TxHash: "plugin_pi_1", Amount: 2040,
		Status: database.PaymentStatusConfirmed, ConfirmedAt: at(-1),
	}).Error)

	_, html, err := NewService(db).PrintBill(context.Background(), EnqueueParams{
		BusinessID: business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: bill.ID, Language: "es-AR",
	}, true)
	require.NoError(t, err)
	require.Contains(t, html, `<span class="item-name">Efectivo</span><span class="amount">16.60</span>`)
	require.Contains(t, html, `<span class="item-name">Tarjeta (Stripe)</span><span class="amount">20.40</span>`)
	require.Contains(t, html, `<span class="amount">37.00</span>`)
	require.Contains(t, html, "plugin_pi_1")
	require.NotContains(t, html, "Método", "no single method paid it")
}

// The cents Mercado Pago cannot charge are a row of their own, whose internal
// reference nobody can look up: the receipt names the payment.
func TestReceiptNamesTheMercadoPagoPaymentBesideItsRounding(t *testing.T) {
	for name, roundingAfter := range map[string]time.Duration{"rounding last": time.Second, "rounding first": -time.Second} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			business := mustCreateBusiness(t, db)
			bill := mustCreateBill(t, db, business.ID)
			now := time.Now()
			require.NoError(t, db.Model(bill).Updates(map[string]any{
				"status": database.BillStatusPaid, "closed_at": now, "settled_at": now, "paid_amount": 3540,
			}).Error)
			rounded := now.Add(roundingAfter)
			for _, payment := range []database.Payment{
				{PaymentMethod: "mercadopago", TxHash: "plugin_1234567890", Amount: 3500, ConfirmedAt: &now},
				{PaymentMethod: database.PaymentMethodMercadoPagoRounding, TxHash: database.MercadoPagoRoundingReference("1234567890"), Amount: 40, ConfirmedAt: &rounded},
			} {
				payment.BillID, payment.PayerAddr, payment.Status = bill.ID, "plugin", database.PaymentStatusConfirmed
				require.NoError(t, db.Create(&payment).Error)
			}
			_, html, err := NewService(db).PrintBill(context.Background(), EnqueueParams{
				BusinessID: business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: bill.ID, Language: "en",
			}, true)
			require.NoError(t, err)
			require.Contains(t, html, "35.40")
			require.Contains(t, html, "plugin_1234567890")
			require.NotContains(t, html, "mp_dust")
		})
	}
}
