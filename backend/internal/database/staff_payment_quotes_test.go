package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

func setupStaffBesideQuotes(t testing.TB) *Bill {
	t.Helper()
	wrapper := setupCryptoQuoteTestDB(t)
	bill := createBillSplitBill(t, wrapper, "staff-quotes", 10000)
	lastChangedMinutesAgo(t, bill.ID)
	return bill
}

// lastChangedMinutesAgo makes a bill one that nobody touched since its last
// order, as most are when a guest starts to pay.
func lastChangedMinutesAgo(t testing.TB, billID uint) {
	t.Helper()
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", billID).UpdateColumn("updated_at", time.Now().UTC().Add(-10*time.Minute)).Error)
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

// Staff try again when the first wait is over. The guest opened another share
// just before that, and that is the last one: the longest wait is twice as long.
func TestTheSecondPauseCoversTheWholeBill(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	wholeBill := func(key string) error {
		_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10_000, 0, key), nil)
		return err
	}
	openWallet(t, bill, holdTestShare(t, bill.ID, "g1", 1_000))
	require.ErrorIs(t, wholeBill("a"), ErrOnlineCheckoutInProgress)
	neighbour := holdTestShare(t, bill.ID, "g2", 1_000)
	_, err := askForShare(bill, neighbour)
	require.NoError(t, err, "one refusal pauses that share only")

	passMinutes(t, bill.ID, 34)
	openWallet(t, bill, holdTestShare(t, bill.ID, "g3", 1_000))
	require.ErrorIs(t, wholeBill("b"), ErrOnlineCheckoutInProgress)
	_, err = askForShare(bill, holdTestShare(t, bill.ID, "g4", 1_000))
	require.ErrorIs(t, err, ErrCryptoQuotesPaused)
	_, err = askUSDC(t, bill, "g5", 1_000)
	require.ErrorIs(t, err, ErrCryptoQuotesPaused)
	passMinutes(t, bill.ID, 36)
	require.NoError(t, wholeBill("c"))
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

// A card checkout that is paid after the cash is refunded, so the guest who left
// one open and went to the counter does not wait (TestLateCheckoutIsRecordedOrReturned).
func TestConfirmingARequestDoesNotWaitForTheCardCheckoutOfItsShare(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	request := counterRequestForShare(t, bill, share)
	checkout := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "pi_1", ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", share.ID),
		Amount: 6000, BillAmountCents: 6000, PaymentMethod: "stripe", Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, db.Create(checkout).Error)

	_, updated, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
	require.NoError(t, err)
	require.EqualValues(t, 6000, updated.PaidAmount)
}

// counterRequest asks to pay cents of the bill, for no share, as a guest does.
func counterRequest(t testing.TB, bill *Bill, cents int64) *AlternativePayment {
	t.Helper()
	return counterRequestOf(t, bill, "", cents)
}

func counterRequestOf(t testing.TB, bill *Bill, guest string, cents int64) *AlternativePayment {
	t.Helper()
	request, err := askCounter(bill, guest, cents)
	require.NoError(t, err)
	return request
}

func askCounter(bill *Bill, guest string, cents int64) (*AlternativePayment, error) {
	var session *string
	if guest != "" {
		session = &guest
	}
	service := &AlternativePaymentService{repo: &Repository[AlternativePayment]{db: db}}
	request, _, err := service.CreatePendingRequest(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "table", Amount: cents, PayerGuestSession: session,
		PaymentMethod: PaymentMethodCash, IdempotencyKeyHash: fmt.Sprintf("%064x", cents), PayloadHash: fmt.Sprintf("%064x", cents)}, time.Now().UTC(), guest, 0, nil)
	return request, err
}

func openWalletForBill(t testing.TB, bill *Bill, cents, tipCents int64, at time.Time) *CryptoPaymentQuote {
	t.Helper()
	in := quoteInput(bill, "0x1111111111111111111111111111111111111111", (cents+tipCents)*10_000, at)
	in.AmountCents = cents
	quote, err := IssueCryptoPaymentQuote(in)
	require.NoError(t, err)
	require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now()))
	return quote
}

