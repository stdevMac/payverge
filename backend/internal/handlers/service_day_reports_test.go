package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/accounting"
	"github.com/stdevmac/payverge/backend/internal/analytics"
	"github.com/stdevmac/payverge/backend/internal/database"
)

// One bar closing at 04:00: sales at 01:30 belong to the evening before on every
// screen, while ledger entries stay on the date somebody typed.
func TestSalesScreensAgreeOnServiceDay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xServiceDay")
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Model(business).Updates(map[string]any{
		"timezone": loc.String(), "service_day_start_minute": 240,
	}).Error)

	at := func(day, hour, minute int) time.Time { return time.Date(2026, 8, day, hour, minute, 0, 0, loc).UTC() }
	createAnalyticsHandlerRecognizedPayment(t, business.ID, 1000, 0, at(16, 1, 30), "sd_night_before") // Saturday the 15th
	createAnalyticsHandlerRecognizedPayment(t, business.ID, 2000, 0, at(16, 22, 0), "sd_evening")
	createAnalyticsHandlerRecognizedPayment(t, business.ID, 4000, 0, at(17, 1, 30), "sd_after_midnight") // Sunday the 16th
	createAnalyticsHandlerRecognizedPayment(t, business.ID, 8000, 0, at(17, 5, 0), "sd_next_day")
	for day, cents := range map[int]int64{16: 500, 17: 700} {
		require.NoError(t, database.GetDB().Create(&database.ManualLedgerEntry{
			BusinessID: business.ID, EntryType: database.AccountingEntryTypeExpense, Category: "other",
			Amount: cents, Currency: "USD", OccurredAt: time.Date(2026, 8, day, 3, 0, 0, 0, loc).UTC(),
		}).Error)
	}

	// Monday the 17th at 20:00.
	handler := NewAnalyticsHandler(database.GetDBWrapper())
	handler.analytics = analytics.NewAnalyticsService(database.GetDBWrapper()).WithClock(func() time.Time { return at(17, 20, 0) })
	books := NewAccountingHandler(database.GetDBWrapper())

	router := newOwnerAnalyticsTestRouter("0xServiceDay")
	router.GET("/b/:id/sales", handler.GetSalesAnalytics)
	router.GET("/b/:id/series", handler.GetTimeseries)
	router.GET("/b/:id/dashboard", handler.GetDashboardSummary)
	router.GET("/b/:id/summary", books.GetSummary)
	router.GET("/b/:id/pnl", books.GetProfitLoss)
	router.GET("/b/:id/entries.csv", books.ExportEntriesCSV)
	get := func(path string) map[string]any {
		t.Helper()
		w := performAccountingRequest(t, router, http.MethodGet, fmt.Sprintf("/b/%d/%s", business.ID, path), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var body struct{ Data map[string]any }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body.Data
	}

	const sunday = 60.0
	assert.InDelta(t, sunday, get("sales?start=2026-08-16&end=2026-08-16")["total_revenue"], 0.001)
	assert.InDelta(t, sunday, get("sales?period=custom&date=2026-08-16")["total_revenue"], 0.001)
	buckets := get("series?from=2026-08-16&to=2026-08-16")["buckets"].([]any)
	require.Len(t, buckets, 1)
	assert.InDelta(t, sunday, buckets[0].(map[string]any)["revenue"], 0.001)

	books16 := get("summary?start=2026-08-16&end=2026-08-16")
	assert.InDelta(t, sunday, books16["auto_income_total"], 0.001)
	assert.InDelta(t, 5, books16["expense_total"], 0.001, "an entry dated the 16th stays on the 16th")
	pnl := get("pnl?compare=prev&start=2026-08-16&end=2026-08-16")
	assert.InDelta(t, sunday, pnl["current"].(map[string]any)["revenue"], 0.001)
	assert.InDelta(t, 5, pnl["current"].(map[string]any)["opex"], 0.001)
	assert.InDelta(t, 10, pnl["previous"].(map[string]any)["revenue"], 0.001, "Saturday's service day")

	csv := performAccountingRequest(t, router, http.MethodGet, fmt.Sprintf("/b/%d/entries.csv?start=2026-08-16&end=2026-08-16", business.ID), nil)
	require.Equal(t, http.StatusOK, csv.Code, csv.Body.String())
	assert.Contains(t, csv.Body.String(), "5.00")
	assert.NotContains(t, csv.Body.String(), "7.00")

	// The week that started on Monday the 17th at 04:00 does not contain Sunday night.
	assert.InDelta(t, 80, get("sales?period=week")["total_revenue"], 0.001)
	assert.InDelta(t, 80, get("dashboard")["week"].(map[string]any)["revenue"], 0.001)
}

func TestPreviousPeriodKeepsServiceDayCutoff(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	// Two service days after the clocks moved forward on 2026-03-08.
	start := time.Date(2026, 3, 9, 4, 0, 0, 0, loc)
	end := time.Date(2026, 3, 11, 4, 0, 0, 0, loc)
	prevStart, prevEnd := previousPeriodWindow(start.UTC(), end.UTC(), loc)
	assert.True(t, prevStart.Equal(time.Date(2026, 3, 7, 4, 0, 0, 0, loc)), prevStart.In(loc).String())
	assert.True(t, prevEnd.Equal(start))
}

