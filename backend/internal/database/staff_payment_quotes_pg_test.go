//go:build integration_postgres

package database

import (
	"fmt"
	"maps"
	"math"
	"slices"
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

// quote opens the wallet of a guest for cents of the bill and a tip.
func (v *besideUSDC) quote(bill *Bill, cents, tip int64, share *BillSplitShare) *CryptoPaymentQuote {
	v.t.Helper()
	quote := v.ask(bill, cents, tip, share)
	require.NoError(v.t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
	return quote
}

// ask gives a guest a quote two minutes ago, converted the way
// ConvertAmountForQuote does it. The wallet stays closed.
func (v *besideUSDC) ask(bill *Bill, cents, tip int64, share *BillSplitShare) *CryptoPaymentQuote {
	v.t.Helper()
	base := (cents + tip) * 10_000
	if v.ars {
		base = int64(math.Round(float64(cents+tip) / 100.0 * (usdPerUSDC / arsPerUSDC) * 1_000_000))
	}
	in := quoteInput(bill, quoteTestWallet, base, time.Now().Add(-2*time.Minute))
	in.AmountCents = cents
	if share != nil {
		in.SplitShareID = share.ID
	}
	quote, err := IssueCryptoPaymentQuote(in)
	require.NoError(v.t, err)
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
	"asked for by a guest": func(_ *testing.T, bill *Bill, cents int64) error {
		request, err := askCounter(bill, "", cents)
		if err == nil {
			_, _, err = ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
		}
		return err
	},
}

const askedBeforeTheQuotes = "asked for by a guest before the quotes"

// cashAt prepares cash that staff take at the end, in one of waysToTakeCash or
// for a request that waits since three minutes, longer than the quotes. Quotes
// that do not fit beside such a request are refused now, so it is written late.
func cashAt(t *testing.T, way string, bill *Bill, cents int64) func() error {
	t.Helper()
	return func() error {
		if way != askedBeforeTheQuotes {
			return waysToTakeCash[way](t, bill, cents)
		}
		request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "table", Amount: cents, BillAmountCents: cents,
			PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC().Add(-3 * time.Minute)}
		require.NoError(t, db.Create(request).Error)
		_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
		return err
	}
}

func allWaysToTakeCash() []string {
	return append(slices.Sorted(maps.Keys(waysToTakeCash)), askedBeforeTheQuotes)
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

// Several guests pay one bill in USDC. Cash that would leave no room for one of
// the transfers waits.
func TestCashBesideSeveralUSDCPayments_Postgres(t *testing.T) {
	type guest struct {
		cents, tip   int64
		share, asked bool // pays a held share; has not opened the wallet, which reserves nothing
	}
	gdb := besideUSDCDatabase(t)
	for _, currency := range []string{"USD", "ARS"} {
		v := newBesideUSDC(t, gdb, currency)
		for _, tc := range []struct {
			name   string
			guests []guest
			most   int64 // the most cash the bill takes beside them
		}{
			{"together the whole bill", []guest{{cents: 4_000_000}, {cents: 5_800_000}}, 0},
			{"together the whole bill, with tips", []guest{{cents: 4_000_000, tip: 400_000}, {cents: 5_800_000, tip: 1}}, 0},
			{"together a part", []guest{{cents: 3_000_000}, {cents: 4_000_000}}, 2_800_000},
			{"together a part, with tips", []guest{{cents: 3_000_000, tip: 300_000}, {cents: 4_000_000, tip: 1_000_000}}, 2_800_000},
			{"three", []guest{{cents: 1_234_567}, {cents: 2_000_001}, {cents: 3_333_333, tip: 77}}, 3_232_099},
			{"one beside a share", []guest{{cents: 6_000_000}, {cents: 3_000_000, share: true}}, 800_000},
			{"two beside a share", []guest{{cents: 3_000_000, tip: 5}, {cents: 3_000_000}, {cents: 2_000_000, tip: 9, share: true}}, 1_800_000},
			{"two and a share, together the whole bill", []guest{{cents: 3_000_000}, {cents: 3_000_000}, {cents: 3_800_000, share: true}}, 0},
			{"one never opened the wallet", []guest{{cents: 4_000_000}, {cents: 5_800_000, asked: true}}, 5_800_000},
			{"two never opened the wallet", []guest{{cents: 4_000_000, asked: true}, {cents: 5_800_000, asked: true}}, 9_800_000},
			{"two paid, one never opened the wallet", []guest{{cents: 3_000_000}, {cents: 3_000_000}, {cents: 3_800_000, asked: true}}, 3_800_000},
		} {
			for _, reversed := range []bool{false, true} {
				guests := slices.Clone(tc.guests)
				if reversed {
					slices.Reverse(guests)
				}
				for _, way := range allWaysToTakeCash() {
					for _, cash := range []int64{tc.most, tc.most + 1} {
						if cash == 0 {
							continue
						}
						t.Run(fmt.Sprintf("%s/%s/reversed=%t/%s/%d", currency, tc.name, reversed, way, cash), func(t *testing.T) {
							bill := v.bill(9_800_000)
							take := cashAt(t, way, bill, cash)
							quotes := make([]*CryptoPaymentQuote, len(guests))
							for i, g := range guests {
								var share *BillSplitShare
								if g.share {
									share = holdTestShare(t, bill.ID, fmt.Sprintf("g%d", i), g.cents)
								}
								if quotes[i] = v.ask(bill, g.cents, g.tip, share); !g.asked {
									require.NoError(t, SetCryptoPaymentQuoteSubmitted(quotes[i].ID, bill.ID, true, time.Now()))
								}
							}
							lastChangedMinutesAgo(t, bill.ID)

							err := take()
							var want int64
							if cash <= tc.most {
								require.NoError(t, err)
								want = cash
							} else if cash > bill.TotalAmount {
								require.ErrorIs(t, err, ErrPaymentExceedsRemaining)
							} else {
								require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
							}
							require.Equal(t, want, v.paid(bill))
							for i, g := range guests {
								if g.asked {
									continue
								}
								require.NoError(t, v.arrive(bill, quotes[i], g.cents, g.tip))
								want += g.cents
							}
							require.Equal(t, want, v.paid(bill))
						})
					}
				}
			}
		}
	}
}

// The rate changes in the second a quote is made, whose issue time is cut to the
// start of that second. The quote still counts with the cents it was made for.
func TestCashBesideAUSDCPaymentWhenTheRateJustChanged_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	v := newBesideUSDC(t, gdb, "ARS")
	second := time.Now().Truncate(time.Second).Add(-50 * time.Second)
	for i, change := range []float64{0.9993, 1.0007} {
		for _, stamped := range []time.Duration{-time.Second, 400 * time.Millisecond} { // the USD rate, before or after
			for _, way := range allWaysToTakeCash() {
				for cash, fits := range map[int64]bool{5_799_999: true, 5_800_000: true, 5_800_001: false, 5_802_000: false} {
					second = second.Add(-time.Second)
					rate := arsPerUSDC * change
					rates := NewCurrencyService(gdb)
					require.NoError(t, rates.RecordRateObservation("USDC", "ARS", arsPerUSDC, "coinbase", second.Add(-time.Second)))
					require.NoError(t, rates.RecordRateObservation("USDC", "ARS", rate, "coinbase", second.Add(400*time.Millisecond)))
					require.NoError(t, rates.RecordRateObservation("USDC", "USD", usdPerUSDC*change, "coinbase", second.Add(stamped)))
					bill := v.bill(9_800_000)
					take := cashAt(t, way, bill, cash)
					in := quoteInput(bill, quoteTestWallet, int64(math.Round(4_400_000/100.0*(usdPerUSDC*change/rate)*1_000_000)), second.Add(500*time.Millisecond))
					in.AmountCents = 4_000_000 // and a tip of 400,000
					quote, err := IssueCryptoPaymentQuote(in)
					require.NoError(t, err)
					require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
					lastChangedMinutesAgo(t, bill.ID)

					err = take()
					if fits {
						require.NoError(t, err, "%d %s %d", i, way, cash)
					} else {
						require.ErrorIs(t, err, ErrOnlineCheckoutInProgress, "%d %s %d", i, way, cash)
					}
					require.NoError(t, v.arrive(bill, quote, 4_000_000, 400_000))
				}
			}
		}
	}
}

// The bill part of a quote from before the upgrade is not known: it counts with
// all it is worth, however old the request is that the cash is for.
func TestCashBesideAnOlderQuote_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	for _, currency := range []string{"USD", "ARS"} {
		v := newBesideUSDC(t, gdb, currency)
		for _, way := range allWaysToTakeCash() {
			t.Run(currency+"/"+way, func(t *testing.T) {
				take := func(cash int64, quotes ...[2]int64) error {
					bill := v.bill(9_800_000)
					take := cashAt(t, way, bill, cash)
					for i, quoted := range slices.Backward(quotes) {
						quote := v.quote(bill, quoted[0], quoted[1], nil)
						if i == 0 {
							require.NoError(t, gdb.Model(quote).Update("bill_cents", nil).Error)
						}
					}
					return take()
				}
				require.ErrorIs(t, take(5_000_000, [2]int64{9_800_000, 0}), ErrOnlineCheckoutInProgress)
				require.ErrorIs(t, take(5_800_000, [2]int64{4_000_000, 400_000}), ErrOnlineCheckoutInProgress, "it may all be bill")
				require.NoError(t, take(5_800_000, [2]int64{4_000_000, 0}))
				require.NoError(t, take(2_800_000, [2]int64{4_000_000, 0}, [2]int64{3_000_000, 200_000}))
				require.ErrorIs(t, take(4_000_000, [2]int64{4_000_000, 400_000}, [2]int64{5_800_000, 0}), ErrOnlineCheckoutInProgress, "both fit without the cash")
				require.ErrorIs(t, take(2_900_000, [2]int64{4_000_000, 0}, [2]int64{3_000_000, 200_000}), ErrOnlineCheckoutInProgress)
			})
		}
	}
}

