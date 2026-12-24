package database

import (
	"time"

	"gorm.io/gorm"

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

// ServiceDayStartMinute reads only a venue's cutoff, for callers that have no
// loaded business. An unknown venue uses midnight.
func ServiceDayStartMinute(db *gorm.DB, businessID uint) int {
	var minutes []int
	if err := db.Model(&Business{}).Where("id = ?", businessID).
		Limit(1).Pluck("service_day_start_minute", &minutes).Error; err != nil || len(minutes) == 0 {
		return 0
	}
	return ClampServiceDayStartMinute(minutes[0])
}
