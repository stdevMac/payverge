package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// openingHoursVenue is a Buenos Aires venue (UTC-3) without any hours yet.
func openingHoursVenue(t testing.TB) (*gorm.DB, *database.Business) {
	t.Helper()
	service, table := setupGuestCheckoutTest(t)
	require.NoError(t, service.db.Model(&database.Business{}).Where("id = ?", table.BusinessID).
		Update("timezone", "America/Argentina/Buenos_Aires").Error)
	var business database.Business
	require.NoError(t, service.db.First(&business, table.BusinessID).Error)
	return service.db, &business
}

func addHours(t testing.TB, db *gorm.DB, businessID uint, day time.Weekday, open, closeAt string) {
	t.Helper()
	require.NoError(t, db.Create(&database.BusinessOperatingHours{
		BusinessID: businessID, DayOfWeek: int(day), OpenTime: open, CloseTime: closeAt, IsClosed: open == "",
	}).Error)
}

// addSpecialDate marks a date closed when open is empty.
func addSpecialDate(t testing.TB, db *gorm.DB, businessID uint, date, open, closeAt string) {
	t.Helper()
	day, err := time.Parse("2006-01-02", date)
	require.NoError(t, err)
	row := database.BusinessOperatingException{BusinessID: businessID, ExceptionDate: day, IsClosed: open == ""}
	if open != "" {
		row.OpenTime, row.CloseTime = &open, &closeAt
	}
	require.NoError(t, db.Create(&row).Error)
}

func venueClock(t testing.TB, business *database.Business, wall string) time.Time {
	t.Helper()
	at, err := time.ParseInLocation("2006-01-02 15:04", wall, database.ResolveBusinessLocation(business))
	require.NoError(t, err)
	return at.UTC()
}

func deliveryOpenAt(business *database.Business, at time.Time) (bool, *time.Time) {
	quote := &DeliveryQuoteDTO{}
	err := (&DeliveryService{}).validateDeliveryWindowAt(business,
		&database.DeliverySettings{DeliveryHoursSameAsBusiness: true}, quote, at)
	return err == nil, quote.CutoffAt
}

// Guest ordering and delivery on business hours answer from the same rows.
func requireOpen(t *testing.T, db *gorm.DB, business *database.Business, want bool, walls ...string) {
	t.Helper()
	for _, wall := range walls {
		at := venueClock(t, business, wall)
		require.Equal(t, want, BusinessOpenAt(db, business, at), "guest ordering at %s", wall)
		delivery, _ := deliveryOpenAt(business, at)
		require.Equal(t, want, delivery, "delivery at %s", wall)
	}
}

// 31 December 2026 is a Thursday.
func TestOpeningHoursNewYearsEve(t *testing.T) {
	for name, seed := range map[string]func(t *testing.T, db *gorm.DB, id uint){
		"weekly hours": func(t *testing.T, db *gorm.DB, id uint) {
			addHours(t, db, id, time.Thursday, "18:00", "03:00")
			addHours(t, db, id, time.Friday, "12:00", "22:00")
		},
		"special hours": func(t *testing.T, db *gorm.DB, id uint) {
			addHours(t, db, id, time.Thursday, "12:00", "23:00")
			addHours(t, db, id, time.Friday, "12:00", "22:00")
			addSpecialDate(t, db, id, "2026-12-31", "18:00", "03:00")
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, business := openingHoursVenue(t)
			seed(t, db, business.ID)
			addSpecialDate(t, db, business.ID, "2027-01-01", "", "")

			requireOpen(t, db, business, false, "2026-12-31 17:59")
			requireOpen(t, db, business, true, "2026-12-31 18:00", "2026-12-31 23:59",
				"2027-01-01 00:00", "2027-01-01 00:30", "2027-01-01 02:59")
			requireOpen(t, db, business, false, "2027-01-01 03:01", "2027-01-01 12:30", "2027-01-01 21:00")

			_, cutoff := deliveryOpenAt(business, venueClock(t, business, "2027-01-01 00:30"))
			require.NotNil(t, cutoff)
			require.True(t, cutoff.Equal(venueClock(t, business, "2027-01-01 03:00")), "cutoff %s", cutoff)
		})
	}
}

