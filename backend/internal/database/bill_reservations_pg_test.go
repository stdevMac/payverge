//go:build integration_postgres

package database

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/guestsession"
)

// Refusals that the people at a table may meet. Everything else fails the test,
// lock errors of the database first of all.
var expectedAtTheTable = []error{
	ErrPaymentExceedsRemaining, ErrOnlineCheckoutInProgress, ErrSplitAmountUnavailable, ErrBillNotPayable, ErrBillVoidPaymentOnItsWay,
	ErrBillCannotBeVoided, ErrCryptoQuotesPaused, ErrCryptoQuoteUnavailable, ErrCryptoQuoteLimitReached, ErrPaymentRequestAlreadyPending,
	ErrSplitShareAlreadyFinal, ErrSplitHoldExpired, ErrAlternativePaymentRequestNotPending, ErrAlternativePaymentAlreadyConfirmed,
	ErrAlternativePaymentRequestExpired,
}

// busyTable is one bill that guests and staff use all at once.
type busyTable struct {
	bill    *Bill
	service *AlternativePaymentService
	fail    func(string, ...any)
}

func (table *busyTable) ok(what string, err error) bool {
	if err != nil && !slices.ContainsFunc(expectedAtTheTable, func(known error) bool { return errors.Is(err, known) }) {
		table.fail("bill %d, %s: %v", table.bill.ID, what, err)
	}
	return err == nil
}

// sent is a transfer whose wallet was opened: it has to settle.
type sent struct {
	quote *CryptoPaymentQuote
	share *BillSplitShare
}

func (table *busyTable) settle(guest string, s sent) error {
	minedAt := time.Now()
	hash := fmt.Sprintf("0x%064x", s.quote.ID)
	if s.share != nil {
		_, _, _, err := SettleBillSplitShare(SettleBillSplitShareInput{ShareID: s.share.ID, GuestSessionID: guest, IdempotencyKey: hash,
			Tender: "crypto", TxHash: hash, PayerAddr: "0xguest", Now: time.Now().UTC(),
			CryptoQuoteID: s.quote.ID, CryptoQuoteExactMicrounits: s.quote.ExactMicrounits, CryptoTransferMinedAt: &minedAt})
		return err
	}
	return settleUSDC(table.bill, s.quote)
}

