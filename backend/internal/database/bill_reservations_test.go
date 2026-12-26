package database

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// askUSDC gives a guest a quote for part of a bill, for no share, without
// opening the wallet.
func askUSDC(t testing.TB, bill *Bill, guest string, cents int64) (*CryptoPaymentQuote, error) {
	t.Helper()
	in := quoteInput(bill, quoteTestWallet, cents*10_000, time.Now())
	in.AmountCents, in.PayerGuestSession = cents, &guest
	return IssueCryptoPaymentQuote(in)
}

func openWalletFor(bill *Bill, quote *CryptoPaymentQuote) error {
	return SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now())
}

func openUSDC(t testing.TB, bill *Bill, guest string, cents int64) *CryptoPaymentQuote {
	t.Helper()
	quote, err := askUSDC(t, bill, guest, cents)
	require.NoError(t, err)
	require.NoError(t, openWalletFor(bill, quote))
	return quote
}

func settleUSDC(bill *Bill, quote *CryptoPaymentQuote) error {
	minedAt := time.Now()
	_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "0xguest", Amount: *quote.BillCents,
		TxHash: fmt.Sprintf("0x%064x", quote.ID), Status: PaymentStatusConfirmed, PaymentMethod: "crypto",
		CryptoQuoteID: quote.ID, CryptoQuoteExactMicrounits: quote.ExactMicrounits, CryptoTransferMinedAt: &minedAt}, nil)
	return err
}

func setupReservations(t testing.TB, total int64) *Bill {
	t.Helper()
	setupStaffBesideQuotes(t)
	return createBillSplitBill(t, &DB{conn: db}, "reservations", total)
}

func cashOf(bill *Bill, cents int64, key string) error {
	_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, cents, 0, key), nil)
	return err
}

// addToTotal is a dish that comes, or goes for less than nothing.
func addToTotal(bill *Bill, cents int64) error {
	_, _, err := UpdateBillWithHistoryFn(bill.ID, func(_ *gorm.DB, locked *Bill, items []BillItem) ([]BillItem, []BillHistoryEvent, error) {
		if locked.TotalAmount+cents < locked.PaidAmount {
			return nil, nil, ErrPaymentExceedsRemaining
		}
		locked.Subtotal, locked.TotalAmount = locked.Subtotal+cents, locked.TotalAmount+cents
		return items, []BillHistoryEvent{{EventType: BillHistoryEventBillUpdated, Actor: "ana@resto.test"}}, nil
	})
	return err
}

func TestStaffCashLeavesRoomForAnIdleShareAndAUSDCPaymentTogether(t *testing.T) {
	bill := setupReservations(t, 98_000)
	share := holdTestShare(t, bill.ID, "g1", 30_000)
	quote := openUSDC(t, bill, "g2", 68_000)

	require.ErrorIs(t, cashOf(bill, 20_000, "a"), ErrSplitAmountUnavailable, "only the idle share is in the way")
	_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 30_001, 0, "b"), nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, share), "a refusal frees nothing")
	_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 30_000, 0, "c"), nil)
	require.NoError(t, err)
	require.NoError(t, settleUSDC(bill, quote))
}

func TestOpeningAWalletNeedsRoomOnTheBill(t *testing.T) {
	bill := setupReservations(t, 98_000)
	first := openUSDC(t, bill, "g1", 40_000)
	second, err := askUSDC(t, bill, "g2", 58_000)
	require.NoError(t, err)
	require.NoError(t, cashOf(bill, 40_000, "a"), "a wallet that is not open reserves nothing")

	require.ErrorIs(t, openWalletFor(bill, second), ErrOnlineCheckoutInProgress, "18,000 are free, 58,000 once the other is over")
	_, err = askUSDC(t, bill, "g2", 18_001)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
	third := openUSDC(t, bill, "g2", 18_000)
	require.NoError(t, openWalletFor(bill, third), "a repeated report is no second payment")
	require.NoError(t, settleUSDC(bill, first))
	require.NoError(t, settleUSDC(bill, third))
}

func TestOpeningAWalletAfterTheBillWasPaidInPart(t *testing.T) {
	bill := setupReservations(t, 10_000)
	quote, err := askUSDC(t, bill, "g1", 10_000)
	require.NoError(t, err)
	require.NoError(t, cashOf(bill, 1, "a"))
	require.ErrorIs(t, openWalletFor(bill, quote), ErrPaymentExceedsRemaining)
}

