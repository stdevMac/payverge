package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func setupStaffBesideQuotes(t *testing.T) *Bill {
	t.Helper()
	wrapper := setupCryptoQuoteTestDB(t)
	bill := createBillSplitBill(t, wrapper, "staff-quotes", 10000)
	return bill
}

func askForShare(bill *Bill, share *BillSplitShare) (*CryptoPaymentQuote, error) {
	in := quoteInput(bill, "0x1111111111111111111111111111111111111111", 20_000_000, time.Now())
	in.SplitShareID, in.AmountCents = share.ID, share.AmountCents
	return IssueCryptoPaymentQuote(in)
}

func openWallet(t *testing.T, bill *Bill, share *BillSplitShare) *CryptoPaymentQuote {
	t.Helper()
	quote, err := askForShare(bill, share)
	require.NoError(t, err)
	require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
	return quote
}

func shareStatus(t *testing.T, share *BillSplitShare) BillSplitShareStatus {
	t.Helper()
	var stored BillSplitShare
	require.NoError(t, db.First(&stored, share.ID).Error)
	return stored.Status
}

// Staff take cash for the share of one guest while another pays theirs in USDC.
func TestStaffPaymentForAShareIgnoresQuotesOfOthers(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	mine, other := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)
	openWallet(t, bill, other)

	_, applied, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "a"), mine.ID, nil)
	require.NoError(t, err)
	require.True(t, applied)
	_, err = askForShare(bill, other)
	require.NoError(t, err, "nothing was paused")
}

// A payment that needs reserved money leaves the share a guest is paying in USDC
// alone, when there is enough beside it.
func TestStaffPaymentKeepsTheShareBeingPaidInUSDC(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	idle, paying := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)
	request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: BillSplitAlternativePaymentParticipantAddr(paying.ID),
		Amount: 4000, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, db.Create(request).Error)
	openWallet(t, bill, paying)

	_, applied, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 6000, 0, "a"), nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, BillSplitShareStatusReleased, shareStatus(t, idle))
	require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, paying))
	require.NoError(t, db.First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusPending, request.Status, "that share can still be paid at the counter")
}

// However often a guest asks for a quote, or takes a new share, staff get their
// payment recorded once a transfer already sent can no longer settle.
func TestStaffPaymentGoesThroughHoweverOftenAGuestAsksForAQuote(t *testing.T) {
	for name, forShare := range map[string]bool{"for the share": true, "releasing the holds": false} {
		t.Run(name, func(t *testing.T) {
			bill := setupStaffBesideQuotes(t)
			share, neighbour := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)
			openWallet(t, bill, share)
			waiting, err := askForShare(bill, share)
			require.NoError(t, err)

			staffID := uint(7)
			for minute := 0; ; minute += 4 {
				require.Less(t, minute, 45, "staff never get their payment")
				if forShare {
					_, _, err = CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "a"), share.ID, &staffID)
				} else {
					_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10000, 0, "a"), &staffID)
				}
				if err == nil {
					require.GreaterOrEqual(t, minute, 32, "a transfer for the first quote may arrive for 32 minutes")
					break
				}
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
				_, err = askForShare(bill, share)
				require.ErrorIs(t, err, ErrCryptoQuotesPaused)
				require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(waiting.ID, bill.ID, true, time.Now()), ErrCryptoQuotesPaused)
				_, err = askForShare(bill, neighbour)
				require.NoError(t, err, "the others at the table can still pay in USDC")
				// The neighbour does not pay, so only the first guest is in the way.
				require.NoError(t, db.Where("split_share_id = ?", neighbour.ID).Delete(&CryptoPaymentQuote{}).Error)
				passMinutes(t, bill.ID, 4)
			}
			var pauses []BillHistoryEvent
			require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).Find(&pauses).Error)
			require.Len(t, pauses, 1)
			require.Equal(t, "staff_payment", pauses[0].Details["cause"])
		})
	}
}

// Giving the share back and taking a new one does not reset the wait for good.
func TestStaffPaymentGoesThroughWhenAGuestKeepsTakingNewShares(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	refusals := 0
	for minute := 0; ; minute += 4 {
		require.Less(t, minute, 60, "staff never get their payment")
		guest := fmt.Sprintf("g%d", minute)
		if share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: guest, Mode: BillSplitModeCustom,
			AmountCents: 1000, IdempotencyKey: guest, HoldTTL: 30 * time.Minute, Now: time.Now().UTC()}); err == nil {
			if quote, err := askForShare(bill, share); err == nil {
				require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
			}
		}
		_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10000, 0, "a"), nil)
		if err == nil {
			break
		}
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
		refusals++
		passMinutes(t, bill.ID, 4)
	}
	require.Positive(t, refusals)
}

