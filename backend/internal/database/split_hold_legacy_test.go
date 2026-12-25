package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A share from before holds had an end gets one with the next payment, so
// nobody can keep a part of the bill reserved forever.
func TestExtendingAShareWithoutAnEndGivesItOne(t *testing.T) {
	sdb := setupBillSplitTestDB(t, nil)
	now := time.Now().UTC()
	bill := createBillSplitBill(t, sdb, "legacy-hold", 4000)
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID: bill.ID, GuestSessionID: "g1", Mode: BillSplitModeCustom, AmountCents: 1000, HoldTTL: 5 * time.Minute, Now: now,
	})
	require.NoError(t, err)
	require.NoError(t, db.Model(&BillSplitShare{}).Where("id = ?", share.ID).Update("hold_expires_at", nil).Error)

	_, err = ExtendBillSplitShareHoldForGuest(share.ID, bill.ID, "g1", now, 30*time.Minute)
	require.NoError(t, err)
	var held BillSplitShare
	require.NoError(t, db.First(&held, share.ID).Error)
	require.NotNil(t, held.HoldExpiresAt)
	require.WithinDuration(t, now.Add(30*time.Minute), *held.HoldExpiresAt, time.Second)
}
