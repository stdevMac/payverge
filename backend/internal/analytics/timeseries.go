package analytics

import (
	"fmt"
	"time"

	"github.com/stdevmac/payverge/backend/internal/reporting"
)

// GetDailySeries returns one zero-filled bucket per service day in [from, to],
// both read as calendar dates in their own location,
// aggregating recognized payments in a single GROUP BY query. Mirrors the
// recognized-payments CTE pattern used by GetPaymentWindowSummary: a bill counts
// on a day only when it brought money in that day, so a refunded bill does not
// lower the average ticket.
//
// Window widening: recognizedPaymentBillAmountsSubquerySQL uses half-open
// [from, to) comparisons. To ensure that every event whose stored timestamp
// falls on any day within [from_day, to_day] is included, the query's
// effective window is widened to [start-of-from-day, start-of-day-after-to)
// before being passed to the subquery builder.  enumerateDays still receives
// the original from/to so the bucket labels are not affected.
func (s *AnalyticsService) GetDailySeries(businessID uint, from, to time.Time) (*DailySeries, error) {
	// Widen the time window to cover whole days so the half-open [from,to)
	// window includes every event on every day in the series range.
	queryFrom := reporting.ServiceDayOn(from, s.serviceDayMinute, from.Location())
	queryTo := reporting.ServiceDayOn(reporting.AddDays(to, 1), s.serviceDayMinute, to.Location())

	recognizedSQL, args := s.recognizedPaymentBillAmountsSubquerySQL(businessID, queryFrom, queryTo)
	recognizedCTE := s.recognizedEventsCTE(recognizedSQL)
	// Bucket each day label in the window's location (business TZ) so a
	// late-local sale isn't filed under the UTC calendar day. A sale before the
	// service-day cutoff belongs to the day before.
	dayExpr := dayExpressionForDialect(s.db.GetGorm().Name(), "recognized_events.recognized_at", from.Location(), s.serviceDayMinute)

	var rows []struct {
		Day              string `gorm:"column:day"`
		RevenueCents     int64  `gorm:"column:revenue_cents"`
		TipCents         int64  `gorm:"column:tip_cents"`
		TransactionCount int    `gorm:"column:transaction_count"`
		BillCount        int    `gorm:"column:bill_count"`
	}
	if err := s.db.GetGorm().Raw(fmt.Sprintf(`
		WITH %s,
		bill_days AS (
			SELECT
				%s AS day,
				recognized_events.bill_id,
				SUM(recognized_events.amount_cents) AS amount_cents,
				SUM(recognized_events.tip_cents) AS tip_cents,
				-- A refund is a negative event, not one more payment.
				SUM(CASE WHEN `+recognizedPaymentCountedSQL+` THEN 1 ELSE 0 END) AS event_count,
				CASE WHEN `+recognizedBillCountedSQL+` THEN 1 ELSE 0 END AS bill_count
			FROM recognized_events
			GROUP BY 1, recognized_events.bill_id
		)
		SELECT
			day,
			COALESCE(SUM(amount_cents), 0) AS revenue_cents,
			COALESCE(SUM(tip_cents), 0) AS tip_cents,
			SUM(event_count) AS transaction_count,
			COALESCE(SUM(bill_count), 0) AS bill_count
		FROM bill_days
		GROUP BY day
		ORDER BY day
	`, recognizedCTE, dayExpr), args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to aggregate daily series: %w", err)
	}

	byDay := make(map[string]DailyBucket, len(rows))
	for _, r := range rows {
		revenue := centsToDollars(r.RevenueCents)
		bucket := DailyBucket{
			Date:         r.Day,
			Revenue:      revenue,
			Tips:         centsToDollars(r.TipCents),
			Bills:        r.BillCount,
			Transactions: r.TransactionCount,
		}
		if r.BillCount > 0 {
			bucket.AverageTicket = revenue / float64(r.BillCount)
		}
		byDay[r.Day] = bucket
	}

	days := enumerateDays(from, to)
	buckets := make([]DailyBucket, 0, len(days))
	for _, day := range days {
		if b, ok := byDay[day]; ok {
			buckets = append(buckets, b)
		} else {
			buckets = append(buckets, DailyBucket{Date: day})
		}
	}

	return &DailySeries{
		Buckets: buckets,
		Range:   DateRange{From: days[0], To: days[len(days)-1]},
	}, nil
}

// dayExpressionForDialect returns a SQL expression that renders the date
// portion ("YYYY-MM-DD") of a timestamp column in the business's local calendar
// (loc), parallel to hourExpressionForDialect. loc==UTC (or nil) buckets on the
// stored UTC value, preserving the original SQL. serviceDayMinute moves the wall
// clock back by the cutoff first, so 01:30 with a 04:00 cutoff is the day before.
func dayExpressionForDialect(dialectName, column string, loc *time.Location, serviceDayMinute int) string {
	col := localizedTimestampExpr(dialectName, column, loc)
	if dialectName == "sqlite" {
		if serviceDayMinute > 0 {
			return fmt.Sprintf("strftime('%%Y-%%m-%%d', %s, '-%d minutes')", col, serviceDayMinute)
		}
		return fmt.Sprintf("strftime('%%Y-%%m-%%d', %s)", col)
	}
	if serviceDayMinute > 0 {
		return fmt.Sprintf("to_char(%s - INTERVAL '%d minutes', 'YYYY-MM-DD')", col, serviceDayMinute)
	}
	return fmt.Sprintf("to_char(%s, 'YYYY-MM-DD')", col)
}

// DailyBucket is one day's aggregated analytics, money in dollars.
type DailyBucket struct {
	Date          string  `json:"date"`
	Revenue       float64 `json:"revenue"`
	Tips          float64 `json:"tips"`
	Bills         int     `json:"bills"`
	Transactions  int     `json:"transactions"`
	AverageTicket float64 `json:"average_ticket"`
}

// DateRange is the inclusive window the series covers.
type DateRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// DailySeries is a continuous (zero-filled) per-day series.
type DailySeries struct {
	Buckets []DailyBucket `json:"buckets"`
	Range   DateRange     `json:"range"`
}

// dateLayout is the canonical day key/format used across the series.
const dateLayout = "2006-01-02"

// enumerateDays returns every day key from `from` to `to` inclusive,
// both read as calendar dates in their own location. It steps through UTC
// dates: a local midnight that a clock change skips would repeat the day before.
func enumerateDays(from, to time.Time) []string {
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	var days []string
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d.Format(dateLayout))
	}
	return days
}