// The transfer of a guest whose wallet was open is never met by cash for the
// same share: the hold outlasts every transfer the quote accepts.
func TestStaffPaymentWaitsAsLongAsATransferCanSettle(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	require.NoError(t, db.Model(share).Update("hold_expires_at", time.Now().UTC().Add(5*time.Minute)).Error)
	quote := openWallet(t, bill, share)

	var held BillSplitShare
	require.NoError(t, db.First(&held, share.ID).Error)
	require.NotNil(t, held.HoldExpiresAt)
	require.True(t, held.HoldExpiresAt.After(quote.ExpiresAt.Add(CryptoQuoteLateTransferGrace)))

	passMinutes(t, bill.ID, 31) // the quote is over, its grace is not
	require.NoError(t, db.Model(&CryptoPaymentQuote{}).Where("id = ?", quote.ID).Update("status", CryptoPaymentQuoteStatusExpired).Error)
	_, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "a"), share.ID, nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10000, 0, "b"), nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, share))
}

// Staff released the share between the quote and the wallet: nothing may be sent.
func TestQuoteOfAShareThatIsGone(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	quote, err := askForShare(bill, share)
	require.NoError(t, err)
	require.NotNil(t, quote.SplitShareID)
	require.NoError(t, db.Model(share).Update("status", BillSplitShareStatusReleased).Error)

	require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()), ErrCryptoQuoteUnavailable)
	_, err = askForShare(bill, share)
	require.ErrorIs(t, err, ErrSplitShareAlreadyFinal)
	other := createBillSplitBill(t, &DB{conn: db}, "staff-quotes-other", 10000)
	_, err = askForShare(other, share)
	require.ErrorIs(t, err, ErrSplitShareNotFound)
}

// A refused void still pauses the whole bill, after a pause of one share too.
func TestVoidPausesTheBillAfterASharePause(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	require.NoError(t, db.AutoMigrate(&Order{}, &CustomerBusiness{}, &OperationalAlert{}, &OperationalAlertEvent{}))
	share, neighbour := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)
	openWallet(t, bill, share)
	_, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "a"), share.ID, nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	_, err = askForShare(bill, neighbour)
	require.NoError(t, err)
	_, err = VoidBill(bill.ID, "staff:1", "guest left")
	require.ErrorIs(t, err, ErrBillVoidPaymentOnItsWay)
	_, err = askForShare(bill, neighbour)
	require.ErrorIs(t, err, ErrCryptoQuotesPaused)
}

func counterRequestForShare(t *testing.T, bill *Bill, share *BillSplitShare) *AlternativePayment {
	t.Helper()
	request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: BillSplitAlternativePaymentParticipantAddr(share.ID),
		Amount: share.AmountCents, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, db.Create(request).Error)
	return request
}

// A guest asked to pay a share at the counter and then opened the wallet for it:
// confirming the request waits for the transfer, like any payment of that share.
func TestConfirmingARequestWaitsForTheTransferOfItsShare(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	share, neighbour := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)
	request, other := counterRequestForShare(t, bill, share), counterRequestForShare(t, bill, neighbour)
	openWallet(t, bill, share)

	_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "ana@resto.test", nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	require.NoError(t, db.First(bill, bill.ID).Error)
	require.Zero(t, bill.PaidAmount)
	require.NoError(t, db.First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusPending, request.Status)
	require.Empty(t, request.ConfirmedBy)
	_, err = askForShare(bill, share)
	require.ErrorIs(t, err, ErrCryptoQuotesPaused, "asking again cannot keep staff waiting for good")
	var pause BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).First(&pause).Error)
	require.Equal(t, "ana@resto.test", pause.Actor)

	_, _, err = ConfirmPendingAlternativePayment(bill.ID, other.ID, "ana@resto.test", nil)
	require.NoError(t, err, "the share of the neighbour is not being paid online")
}

func TestConfirmingARequestWaitsForTheCardCheckoutOfItsShare(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	request := counterRequestForShare(t, bill, share)
	checkout := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "pi_1", ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", share.ID),
		Amount: 6000, BillAmountCents: 6000, PaymentMethod: "stripe", Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, db.Create(checkout).Error)

	_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	require.NoError(t, db.Model(checkout).Update("created_at", time.Now().UTC().Add(-AlternativePaymentRequestTTL-time.Minute)).Error)
	_, _, err = ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
	require.NoError(t, err, "an abandoned checkout does not hold staff up")
}