// The clock stamps a payroll payment, so one made at 01:30 is part of the evening
// before on every accounting screen, and of that day's closed books.
func TestPayrollPaidAfterMidnightFollowsServiceDay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPayrollServiceDay")
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	require.NoError(t, db.Model(business).Updates(map[string]any{
		"timezone": loc.String(), "service_day_start_minute": 240,
	}).Error)
	addRun := func(cents int64, periodDay int, paidAt *time.Time) *database.PayrollRun {
		t.Helper()
		run := &database.PayrollRun{
			BusinessID: business.ID, Currency: "USD", Status: database.PayrollRunStatusDraft,
			PeriodStart: time.Date(2026, 8, periodDay, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 8, periodDay, 0, 0, 0, 0, time.UTC),
			GrossTotal: cents, NetTotal: cents, PaidAt: paidAt,
		}
		if paidAt != nil {
			run.Status = database.PayrollRunStatusPaid
		}
		require.NoError(t, db.Create(run).Error)
		return run
	}
	at := func(day, hour, minute int) *time.Time {
		v := time.Date(2026, 8, day, hour, minute, 0, 0, loc).UTC()
		return &v
	}
	addRun(10000, 1, at(14, 1, 30)) // Thursday the 13th
	addRun(20000, 2, at(15, 1, 30)) // Friday the 14th
	addRun(40000, 3, at(15, 5, 0))  // Saturday the 15th
	addRun(99900, 15, nil)          // a draft for Saturday stays on its calendar period

	books := NewAccountingHandler(database.GetDBWrapper())
	router := newOwnerAnalyticsTestRouter("0xPayrollServiceDay")
	router.GET("/b/:id/summary", books.GetSummary)
	router.GET("/b/:id/pnl", books.GetProfitLoss)
	router.GET("/b/:id/series", books.GetTimeseries)
	router.GET("/b/:id/runs", books.ListPayrollRuns)
	router.GET("/b/:id/runs.csv", books.ExportPayrollRunsCSV)
	get := func(path string, out any) string {
		t.Helper()
		w := performAccountingRequest(t, router, http.MethodGet, fmt.Sprintf("/b/%d/%s", business.ID, path), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		if out != nil {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &struct{ Data any }{out}))
		}
		return w.Body.String()
	}

	const friday = "start=2026-08-14&end=2026-08-14"
	var summary struct {
		PayrollTotal float64 `json:"payroll_total"`
	}
	get("summary?"+friday, &summary)
	assert.InDelta(t, 200, summary.PayrollTotal, 0.001)
	var pnl struct{ Current map[string]any }
	get("pnl?"+friday, &pnl)
	assert.InDelta(t, 200, pnl.Current["labor"], 0.001)
	for _, query := range []string{friday, friday + "&status=paid"} {
		var runs struct {
			Runs []struct {
				NetTotal float64 `json:"net_total"`
			}
		}
		get("runs?"+query, &runs)
		require.Len(t, runs.Runs, 1, query)
		assert.InDelta(t, 200, runs.Runs[0].NetTotal, 0.001)
		csv := get("runs.csv?"+query, nil)
		assert.Contains(t, csv, "200.00")
		assert.NotContains(t, csv, "100.00")
		assert.NotContains(t, csv, "400.00")
		assert.NotContains(t, csv, "999.00")
	}
	var series struct {
		Series []struct {
			Date    string
			Payroll float64
		}
	}
	get("series?start=2026-08-14&end=2026-08-15", &series)
	require.Len(t, series.Series, 2)
	assert.InDelta(t, 200, series.Series[0].Payroll, 0.001)
	assert.InDelta(t, 400, series.Series[1].Payroll, 0.001)

	// Books closed through Friday: a payment at 01:30 on Saturday would change them.
	through := time.Date(2026, 8, 14, 0, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&database.AccountingPeriodLock{BusinessID: business.ID, LockedThrough: &through, Note: "close"}).Error)
	svc := accounting.NewService(database.GetDBWrapper())
	draft := addRun(5000, 16, nil)
	_, err = svc.MarkPayrollRunPaid(business.ID, draft.ID, *at(15, 1, 30), nil, nil)
	require.ErrorIs(t, err, accounting.ErrPeriodLocked)
	require.ErrorIs(t, books.checkPayrollRunPeriodUnlocked(business.ID, draft.ID, *at(15, 1, 30)), accounting.ErrPeriodLocked)
	_, err = svc.MarkPayrollRunPaid(business.ID, draft.ID, *at(15, 4, 30), nil, nil)
	require.NoError(t, err)
}

// A preset range ends now; payroll paid earlier the same day must stay in it.
func TestPayrollPaidTodayStaysInPresetRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPayrollPreset")
	require.NoError(t, db.Model(business).Updates(map[string]any{"timezone": "UTC", "service_day_start_minute": 240}).Error)
	paidAt := time.Now().UTC().Add(-time.Second)
	require.NoError(t, db.Create(&database.PayrollRun{
		BusinessID: business.ID, Currency: "USD", Status: database.PayrollRunStatusPaid, PaidAt: &paidAt,
		PeriodStart: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC),
		GrossTotal: 12300, NetTotal: 12300,
	}).Error)
	books := NewAccountingHandler(database.GetDBWrapper())
	router := newOwnerAnalyticsTestRouter("0xPayrollPreset")
	router.GET("/b/:id/series", books.GetTimeseries)
	router.GET("/b/:id/runs.csv", books.ExportPayrollRunsCSV)
	for _, path := range []string{"series", "runs.csv"} {
		w := performAccountingRequest(t, router, http.MethodGet, fmt.Sprintf("/b/%d/%s?period=month", business.ID, path), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), "123", path)
	}
}
