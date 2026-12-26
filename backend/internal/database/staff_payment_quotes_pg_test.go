//go:build integration_postgres

package database

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	arsPerUSDC = 1483.27
	usdPerUSDC = 0.99985
)

// besideUSDC is a venue on Postgres whose guests pay in USDC while staff take
// money for the same bill.
type besideUSDC struct {
	t          *testing.T
	businessID uint
	ars        bool
	seq        int
}

func newBesideUSDC(t *testing.T, gdb *gorm.DB, currency string) *besideUSDC {
	t.Helper()
	v := &besideUSDC{t: t, businessID: seedGenesisBusiness(t, gdb, "beside-usdc-"+currency), ars: currency == "ARS"}
	require.NoError(t, gdb.Model(&Business{}).Where("id = ?", v.businessID).Update("default_currency", currency).Error)
	return v
}

// bill has not changed for ten minutes, longer than any quote below exists.
func (v *besideUSDC) bill(total int64) *Bill {
	v.t.Helper()
	v.seq++
	bill := &Bill{BusinessID: v.businessID, BillNumber: fmt.Sprintf("BU-%d-%d", v.businessID, v.seq), Status: BillStatusOpen,
		Items: "[]", Subtotal: total, TotalAmount: total}
	require.NoError(v.t, db.Create(bill).Error)
	lastChangedMinutesAgo(v.t, bill.ID)
	return bill
}

// quote opens the wallet of a guest for cents of the bill and a tip, two minutes
// ago, converted the way ConvertAmountForQuote does it.
func (v *besideUSDC) quote(bill *Bill, cents, tip int64, share *BillSplitShare) *CryptoPaymentQuote {
	v.t.Helper()
	base := (cents + tip) * 10_000
	if v.ars {
		base = int64(math.Round(float64(cents+tip) / 100.0 * (usdPerUSDC / arsPerUSDC) * 1_000_000))
	}
	in := quoteInput(bill, quoteTestWallet, base, time.Now().Add(-2*time.Minute))
	in.AmountCents, in.TipCents = cents, tip
	if share != nil {
		in.SplitShareID = share.ID
	}
	quote, err := IssueCryptoPaymentQuote(in)
	require.NoError(v.t, err)
	require.NoError(v.t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
	return quote
}

// arrive settles the transfer of a quote.
func (v *besideUSDC) arrive(bill *Bill, quote *CryptoPaymentQuote, cents, tip int64) error {
	v.t.Helper()
	_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "0xguest", Amount: cents, TipAmount: tip,
		TxHash: fmt.Sprintf("0x%064x", quote.ID), Status: PaymentStatusConfirmed, PaymentMethod: "usdc_payment",
		CryptoQuoteID: quote.ID, CryptoQuoteExactMicrounits: quote.ExactMicrounits}, nil)
	return err
}

func (v *besideUSDC) paid(bill *Bill) int64 {
	v.t.Helper()
	var stored Bill
	require.NoError(v.t, db.First(&stored, bill.ID).Error)
	return stored.PaidAmount
}

// waysToTakeCash are the three ways staff record money for no share.
var waysToTakeCash = map[string]func(t *testing.T, bill *Bill, cents int64) error{
	"recorded by staff": func(_ *testing.T, bill *Bill, cents int64) error {
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, cents, 0, "a"), nil)
		return err
	},
	"recorded by staff who may free shares": func(_ *testing.T, bill *Bill, cents int64) error {
		_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, cents, 0, "a"), nil)
		return err
	},
	"asked for by a guest": func(t *testing.T, bill *Bill, cents int64) error {
		_, _, err := ConfirmPendingAlternativePayment(bill.ID, counterRequest(t, bill, cents).ID, "owner", nil)
		return err
	},
}

func besideUSDCDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gdb := startGenesisPostgres(t).DB
	prev := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(prev) })
	rates := NewCurrencyService(gdb)
	require.NoError(t, rates.RecordRateObservation("USDC", "ARS", arsPerUSDC, "coinbase", time.Now().Add(-5*time.Minute)))
	require.NoError(t, rates.RecordRateObservation("USDC", "USD", usdPerUSDC, "coinbase", time.Now().Add(-5*time.Minute)))
	// Newer than the quotes, so not the rates they were made with.
	require.NoError(t, rates.RecordRateObservation("USDC", "ARS", arsPerUSDC*1.1, "coinbase", time.Now().Add(-time.Minute)))
	return gdb
}

