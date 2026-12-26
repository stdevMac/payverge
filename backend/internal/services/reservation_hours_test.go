package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// nextWeekdayAt returns the next UTC occurrence of weekday at hour:minute
// that is at least a day ahead, so min-advance and "today" never swallow it.
func nextWeekdayAt(weekday time.Weekday, hour, minute int) time.Time {
	now := time.Now().UTC()
	days := (int(weekday) - int(now.Weekday()) + 7) % 7
	if days == 0 {
		days = 7
	}
	return time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.UTC).AddDate(0, 0, days)
}

func TestReservationMissingWeekdayHoursAreClosed(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "reservation-monday-only")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.DefaultDuration = 90
		settings.SlotIntervalMinutes = 30
		settings.MinAdvanceMinutes = 0
		settings.ServiceBufferMinutes = 0
	})

	require.NoError(t, db.Where("business_id = ?", business.ID).Delete(&database.BusinessOperatingHours{}).Error)
	require.NoError(t, db.Create(&database.BusinessOperatingHours{
		BusinessID: business.ID,
		DayOfWeek:  int(time.Monday),
		OpenTime:   "11:00",
		CloseTime:  "22:00",
		IsClosed:   false,
	}).Error)

	monday := nextWeekdayAt(time.Monday, 18, 0)
	tuesday := nextWeekdayAt(time.Tuesday, 18, 0)
	publicBusiness := publicBusinessForTest(t, business.ID)

	tuesdayAvailability, err := service.GetPublicAvailability(publicBusiness, tuesday, 2)
	require.NoError(t, err)
	assert.Empty(t, tuesdayAvailability.AvailableSlots)

	_, err = service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName:    "Tuesday Guest",
		CustomerPhone:   "5550100202",
		CustomerEmail:   "tuesday@example.test",
		PartySize:       2,
		ReservationTime: tuesday.Format(time.RFC3339),
		Source:          "customer",
	}, "customer", true)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "closed")

	mondayAvailability, err := service.GetPublicAvailability(publicBusiness, monday, 2)
	require.NoError(t, err)
	require.NotEmpty(t, mondayAvailability.AvailableSlots)
	openSlots := 0
	for _, slot := range mondayAvailability.AvailableSlots {
		if slot.AvailableTables > 0 {
			openSlots++
		}
	}
	assert.Greater(t, openSlots, 0)
}

