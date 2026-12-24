package database

import (
	"time"

	"github.com/stdevmac/payverge/backend/internal/reporting"
)

// ClampServiceDayStartMinute keeps a service-day cutoff in [0, 1439].
func ClampServiceDayStartMinute(minute int) int {
	if minute < 0 || minute >= 24*60 {
		return 0
	}
	return minute
}

// ServiceDayStart returns the start instant of the service day containing t
// in loc. The rule itself lives in reporting.ServiceDayStart.
func ServiceDayStart(t time.Time, loc *time.Location, startMinute int) time.Time {
	return reporting.ServiceDayStart(t, loc, startMinute)
}
