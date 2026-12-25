package database

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func holdTestShare(t *testing.T, billID uint, guest string, cents int64) *BillSplitShare {
	t.Helper()
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID: billID, GuestSessionID: guest, Mode: BillSplitModeCustom, AmountCents: cents,
		IdempotencyKey: "hold-" + guest, HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	return share
}

func staffCash(billID uint, cents, tip int64, key string) *AlternativePayment {
	return &AlternativePayment{BillID: billID, ParticipantAddr: "counter", Amount: cents, BillAmountCents: cents,
		TipAmountCents: tip, PaymentMethod: PaymentMethodCash, IdempotencyKey: key}
}

// Two guests hold everything; one pays their share in cash, with a tip.
func TestStaffPaymentReleasesHolds(t *testing.T) {
	testDB := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBill(t, testDB, "release-holds", 10000)
	first := holdTestShare(t, bill.ID, "g1", 6000)
	second := holdTestShare(t, bill.ID, "g2", 4000)

	_, _, err := CreateConfirmedAlternativePayment(staffCash(bill.ID, 4000, 500, "a"), nil)
	require.ErrorIs(t, err, ErrSplitAmountUnavailable, "without staff agreeing the holds stand")

	_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10001, 0, "over"), nil)
	require.ErrorIs(t, err, ErrPaymentExceedsRemaining)
	for _, share := range []*BillSplitShare{first, second} {
		require.NoError(t, testDB.GetGorm().First(share, share.ID).Error)
		require.Equal(t, BillSplitShareStatusHeld, share.Status, "a refused payment releases nothing")
	}

	for range 2 { // the second call is a retry after a lost answer
		updated, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 500, "b"), nil)
		require.NoError(t, err)
		require.Equal(t, int64(4000), updated.PaidAmount)
		require.Equal(t, int64(500), updated.TipAmount)
		require.NotEqual(t, BillStatusPaid, updated.Status)
	}
	state, err := GetBillSplitStateByBillID(bill.ID, time.Now().UTC())
	require.NoError(t, err)
	require.Zero(t, state.HeldCents)
	require.Equal(t, int64(6000), state.AvailableCents, "the other guest can reserve again")
}

func TestStaffPaymentLeavesHoldsItDoesNotNeed(t *testing.T) {
	testDB := setupBillSplitTestDB(t, nil)
	bill := createBillSplitBill(t, testDB, "release-unneeded", 10000)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "k"), nil)
	require.NoError(t, err)
	require.NoError(t, testDB.GetGorm().First(share, share.ID).Error)
	require.Equal(t, BillSplitShareStatusHeld, share.Status)
}

// A card payment under way for a held share must not meet cash for the same money.
func TestStaffPaymentWaitsForAnOnlineSharePayment(t *testing.T) {
	testDB := setupBillSplitTestDB(t, nil)
	require.NoError(t, testDB.GetGorm().AutoMigrate(&CryptoPaymentQuote{}))
	now := time.Now().UTC()
	bill := createBillSplitBill(t, testDB, "release-online", 10000)
	share := holdTestShare(t, bill.ID, "g1", 6000)
	holdTestShare(t, bill.ID, "g2", 4000)
	checkout := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "pi_1", ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", share.ID),
		Amount: 6000, BillAmountCents: 6000, PaymentMethod: "stripe", Status: AltPaymentStatusPending, CreatedAt: now}
	require.NoError(t, testDB.GetGorm().Create(checkout).Error)

	_, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "a"), nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	// The guest walked away from the card page: it stops blocking.
	require.NoError(t, testDB.GetGorm().Model(checkout).Update("created_at", now.Add(-AlternativePaymentRequestTTL-time.Second)).Error)
	quote := &CryptoPaymentQuote{BillID: bill.ID, BusinessID: bill.BusinessID, ChainID: 8453, SettlementAddress: "0x1", ExactMicrounits: 1,
		PaymentMethod: "crypto", Status: CryptoPaymentQuoteStatusActive, IssuedAt: now, ExpiresAt: now.Add(30 * time.Minute)}
	require.NoError(t, testDB.GetGorm().Create(quote).Error)
	_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "b"), nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	require.NoError(t, testDB.GetGorm().Model(quote).Update("issued_at", now.Add(-AlternativePaymentRequestTTL-time.Second)).Error)
	_, applied, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "c"), nil)
	require.NoError(t, err)
	require.True(t, applied)
}