func TestOpeningHoursOvernightAndSplitPeriods(t *testing.T) {
	db, business := openingHoursVenue(t)
	addHours(t, db, business.ID, time.Thursday, "18:00", "03:00")
	addHours(t, db, business.ID, time.Friday, "", "")
	addHours(t, db, business.ID, time.Saturday, "12:00", "15:00")
	addHours(t, db, business.ID, time.Saturday, "19:00", "23:00")
	addHours(t, db, business.ID, time.Sunday, "20:00", "02:00")

	requireOpen(t, db, business, true, "2027-01-01 00:30", "2027-01-02 12:00", "2027-01-02 14:59",
		"2027-01-02 20:00", "2027-01-03 23:00")
	requireOpen(t, db, business, false, "2027-01-01 03:01", "2027-01-01 20:00", "2027-01-02 16:00",
		// Sunday's own overnight hours do not reach back to Sunday morning.
		"2027-01-03 00:30")
}

func TestOpeningHoursSpecialDateReplacesWeeklyRows(t *testing.T) {
	db, business := openingHoursVenue(t)
	for day := time.Sunday; day <= time.Saturday; day++ {
		addHours(t, db, business.ID, day, "18:00", "02:00")
	}
	addSpecialDate(t, db, business.ID, "2027-01-04", "", "")
	addSpecialDate(t, db, business.ID, "2027-01-07", "12:00", "16:00")

	requireOpen(t, db, business, true, "2027-01-04 01:00") // Sunday's service
	requireOpen(t, db, business, false, "2027-01-04 21:00", "2027-01-05 01:00")
	requireOpen(t, db, business, true, "2027-01-05 21:00", "2027-01-07 13:00")
	requireOpen(t, db, business, false, "2027-01-07 21:00", "2027-01-08 01:00")
}

func TestOpeningHoursEqualTimesMeanAllDay(t *testing.T) {
	db, business := openingHoursVenue(t)
	addHours(t, db, business.ID, time.Monday, "00:00", "00:00")
	addHours(t, db, business.ID, time.Tuesday, "", "")
	addHours(t, db, business.ID, time.Wednesday, "09:00", "09:00")
	addHours(t, db, business.ID, time.Thursday, "", "")

	requireOpen(t, db, business, true, "2027-01-04 00:00", "2027-01-04 08:00", "2027-01-04 23:59",
		"2027-01-06 08:00", "2027-01-06 09:00", "2027-01-06 23:59")
	requireOpen(t, db, business, false, "2027-01-05 00:00", "2027-01-05 12:00", "2027-01-07 09:00")
}

// A missing row keeps its two old meanings: no limit for guests at the table,
// no delivery.
func TestOpeningHoursMissingRows(t *testing.T) {
	db, business := openingHoursVenue(t)
	at := func(wall string) (bool, bool) {
		delivery, _ := deliveryOpenAt(business, venueClock(t, business, wall))
		return BusinessOpenAt(db, business, venueClock(t, business, wall)), delivery
	}

	guests, delivery := at("2027-01-05 04:00")
	require.True(t, guests, "no weekly rows at all")
	require.False(t, delivery)

	addHours(t, db, business.ID, time.Monday, "12:00", "22:00")
	guests, delivery = at("2027-01-05 04:00")
	require.True(t, guests, "Tuesday has no row, Monday has one")
	require.False(t, delivery)

	addSpecialDate(t, db, business.ID, "2027-01-05", "", "")
	guests, delivery = at("2027-01-05 04:00")
	require.False(t, guests, "a special date needs no weekly row")
	require.False(t, delivery)
}

func TestOpeningHoursWhenClocksChange(t *testing.T) {
	db, business := openingHoursVenue(t)
	addHours(t, db, business.ID, time.Saturday, "20:00", "04:00")
	addHours(t, db, business.ID, time.Sunday, "", "")

	business.Timezone = "America/New_York"
	requireOpen(t, db, business, true, "2027-03-14 03:30", "2026-11-01 03:30")
	requireOpen(t, db, business, false, "2027-03-14 04:01", "2026-11-01 04:01")

	// In Chile 6 September 2026 starts at 01:00.
	require.NoError(t, db.Where("business_id = ?", business.ID).Delete(&database.BusinessOperatingHours{}).Error)
	addHours(t, db, business.ID, time.Saturday, "12:00", "00:00")
	addHours(t, db, business.ID, time.Sunday, "", "")
	business.Timezone = "America/Santiago"
	requireOpen(t, db, business, true, "2026-09-05 23:30")
	requireOpen(t, db, business, false, "2026-09-06 01:00")
}

