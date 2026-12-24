package database

import (
	"fmt"
	"math/big"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var partialSettlementNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func holdItemsForTest(t testing.TB, billID uint, guest string, itemIDs []string, fractions map[string]string) *BillSplitShare {
	t.Helper()
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID:           billID,
		GuestSessionID:   guest,
		Mode:             BillSplitModeItems,
		ClaimedItemIDs:   itemIDs,
		ClaimedFractions: fractions,
		IdempotencyKey:   "hold-" + guest,
		HoldTTL:          5 * time.Minute,
		Now:              partialSettlementNow,
	})
	require.NoError(t, err)
	return share
}

func settleShareForTest(t testing.TB, share *BillSplitShare) *Bill {
	t.Helper()
	_, bill, applied, err := SettleBillSplitShare(SettleBillSplitShareInput{
		ShareID:        share.ID,
		GuestSessionID: share.GuestSessionID,
		IdempotencyKey: fmt.Sprintf("settle-%d", share.ID),
		Tender:         "crypto",
		TxHash:         fmt.Sprintf("0xsettle-%d", share.ID),
		PayerAddr:      share.GuestSessionID,
		Now:            partialSettlementNow.Add(time.Minute),
	})
	require.NoError(t, err)
	require.True(t, applied)
	return bill
}

func TestHoldBillSplitShareItems_SecondPayerOwesFullPriceAfterFirstSettles(t *testing.T) {
	db := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBillWithItems(t, db, "split-items-second-payer", 10000, 0, 0, []BillItem{
		{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
		{ID: "b", Name: "B", Price: 50, Quantity: 1, Subtotal: 50},
	})

	first := holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil)
	require.Equal(t, int64(5000), first.AmountCents)
	settleShareForTest(t, first)

	second := holdItemsForTest(t, bill.ID, "guest-b", []string{"b"}, nil)
	require.Equal(t, int64(5000), second.AmountCents, "the first guest's payment must not discount the second guest's items")
	require.Equal(t, BillStatusPaid, settleShareForTest(t, second).Status)
}

func TestHoldBillSplitShareItems_SequentialSettlementsSumToTotal(t *testing.T) {
	db := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBillWithItems(t, db, "split-items-sequential", 9998, 875, 1001, []BillItem{
		{ID: "a", Name: "A", Price: 33.33, Quantity: 1, Subtotal: 33.33},
		{ID: "b", Name: "B", Price: 21.17, Quantity: 1, Subtotal: 21.17},
		{ID: "c", Name: "C", Price: 45.48, Quantity: 1, Subtotal: 45.48},
	})

	var paid int64
	var last *Bill
	for _, id := range []string{"a", "b", "c"} {
		share := holdItemsForTest(t, bill.ID, "guest-"+id, []string{id}, nil)
		paid += share.AmountCents
		last = settleShareForTest(t, share)
	}
	require.Equal(t, int64(11874), paid)
	require.Equal(t, BillStatusPaid, last.Status)
}

func TestHoldBillSplitShareItems_CustomPaymentReducesEveryItemPayer(t *testing.T) {
	db := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBillWithItems(t, db, "split-items-after-custom", 10000, 0, 0, []BillItem{
		{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
		{ID: "b", Name: "B", Price: 50, Quantity: 1, Subtotal: 50},
	})
	custom, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID: bill.ID, GuestSessionID: "guest-custom", Mode: BillSplitModeCustom,
		AmountCents: 2000, HoldTTL: 5 * time.Minute, Now: partialSettlementNow,
	})
	require.NoError(t, err)
	settleShareForTest(t, custom)

	first := holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil)
	require.Equal(t, int64(4000), first.AmountCents)
	settleShareForTest(t, first)
	second := holdItemsForTest(t, bill.ID, "guest-b", []string{"b"}, nil)
	require.Equal(t, int64(4000), second.AmountCents)
}

func TestHoldBillSplitShareItems_SettledAndHeldSharesBothLeaveThePool(t *testing.T) {
	db := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBillWithItems(t, db, "split-items-settled-held", 10000, 0, 0, []BillItem{
		{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
		{ID: "b", Name: "B", Price: 30, Quantity: 1, Subtotal: 30},
		{ID: "c", Name: "C", Price: 20, Quantity: 1, Subtotal: 20},
	})
	settleShareForTest(t, holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil))
	require.Equal(t, int64(3000), holdItemsForTest(t, bill.ID, "guest-b", []string{"b"}, nil).AmountCents)
	require.Equal(t, int64(2000), holdItemsForTest(t, bill.ID, "guest-c", []string{"c"}, nil).AmountCents)
}

