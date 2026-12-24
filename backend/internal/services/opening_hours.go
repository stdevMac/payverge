package services

import (
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const civilDate = "2006-01-02"

// openingPeriod is one service, open from start up to but not including end.
type openingPeriod struct{ start, end time.Time }

// openingState is what a venue's hours say about one moment.
type openingState struct {
	configured bool // today has a weekly row or a special date
	opensToday bool // today has at least one usable period
	open       bool
	closesAt   time.Time // end of the current period, when open
}

// openingStateAt is the one reading of opening hours for guest ordering, the
// guest menu, the AI waiter and delivery. The venue is open during any of
// today's periods, and until the close of a period of yesterday that runs past
// midnight. A special date replaces the weekly rows of its own date, so New
// Year's Eve runs to its end although 1 January is closed.
func openingStateAt(db *gorm.DB, businessID uint, now time.Time, loc *time.Location) (openingState, error) {
	days, err := loadOpeningDays(db, businessID, now, loc)
	if err != nil {
		return openingState{}, err
	}
	state := openingState{configured: len(days.todayRows) > 0, opensToday: len(days.today) > 0}
	period, open := periodAt(days.yesterday, now)
	if !open {
		period, open = periodAt(days.today, now)
	}
	if open {
		state.open, state.closesAt = true, period.end
	}
	return state, nil
}

// openingDays is what the hours say about the venue's current date and the one before.
type openingDays struct {
	yesterday, today []openingPeriod
	todayRows        []database.BusinessOperatingHours
}

func loadOpeningDays(db *gorm.DB, businessID uint, now time.Time, loc *time.Location) (openingDays, error) {
	local := now.In(loc)
	// Noon exists on every date; midnight does not where clocks change then.
	today := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc)
	yesterday := today.AddDate(0, 0, -1)
	hours, specialDates, err := database.GetOperatingHoursForDates(db, businessID, yesterday, today)
	if err != nil {
		return openingDays{}, err
	}
	todayRows := openingRowsForDate(today, hours, specialDates)
	return openingDays{
		yesterday: openingPeriods(yesterday, openingRowsForDate(yesterday, hours, specialDates)),
		today:     openingPeriods(today, todayRows),
		todayRows: todayRows,
	}, nil
}

func periodAt(periods []openingPeriod, now time.Time) (openingPeriod, bool) {
	for _, period := range periods {
		if !now.Before(period.start) && now.Before(period.end) {
			return period, true
		}
	}
	return openingPeriod{}, false
}

// SetOpeningHours fills in the hours the AI waiter quotes. While only last
// night's service is still running those are its hours, so the waiter does not
// say "closed today" while it takes orders; otherwise they are today's.
func (facts *WaiterVisitFacts) SetOpeningHours(db *gorm.DB, business *database.Business, now time.Time) error {
	days, err := loadOpeningDays(db, business.ID, now, database.ResolveBusinessLocation(business))
	if err != nil {
		return err
	}
	lastNight, running := periodAt(days.yesterday, now)
	if _, openToday := periodAt(days.today, now); running && !openToday {
		facts.HoursKnown, facts.TodayClosed = true, false
		facts.TodayOpen, facts.TodayClose = lastNight.start.Format("15:04"), lastNight.end.Format("15:04")
		return nil
	}
	facts.TodayOpen, facts.TodayClose, facts.TodayClosed, facts.HoursKnown =
		BuildWaiterHoursFacts(days.todayRows, business.Timezone, now)
	return nil
}

// openingRowsForDate returns the hours that apply on date: its special date when
// there is one, otherwise the rows of its weekday.
func openingRowsForDate(date time.Time, hours []database.BusinessOperatingHours, specialDates []database.BusinessOperatingException) []database.BusinessOperatingHours {
	weekday := int(date.Weekday())
	for _, special := range specialDates {
		if special.ExceptionDate.UTC().Format(civilDate) != date.Format(civilDate) {
			continue
		}
		row := database.BusinessOperatingHours{DayOfWeek: weekday, IsClosed: special.IsClosed}
		if special.OpenTime != nil {
			row.OpenTime = *special.OpenTime
		}
		if special.CloseTime != nil {
			row.CloseTime = *special.CloseTime
		}
		return []database.BusinessOperatingHours{row}
	}
	var rows []database.BusinessOperatingHours
	for _, row := range hours {
		if row.DayOfWeek == weekday {
			rows = append(rows, row)
		}
	}
	return rows
}

// openingPeriods resolves the rows of one date. A closed row closes the whole
// date, and a row with an unreadable time is never open.
func openingPeriods(date time.Time, rows []database.BusinessOperatingHours) []openingPeriod {
	periods := make([]openingPeriod, 0, len(rows))
	for _, row := range rows {
		if row.IsClosed {
			return nil
		}
		start, openErr := venueClockOn(date, row.OpenTime)
		end, closeErr := venueClockOn(date, row.CloseTime)
		if openErr != nil || closeErr != nil {
			continue
		}
		if !end.After(start) {
			// Equal times mean 24 hours: open all of this date as well.
			if end.Equal(start) {
				start, _ = venueClockOn(date, "00:00")
			}
			end, _ = venueClockOn(date.AddDate(0, 0, 1), row.CloseTime)
		}
		periods = append(periods, openingPeriod{start: start, end: end})
	}
	return periods
}

// venueClockOn is a wall clock on date, in the location of date. A time skipped
// by a clock change at midnight is the first one after it, never the evening before.
func venueClockOn(date time.Time, clock string) (time.Time, error) {
	at, err := parseSimpleClock(date, clock, date.Location())
	if err == nil && at.Day() != date.Day() {
		at = at.Add(time.Hour)
	}
	return at, err
}

// BusinessOpenAt reports whether opening hours let guests order now. A date
// without a weekly row or special date has no hours-based restriction.
func BusinessOpenAt(tx *gorm.DB, business *database.Business, now time.Time) bool {
	if tx == nil || business == nil {
		return false
	}
	loc := database.ResolveLocation(strings.TrimSpace(business.Timezone))
	state, err := openingStateAt(tx, business.ID, now, loc)
	return err == nil && (state.open || !state.configured)
}
