package services

import "time"

// NextRecurringRunOnOrAfter returns the first occurrence of a recurring
// template's schedule, starting at nextRunOn, that falls on or after the
// calendar day of today. Pass today in the venue's timezone. A nextRunOn that
// is not in the past is returned unchanged.
func NextRecurringRunOnOrAfter(nextRunOn, today time.Time, cadence string, anchorDay int) time.Time {
	day := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	target := day(today)
	next := day(nextRunOn)
	if !next.Before(target) {
		return nextRunOn
	}
	for next.Before(target) {
		next = advanceNextRun(next, cadence, anchorDay)
	}
	return next
}
