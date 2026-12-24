//go:build integration_postgres

package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The order these tests place adds 9.99 to a 40.00 bill, without tax.
const partialBillOrderCents = 999

func (v *moneyRaceVenue) partialBill(t testing.TB, paid int64) (*database.Table, *database.Bill) {
	t.Helper()
	table, bill := v.openBill(t)
	require.NoError(t, v.cash(bill.ID, paid)())
	require.Equal(t, database.BillStatusPartial, v.bill(t, bill.ID).Status)
	return table, bill
}

func (v *moneyRaceVenue) hold(t testing.TB, billID uint, cents int64) *database.BillSplitShare {
	t.Helper()
	share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
		BillID: billID, GuestSessionID: "guest", Mode: database.BillSplitModeCustom, AmountCents: cents, HoldTTL: 5 * time.Minute,
	})
	require.NoError(t, err)
	return share
}

func (v *moneyRaceVenue) settle(shareID uint) func() error {
	return func() error {
		_, _, _, err := database.SettleBillSplitShare(database.SettleBillSplitShareInput{
			ShareID: shareID, GuestSessionID: "guest", IdempotencyKey: fmt.Sprintf("settle-%d", shareID), Tender: "card",
		})
		return err
	}
}

// requestCash is the guest's "pay at the counter" for part of the bill.
func (v *moneyRaceVenue) requestCash(billID uint, cents int64, created *database.AlternativePayment) func() error {
	n := v.next()
	return func() error {
		got, _, err := database.NewAlternativePaymentService().CreatePendingRequest(&database.AlternativePayment{
			BillID: billID, ParticipantAddr: "guest", Amount: cents, PaymentMethod: database.PaymentMethodCash,
			IdempotencyKeyHash: fmt.Sprintf("%064x", n), PayloadHash: fmt.Sprintf("%064x", n),
		}, time.Now(), "", 0, nil)
		if err == nil && created != nil {
			*created = *got
		}
		return err
	}
}

func requireOrderCode(t *testing.T, err error, code string) {
	t.Helper()
	var validation *OrderValidationError
	require.ErrorAs(t, err, &validation)
	require.Equal(t, code, validation.Code)
}

func (v *moneyRaceVenue) requireTotals(t *testing.T, billID uint, status database.BillStatus, total, paid int64) {
	t.Helper()
	got := v.bill(t, billID)
	require.Equal(t, status, got.Status)
	require.EqualValues(t, total, got.TotalAmount, "total")
	require.EqualValues(t, paid, got.PaidAmount, "paid")
}

func TestGuestOrdersOnPartlyPaidBill(t *testing.T) {
	v := newMoneyRaceVenue(t)

	for name, withID := range map[string]bool{"known bill id": true, "no bill id": false} {
		t.Run(name, func(t *testing.T) {
			table, bill := v.openBill(t)
			_, _, err := database.CreateConfirmedAlternativePayment(&database.AlternativePayment{
				BillID: bill.ID, ParticipantAddr: "counter", Amount: 1500, TipAmountCents: 200,
				PaymentMethod: database.PaymentMethodCash, IdempotencyKey: fmt.Sprintf("tip-%d", bill.ID),
			}, nil)
			require.NoError(t, err)
			before := v.bill(t, bill.ID)
			require.Equal(t, database.BillStatusPartial, before.Status)
			require.EqualValues(t, 200, before.TipAmount)

			var id *uint
			if withID {
				id = &bill.ID
			}
			require.NoError(t, v.checkout(table, id)())

			v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 1500)
			require.EqualValues(t, 200, v.bill(t, bill.ID).TipAmount)
			var bills int64
			require.NoError(t, v.db.Model(&database.Bill{}).Where("table_id = ?", table.ID).Count(&bills).Error)
			require.EqualValues(t, 1, bills, "the order must not open a second bill")

			// The old balance no longer closes the bill, the new one does.
			require.NoError(t, v.cash(bill.ID, 2500)())
			v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 4000)
			require.NoError(t, v.cash(bill.ID, partialBillOrderCents)())
			v.requireTotals(t, bill.ID, database.BillStatusPaid, 4000+partialBillOrderCents, 4000+partialBillOrderCents)
			requireNotOpen(t, v.checkout(table, &bill.ID)())
		})
	}
}

func requireNotOpen(t *testing.T, err error) {
	t.Helper()
	require.ErrorContains(t, err, "bill is not open")
}

