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