func TestGuestCheckoutOnSpecialDates(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	today := time.Now().UTC().Format("2006-01-02")
	for day := time.Sunday; day <= time.Saturday; day++ {
		addHours(t, service.db, table.BusinessID, day, "00:00", "00:00")
	}
	addSpecialDate(t, service.db, table.BusinessID, today, "", "")

	_, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "closed-date"))
	assertOrderValidationCode(t, err, OrderErrCodeBusinessClosed)

	require.NoError(t, service.db.Where("business_id = ?", table.BusinessID).Delete(&database.BusinessOperatingException{}).Error)
	_, err = service.Checkout(context.Background(), checkoutInput(table.TableCode, "open-date"))
	require.NoError(t, err)
}

// The waiter quotes the service that is running, so it never says "closed" while
// it takes orders.
func TestWaiterQuotesLastNightsHoursUntilTheyEnd(t *testing.T) {
	db, business := openingHoursVenue(t)
	for day := time.Sunday; day <= time.Saturday; day++ {
		addHours(t, db, business.ID, day, "18:00", "02:00")
	}
	addSpecialDate(t, db, business.ID, "2027-01-01", "", "")
	addSpecialDate(t, db, business.ID, "2027-02-10", "09:00", "09:00")
	addSpecialDate(t, db, business.ID, "2027-02-11", "", "")

	for wall, want := range map[string]string{
		"2026-12-31 20:00": "We're open 18:00–02:00 today.",
		"2027-01-01 00:30": "We're open 18:00–02:00 today.",
		"2027-01-01 02:00": "We're closed today.",
		"2027-01-01 20:00": "We're closed today.",
		"2027-01-02 00:30": "We're open 18:00–02:00 today.",
		"2027-02-10 10:00": "We're open 24 hours today.",
		"2027-02-11 05:00": "We're open 00:00–09:00 today.",
		"2027-02-11 09:00": "We're closed today.",
	} {
		at := venueClock(t, business, wall)
		var facts WaiterVisitFacts
		require.NoError(t, facts.SetOpeningHours(db, business, at))
		require.Equal(t, want, WaiterHoursAnswer("en", facts), wall)
		if BusinessOpenAt(db, business, at) {
			require.False(t, facts.TodayClosed, wall)
		}
	}
}

// busyOpeningHours is a venue with two periods a day and a year of special dates.
func busyOpeningHours(t testing.TB) (*gorm.DB, *database.Business) {
	db, business := openingHoursVenue(t)
	for day := time.Sunday; day <= time.Saturday; day++ {
		addHours(t, db, business.ID, day, "12:00", "15:00")
		addHours(t, db, business.ID, day, "19:00", "02:00")
	}
	for i := 0; i < 60; i++ {
		addSpecialDate(t, db, business.ID, time.Date(2026, 1, 2+6*i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), "", "")
	}
	db.Logger = logger.Default.LogMode(logger.Silent)
	return db, business
}

// The check runs on every guest menu read: one read of two weekdays and one of
// two dates, whatever the venue stores.
func TestOpeningHoursReadsAreNarrow(t *testing.T) {
	db, business := busyOpeningHours(t)
	var sqls []string
	var rows []int64
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("opening_hours_shape", func(tx *gorm.DB) {
		sqls = append(sqls, tx.Statement.SQL.String())
		rows = append(rows, tx.RowsAffected)
	}))
	require.True(t, BusinessOpenAt(db, business, venueClock(t, business, "2026-12-23 20:00")))
	require.Len(t, sqls, 2, "%v", sqls)
	for i, sql := range sqls {
		require.NotContains(t, sql, "*")
		require.LessOrEqual(t, rows[i], int64(4), sql)
	}
}