// Shares beside a USDC payment that is for none.
func TestCashAndSharesBesideAUSDCPayment_Postgres(t *testing.T) {
	v := newBesideUSDC(t, besideUSDCDatabase(t), "USD")
	// A bill whose reservations do not fit is one from before the upgrade.
	fullerThanAllowed := func(bill *Bill, total int64) {
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("total_amount", total).Error)
	}

	t.Run("cash for a share", func(t *testing.T) {
		for quoted, fits := range map[int64]bool{4000: true, 4001: false} {
			bill := v.bill(10001)
			quote := v.quote(bill, quoted, 500, nil)
			share := holdTestShare(t, bill.ID, "g1", 6000)
			fullerThanAllowed(bill, 10000)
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
	t.Run("an idle share is freed when two fit without it", func(t *testing.T) {
		for cash, fits := range map[int64]bool{3000: true, 3001: false} {
			bill := v.bill(10000)
			one, two := v.quote(bill, 3000, 500, nil), v.quote(bill, 4000, 0, nil)
			idle := holdTestShare(t, bill.ID, "g1", 8000)
			_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, cash, 0, "a"), nil)
			if fits {
				require.NoError(t, err)
				require.Equal(t, BillSplitShareStatusReleased, shareStatus(t, idle))
			} else {
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
				require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, idle), "a refusal frees nothing")
			}
			require.NoError(t, v.arrive(bill, two, 4000, 0))
			require.NoError(t, v.arrive(bill, one, 3000, 500))
		}
	})
	t.Run("cash for a share beside two", func(t *testing.T) {
		for held, fits := range map[int64]bool{3000: true, 3001: false} {
			bill := v.bill(10001)
			one, two := v.quote(bill, 3000, 500, nil), v.quote(bill, 4000, 0, nil)
			share := holdTestShare(t, bill.ID, "g1", held)
			fullerThanAllowed(bill, 10000)
			_, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, held, 0, "a"), share.ID, nil)
			if fits {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
			}
			require.NoError(t, v.arrive(bill, one, 3000, 500))
			require.NoError(t, v.arrive(bill, two, 4000, 0))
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
	t.Run("a dish was voided beside two", func(t *testing.T) {
		for _, way := range allWaysToTakeCash() {
			for total, most := range map[int64]int64{9000: 2000, 7001: 1, 6000: 0} { // 6000, from before the upgrade, cannot take both
				for _, cash := range []int64{most, most + 1} {
					if cash == 0 {
						continue
					}
					bill := v.bill(10000)
					take := cashAt(t, way, bill, cash)
					one, two := v.quote(bill, 3000, 0, nil), v.quote(bill, 4000, 400, nil)
					require.NoError(t, gdb.Model(&Bill{}).Where("id = ?", bill.ID).Update("total_amount", total).Error)
					lastChangedMinutesAgo(t, bill.ID)
					err := take()
					if cash == most {
						require.NoError(t, err, way)
					} else {
						require.ErrorIs(t, err, ErrOnlineCheckoutInProgress, way)
					}
					require.NoError(t, v.arrive(bill, two, 4000, 400), way)
					if total > 6000 {
						require.NoError(t, v.arrive(bill, one, 3000, 0), way)
					}
				}
			}
		}
	})
	t.Run("the bill cannot be voided", func(t *testing.T) {
		bill := v.bill(10000)
		v.quote(bill, 4000, 400, nil)
		v.quote(bill, 6000, 0, nil)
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
		quote, second := v.quote(target, 600, 200, nil), v.quote(target, 400, 0, nil)
		_, _, err := CreateConfirmedAlternativePayment(staffCash(target.ID, 400, 0, "before"), nil)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

		_, _, err = MergeTableChecks(MergeTablesInput{BusinessID: v.businessID, SourceTableID: sourceTable.ID, TargetTableID: targetTable.ID, Actor: "host"})
		require.NoError(t, err)
		_, _, err = CreateConfirmedAlternativePayment(staffCash(target.ID, 2001, 0, "a"), nil)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
		_, _, err = CreateConfirmedAlternativePayment(staffCash(target.ID, 2000, 0, "b"), nil)
		require.NoError(t, err)
		require.NoError(t, v.arrive(target, quote, 600, 200))
		require.NoError(t, v.arrive(target, second, 400, 0))
		require.EqualValues(t, 3000, v.paid(target))
	})
}
