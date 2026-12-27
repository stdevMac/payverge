package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/guestsession"
)

// abandonWholeBill is a guest whose wallet was opened for the whole bill and
// never came back.
func abandonWholeBill(t testing.TB, bill *Bill, guest string) *CryptoPaymentQuote {
	t.Helper()
	return openUSDC(t, bill, *guestsession.FingerprintPtr(guest), bill.TotalAmount)
}

func holdCustom(bill *Bill, guest string, cents int64) (*BillSplitShare, error) {
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: guest, Mode: BillSplitModeCustom,
		AmountCents: cents, IdempotencyKey: fmt.Sprint(guest, cents), HoldTTL: 30 * time.Minute, Now: time.Now().UTC()})
	return share, err
}

// A guest who gave up paying it all takes a share instead, and can pay that in
// every way. The rest of the bill is free for the others again.
func TestAShareReplacesTheUSDCPaymentTheSameGuestGaveUp(t *testing.T) {
	for name, pay := range map[string]func(t *testing.T, bill *Bill, share *BillSplitShare){
		"in cash": func(t *testing.T, bill *Bill, share *BillSplitShare) {
			_, applied, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 4_000, 0, "a"), share.ID, nil)
			require.NoError(t, err)
			require.True(t, applied)
		},
		"at the counter": func(t *testing.T, bill *Bill, share *BillSplitShare) {
			_, _, err := ConfirmPendingAlternativePayment(bill.ID, counterRequestForShare(t, bill, share).ID, "owner", nil)
			require.NoError(t, err)
		},
		"by card": func(t *testing.T, bill *Bill, share *BillSplitShare) {
			require.NoError(t, RefuseGuestCheckout(bill.ID, 4_000, guestsession.FingerprintPtr("g1"), share.ID, time.Now()))
			_, _, _, err := SettleBillSplitShare(SettleBillSplitShareInput{ShareID: share.ID, GuestSessionID: "g1", IdempotencyKey: "plugin_a",
				Tender: "plugin", TxHash: "plugin_a", PayerAddr: "plugin", Now: time.Now().UTC()})
			require.NoError(t, err)
		},
		"in USDC": func(t *testing.T, bill *Bill, share *BillSplitShare) {
			settleShareInUSDC(t, bill, share, openShareWallet(t, bill, share, "g1"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			bill := setupReservations(t, 10_000)
			abandonWholeBill(t, bill, "g1")
			_, err := holdCustom(bill, "g2", 1)
			require.ErrorIs(t, err, ErrSplitAmountUnavailable, "somebody else still waits for it")
			share, err := holdCustom(bill, "g1", 4_000)
			require.NoError(t, err)
			require.EqualValues(t, 4_000, share.AmountCents)
			_, err = askUSDC(t, bill, "g2", 6_001)
			require.Error(t, err)

			pay(t, bill, share)
			require.Equal(t, BillSplitShareStatusSettled, shareStatus(t, share))
			require.NoError(t, settleUSDC(bill, openUSDC(t, bill, "g2", 6_000)))
			require.Equal(t, BillStatusPaid, billNow(t, bill.ID).Status)
		})
	}
}

// Every way to split sees the whole bill, not what is left beside the attempt.
func TestTheRestOfTheBillIsAShareAfterAUSDCPaymentTheGuestGaveUp(t *testing.T) {
	bill := setupReservations(t, 10_000)
	abandonWholeBill(t, bill, "g1")
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: "g1", Mode: BillSplitModeCustom, CoverRemaining: true, IdempotencyKey: "k"})
	require.NoError(t, err)
	require.EqualValues(t, 10_000, share.AmountCents)
}

// Money of the attempt that was given up arrives after all. It is recorded while
// it fits beside what others opened, and the guest's own opened share comes first.
func TestMoneyOfTheUSDCPaymentThatAShareReplaced(t *testing.T) {
	t.Run("before the share is paid", func(t *testing.T) {
		bill := setupReservations(t, 10_000)
		gaveUp := abandonWholeBill(t, bill, "g1")
		share, err := holdCustom(bill, "g1", 4_000)
		require.NoError(t, err)
		require.NoError(t, settleUSDC(bill, gaveUp))
		require.Equal(t, BillStatusPaid, billNow(t, bill.ID).Status)
		_, err = askShareUSDC(bill, share, "g1")
		require.ErrorIs(t, err, ErrBillNotPayable, "nobody pays twice")
	})
	t.Run("while the share is being paid", func(t *testing.T) {
		bill := setupReservations(t, 10_000)
		gaveUp := abandonWholeBill(t, bill, "g1")
		share, err := holdCustom(bill, "g1", 4_000)
		require.NoError(t, err)
		quote := openShareWallet(t, bill, share, "g1")
		require.ErrorIs(t, openWalletFor(bill, gaveUp), ErrPaymentExceedsRemaining, "both would not fit")
		require.ErrorIs(t, settleUSDC(bill, gaveUp), ErrPaymentExceedsRemaining, "staff review it")
		settleShareInUSDC(t, bill, share, quote)
	})
}

func askShareUSDC(bill *Bill, share *BillSplitShare, guest string) (*CryptoPaymentQuote, error) {
	in := quoteInput(bill, quoteTestWallet, share.AmountCents*10_000, time.Now())
	in.AmountCents, in.SplitShareID, in.PayerGuestSession = share.AmountCents, share.ID, guestsession.FingerprintPtr(guest)
	return IssueCryptoPaymentQuote(in)
}

func openShareWallet(t *testing.T, bill *Bill, share *BillSplitShare, guest string) *CryptoPaymentQuote {
	t.Helper()
	quote, err := askShareUSDC(bill, share, guest)
	require.NoError(t, err)
	require.NoError(t, openWalletFor(bill, quote))
	return quote
}

func settleShareInUSDC(t *testing.T, bill *Bill, share *BillSplitShare, quote *CryptoPaymentQuote) {
	t.Helper()
	minedAt, hash := time.Now(), fmt.Sprintf("0x%064x", quote.ID)
	_, _, _, err := SettleBillSplitShare(SettleBillSplitShareInput{ShareID: share.ID, GuestSessionID: share.GuestSessionID, IdempotencyKey: hash,
		Tender: "crypto", TxHash: hash, PayerAddr: "0xguest", Now: time.Now().UTC(),
		CryptoQuoteID: quote.ID, CryptoQuoteExactMicrounits: quote.ExactMicrounits, CryptoTransferMinedAt: &minedAt})
	require.NoError(t, err)
}