// Cash is taken beside a USDC payment exactly when the bill takes both, cent for
// cent and without the tip, and the transfer then always settles.
func TestCashBesideAUSDCPayment_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	for _, currency := range []string{"USD", "ARS"} {
		v := newBesideUSDC(t, gdb, currency)
		for _, tc := range []struct {
			name              string
			quoted, tip, cash int64
			fits              bool
		}{
			{"whole bill, all in cash", 9_800_000, 0, 9_800_000, false},
			{"whole bill, part in cash", 9_800_000, 0, 5_000_000, false},
			{"whole bill, one cent in cash", 9_800_000, 0, 1, false},
			{"part of the bill, both fit", 3_000_000, 0, 5_000_000, true},
			{"part of the bill, exact fit", 4_000_000, 0, 5_800_000, true},
			{"part of the bill, one cent too many", 4_000_001, 0, 5_800_000, false},
			{"exact fit with a tip", 4_000_000, 400_000, 5_800_000, true},
			{"one cent too many with a tip", 4_000_000, 400_000, 5_800_001, false},
		} {
			for way, take := range waysToTakeCash {
				t.Run(currency+"/"+tc.name+"/"+way, func(t *testing.T) {
					bill := v.bill(9_800_000)
					quote := v.quote(bill, tc.quoted, tc.tip, nil)
					err := take(t, bill, tc.cash)
					want := tc.quoted
					if tc.fits {
						require.NoError(t, err)
						want += tc.cash
					} else {
						require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
						require.Zero(t, v.paid(bill))
					}
					require.NoError(t, v.arrive(bill, quote, tc.quoted, tc.tip))
					require.Equal(t, want, v.paid(bill))
				})
			}
		}
	}
}

// A quote from before the upgrade has no tip: it counts with all it is worth.
func TestCashBesideAnOlderQuote_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	for _, currency := range []string{"USD", "ARS"} {
		v := newBesideUSDC(t, gdb, currency)
		for way, take := range waysToTakeCash {
			t.Run(currency+"/"+way, func(t *testing.T) {
				open := func(quoted, tip int64) *Bill {
					bill := v.bill(9_800_000)
					quote := v.quote(bill, quoted, tip, nil)
					require.NoError(t, gdb.Model(quote).Update("tip_cents", nil).Error)
					return bill
				}
				require.ErrorIs(t, take(t, open(9_800_000, 0), 5_000_000), ErrOnlineCheckoutInProgress)
				require.ErrorIs(t, take(t, open(4_000_000, 400_000), 5_800_000), ErrOnlineCheckoutInProgress, "it may all be bill")
				require.NoError(t, take(t, open(4_000_000, 0), 5_800_000))
			})
		}
	}
}

// Shares beside a USDC payment that is for none.
func TestCashAndSharesBesideAUSDCPayment_Postgres(t *testing.T) {
	v := newBesideUSDC(t, besideUSDCDatabase(t), "USD")

	t.Run("cash for a share", func(t *testing.T) {
		for quoted, fits := range map[int64]bool{4000: true, 4001: false} {
			bill := v.bill(10000)
			quote := v.quote(bill, quoted, 500, nil)
			share := holdTestShare(t, bill.ID, "g1", 6000)
			_, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "a"), share.ID, nil)
			if !fits {
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
				require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, share))
				continue
			}
			require.NoError(t, err)
			require.NoError(t, v.arrive(bill, quote, quoted, 500))
			require.EqualValues(t, 10000, v.paid(bill))
		}
	})
	t.Run("an idle share is freed when both fit without it", func(t *testing.T) {
		for quoted, fits := range map[int64]bool{4000: true, 4001: false} {
			bill := v.bill(10000)
			quote := v.quote(bill, quoted, 500, nil)
			idle := holdTestShare(t, bill.ID, "g1", 5999)
			_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 6000, 0, "a"), nil)
			if !fits {
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
				require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, idle), "a refusal frees nothing")
				continue
			}
			require.NoError(t, err)
			require.Equal(t, BillSplitShareStatusReleased, shareStatus(t, idle))
			require.NoError(t, v.arrive(bill, quote, quoted, 500))
		}
	})
	t.Run("a share that is paid in USDC too", func(t *testing.T) {
		for cash, fits := range map[int64]bool{2000: true, 2001: false} {
			for way, take := range waysToTakeCash {
				bill := v.bill(10000)
				share := holdTestShare(t, bill.ID, "g1", 4000)
				ofShare := v.quote(bill, 4000, 300, share)
				quote := v.quote(bill, 4000, 500, nil)
				err := take(t, bill, cash)
				if !fits {
					require.ErrorIs(t, err, ErrOnlineCheckoutInProgress, way)
					continue
				}
				require.NoError(t, err, way)
				require.NoError(t, v.arrive(bill, quote, 4000, 500), way)
				require.NoError(t, v.arrive(bill, ofShare, 4000, 300), way)
			}
		}
	})
}

