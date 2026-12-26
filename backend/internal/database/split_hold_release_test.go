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

	request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: BillSplitAlternativePaymentParticipantAddr(first.ID),
		Amount: 6000, BillAmountCents: 6000, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, testDB.GetGorm().Create(request).Error)
	for range 2 { // the second call is a retry after a lost answer
		updated, _, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 500, "b"), nil)
		require.NoError(t, err)
		require.Equal(t, int64(4000), updated.PaidAmount)
		require.Equal(t, int64(500), updated.TipAmount)
		require.NotEqual(t, BillStatusPaid, updated.Status)
	}
	require.NoError(t, testDB.GetGorm().First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusExpired, request.Status, "nobody can confirm a request for a share that is gone")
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
	cents := int64(10_000)
	quote := &CryptoPaymentQuote{BillID: bill.ID, BusinessID: bill.BusinessID, ChainID: 8453, SettlementAddress: "0x1", BaseMicrounits: 100_000_000, ExactMicrounits: 100_000_001,
		PaymentMethod: "crypto", Status: CryptoPaymentQuoteStatusActive, IssuedAt: now, ExpiresAt: now.Add(30 * time.Minute), SubmittedAt: &now, BillCents: &cents}
	require.NoError(t, testDB.GetGorm().Create(quote).Error)
	_, _, err = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "b"), nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	require.NoError(t, testDB.GetGorm().Model(quote).Update("submitted_at", nil).Error, "the guest said no in the wallet")
	_, applied, err := CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 4000, 0, "c"), nil)
	require.NoError(t, err)
	require.True(t, applied)
}

// Staff take the money of one guest: that share is paid, the other stays reserved.
func TestStaffPaymentForOneHeldShare(t *testing.T) {
	testDB := setupBillSplitTestDB(t, nil)
	now := time.Now().UTC()
	bill := createBillSplitBill(t, testDB, "staff-share", 10000)
	other := createBillSplitBill(t, testDB, "staff-share-other", 10000)
	first := holdTestShare(t, bill.ID, "g1", 6000)
	second := holdTestShare(t, bill.ID, "g2", 4000)

	_, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(other.ID, 6000, 0, "o"), first.ID, nil)
	require.ErrorIs(t, err, ErrSplitShareNotFound, "a share of another bill")
	_, _, err = CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 5000, 0, "s"), first.ID, nil)
	require.ErrorIs(t, err, ErrSplitAmountUnavailable, "not the amount of the share")

	checkout := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "pi_1", ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", second.ID),
		Amount: 4000, BillAmountCents: 4000, PaymentMethod: "stripe", Status: AltPaymentStatusPending, CreatedAt: now}
	request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: BillSplitAlternativePaymentParticipantAddr(first.ID),
		Amount: 6000, BillAmountCents: 6000, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending, CreatedAt: now}
	require.NoError(t, testDB.GetGorm().Create(checkout).Error)
	require.NoError(t, testDB.GetGorm().Create(request).Error)
	_, _, err = CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 4000, 0, "n"), second.ID, nil)
	require.ErrorIs(t, err, ErrOnlineCheckoutInProgress)

	for range 2 { // the second call is a retry after a lost answer
		updated, _, err := CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 300, "y"), first.ID, nil)
		require.NoError(t, err)
		require.Equal(t, int64(6000), updated.PaidAmount)
		require.Equal(t, int64(300), updated.TipAmount)
	}
	_, _, err = CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "again"), first.ID, nil)
	require.ErrorIs(t, err, ErrSplitShareAlreadyFinal, "a paid share is not paid twice")

	require.NoError(t, testDB.GetGorm().First(first, first.ID).Error)
	require.Equal(t, BillSplitShareStatusSettled, first.Status)
	require.NotNil(t, first.AlternativePaymentID)
	require.NoError(t, testDB.GetGorm().First(second, second.ID).Error)
	require.Equal(t, BillSplitShareStatusHeld, second.Status)
	require.NoError(t, testDB.GetGorm().First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusExpired, request.Status, "the request for the paid share is done")
	require.NoError(t, testDB.GetGorm().First(checkout, checkout.ID).Error)
	require.Equal(t, AltPaymentStatusPending, checkout.Status, "the provider may still take this money")
}

// Guests are numbered in the order they came. Giving a share back and taking
// another one does not change anybody's number.
func TestSplitStateNumbersGuestsPerBill(t *testing.T) {
	testDB := setupBillSplitTestDB(t, nil)
	now := time.Now().UTC()
	holdTestShare(t, createBillSplitBill(t, testDB, "guest-number-before", 10000).ID, "x", 1000)
	bill := createBillSplitBill(t, testDB, "guest-number", 10000)
	first := holdTestShare(t, bill.ID, "g1", 2000)
	holdTestShare(t, bill.ID, "g2", 3000)
	require.NoError(t, testDB.GetGorm().Model(first).Update("status", BillSplitShareStatusReleased).Error)
	_, _, err := HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: "g1", Mode: BillSplitModeCustom,
		AmountCents: 1000, IdempotencyKey: "g1-again", HoldTTL: time.Minute, Now: now})
	require.NoError(t, err)

	single, err := GetBillSplitStateByBillID(bill.ID, now)
	require.NoError(t, err)
	numbers := map[int64]int{}
	for _, share := range single.Shares {
		numbers[share.AmountCents] = share.GuestNumber
	}
	require.Equal(t, map[int64]int{3000: 2, 1000: 1}, numbers)

	batch, err := loadProjectedBillSplitStateRowsTx(testDB.GetGorm(), []uint{bill.ID})
	require.NoError(t, err)
	require.Len(t, batch[bill.ID], 2)
	for _, row := range batch[bill.ID] {
		require.Equal(t, numbers[row.AmountCents], row.GuestNumber)
	}
}
