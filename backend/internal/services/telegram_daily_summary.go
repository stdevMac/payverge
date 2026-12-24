package services

import (
	"encoding/json"
	"log"
	"math"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/reporting"
)

// telegramDailySummaryHour is the venue's local hour from which the summary of the
// last finished service day is sent.
const telegramDailySummaryHour = 8

// enqueueTelegramDailySummaries queues yesterday's summary for every venue whose
// Telegram daily summary is on. It stands on its own, so the setting works without
// the email report. It runs every minute: one query finds the venues and one finds
// the summaries that already exist; only a missing one reads sales.
func (rs *ReportScheduler) enqueueTelegramDailySummaries(now time.Time) {
	if rs == nil || rs.db == nil || rs.analyticsServ == nil ||
		!PluginDeliveryEnabled("telegram") || !pluginNotificationEventEnabled("telegram", PluginEventDailySummary) {
		return
	}
	gdb := rs.db.GetGorm()
	var rows []struct {
		database.Business
		PluginConfig string `gorm:"column:plugin_config"`
	}
	if err := gdb.Raw(`
		SELECT b.id, b.timezone, b.service_day_start_minute, b.default_currency, b.display_currency, b.created_at,
			COALESCE(bp.config, '') AS plugin_config
		FROM business_plugins bp
		JOIN plugins p ON p.id = bp.plugin_id
		JOIN businesses b ON b.id = bp.business_id
		WHERE p.name = 'telegram' AND p.is_active = ? AND bp.is_enabled = ?
			AND b.is_active = ? AND b.closed_at IS NULL
	`, true, true, true).Scan(&rows).Error; err != nil {
		log.Printf("Error loading venues for the Telegram daily summary: %v", err)
		return
	}

	type dueSummary struct {
		business   *database.Business
		start, end time.Time
	}
	due := make([]dueSummary, 0, len(rows))
	ids := make([]uint, 0, len(rows))
	for i := range rows {
		var config map[string]interface{}
		if json.Unmarshal([]byte(rows[i].PluginConfig), &config) != nil ||
			!telegramConnectionConfigured(config) || !TelegramEventNotificationEnabled(config, PluginEventDailySummary) {
			continue
		}
		business := &rows[i].Business
		loc := database.ResolveBusinessLocation(business)
		if now.In(loc).Hour() < telegramDailySummaryHour {
			continue
		}
		end := reporting.ServiceDayStart(now, loc, business.ServiceDayStartMinute)
		if !business.CreatedAt.Before(end) {
			continue // opened today: there is no yesterday to report
		}
		start := reporting.ServiceDayOn(reporting.AddDays(end, -1), business.ServiceDayStartMinute, loc)
		due = append(due, dueSummary{business: business, start: start, end: end})
		ids = append(ids, business.ID)
	}
	if len(due) == 0 {
		return
	}

	type summaryKey struct {
		BusinessID uint
		EventID    string
	}
	var existing []summaryKey
	if err := gdb.Model(&database.PluginNotificationDelivery{}).
		Select("business_id", "event_id").
		Where("plugin_name = ? AND event_type = ? AND business_id IN ? AND created_at >= ?",
			"telegram", PluginEventDailySummary, ids, now.UTC().AddDate(0, 0, -3)).
		Scan(&existing).Error; err != nil {
		log.Printf("Error loading queued Telegram daily summaries: %v", err)
		return
	}
	queued := make(map[summaryKey]bool, len(existing))
	for _, key := range existing {
		queued[key] = true
	}

	for _, d := range due {
		if queued[summaryKey{d.business.ID, telegramDailySummaryEventID(d.start.Format(time.DateOnly))}] {
			continue
		}
		report, err := rs.analyticsServ.GetPaymentWindowSummary(d.business.ID, d.start, d.end)
		if err != nil {
			log.Printf("Error building Telegram daily summary for business ID %d: %v", d.business.ID, err)
			continue
		}
		var reservations int64
		if err := gdb.Model(&database.TableReservation{}).
			Where("business_id = ? AND status NOT IN ? AND reservation_time >= ? AND reservation_time < ?",
				d.business.ID, []string{"cancelled", "no_show", "waitlist"}, d.start.UTC(), d.end.UTC()).
			Count(&reservations).Error; err != nil {
			log.Printf("Error counting reservations for the Telegram daily summary of business ID %d: %v", d.business.ID, err)
			continue
		}
		if _, err := EnqueueTelegramDailySummary(PluginDailySummary{
			BusinessID:       d.business.ID,
			Date:             time.Date(d.start.Year(), d.start.Month(), d.start.Day(), 0, 0, 0, 0, time.UTC),
			RevenueCents:     int64(math.Round(report.TotalRevenue * 100)),
			OrderCount:       report.BillCount,
			PaymentCount:     report.TransactionCount,
			ReservationCount: int(reservations),
			Currency:         resolveReportCurrency(d.business),
			GeneratedAt:      now.UTC(),
		}); err != nil {
			log.Printf("Error enqueueing Telegram daily summary for business ID %d: %v", d.business.ID, err)
		}
	}
}