// Whatever lowers the total has to leave what the opened wallets pay.
func TestADishStaysWhileUSDCPaymentsNeedIt(t *testing.T) {
	bill := setupReservations(t, 90_000)
	var quotes []*CryptoPaymentQuote
	for _, guest := range []string{"g1", "g2", "g3"} {
		quotes = append(quotes, openUSDC(t, bill, guest, 30_000))
	}
	require.ErrorIs(t, addToTotal(bill, -10_000), ErrOnlineCheckoutInProgress)
	var stored Bill
	require.NoError(t, db.First(&stored, bill.ID).Error)
	require.EqualValues(t, 90_000, stored.TotalAmount)
	var pause BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).First(&pause).Error)
	require.Equal(t, "ana@resto.test", pause.Actor)

	require.NoError(t, addToTotal(bill, 5_000))
	require.ErrorIs(t, cashOf(bill, 5_001, "a"), ErrOnlineCheckoutInProgress)
	require.NoError(t, addToTotal(bill, -5_000))
	for _, quote := range quotes {
		require.NoError(t, settleUSDC(bill, quote))
	}
}

func TestIdleSharesDoNotKeepADish(t *testing.T) {
	bill := setupReservations(t, 10_000)
	holdTestShare(t, bill.ID, "g1", 6_000)
	holdTestShare(t, bill.ID, "g2", 4_000)
	require.NoError(t, addToTotal(bill, -5_000))
}

func TestARetryReplacesTheUSDCPaymentOfTheSameGuest(t *testing.T) {
	bill := setupReservations(t, 98_000)
	abandoned := openUSDC(t, bill, "g1", 40_000)
	retry := openUSDC(t, bill, "g1", 40_000)
	other := openUSDC(t, bill, "g2", 40_000)
	require.ErrorIs(t, cashOf(bill, 18_001, "a"), ErrOnlineCheckoutInProgress)
	require.NoError(t, cashOf(bill, 18_000, "b"))

	// Both arrive after all. One of them has room, whichever comes first, and the
	// other guest's payment always does.
	require.NoError(t, settleUSDC(bill, abandoned))
	require.ErrorIs(t, settleUSDC(bill, retry), ErrPaymentExceedsRemaining)
	require.NoError(t, settleUSDC(bill, other))
}

// The guest sent both: the replaced payment settles while its room is there.
func TestTheReplacedUSDCPaymentSettlesWhenItFits(t *testing.T) {
	bill := setupReservations(t, 98_000)
	first := openUSDC(t, bill, "g1", 40_000)
	second := openUSDC(t, bill, "g1", 40_000)
	require.NoError(t, settleUSDC(bill, first))
	require.NoError(t, settleUSDC(bill, second))
}

// Guests whose session is not known are never taken for the same one.
func TestUSDCPaymentsOfUnknownGuestsAllCount(t *testing.T) {
	bill := setupReservations(t, 10_000)
	openWalletForBill(t, bill, 4_000, 0, time.Now())
	openWalletForBill(t, bill, 4_000, 0, time.Now())
	require.ErrorIs(t, cashOf(bill, 2_001, "a"), ErrOnlineCheckoutInProgress)
	require.NoError(t, cashOf(bill, 2_000, "b"))
}

func TestAShareIsNotGivenBackWhileItsTransferCanSettle(t *testing.T) {
	bill := setupReservations(t, 10_000)
	share := holdTestShare(t, bill.ID, "g1", 6_000)
	release := func() error {
		_, _, err := ReleaseBillSplitShare(ReleaseBillSplitShareInput{ShareID: share.ID, BillID: bill.ID, GuestSessionID: "g1", Now: time.Now().UTC()})
		return err
	}
	openWallet(t, bill, share)
	retry := openWallet(t, bill, share)
	require.ErrorIs(t, release(), ErrOnlineCheckoutInProgress)

	// Neither do staff, who can still close the request at the counter.
	request := counterRequestForShare(t, bill, share)
	_, err := RejectPendingAlternativePayment(bill.ID, request.ID, "ana@resto.test", "", time.Now())
	require.NoError(t, err)
	require.Equal(t, BillSplitShareStatusHeld, shareStatus(t, share))

	require.NoError(t, SetCryptoPaymentQuoteSubmitted(retry.ID, bill.ID, false, time.Now()))
	require.NoError(t, release(), "the guest said no in the wallet")
	require.Equal(t, BillSplitShareStatusReleased, shareStatus(t, share))
}

