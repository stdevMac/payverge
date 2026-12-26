package analytics

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Chile skips 00:00-01:00 on 6 September 2026.
func TestGetDailySeriesWhenMidnightIsSkipped(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	loc, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	business := database.Business{Name: "Santiago", Timezone: loc.String()}
	require.NoError(t, db.GetGorm().Create(&business).Error)
	mkPaidBill(t, db, business.ID, "SAT", 700, 0, time.Date(2026, 9, 5, 16, 0, 0, 0, time.UTC))
	mkPaidBill(t, db, business.ID, "TUE", 900, 0, time.Date(2026, 9, 8, 16, 0, 0, 0, time.UTC))

	series, err := NewAnalyticsService(db).GetDailySeries(business.ID,
		time.Date(2026, 9, 4, 0, 0, 0, 0, loc), time.Date(2026, 9, 8, 0, 0, 0, 0, loc))
	require.NoError(t, err)
	got := map[string]float64{}
	var days []string
	for _, bucket := range series.Buckets {
		days = append(days, bucket.Date)
		got[bucket.Date] = bucket.Revenue
	}
	require.Equal(t, []string{"2026-09-04", "2026-09-05", "2026-09-06", "2026-09-07", "2026-09-08"}, days)
	require.Equal(t, 7.0, got["2026-09-05"])
	require.Equal(t, 9.0, got["2026-09-08"])
}

func TestExportEventsToCSVUsesVenueTime(t *testing.T) {
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	number := int64(42)
	out, err := (&AnalyticsService{}).exportEventsToCSV([]database.RecognizedPaymentEvent{{
		BillNumber: "NYE", DisplayNumber: &number, AmountCents: 1000, RecognizedAt: time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC),
	}}, "en", "ARS", loc)
	require.NoError(t, err)
	row := strings.Split(string(out), "\n")[1]
	require.True(t, strings.HasPrefix(row, "2026-12-31 22:00:00,NYE,"), row)
	require.True(t, strings.HasSuffix(row, ",ARS,America/Argentina/Buenos_Aires,42"), row)
}
