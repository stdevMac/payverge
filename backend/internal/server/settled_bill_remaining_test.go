package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A refund on a settled bill is not money the guest still owes. A bill closed
// unpaid before settlement was recorded still shows its debt.
func TestSettledBillShowsNothingRemaining(t *testing.T) {
	settled := time.Now()
	for _, tc := range []struct {
		status    database.BillStatus
		settledAt *time.Time
		want      float64
	}{
		{database.BillStatusPaid, nil, 0},
		{database.BillStatusClosed, &settled, 0},
		{database.BillStatusClosed, nil, 3},
		{database.BillStatusPartial, &settled, 3},
	} {
		row := database.BillListRow{Status: tc.status, SettledAt: tc.settledAt, TotalAmount: 1000, PaidAmount: 700}
		require.InDelta(t, tc.want, newBillListResponseBill(row, "USD").Remaining, 0.001, tc.status)
		bill := database.Bill{Status: tc.status, SettledAt: tc.settledAt, TotalAmount: 1000, PaidAmount: 700}
		require.InDelta(t, tc.want, buildPublicGuestBillResponse(&bill)["remaining"], 0.001, tc.status)
	}
}
