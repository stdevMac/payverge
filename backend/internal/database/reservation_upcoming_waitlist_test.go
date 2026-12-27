package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGetUpcomingReservationsCanLeaveOutTheWaitlist(t *testing.T) {
	setupReservationPerfTestDB(t, nil)
	business := helperReservationPerfBusiness(t)
	evening := time.Now().UTC().Add(time.Hour)
	for i := 0; i < 3; i++ {
		createTestReservationRecord(t, business.ID, evening.Add(time.Duration(i)*time.Minute), "waitlist", 2)
	}
	createTestReservationRecord(t, business.ID, evening.Add(time.Hour), "pending", 2)
	createTestReservationRecord(t, business.ID, evening.Add(2*time.Hour), "confirmed", 2)

	statuses := func(excludeWaitlist bool) []string {
		rows, err := GetUpcomingReservations(business.ID, 3, excludeWaitlist)
		require.NoError(t, err)
		var got []string
		for _, row := range rows {
			got = append(got, row.Status)
		}
		return got
	}
	require.Equal(t, []string{"waitlist", "waitlist", "waitlist"}, statuses(false))
	require.Equal(t, []string{"pending", "confirmed"}, statuses(true))
}

func BenchmarkGetUpcomingReservations(b *testing.B) {
	setupReservationPerfTestDB(b, nil)
	business := helperReservationPerfBusiness(b)
	evening := time.Now().UTC().Add(time.Hour)
	rows := make([]TableReservation, 200)
	for i := range rows {
		status := "waitlist"
		if i%2 == 1 {
			status = "confirmed"
		}
		rows[i] = TableReservation{
			BusinessID:      business.ID,
			CustomerName:    "Guest",
			PartySize:       2,
			ReservationTime: evening.Add(time.Duration(i) * time.Minute),
			Duration:        60,
			Status:          status,
		}
	}
	require.NoError(b, db.CreateInBatches(rows, 50).Error)
	for _, exclude := range []bool{false, true} {
		name := "all"
		if exclude {
			name = "without_waitlist"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := GetUpcomingReservations(business.ID, 50, exclude); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