// The bill counts as it is now, not as it was when the guest asked for the quote.
func TestCashBesideAUSDCPaymentAfterTheBillChanged_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	v := newBesideUSDC(t, gdb, "USD")

	t.Run("a dish was voided", func(t *testing.T) {
		for way, take := range waysToTakeCash {
			for cash, fits := range map[int64]bool{5000: true, 5001: false} {
				bill := v.bill(10000)
				quote := v.quote(bill, 4000, 400, nil)
				require.NoError(t, gdb.Model(&Bill{}).Where("id = ?", bill.ID).Update("total_amount", 9000).Error)
				err := take(t, bill, cash)
				if fits {
					require.NoError(t, err, way)
				} else {
					require.ErrorIs(t, err, ErrOnlineCheckoutInProgress, way)
				}
				require.NoError(t, v.arrive(bill, quote, 4000, 400), way)
			}
		}
	})
	t.Run("the bill cannot be voided", func(t *testing.T) {
		bill := v.bill(10000)
		v.quote(bill, 4000, 400, nil)
		_, err := VoidBill(bill.ID, "staff:1", "guest left")
		require.ErrorIs(t, err, ErrBillVoidPaymentOnItsWay)
	})
	t.Run("another check was merged into it", func(t *testing.T) {
		require.NoError(t, gdb.Model(&Business{}).Where("id = ?", v.businessID).Updates(map[string]any{"tax_rate": 0, "service_fee_rate": 0}).Error)
		seat := func(name, itemID string, dollars float64) (*Table, *Bill) {
			table := &Table{BusinessID: v.businessID, TableCode: "usdc-" + name, Name: name, Capacity: 4, IsActive: true}
			require.NoError(t, gdb.Create(table).Error)
			bill, err := SeatWalkIn(SeatWalkInInput{BusinessID: v.businessID, TableID: table.ID, Actor: "host"})
			require.NoError(t, err)
			insertFloorItem(t, bill.ID, itemID, "Dish", dollars, dollars, 1)
			require.NoError(t, gdb.Model(&Bill{}).Where("id = ?", bill.ID).
				Updates(map[string]any{"subtotal": int64(dollars * 100), "total_amount": int64(dollars * 100)}).Error)
			lastChangedMinutesAgo(t, bill.ID)
			return table, bill
		}
		sourceTable, _ := seat("source", "11111111-1111-4111-8111-111111111111", 20)
		targetTable, target := seat("target", "22222222-2222-4222-8222-222222222222", 10)
		quote := v.quote(target, 1000, 200, nil)
		_, _, err := CreateConfirmedAlternativePayment(staffCash(target.ID, 500, 0, "before"), nil)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

		_, _, err = MergeTableChecks(MergeTablesInput{BusinessID: v.businessID, SourceTableID: sourceTable.ID, TargetTableID: targetTable.ID, Actor: "host"})
		require.NoError(t, err)
		_, _, err = CreateConfirmedAlternativePayment(staffCash(target.ID, 2001, 0, "a"), nil)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
		_, _, err = CreateConfirmedAlternativePayment(staffCash(target.ID, 2000, 0, "b"), nil)
		require.NoError(t, err)
		require.NoError(t, v.arrive(target, quote, 1000, 200))
		require.EqualValues(t, 3000, v.paid(target))
	})
}
