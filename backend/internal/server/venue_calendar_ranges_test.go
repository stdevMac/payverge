package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestDayRangesOnClockChanges(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2027, 4, 1, 12, 0, 0, 0, loc)
	for _, day := range []time.Time{
		time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
		time.Date(2027, 3, 14, 0, 0, 0, 0, loc),
		time.Date(2026, 12, 31, 0, 0, 0, 0, loc),
	} {
		date := day.Format("2006-01-02")
		next := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc)
		for _, startStr := range []string{date, ""} {
			start, end, err := resolvePaymentHistoryRange("", startStr, date, now, loc, 0)
			require.NoError(t, err)
			require.True(t, start.Equal(day), "payments of %s start %s", date, start)
			require.True(t, end.Equal(next), "payments of %s end %s", date, end)
		}
		start, end, err := parseReservationDayBounds(date, date, loc)
		require.NoError(t, err)
		require.True(t, start.Equal(day))
		require.True(t, end.Equal(next.Add(-time.Second)), "reservations of %s end %s", date, end.In(loc))
	}
}

func TestAdminGrowthListsTwelveMonthsOnThe31st(t *testing.T) {
	db := setupAdminStatsLedgerTestDB(t)
	previous := adminStatsNow
	t.Cleanup(func() { adminStatsNow = previous })
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	adminStatsNow = func() time.Time { return now }
	business := createAdminStatsLedgerBusiness(t, db, "NYE")
	createAdminStatsLedgerBill(t, db, business.ID, "NOV", 1000, 1000, database.BillStatusPaid,
		time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC))

	want := []string{"Jan 2026", "Feb 2026", "Mar 2026", "Apr 2026", "May 2026", "Jun 2026",
		"Jul 2026", "Aug 2026", "Sep 2026", "Oct 2026", "Nov 2026", "Dec 2026"}
	months := func(growth []MonthlyGrowth) (out []string) {
		for _, g := range growth {
			out = append(out, g.Month)
		}
		return out
	}
	var stats AdminStats
	require.NoError(t, getBillMetrics(&stats))
	require.NoError(t, getPaymentMetrics(&stats))
	require.NoError(t, getBusinessMetrics(&stats))
	require.NoError(t, getUserMetrics(&stats))
	require.Equal(t, want, months(stats.BillGrowth))
	require.EqualValues(t, 1, stats.BillGrowth[10].Count)
	require.Equal(t, want, months(stats.PaymentVolumeGrowth))
	require.Equal(t, want, months(stats.BusinessGrowth))
	require.Equal(t, want, months(stats.UserGrowth))
}