func TestGuestOrderRacesPayments(t *testing.T) {
	v := newMoneyRaceVenue(t)

	t.Run("a part payment first", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		payErr, orderErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 1000), v.checkout(table, &bill.ID))
		require.NoError(t, payErr)
		require.NoError(t, orderErr)
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 2000)
	})
	t.Run("the last payment first", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		payErr, orderErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 3000), v.checkout(table, &bill.ID))
		require.NoError(t, payErr)
		requireNotOpen(t, orderErr)
		v.requireTotals(t, bill.ID, database.BillStatusPaid, 4000, 4000)
	})
	t.Run("the order before the last payment", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		orderErr, payErr := v.lineUp(t, "bills", bill.ID, v.checkout(table, &bill.ID), v.cash(bill.ID, 3000))
		require.NoError(t, orderErr)
		require.NoError(t, payErr)
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 4000)
	})
	t.Run("a cash request for the balance first", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		requestErr, orderErr := v.lineUp(t, "bills", bill.ID, v.requestCash(bill.ID, 3000, nil), v.checkout(table, &bill.ID))
		require.NoError(t, requestErr)
		requireOrderCode(t, orderErr, OrderErrCodeBillPaymentInProgress)
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000, 1000)
	})
	t.Run("the order before a cash request for the old balance", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		orderErr, requestErr := v.lineUp(t, "bills", bill.ID, v.checkout(table, &bill.ID), v.requestCash(bill.ID, 3000, nil))
		require.NoError(t, orderErr)
		require.NoError(t, requestErr)
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 1000)
	})
}

func TestGuestOrderWithSplitShares(t *testing.T) {
	v := newMoneyRaceVenue(t)

	t.Run("a held share keeps its amount and still settles", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		share := v.hold(t, bill.ID, 1200)
		orderErr, settleErr := v.lineUp(t, "bills", bill.ID, v.checkout(table, &bill.ID), v.settle(share.ID))
		require.NoError(t, orderErr)
		require.NoError(t, settleErr)
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 2200)
		var got database.BillSplitShare
		require.NoError(t, v.db.First(&got, share.ID).Error)
		require.Equal(t, database.BillSplitShareStatusSettled, got.Status)
		require.EqualValues(t, 1200, got.AmountCents)
	})
	t.Run("a paid share stays paid", func(t *testing.T) {
		table, bill := v.openBill(t)
		share := v.hold(t, bill.ID, 1500)
		require.NoError(t, v.settle(share.ID)())
		require.NoError(t, v.checkout(table, nil)())
		v.requireTotals(t, bill.ID, database.BillStatusPartial, 4000+partialBillOrderCents, 1500)
		var got database.BillSplitShare
		require.NoError(t, v.db.First(&got, share.ID).Error)
		require.Equal(t, database.BillSplitShareStatusSettled, got.Status)
	})
	t.Run("shares and requests that cover the balance together", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		v.hold(t, bill.ID, 1200)
		require.NoError(t, v.requestCash(bill.ID, 1799, nil)())
		require.NoError(t, v.checkout(table, &bill.ID)(), "one cent is still unclaimed")
		require.NoError(t, v.requestCash(bill.ID, 1+partialBillOrderCents, nil)())
		requireOrderCode(t, v.checkout(table, &bill.ID)(), OrderErrCodeBillPaymentInProgress)
	})
	t.Run("a card payment for a held share counts once", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		share := v.hold(t, bill.ID, 1500)
		require.NoError(t, v.db.Create(&database.AlternativePayment{
			BillID: bill.ID, ParticipantAddr: "pi_1", ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", share.ID),
			Amount: 1500, PaymentMethod: "stripe", Status: database.AltPaymentStatusPending,
		}).Error)
		require.NoError(t, v.checkout(table, &bill.ID)(), "15.00 of 30.00 is being paid, not all of it")
	})
}