// guest does random things and returns the transfers that are still to come.
func (table *busyTable) guest(name string, rnd *rand.Rand, turns int) []sent {
	bill, payer := table.bill, guestsession.FingerprintPtr(name)
	var whole, replaced, ofShare *sent
	var share *BillSplitShare
	open := func(cents int64, share *BillSplitShare) *sent {
		in := quoteInput(bill, quoteTestWallet, cents*10_000, time.Now())
		in.AmountCents, in.PayerGuestSession = cents, payer
		if share != nil {
			in.SplitShareID = share.ID
		}
		quote, err := IssueCryptoPaymentQuote(in)
		if !table.ok("quote", err) || !table.ok("open wallet", SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now())) {
			return nil
		}
		return &sent{quote, share}
	}
	arrive := func(s **sent) {
		if *s != nil {
			if err := table.settle(name, **s); err != nil {
				table.fail("bill %d: the transfer of %s for %d was refused: %v", bill.ID, name, *(*s).quote.BillCents, err)
			}
			*s = nil
		}
	}
	for turn := range turns {
		cents := 1 + rnd.Int64N(40_000)
		switch rnd.IntN(13) {
		case 0, 1, 2: // the first try, or a retry that replaces it
			if s := open(cents, nil); s != nil {
				replaced, whole = whole, s
			}
		case 3, 4:
			if share == nil {
				held, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: name, Mode: BillSplitModeCustom,
					AmountCents: cents, IdempotencyKey: fmt.Sprintf("%s-%d", name, turn)})
				if table.ok("hold", err) {
					share = held
					if whole != nil { // the share took its place
						replaced, whole = whole, nil
					}
				}
			} else if s := open(share.AmountCents, share); s != nil {
				ofShare = s
			}
		case 5:
			if share == nil {
				continue
			}
			_, _, err := ReleaseBillSplitShare(ReleaseBillSplitShareInput{ShareID: share.ID, BillID: bill.ID, GuestSessionID: name})
			if released := table.ok("release", err); released && ofShare != nil {
				table.fail("bill %d: %s gave back a share with a transfer on its way", bill.ID, name)
			} else if released {
				share = nil
			}
		case 6:
			arrive(&whole)
		case 7:
			if ofShare != nil {
				arrive(&ofShare)
				share = nil
			}
		case 8: // no in the wallet
			for _, s := range []**sent{&whole, &ofShare} {
				if *s != nil && rnd.IntN(2) == 0 {
					table.ok("refuse", SetCryptoPaymentQuoteSubmitted((*s).quote.ID, bill.ID, false, time.Now()))
					*s = nil
				}
			}
		case 9, 10: // asks for the waiter, for a share or not
			request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: name, Amount: cents, PaymentMethod: PaymentMethodCash,
				PayerGuestSession: payer, IdempotencyKeyHash: fmt.Sprintf("%-60s%4d", name, turn), PayloadHash: fmt.Sprintf("%64d", turn)}
			if share != nil {
				request.ParticipantAddr, request.Amount = BillSplitAlternativePaymentParticipantAddr(share.ID), share.AmountCents
			}
			_, _, err := table.service.CreatePendingRequest(request, time.Now(), name, 0, nil)
			table.ok("request", err)
		case 11: // a card checkout, which gives way to the transfers of others
			if whole != nil || !table.ok("start checkout", RefuseGuestCheckout(bill.ID, cents, payer, 0, time.Now())) {
				continue
			}
			_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "plugin", Amount: cents,
				TxHash: fmt.Sprintf("plugin_%d_%s_%d", bill.ID, name, turn), Status: PaymentStatusConfirmed, PaymentMethod: "stripe",
				CheckoutGuestSession: payer}, nil)
			table.ok("checkout", err)
		case 12:
			// The guest sent the abandoned payment after all. When it settles, the
			// retry gave its room up.
			if replaced != nil && table.ok("replaced transfer", table.settle(name, *replaced)) {
				whole = nil
			}
			replaced = nil
		}
	}
	var toCome []sent
	for _, s := range []*sent{whole, ofShare} {
		if s != nil {
			toCome = append(toCome, *s)
		}
	}
	return toCome
}

// staff does random things to the bill and its payments.
func (table *busyTable) staff(name string, rnd *rand.Rand, turns int) {
	bill := table.bill
	for turn := range turns {
		cash := staffCash(bill.ID, 1+rnd.Int64N(25_000), rnd.Int64N(500), fmt.Sprintf("%s-%d", name, turn))
		var ids []uint
		switch rnd.IntN(10) {
		case 0:
			_, _, err := CreateConfirmedAlternativePayment(cash, nil)
			table.ok("cash", err)
		case 1:
			_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(cash, nil)
			table.ok("cash in place of shares", err)
		case 2, 3:
			var shares []BillSplitShare
			if db.Where("bill_id = ? AND status = ?", bill.ID, BillSplitShareStatusHeld).Limit(1).Find(&shares); len(shares) > 0 {
				cash.Amount, cash.BillAmountCents = shares[0].AmountCents, shares[0].AmountCents
				_, _, err := CreateConfirmedAlternativePaymentForShare(cash, shares[0].ID, nil)
				table.ok("cash for a share", err)
			}
		case 4, 5:
			db.Model(&AlternativePayment{}).Where("bill_id = ? AND status = ?", bill.ID, AltPaymentStatusPending).Limit(1).Pluck("id", &ids)
			for _, id := range ids {
				confirm := []func(uint, uint, string, *uint) (*AlternativePayment, *Bill, error){
					ConfirmPendingAlternativePayment, ConfirmPendingAlternativePaymentReleasingHolds}[rnd.IntN(2)]
				_, _, err := confirm(bill.ID, id, name, nil)
				table.ok("confirm", err)
			}
		case 6:
			db.Model(&AlternativePayment{}).Where("bill_id = ? AND status = ?", bill.ID, AltPaymentStatusPending).Limit(1).Pluck("id", &ids)
			for _, id := range ids {
				_, err := RejectPendingAlternativePayment(bill.ID, id, name, "", time.Now())
				table.ok("reject", err)
			}
		case 7:
			table.ok("remove a dish", addToTotal(bill, -1-rnd.Int64N(30_000)))
		case 8:
			table.ok("add a dish", addToTotal(bill, 1+rnd.Int64N(30_000)))
		case 9:
			// Refusals pause new wallets for longer than this test runs.
			if err := db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).Delete(&BillHistoryEvent{}).Error; err != nil {
				table.fail("end pause: %v", err)
			}
			if rnd.IntN(8) == 0 {
				_, err := VoidBill(bill.ID, name, "left")
				table.ok("void", err)
			}
		}
	}
}