func TestHoldBillSplitShareItems_ReplayReturnsTheSameHold(t *testing.T) {
	db := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBillWithItems(t, db, "split-items-replay", 10000, 0, 0, []BillItem{
		{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
		{ID: "b", Name: "B", Price: 49.99, Quantity: 1, Subtotal: 49.99},
		{ID: "c", Name: "C", Price: 0.01, Quantity: 1, Subtotal: 0.01},
	})
	settleShareForTest(t, holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil))

	fraction := map[string]string{"b": "1/2"}
	first := holdItemsForTest(t, bill.ID, "guest-half", []string{"b"}, fraction)
	replay := holdItemsForTest(t, bill.ID, "guest-half", []string{"b"}, fraction)
	require.Equal(t, first.ID, replay.ID)
	require.Equal(t, first.AmountCents, replay.AmountCents)

	whole := holdItemsForTest(t, bill.ID, "guest-whole", []string{"c"}, nil)
	require.Equal(t, whole.ID, holdItemsForTest(t, bill.ID, "guest-whole", []string{"c"}, nil).ID)

	// The same key with a different claim is still a conflict.
	_, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID: bill.ID, GuestSessionID: "guest-half", Mode: BillSplitModeItems,
		ClaimedItemIDs: []string{"b"}, ClaimedFractions: map[string]string{"b": "1/4"},
		IdempotencyKey: "hold-guest-half", HoldTTL: 5 * time.Minute, Now: partialSettlementNow,
	})
	require.ErrorIs(t, err, ErrPaymentTxHashConflict)
}

func setBillSplitCurrency(t testing.TB, db *DB, bill *Bill, currency string) {
	t.Helper()
	require.NoError(t, db.GetGorm().Model(&Business{}).Where("id = ?", bill.BusinessID).
		Update("default_currency", currency).Error)
}

func TestHoldBillSplitShareEqual_WholeUnitCurrencies(t *testing.T) {
	for _, currency := range []string{"JPY", "CLP", "COP"} {
		t.Run(currency, func(t *testing.T) {
			db := setupBillSplitTestDB(t, nil)
			bill := createBillSplitBill(t, db, "split-equal-"+currency, 100000)
			setBillSplitCurrency(t, db, bill, currency)
			got := make([]int64, 0, 3)
			for i := 0; i < 3; i++ {
				share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
					BillID: bill.ID, GuestSessionID: fmt.Sprintf("guest-%d", i), Mode: BillSplitModeEqual,
					NumPeople: 3, SharesCovered: 1, HoldTTL: 5 * time.Minute, Now: partialSettlementNow,
				})
				require.NoError(t, err)
				got = append(got, share.AmountCents)
			}
			require.Equal(t, []int64{33300, 33300, 33400}, got)
		})
	}
}

func TestHoldBillSplitShareItems_WholeUnitCurrencies(t *testing.T) {
	for _, settle := range []bool{false, true} {
		t.Run(fmt.Sprintf("settle=%v", settle), func(t *testing.T) {
			db := setupBillSplitTestDB(t, nil)
			bill := createBillSplitBillWithItems(t, db, "split-items-jpy", 100000, 0, 0, []BillItem{
				{ID: "shared", Name: "Shared", Price: 1000, Quantity: 1, Subtotal: 1000},
			})
			setBillSplitCurrency(t, db, bill, "JPY")
			var sum int64
			for i := 0; i < 3; i++ {
				share := holdItemsForTest(t, bill.ID, fmt.Sprintf("guest-%d", i), []string{"shared"}, map[string]string{"shared": "1/3"})
				require.Zero(t, share.AmountCents%100, "guest %d holds %d", i, share.AmountCents)
				sum += share.AmountCents
				if settle {
					settleShareForTest(t, share)
				}
			}
			require.Equal(t, int64(100000), sum)
		})
	}
}

// redeemLoyaltyForTest writes what a loyalty redemption writes: only the total
// goes down, subtotal, tax and service fee stay gross.
func redeemLoyaltyForTest(t testing.TB, db *DB, bill *Bill, discountCents int64) {
	t.Helper()
	bill.LoyaltyDiscountCents = discountCents
	bill.TotalAmount = NetBillTotalCents(bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount, discountCents)
	require.NoError(t, db.GetGorm().Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]interface{}{
		"loyalty_discount_cents": discountCents,
		"total_amount":           bill.TotalAmount,
	}).Error)
}