func TestGuestOrderWaitsForFullBalancePayment(t *testing.T) {
	v := newMoneyRaceVenue(t)

	for name, paid := range map[string]int64{"open bill": 0, "partly paid bill": 1000} {
		seat := func(t *testing.T) (*database.Table, *database.Bill, int64) {
			if paid == 0 {
				table, bill := v.openBill(t)
				return table, bill, 4000
			}
			table, bill := v.partialBill(t, paid)
			return table, bill, 4000 - paid
		}
		t.Run(name+", held share", func(t *testing.T) {
			table, bill, due := seat(t)
			share := v.hold(t, bill.ID, due)
			requireOrderCode(t, v.checkout(table, &bill.ID)(), OrderErrCodeBillPaymentInProgress)
			requireOrderCode(t, v.checkout(table, nil)(), OrderErrCodeBillPaymentInProgress)
			var orders int64
			require.NoError(t, v.db.Model(&database.Order{}).Where("bill_id = ?", bill.ID).Count(&orders).Error)
			require.Zero(t, orders)

			require.NoError(t, v.db.Model(&database.BillSplitShare{}).Where("id = ?", share.ID).
				Update("hold_expires_at", time.Now().Add(-time.Second)).Error)
			require.NoError(t, v.checkout(table, &bill.ID)(), "an expired hold no longer blocks orders")
		})
		t.Run(name+", share payment left open", func(t *testing.T) {
			table, bill, due := seat(t)
			share := v.hold(t, bill.ID, due)
			extend := func(at time.Time) {
				held, err := database.ExtendBillSplitShareHoldForGuest(share.ID, bill.ID, share.GuestSessionID, at, 30*time.Minute)
				require.NoError(t, err)
				require.True(t, held.HoldExpiresAt.After(time.Now().Add(20*time.Minute)), "the hold itself stays")
			}
			extend(time.Now().Add(-6 * time.Minute))
			require.NoError(t, v.checkout(table, &bill.ID)(), "a share payment the guest walked away from must not block the table")

			table, bill, due = seat(t)
			share = v.hold(t, bill.ID, due)
			extend(time.Now())
			requireOrderCode(t, v.checkout(table, &bill.ID)(), OrderErrCodeBillPaymentInProgress)
		})
		t.Run(name+", cash request turned down", func(t *testing.T) {
			table, bill, due := seat(t)
			var request database.AlternativePayment
			require.NoError(t, v.requestCash(bill.ID, due, &request)())
			requireOrderCode(t, v.checkout(table, &bill.ID)(), OrderErrCodeBillPaymentInProgress)
			_, err := database.RejectPendingAlternativePayment(bill.ID, request.ID, "staff", "changed their mind", time.Now())
			require.NoError(t, err)
			require.NoError(t, v.checkout(table, &bill.ID)())
		})
		t.Run(name+", card checkout left open", func(t *testing.T) {
			table, bill, due := seat(t)
			tracker := database.AlternativePayment{
				BillID: bill.ID, ParticipantAddr: fmt.Sprintf("pi_%d", bill.ID), ParticipantName: "stripe",
				Amount: due + 300, BillAmountCents: due, TipAmountCents: 300, PaymentMethod: "stripe", Status: database.AltPaymentStatusPending,
			}
			require.NoError(t, v.db.Create(&tracker).Error)
			requireOrderCode(t, v.checkout(table, &bill.ID)(), OrderErrCodeBillPaymentInProgress)
			require.NoError(t, v.db.Model(&tracker).Update("created_at", time.Now().Add(-6*time.Minute)).Error)
			require.NoError(t, v.checkout(table, &bill.ID)(), "a checkout the guest walked away from must not block the table")
		})
		t.Run(name+", card checkout whose tip reaches the balance", func(t *testing.T) {
			table, bill, due := seat(t)
			require.NoError(t, v.db.Create(&database.AlternativePayment{
				BillID: bill.ID, ParticipantAddr: fmt.Sprintf("pi_%d", bill.ID), ParticipantName: "stripe",
				Amount: due, BillAmountCents: due - 300, TipAmountCents: 300, PaymentMethod: "stripe", Status: database.AltPaymentStatusPending,
			}).Error)
			require.NoError(t, v.checkout(table, &bill.ID)())
		})
	}

	t.Run("a repeated request still gets its order", func(t *testing.T) {
		table, bill := v.partialBill(t, 1000)
		input := checkoutInput(table.TableCode, "placed-before-payment")
		input.BillID = &bill.ID
		first, err := NewGuestCheckoutService(v.db).Checkout(context.Background(), input)
		require.NoError(t, err)
		v.hold(t, bill.ID, 3000+partialBillOrderCents)
		again, err := NewGuestCheckoutService(v.db).Checkout(context.Background(), input)
		require.NoError(t, err)
		require.True(t, again.Replay)
		require.Equal(t, first.Order.ID, again.Order.ID)
	})
}

// BenchmarkGuestCheckoutOnBill orders onto a bill that already exists, each
// time on a fresh one. "open" also runs on code that refuses partial bills.
func BenchmarkGuestCheckoutOnBill(b *testing.B) {
	v := newMoneyRaceVenue(b)
	for _, status := range []string{"open", "partial"} {
		b.Run(status, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				table, bill := v.openBill(b)
				if status == "partial" {
					if err := v.cash(bill.ID, 1000)(); err != nil {
						b.Fatal(err)
					}
				}
				order := v.checkout(table, &bill.ID)
				b.StartTimer()
				if err := order(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