// Money that nobody can send back goes first: a new share, a request and a card
// checkout all leave room for an opened wallet.
func TestNothingElseTakesTheRoomOfAnOpenedWallet(t *testing.T) {
	bill := setupReservations(t, 10_000)
	quote := openUSDC(t, bill, "g1", 6_000)
	other := "g2"

	held, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: other, Mode: BillSplitModeCustom, AmountCents: 4_001, IdempotencyKey: "k"})
	require.NoError(t, err)
	require.EqualValues(t, 4_000, held.AmountCents, "a share is cut to what is open")
	_, _, err = ReleaseBillSplitShare(ReleaseBillSplitShareInput{ShareID: held.ID, BillID: bill.ID, GuestSessionID: other})
	require.NoError(t, err)
	require.ErrorIs(t, RefuseGuestCheckout(bill.ID, 4_001, &other, 0, time.Now()), ErrOnlineCheckoutInProgress)
	require.NoError(t, RefuseGuestCheckout(bill.ID, 4_000, &other, 0, time.Now()))
	_, err = RefuseStaffCharge(bill.ID, 4_001, "", time.Now())
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	late := func(cents int64, hash string, session *string) error {
		_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "plugin", Amount: cents, TxHash: hash,
			Status: PaymentStatusConfirmed, PaymentMethod: "stripe", CheckoutGuestSession: session}, nil)
		return err
	}
	require.ErrorIs(t, late(4_001, "plugin_a", &other), ErrPaymentExceedsRemaining, "a card can be refunded")
	require.NoError(t, late(4_000, "plugin_b", &other))
	require.NoError(t, settleUSDC(bill, quote))
}

// A guest who left the wallet and paid by card keeps nobody waiting.
func TestTheCardOfAGuestReplacesTheirOwnOpenedWallet(t *testing.T) {
	bill := setupReservations(t, 10_000)
	own := "g1"
	openUSDC(t, bill, own, 10_000)
	require.NoError(t, RefuseGuestCheckout(bill.ID, 6_000, &own, 0, time.Now()))
	_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "plugin", Amount: 6_000, TxHash: "plugin_a",
		Status: PaymentStatusConfirmed, PaymentMethod: "stripe", CheckoutGuestSession: &own}, nil)
	require.NoError(t, err)
	require.NoError(t, cashOf(bill, 4_000, "a"))
}

// A request at the counter needs an answer from staff when only idle shares are
// in its way, exactly like cash without one.
func TestConfirmingARequestAsksBeforeItFreesIdleShares(t *testing.T) {
	bill := setupReservations(t, 10_000)
	request := counterRequest(t, bill, 10_000)
	require.NoError(t, db.Create(&BillSplitShare{BillID: bill.ID, GuestSessionID: "g1", Mode: BillSplitModeCustom, AmountCents: 1_000,
		Status: BillSplitShareStatusHeld}).Error)
	_, _, err := ConfirmPendingAlternativePayment(bill.ID, request.ID, "owner", nil)
	require.ErrorIs(t, err, ErrSplitAmountUnavailable)
	_, updated, err := ConfirmPendingAlternativePaymentReleasingHolds(bill.ID, request.ID, "owner", nil)
	require.NoError(t, err)
	require.Equal(t, BillStatusPaid, updated.Status)
}