func TestHoldBillSplitShareItems_LoyaltyDiscountOnUnpaidBill(t *testing.T) {
	dishes := func() []BillItem {
		return []BillItem{
			{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
			{ID: "b", Name: "B", Price: 50, Quantity: 1, Subtotal: 50},
		}
	}
	t.Run("one guest claims everything", func(t *testing.T) {
		db := setupBillSplitTestDB(t, nil)
		bill := createBillSplitBillWithItems(t, db, "split-loyalty-all", 10000, 0, 0, dishes())
		redeemLoyaltyForTest(t, db, bill, 2000)
		share := holdItemsForTest(t, bill.ID, "guest-a", []string{"a", "b"}, nil)
		require.Equal(t, int64(8000), share.AmountCents)
		require.Equal(t, BillStatusPaid, settleShareForTest(t, share).Status)
	})
	for _, settle := range []bool{false, true} {
		t.Run(fmt.Sprintf("two guests claim one dish each, settle=%v", settle), func(t *testing.T) {
			db := setupBillSplitTestDB(t, nil)
			bill := createBillSplitBillWithItems(t, db, "split-loyalty-two", 10000, 0, 0, dishes())
			redeemLoyaltyForTest(t, db, bill, 2000)
			first := holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil)
			require.Equal(t, int64(4000), first.AmountCents)
			if settle {
				settleShareForTest(t, first)
			}
			require.Equal(t, int64(4000), holdItemsForTest(t, bill.ID, "guest-b", []string{"b"}, nil).AmountCents)
		})
	}
	t.Run("whole-unit currency", func(t *testing.T) {
		db := setupBillSplitTestDB(t, nil)
		bill := createBillSplitBillWithItems(t, db, "split-loyalty-jpy", 100000, 0, 0, []BillItem{
			{ID: "a", Name: "A", Price: 333, Quantity: 1, Subtotal: 333},
			{ID: "b", Name: "B", Price: 667, Quantity: 1, Subtotal: 667},
		})
		setBillSplitCurrency(t, db, bill, "JPY")
		redeemLoyaltyForTest(t, db, bill, 20000)
		// 800 * 333/1000 = 266.4
		require.Equal(t, int64(26600), holdItemsForTest(t, bill.ID, "guest-a", []string{"a"}, nil).AmountCents)
		require.Equal(t, int64(53400), holdItemsForTest(t, bill.ID, "guest-b", []string{"b"}, nil).AmountCents)
	})
}

type splitPropertyClaim struct {
	itemID, fraction string
	settle           bool
}

// randomSplitProperty builds a bill of 2-4 dishes, some shared in fractions,
// and the order in which guests claim every part of it.
func randomSplitProperty(rng *rand.Rand, wholeUnits bool) (items []BillItem, subtotal, tax, service int64, claims []splitPropertyClaim) {
	unit := int64(1)
	if wholeUnits {
		unit = 100
	}
	dishes := 2 + rng.Intn(3)
	for i := 0; i < dishes; i++ {
		cents := (50 + rng.Int63n(5000)) * unit
		price := float64(cents) / 100
		id := fmt.Sprintf("item-%d", i)
		items = append(items, BillItem{ID: id, Name: id, Price: price, Quantity: 1, Subtotal: price})
		subtotal += cents
		parts := 1 + rng.Intn(3)
		for p := 0; p < parts; p++ {
			fraction := "1"
			if parts > 1 {
				fraction = fmt.Sprintf("1/%d", parts)
			}
			claims = append(claims, splitPropertyClaim{id, fraction, rng.Intn(2) == 0})
		}
	}
	tax = subtotal / unit * rng.Int63n(22) / 100 * unit
	service = subtotal / unit * rng.Int63n(16) / 100 * unit
	rng.Shuffle(len(claims), func(i, j int) { claims[i], claims[j] = claims[j], claims[i] })
	return items, subtotal, tax, service, claims
}

func itemCentsForTest(items []BillItem) map[string]int64 {
	cents := make(map[string]int64, len(items))
	for _, item := range items {
		cents[item.ID] = billSplitFloatDollarsToCents(item.Subtotal)
	}
	return cents
}

// Every share of a discounted bill is what the guest panel previews: the money
// still available times selected over unclaimed dish prices.
func TestHoldBillSplitShareItems_LoyaltyDiscountMatchesPreviewProperty(t *testing.T) {
	for seed := int64(0); seed < 60; seed++ {
		currency := []string{"USD", "JPY"}[seed%2]
		t.Run(fmt.Sprintf("seed=%d %s", seed, currency), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			items, subtotal, tax, service, claims := randomSplitProperty(rng, currency == "JPY")
			cents := itemCentsForTest(items)
			db := setupBillSplitTestDB(t, nil)
			bill := createBillSplitBillWithItems(t, db, "split-loyalty-property", subtotal, tax, service, items)
			setBillSplitCurrency(t, db, bill, currency)
			gross := subtotal + tax + service
			discount := gross / 100 * (1 + rng.Int63n(50))
			if currency == "JPY" {
				discount -= discount % 100
			}
			redeemLoyaltyForTest(t, db, bill, discount)

			available := bill.TotalAmount
			unclaimed := new(big.Rat).SetInt64(subtotal)
			for i, claim := range claims {
				fraction, err := parseSplitFraction(claim.fraction)
				require.NoError(t, err)
				selected := new(big.Rat).Mul(new(big.Rat).SetInt64(cents[claim.itemID]), fraction)
				want := available
				if selected.Cmp(unclaimed) < 0 {
					exact := new(big.Rat).Mul(new(big.Rat).SetInt64(available), new(big.Rat).Quo(selected, unclaimed))
					if currency == "JPY" {
						exact.Quo(exact, big.NewRat(100, 1))
						want = 100 * new(big.Int).Quo(exact.Num(), exact.Denom()).Int64()
					} else {
						exact.Add(exact, big.NewRat(1, 2))
						want = new(big.Int).Quo(exact.Num(), exact.Denom()).Int64()
					}
				}
				share := holdItemsForTest(t, bill.ID, fmt.Sprintf("guest-%d", i), []string{claim.itemID}, map[string]string{claim.itemID: claim.fraction})
				require.Equal(t, want, share.AmountCents, "claim %d", i)
				if claim.settle {
					settleShareForTest(t, share)
				}
				available -= share.AmountCents
				unclaimed.Sub(unclaimed, selected)
			}
			require.Zero(t, available, "the shares must add up to the total")
		})
	}
}