func BenchmarkBusinessOpenAt(b *testing.B) {
	db, business := busyOpeningHours(b)
	for name, wall := range map[string]string{"evening": "2026-12-23 20:00", "closed": "2026-12-23 17:00"} {
		at := venueClock(b, business, wall)
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				BusinessOpenAt(db, business, at)
			}
		})
	}
}

func BenchmarkDeliveryWindow(b *testing.B) {
	_, business := busyOpeningHours(b)
	at := venueClock(b, business, "2026-12-23 12:30")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if open, _ := deliveryOpenAt(business, at); !open {
			b.Fatal(fmt.Errorf("closed"))
		}
	}
}

// OpenTimePassed follows the venue's own hours: split shifts add up, special dates
// replace the week, and time after midnight belongs to the window it falls in.
func TestOpenTimePassed(t *testing.T) {
	db, business := openingHoursVenue(t)
	addHours(t, db, business.ID, time.Monday, "12:00", "16:00") // split shift, 8 hours
	addHours(t, db, business.ID, time.Monday, "20:00", "00:00")
	addHours(t, db, business.ID, time.Friday, "18:00", "02:00")
	addHours(t, db, business.ID, time.Saturday, "18:00", "02:00")
	addHours(t, db, business.ID, time.Wednesday, "06:00", "06:00") // all day, until 06:00 the next
	addHours(t, db, business.ID, time.Thursday, "06:00", "06:00")
	addSpecialDate(t, db, business.ID, "2026-08-17", "09:00", "13:00") // a Monday

	at := func(wall string) time.Time {
		return venueClock(t, business, wall).In(database.ResolveBusinessLocation(business))
	}
	for _, tc := range []struct {
		name, from, to, now string
		day, service        float64
	}{
		{"before opening", "2026-08-10 00:00", "2026-08-11 00:00", "2026-08-10 11:00", 0, 0},
		{"mid lunch", "2026-08-10 00:00", "2026-08-11 00:00", "2026-08-10 14:00", 0.25, 0.25},
		{"between shifts", "2026-08-10 00:00", "2026-08-11 00:00", "2026-08-10 18:00", 0.5, 0.5},
		{"after close", "2026-08-10 00:00", "2026-08-11 00:00", "2026-08-10 23:59", 0.997916, 0.997916},
		{"special date", "2026-08-17 00:00", "2026-08-18 00:00", "2026-08-17 12:00", 0.75, 0.75},
		{"no hours that day", "2026-08-11 00:00", "2026-08-12 00:00", "2026-08-11 20:00", 0, 0},
		{"after midnight with a cutoff", "2026-08-14 04:00", "2026-08-15 04:00", "2026-08-15 00:00", 0.8, 0.75},
		{"last night's tail alone, calendar day", "2026-08-15 00:00", "2026-08-16 00:00", "2026-08-15 01:00", 0, 0},
		{"tail counts once today opened", "2026-08-15 00:00", "2026-08-16 00:00", "2026-08-15 21:00", 5.0 / 8, 0.5},
		{"overlapping hours count once", "2026-08-13 00:00", "2026-08-14 00:00", "2026-08-13 12:00", 0.5, 0.5},
	} {
		day, service, err := OpenTimePassed(db, business.ID, at(tc.from), at(tc.to), at(tc.now))
		require.NoError(t, err, tc.name)
		require.InDelta(t, tc.day, day, 1e-4, tc.name)
		require.InDelta(t, tc.service, service, 1e-4, tc.name)
	}
}

func BenchmarkOpenTimePassed(b *testing.B) {
	db, business := openingHoursVenue(b)
	addHours(b, db, business.ID, time.Friday, "12:00", "16:00")
	addHours(b, db, business.ID, time.Friday, "20:00", "02:00")
	loc := database.ResolveBusinessLocation(business)
	from, to := time.Date(2026, 8, 14, 4, 0, 0, 0, loc), time.Date(2026, 8, 15, 4, 0, 0, 0, loc)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := OpenTimePassed(db, business.ID, from, to, from.Add(17*time.Hour)); err != nil {
			b.Fatal(err)
		}
	}
}