// Every way to take a dish off a bill, for a 5.00 dish of a 10.00 bill.
func TestEveryReductionLeavesRoomForUSDCPayments(t *testing.T) {
	// loaded is the bill, the lines that stay and the id of the one staff added.
	loaded := func(t *testing.T, bill *Bill) (current *Bill, left []BillItem, added string) {
		t.Helper()
		current, lines, err := GetBillByID(bill.ID)
		require.NoError(t, err)
		for _, line := range lines {
			if line.OrderID == nil {
				added = line.ID
			} else {
				left = append(left, line)
			}
		}
		return current, left, added
	}
	for name, reduce := range map[string]func(t *testing.T, bill *Bill, order *Order) error{
		"staff cancel the order": func(_ *testing.T, _ *Bill, order *Order) error {
			return UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff:1", "")
		},
		"the guest cancels the order": func(_ *testing.T, _ *Bill, order *Order) error {
			_, err := CancelPendingGuestOrder(order, "", time.Now())
			return err
		},
		"a line is voided": func(t *testing.T, bill *Bill, _ *Order) error {
			_, _, added := loaded(t, bill)
			_, _, err := AdjustBillItem(bill.ID, added, "staff:1", nil, true, "gone")
			return err
		},
		"the lines are replaced": func(t *testing.T, bill *Bill, _ *Order) error {
			current, left, _ := loaded(t, bill)
			_, _, _, err := ReplaceBillLines(current, BillLinesReplacement{Business: &Business{ID: bill.BusinessID}, Actor: "staff:1", Limit: ReductionUnlimited, Lines: left})
			return err
		},
		"the bill is saved with less": func(t *testing.T, bill *Bill, _ *Order) error {
			current, left, _ := loaded(t, bill)
			current.Subtotal, current.TotalAmount = 500, 500
			return UpdateBillWithHistory(current, left, []BillHistoryEvent{{EventType: BillHistoryEventBillUpdated, Actor: "staff:1"}})
		},
	} {
		for cents, fits := range map[int64]bool{500: true, 501: false} {
			t.Run(fmt.Sprintf("%s/%d", name, cents), func(t *testing.T) {
				bill, order := seedGuestOpenedBill(t)
				current, lines, _ := loaded(t, bill)
				current.Subtotal, current.TotalAmount = 1000, 1000
				require.NoError(t, UpdateBillTx(db, current, append(lines, BillItem{ID: "added", BillID: bill.ID, Name: "Coffee", Quantity: 1, Price: 5, Subtotal: 5})))
				quote := openUSDC(t, bill, "g1", cents)
				err := reduce(t, bill, order)
				if fits {
					require.NoError(t, err)
					require.EqualValues(t, 500, billNow(t, bill.ID).TotalAmount)
					return
				}
				require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
				require.EqualValues(t, 1000, billNow(t, bill.ID).TotalAmount)
				var stored Order
				require.NoError(t, db.First(&stored, order.ID).Error)
				require.Equal(t, OrderStatusPending, stored.Status)
				var pauses int64
				require.NoError(t, db.Model(&BillHistoryEvent{}).Where("event_type = ?", BillHistoryEventCryptoPaused).Count(&pauses).Error)
				if name == "the guest cancels the order" {
					require.Zero(t, pauses, "only staff may stop USDC payments")
				} else {
					require.EqualValues(t, 1, pauses)
				}

				require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, false, time.Now()))
				require.NoError(t, reduce(t, bill, order), "the guest said no in the wallet")
			})
		}
	}
}

// A guest is told how long to wait: card checkouts are over after minutes,
// opened USDC payments after half an hour.
func TestARefusalSaysWhetherAUSDCPaymentIsTheReason(t *testing.T) {
	card := func(t *testing.T, bill *Bill, guest string, cents int64) {
		require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "cs_" + guest, Amount: cents, BillAmountCents: cents,
			PaymentMethod: "stripe", Status: AltPaymentStatusPending, PayerGuestSession: &guest, CreatedAt: time.Now().UTC()}).Error)
	}
	for name, test := range map[string]struct {
		usdc, card, cents int64
		isUSDC            bool
	}{
		"only a card checkout":                    {card: 6_000, cents: 5_000},
		"only a USDC payment":                     {usdc: 6_000, cents: 5_000, isUSDC: true},
		"both, and it fits once the card is over": {usdc: 3_000, card: 6_000, cents: 5_000},
		"both, and the card is not enough":        {usdc: 6_000, card: 1_000, cents: 5_000, isUSDC: true},
	} {
		t.Run(name, func(t *testing.T) {
			bill := setupReservations(t, 10_000)
			if test.usdc > 0 {
				openUSDC(t, bill, "g1", test.usdc)
			}
			if test.card > 0 {
				card(t, bill, "g3", test.card)
			}
			_, err := askUSDC(t, bill, "g2", test.cents)
			require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)
			require.Equal(t, test.isUSDC, errors.Is(err, ErrUSDCPaymentInProgress))
		})
	}
	bill := setupReservations(t, 10_000)
	openUSDC(t, bill, "g1", 6_000)
	require.ErrorIs(t, addToTotal(bill, -5_000), ErrUSDCPaymentInProgress, "a cancelled order waits for it too")
}
