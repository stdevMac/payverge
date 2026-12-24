package database

import (
	"fmt"
	"time"
)

// PayrollRunCost is a narrow projection of a paid payroll run for labor-cost
// proration. GrossTotal+BonusTotal is the operator's labor outflow (deductions
// are withheld from gross, not an operator saving, so they are not subtracted).
type PayrollRunCost struct {
	ID          uint
	PeriodStart time.Time
	PeriodEnd   time.Time
	GrossTotal  int64
	BonusTotal  int64
}

// PayrollWindowStartDay is the first calendar day a window starting at start
// touches, read in start's own location, as the UTC midnight payroll periods are
// stored at. Compare it with period_end (>=).
func PayrollWindowStartDay(start time.Time) time.Time {
	return NormalizeWeekStart(start)
}

// PayrollWindowEndDay is the day after the last calendar day a window with the
// exclusive bound end touches, read in end's own location, at UTC midnight.
// Compare it with period_start (<).
func PayrollWindowEndDay(end time.Time) time.Time {
	return NormalizeWeekStart(end.Add(-time.Nanosecond)).AddDate(0, 0, 1)
}

// GetPaidPayrollRunsOverlapping returns PAID runs whose work period
// overlaps [start,end). Payroll periods are inclusive calendar days stored at
// UTC midnight, so the window is compared by the calendar days it touches in the
// bounds' own location: pass them in the venue's timezone. ONE projected query — no
// LineItems Preload, no SELECT *. Windowing is on the work period (labor
// incurred), distinct from ListPayrollRuns which windows paid runs by paid_at.
func (db *DB) GetPaidPayrollRunsOverlapping(businessID uint, start, end time.Time) ([]PayrollRunCost, error) {
	firstDay, dayAfterLast := PayrollWindowStartDay(start), PayrollWindowEndDay(end)
	var rows []PayrollRunCost
	if err := db.GetGorm().
		Model(&PayrollRun{}).
		Where("business_id = ? AND status = ? AND period_end >= ? AND period_start < ?",
			businessID, PayrollRunStatusPaid, firstDay, dayAfterLast).
		Select("id, period_start, period_end, gross_total, bonus_total").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("GetPaidPayrollRunsOverlapping businessID=%d: %w", businessID, err)
	}
	return rows, nil
}