// A guest sent USDC for the whole bill and then asked to pay it at the counter:
// the cash waits, because the transfer could not be recorded after it.
func TestConfirmingARequestWaitsForTheTransferOfTheWholeBill(t *testing.T) {
	bill := setupStaffBesideQuotes(t)
	openUSDC(t, bill, "g1", 10000)
	request := counterRequestOf(t, bill, "g1", 10000)

	_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "ana@resto.test", nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	require.NoError(t, db.First(bill, bill.ID).Error)
	require.Zero(t, bill.PaidAmount)
	require.NoError(t, db.First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusPending, request.Status)
	_, err = IssueCryptoPaymentQuote(quoteInput(bill, "0x1111111111111111111111111111111111111111", 100_000_000, time.Now()))
	require.ErrorIs(t, err, ErrCryptoQuotesPaused, "asking again cannot keep staff waiting for good")
	var pause BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).First(&pause).Error)
	require.Equal(t, "ana@resto.test", pause.Actor)

	passMinutes(t, bill.ID, 36) // no transfer can settle the quote any more
	_, updated, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "ana@resto.test", nil)
	require.NoError(t, err)
	require.EqualValues(t, 10000, updated.PaidAmount)
}

// The request waits only for a transfer that would not fit after it.
func TestConfirmingARequestBesideATransferThatFits(t *testing.T) {
	refused := func(t *testing.T, bill *Bill, request *AlternativePayment) {
		t.Helper()
		_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	}
	confirmed := func(t *testing.T, bill *Bill, request *AlternativePayment) {
		t.Helper()
		_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
		require.NoError(t, err)
		var pauses int64
		require.NoError(t, db.Model(&BillHistoryEvent{}).Where("event_type = ?", BillHistoryEventCryptoPaused).Count(&pauses).Error)
		require.Zero(t, pauses)
	}
	t.Run("both fit", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 4000, 0, time.Now())
		confirmed(t, bill, counterRequest(t, bill, 6000))
	})
	t.Run("one cent too many", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openUSDC(t, bill, "g1", 4001)
		refused(t, bill, counterRequestOf(t, bill, "g1", 6000))
	})
	t.Run("a tip on a quote that was made beside the request", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		request := counterRequest(t, bill, 6000)
		openWalletForBill(t, bill, 4000, 800, time.Now().Add(2*time.Second))
		confirmed(t, bill, request)
	})
	t.Run("the bill was paid down since the quote", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		request := counterRequest(t, bill, 6000)
		openWalletForBill(t, bill, 4000, 0, time.Now())
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 3000, 0, "neighbour"), nil)
		require.NoError(t, err)
		refused(t, bill, request)
	})
	t.Run("a share", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		share := holdTestShare(t, bill.ID, "g1", 6000)
		request := counterRequestForShare(t, bill, share)
		openWalletForBill(t, bill, 4000, 0, time.Now())
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).UpdateColumn("total_amount", 9999).Error)
		refused(t, bill, request) // only a bill from before the upgrade can be this full
	})
	t.Run("a card checkout", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		request := counterRequest(t, bill, 10000)
		require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "pi_2", Amount: 10000, BillAmountCents: 10000,
			PaymentMethod: "stripe", Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}).Error)
		confirmed(t, bill, request)
	})
	t.Run("another currency", func(t *testing.T) {
		for _, tc := range []struct {
			quoted int64
			fits   bool
		}{{4000, true}, {5000, false}} {
			bill := setupStaffBesideQuotes(t)
			require.NoError(t, db.AutoMigrate(&ExchangeRate{}))
			require.NoError(t, db.Model(&Business{}).Where("id = ?", bill.BusinessID).Update("default_currency", "ARS").Error)
			require.NoError(t, NewCurrencyService(db).RecordRateObservation("USDC", "ARS", 1500, "coinbase", time.Now().Add(-time.Minute)))
			in := quoteInput(bill, "0x1111111111111111111111111111111111111111", tc.quoted*10_000/1500, time.Now())
			guest := "g1"
			in.PayerGuestSession = &guest
			_, err := IssueCryptoPaymentQuote(in) // without the part of the bill, like one from before the upgrade
			require.NoError(t, err)
			if request := counterRequestOf(t, bill, guest, 6000); tc.fits {
				confirmed(t, bill, request)
			} else {
				refused(t, bill, request)
			}
		}
	})
}