// A venue that stays open at midnight takes bookings that run into the next
// day. One that closes, or whose kitchen closes, does not.
func TestReservationPastMidnight(t *testing.T) {
	type hours struct{ open, close, kitchen string }
	allDay := hours{open: "00:00", close: "00:00"}
	for name, tc := range map[string]struct {
		saturday, sunday []hours
		sundayClosed     bool // by a holiday
		hour, minute     int  // on Saturday; 24 and more is Sunday
		fits             bool
	}{
		"open 24 hours":                        {saturday: []hours{allDay}, sunday: []hours{allDay}, hour: 23, fits: true},
		"open 24 hours, after midnight":        {saturday: []hours{allDay}, sunday: []hours{allDay}, hour: 24, fits: true},
		"24 hours, closed next day":            {saturday: []hours{allDay}, hour: 23},
		"24 hours, holiday next day":           {saturday: []hours{allDay}, sunday: []hours{allDay}, sundayClosed: true, hour: 23},
		"24 hours, ends when the holiday does": {saturday: []hours{allDay}, sunday: []hours{allDay}, sundayClosed: true, hour: 22, fits: true},
		"24 hours, kitchen closes":             {saturday: []hours{{"00:00", "00:00", "23:30"}}, sunday: []hours{allDay}, hour: 23},
		"runs past midnight":                   {saturday: []hours{{open: "18:00", close: "02:00"}}, hour: 23, fits: true},
		"runs past midnight, too late":         {saturday: []hours{{open: "18:00", close: "02:00"}}, hour: 24, minute: 30},
		"closes at midnight":                   {saturday: []hours{{open: "18:00", close: "00:00"}}, sunday: []hours{{open: "18:00", close: "00:00"}}, hour: 23},
		"windows meet at midnight":             {saturday: []hours{{open: "18:00", close: "00:00"}}, sunday: []hours{{open: "00:00", close: "03:00"}, {open: "18:00", close: "23:00"}}, hour: 23, fits: true},
		"windows meet at midnight, too late":   {saturday: []hours{{open: "18:00", close: "00:00"}}, sunday: []hours{{open: "00:00", close: "00:30"}}, hour: 23},
		"windows meet after midnight":          {saturday: []hours{{open: "18:00", close: "02:00"}}, sunday: []hours{{open: "02:00", close: "12:00"}}, hour: 25, fits: true},
		"windows meet in the afternoon":        {saturday: []hours{{open: "12:00", close: "16:00"}, {open: "16:00", close: "22:00"}}, hour: 15, fits: true},
		"gap in the afternoon":                 {saturday: []hours{{open: "12:00", close: "16:00"}, {open: "16:30", close: "22:00"}}, hour: 15},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			require.NoError(t, db.AutoMigrate(&database.BusinessOperatingException{}))
			service := NewReservationService(db)
			business := createTestHospitalityBusiness(t, db, "past-midnight")
			require.NoError(t, db.Model(business).Update("timezone", "America/Argentina/Buenos_Aires").Error)
			createTestTable(t, db, business.ID, "Main", 4)
			configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
				settings.DefaultDuration = 120
				settings.SlotIntervalMinutes = 30
				settings.MinAdvanceMinutes = 0
				settings.ServiceBufferMinutes = 0
			})
			require.NoError(t, db.Where("business_id = ?", business.ID).Delete(&database.BusinessOperatingHours{}).Error)
			for day, windows := range map[time.Weekday][]hours{time.Saturday: tc.saturday, time.Sunday: tc.sunday} {
				for _, window := range windows {
					row := &database.BusinessOperatingHours{BusinessID: business.ID, DayOfWeek: int(day), OpenTime: window.open, CloseTime: window.close}
					if window.kitchen != "" {
						row.KitchenCloseTime = &window.kitchen
					}
					require.NoError(t, db.Create(row).Error)
				}
			}
			loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
			require.NoError(t, err)
			// Far ahead: past holidays are not read.
			service.now = func() time.Time { return time.Date(2032, 3, 1, 12, 0, 0, 0, loc) }
			if tc.sundayClosed {
				require.NoError(t, db.Create(&database.BusinessOperatingException{
					BusinessID: business.ID, ExceptionDate: time.Date(2032, 3, 7, 0, 0, 0, 0, time.UTC), IsClosed: true,
				}).Error)
			}
			at := time.Date(2032, 3, 6, tc.hour, tc.minute, 0, 0, loc)

			// The slots and the booking agree.
			offered := map[string]int{}
			for _, date := range []int{6, 7} {
				availability, err := service.GetPublicAvailability(publicBusinessForTest(t, business.ID), time.Date(2032, 3, date, 12, 0, 0, 0, loc), 2)
				require.NoError(t, err)
				for _, slot := range availability.AvailableSlots {
					require.NotContains(t, offered, slot.Time, "each time is listed once")
					offered[slot.Time] = slot.AvailableTables
				}
			}
			assert.Equal(t, tc.fits, offered[at.UTC().Format(time.RFC3339)] > 0)
			_, err = service.CreateReservation(business.ID, CreateReservationInput{
				CustomerName: "Late", CustomerPhone: "5550100202", CustomerEmail: "late@example.test",
				PartySize: 2, ReservationTime: at.Format(time.RFC3339),
			}, "customer", true)
			if tc.fits {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

// On the day the clock goes back, a venue open 24 hours is open for 25.
func TestOperatingPeriodFollowsTheClockChange(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	period, err := buildOperatingPeriod(time.Date(2026, 11, 1, 0, 0, 0, 0, loc), "00:00", "00:00", nil, loc)
	require.NoError(t, err)
	assert.True(t, period.end.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, loc)), period.end)
}