// Many tables, each with guests and staff who act at the same moment. Every
// transfer whose wallet the server let open settles, no bill takes more than its
// total, and the database never has to break a deadlock.
func TestEveryOpenedUSDCPaymentSettles_Postgres(t *testing.T) {
	gdb := besideUSDCDatabase(t)
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	const tables, guests, turns = 96, 4, 24
	venues := []*besideUSDC{newBesideUSDC(t, gdb, "USD"), newBesideUSDC(t, gdb, "ARS")}

	var mu sync.Mutex
	var failures []string
	fail := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		failures = append(failures, fmt.Sprintf(format, args...))
	}
	bills := make([]*busyTable, tables)
	for i := range bills {
		venue := venues[i%2]
		bills[i] = &busyTable{bill: venue.bill(40_000 + int64(i)*2_500), service: NewAlternativePaymentService(), fail: fail}
	}
	var settled int
	var running sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, table := range bills {
		running.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var people sync.WaitGroup
			toCome := make([][]sent, guests)
			for g := range guests {
				people.Go(func() {
					toCome[g] = table.guest(fmt.Sprintf("guest-%d-%d", i, g), rand.New(rand.NewPCG(seed, uint64(i*100+g))), turns)
				})
			}
			for s := range 2 {
				people.Go(func() {
					table.staff(fmt.Sprintf("staff-%d", s), rand.New(rand.NewPCG(seed, uint64(i*100+50+s))), turns)
				})
			}
			people.Wait()

			var now Bill
			if err := gdb.First(&now, table.bill.ID).Error; err != nil {
				fail("reload: %v", err)
				return
			}
			reserved, err := billReservationsTx(gdb, &now, reservationsBeside{}, time.Now())
			if err != nil || reserved.opened() > now.TotalAmount-now.PaidAmount {
				fail("bill %d: %d opened, %d of %d paid: %v", now.ID, reserved.opened(), now.PaidAmount, now.TotalAmount, err)
			}
			for g, transfers := range toCome {
				for _, s := range transfers {
					if err := table.settle(fmt.Sprintf("guest-%d-%d", i, g), s); err != nil {
						fail("bill %d: a transfer of %d was refused at the end: %v", now.ID, *s.quote.BillCents, err)
					}
					mu.Lock()
					settled++
					mu.Unlock()
				}
			}
			if err := gdb.First(&now, now.ID).Error; err != nil || now.PaidAmount > now.TotalAmount {
				fail("bill %d: %d of %d paid: %v", now.ID, now.PaidAmount, now.TotalAmount, err)
			}
		})
	}
	running.Wait()
	require.Empty(t, failures)

	count := func(model any, where string, args ...any) (rows int64) {
		require.NoError(t, gdb.Model(model).Where(where, args...).Count(&rows).Error)
		return rows
	}
	t.Logf("%d transfers, %d at the end; %d other payments; %d opened; %d pauses", count(&Payment{}, "payment_method = ?", "crypto"), settled,
		count(&AlternativePayment{}, "status = ?", AltPaymentStatusConfirmed), count(&CryptoPaymentQuote{}, "submitted_at IS NOT NULL"),
		count(&BillHistoryEvent{}, "event_type = ?", BillHistoryEventCryptoPaused))
	require.Greater(t, count(&Payment{}, "payment_method = ?", "crypto"), int64(tables), "the tables have to use what they test")
	require.Greater(t, count(&AlternativePayment{}, "status = ?", AltPaymentStatusConfirmed), int64(tables))
}