// Without a discount the shares keep the amounts of the running-total formula
// while nothing is paid, and always add up to the total.
func TestHoldBillSplitShareItems_NoDiscountUnchangedProperty(t *testing.T) {
	for seed := int64(0); seed < 60; seed++ {
		currency := []string{"USD", "JPY"}[seed%2]
		t.Run(fmt.Sprintf("seed=%d %s", seed, currency), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			items, subtotal, tax, service, claims := randomSplitProperty(rng, currency == "JPY")
			cents := itemCentsForTest(items)
			db := setupBillSplitTestDB(t, nil)
			bill := createBillSplitBillWithItems(t, db, "split-plain-property", subtotal, tax, service, items)
			setBillSplitCurrency(t, db, bill, currency)
			settleShares := seed%4 >= 2

			claimed := map[string]*big.Rat{}
			var sum, runningBefore int64
			paid := false
			for i, claim := range claims {
				fraction, err := parseSplitFraction(claim.fraction)
				require.NoError(t, err)
				if claimed[claim.itemID] == nil {
					claimed[claim.itemID] = new(big.Rat)
				}
				claimed[claim.itemID].Add(claimed[claim.itemID], fraction)
				share := holdItemsForTest(t, bill.ID, fmt.Sprintf("guest-%d", i), []string{claim.itemID}, map[string]string{claim.itemID: claim.fraction})
				if !paid {
					var base int64
					for id, f := range claimed {
						base += prorateCentsByFraction(cents[id], f)
					}
					running := base + prorateCentsBySubtotal(tax, base, subtotal) + prorateCentsBySubtotal(service, base, subtotal)
					if currency == "JPY" && running < bill.TotalAmount {
						running -= running % 100
					}
					require.Equal(t, running-runningBefore, share.AmountCents, "claim %d", i)
					runningBefore = running
				}
				sum += share.AmountCents
				if settleShares && claim.settle {
					settleShareForTest(t, share)
					paid = true
				}
			}
			require.Equal(t, bill.TotalAmount, sum)
		})
	}
}

func BenchmarkHoldBillSplitShareItemsUnpaid(b *testing.B) {
	for _, discount := range []int64{0, 2000} {
		b.Run(fmt.Sprintf("discount=%d", discount), func(b *testing.B) {
			db := setupBillSplitTestDB(b, nil)
			bill := createBillSplitBillWithItems(b, db, "split-items-unpaid-bench", 10000, 800, 1000, []BillItem{
				{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
				{ID: "b", Name: "B", Price: 50, Quantity: 1, Subtotal: 50},
			})
			if discount > 0 {
				redeemLoyaltyForTest(b, db, bill, discount)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				share := holdItemsForTest(b, bill.ID, "guest-b", []string{"b"}, nil)
				b.StopTimer()
				require.NoError(b, db.GetGorm().Delete(&BillSplitShare{}, share.ID).Error)
				b.StartTimer()
			}
		})
	}
}

func BenchmarkHoldBillSplitShareItemsPartlyPaid(b *testing.B) {
	db := setupBillSplitTestDB(b, nil)
	bill := createBillSplitBillWithItems(b, db, "split-items-bench", 10000, 800, 1000, []BillItem{
		{ID: "a", Name: "A", Price: 50, Quantity: 1, Subtotal: 50},
		{ID: "b", Name: "B", Price: 50, Quantity: 1, Subtotal: 50},
	})
	settleShareForTest(b, holdItemsForTest(b, bill.ID, "guest-a", []string{"a"}, nil))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		share := holdItemsForTest(b, bill.ID, "guest-b", []string{"b"}, nil)
		b.StopTimer()
		require.NoError(b, db.GetGorm().Delete(&BillSplitShare{}, share.ID).Error)
		b.StartTimer()
	}
}