// Staff who take money that nobody asked for wait for the same transfer.
func TestStaffPaymentWaitsForTheTransferOfTheWholeBill(t *testing.T) {
	staffID := uint(7)
	t.Run("the whole bill", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 10000, 0, time.Now())

		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 10000, 0, "a"), &staffID)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
		require.NoError(t, db.First(bill, bill.ID).Error)
		require.Zero(t, bill.PaidAmount)
		_, err = IssueCryptoPaymentQuote(quoteInput(bill, "0x1111111111111111111111111111111111111111", 100_000_000, time.Now()))
		require.ErrorIs(t, err, ErrCryptoQuotesPaused, "asking again cannot keep staff waiting for good")

		passMinutes(t, bill.ID, 36) // no transfer can settle the quote any more
		updated, applied, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 10000, 0, "a"), &staffID)
		require.NoError(t, err)
		require.True(t, applied)
		require.EqualValues(t, 10000, updated.PaidAmount)
	})
	t.Run("both fit", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 4000, 0, time.Now())
		_, applied, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 6000, 0, "a"), &staffID)
		require.NoError(t, err)
		require.True(t, applied)
	})
	t.Run("one cent too many", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 4001, 0, time.Now())
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 6000, 0, "a"), &staffID)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	})
	t.Run("a tip is not part of the bill", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 4000, 400, time.Now())
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 6000, 0, "a"), &staffID)
		require.NoError(t, err)
	})
	t.Run("part of the bill beside all of it", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		openWalletForBill(t, bill, 10000, 0, time.Now())
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 5000, 0, "a"), &staffID)
		require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	})
	t.Run("a retry of a payment that was recorded", func(t *testing.T) {
		bill := setupStaffBesideQuotes(t)
		_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 6000, 0, "a"), &staffID)
		require.NoError(t, err)
		openWalletForBill(t, bill, 4000, 0, time.Now())
		_, applied, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 6000, 0, "a"), &staffID)
		require.NoError(t, err)
		require.False(t, applied)
	})
}

// BenchmarkCreateConfirmedAlternativePayment records cash of staff, alone and
// beside a USDC payment that fits next to it.
func BenchmarkCreateConfirmedAlternativePayment(b *testing.B) {
	for _, usdc := range []bool{false, true} {
		b.Run(map[bool]string{false: "alone", true: "beside_usdc"}[usdc], func(b *testing.B) {
			setupStaffBesideQuotes(b)
			db.Logger = db.Logger.LogMode(logger.Silent)
			bills := make([]uint, b.N)
			for i := range bills {
				bill := createBillSplitBill(b, &DB{conn: db}, fmt.Sprintf("bench-%d", i), 10000)
				if usdc {
					openWalletForBill(b, bill, 4000, 0, time.Now())
				}
				bills[i] = bill.ID
			}
			b.ReportAllocs()
			b.ResetTimer()
			for _, id := range bills {
				if _, _, err := CreateConfirmedAlternativePayment(staffCash(id, 6000, 0, "a"), nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkConfirmPendingAlternativePayment confirms a counter request, alone and
// beside a USDC payment that fits next to it.
func BenchmarkConfirmPendingAlternativePayment(b *testing.B) {
	for _, usdc := range []bool{false, true} {
		b.Run(map[bool]string{false: "alone", true: "beside_usdc"}[usdc], func(b *testing.B) {
			setupStaffBesideQuotes(b)
			db.Logger = db.Logger.LogMode(logger.Silent)
			requests := make([]*AlternativePayment, b.N)
			for i := range requests {
				bill := createBillSplitBill(b, &DB{conn: db}, fmt.Sprintf("bench-%d", i), 10000)
				if usdc {
					openWalletForBill(b, bill, 4000, 0, time.Now())
				}
				requests[i] = counterRequest(b, bill, 6000)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for _, request := range requests {
				if _, _, err := ConfirmPendingAlternativePayment(request.BillID, request.ID, "owner", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
