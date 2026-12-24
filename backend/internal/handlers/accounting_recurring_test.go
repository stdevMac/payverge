package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// API-RECUR-01: the template amount is capped at $100,000,000 (an unbounded
// float overflowed the int64 cents conversion) and rounds to the nearest cent.
func TestCreateRecurringTemplate_AmountBoundsAndRounding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	require.NoError(t, db.AutoMigrate(&database.RecurringEntryTemplate{}))
	business := createAccountingHandlerBusiness(t, "0xRecurOwner")

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", business.OwnerAddress)
		c.Set("business_owner_address", business.OwnerAddress)
		c.Next()
	})
	handler := NewAccountingHandler(database.GetDBWrapper())
	router.POST("/inside/businesses/:id/accounting/recurring-templates", server.RoleBasedAccessMiddleware("financial:write"), handler.CreateRecurringTemplate)
	path := fmt.Sprintf("/inside/businesses/%d/accounting/recurring-templates", business.ID)
	body := func(amount float64) map[string]any {
		return map[string]any{
			"entry_type":  "expense",
			"category":    "rent",
			"amount":      amount,
			"description": "Rent",
			"cadence":     "monthly",
			"anchor_day":  1,
			"next_run_on": "2026-11-01",
		}
	}

	w := performAccountingRequest(t, router, http.MethodPost, path, body(1e12))
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	var n int64
	require.NoError(t, db.Model(&database.RecurringEntryTemplate{}).Count(&n).Error)
	require.Zero(t, n)

	for _, tc := range []struct {
		amount float64
		cents  int64
	}{
		{250000000, 25_000_000_000}, // a rent in VND
		{19.99, 1999},
		{0.29, 29},
	} {
		w := performAccountingRequest(t, router, http.MethodPost, path, body(tc.amount))
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		var resp struct {
			Data struct {
				AmountCents int64 `json:"amount_cents"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, tc.cents, resp.Data.AmountCents, "amount %v", tc.amount)
	}
}

func recurringTemplateRouter(t *testing.T, business *database.Business) *gin.Engine {
	t.Helper()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", business.OwnerAddress)
		c.Set("business_owner_address", business.OwnerAddress)
		c.Next()
	})
	handler := NewAccountingHandler(database.GetDBWrapper())
	const base = "/inside/businesses/:id/accounting/recurring-templates"
	router.POST(base, server.RoleBasedAccessMiddleware("financial:write"), handler.CreateRecurringTemplate)
	router.PATCH(base+"/:templateId", server.RoleBasedAccessMiddleware("financial:write"), handler.UpdateRecurringTemplate)
	return router
}

func recurringTemplateBody(cadence string, anchor any, nextRunOn string, active bool) map[string]any {
	body := map[string]any{
		"entry_type":  "expense",
		"category":    "rent",
		"amount":      100,
		"description": "Rent",
		"cadence":     cadence,
		"next_run_on": nextRunOn,
		"active":      active,
	}
	if anchor != nil {
		body["anchor_day"] = anchor
	}
	return body
}

// Sunday is weekday 0: a valid weekly anchor, not a missing field.
func TestRecurringTemplateAcceptsSundayAnchor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	require.NoError(t, db.AutoMigrate(&database.RecurringEntryTemplate{}))
	business := createAccountingHandlerBusiness(t, "0xSundayOwner")
	router := recurringTemplateRouter(t, business)
	path := fmt.Sprintf("/inside/businesses/%d/accounting/recurring-templates", business.ID)

	w := performAccountingRequest(t, router, http.MethodPost, path, recurringTemplateBody("weekly", 0, "2099-11-01", true))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var row database.RecurringEntryTemplate
	require.NoError(t, db.First(&row).Error)
	require.Zero(t, row.AnchorDay)

	w = performAccountingRequest(t, router, http.MethodPatch, fmt.Sprintf("%s/%d", path, row.ID), recurringTemplateBody("weekly", 0, "2099-11-08", true))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	for name, body := range map[string]map[string]any{
		"missing anchor": recurringTemplateBody("weekly", nil, "2099-11-01", true),
		"weekly 7":       recurringTemplateBody("weekly", 7, "2099-11-01", true),
		"monthly 0":      recurringTemplateBody("monthly", 0, "2099-11-01", true),
	} {
		w := performAccountingRequest(t, router, http.MethodPost, path, body)
		require.Equal(t, http.StatusBadRequest, w.Code, name)
	}
}

// PostgreSQL rejects text longer than these columns with an error that used to
// reach the operator as a 500; SQLite stores it.
func TestRecurringTemplateRejectsTextLongerThanItsColumn(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	require.NoError(t, db.AutoMigrate(&database.RecurringEntryTemplate{}))
	business := createAccountingHandlerBusiness(t, "0xLongTextOwner")
	router := recurringTemplateRouter(t, business)
	path := fmt.Sprintf("/inside/businesses/%d/accounting/recurring-templates", business.ID)

	for field, max := range map[string]int{"category": 64, "currency": 8, "reference": 160} {
		body := recurringTemplateBody("monthly", 1, "2099-11-01", true)
		body[field] = strings.Repeat("é", max)
		w := performAccountingRequest(t, router, http.MethodPost, path, body)
		require.Equal(t, http.StatusCreated, w.Code, "%s: %s", field, w.Body.String())

		body[field] = strings.Repeat("é", max+1)
		w = performAccountingRequest(t, router, http.MethodPost, path, body)
		require.Equal(t, http.StatusBadRequest, w.Code, "%s: %s", field, w.Body.String())
		require.Contains(t, w.Body.String(), field)
	}
}

// Resuming a paused template must not leave a past run date behind: the
// scheduler would post every period missed during the pause.
func TestResumeRecurringTemplateSkipsMissedPeriods(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	require.NoError(t, db.AutoMigrate(&database.RecurringEntryTemplate{}))
	business := createAccountingHandlerBusiness(t, "0xResumeOwner")
	// UTC+13/+14: the venue's day differs from the server's for most of the day.
	business.Timezone = "Pacific/Auckland"
	require.NoError(t, db.Model(business).Update("timezone", business.Timezone).Error)
	router := recurringTemplateRouter(t, business)

	loc, err := time.LoadLocation(business.Timezone)
	require.NoError(t, err)
	local := time.Now().In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)

	patch := func(cadence string, anchor int, next time.Time, wasActive, active bool) database.RecurringEntryTemplate {
		tmpl := database.RecurringEntryTemplate{
			BusinessID: business.ID, EntryType: database.AccountingEntryTypeExpense, Category: "rent",
			AmountCents: 10000, Currency: "USD", Description: "Rent", Cadence: cadence,
			AnchorDay: anchor, NextRunOn: next, Active: true,
		}
		require.NoError(t, db.Create(&tmpl).Error)
		require.NoError(t, db.Model(&tmpl).Update("active", wasActive).Error)
		w := performAccountingRequest(t, router, http.MethodPatch,
			fmt.Sprintf("/inside/businesses/%d/accounting/recurring-templates/%d", business.ID, tmpl.ID),
			recurringTemplateBody(cadence, anchor, next.Format("2006-01-02"), active))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var row database.RecurringEntryTemplate
		require.NoError(t, db.First(&row, tmpl.ID).Error)
		require.Equal(t, active, row.Active)
		return row
	}
	sameDay := func(want, got time.Time) {
		t.Helper()
		require.Equal(t, want.Format("2006-01-02"), got.Format("2006-01-02"))
	}

	// 23 days ago on a weekly cadence: the next occurrence is 5 days ahead.
	weekly := today.AddDate(0, 0, -23)
	sameDay(today.AddDate(0, 0, 5), patch("weekly", int(weekly.Weekday()), weekly, false, true).NextRunOn)
	// An occurrence that falls today is kept.
	dueToday := today.AddDate(0, 0, -21)
	sameDay(today, patch("weekly", int(dueToday.Weekday()), dueToday, false, true).NextRunOn)

	monthly := time.Date(today.Year(), today.Month()-3, 15, 0, 0, 0, 0, time.UTC)
	wantMonthly := time.Date(today.Year(), today.Month(), 15, 0, 0, 0, 0, time.UTC)
	if today.Day() > 15 {
		wantMonthly = wantMonthly.AddDate(0, 1, 0)
	}
	sameDay(wantMonthly, patch("monthly", 15, monthly, false, true).NextRunOn)

	future := today.AddDate(0, 0, 40)
	sameDay(future, patch("weekly", int(future.Weekday()), future, false, true).NextRunOn)
	// Editing a template that was never paused keeps catch-up intact, and a
	// paused template keeps its date until it is resumed.
	sameDay(weekly, patch("weekly", int(weekly.Weekday()), weekly, true, true).NextRunOn)
	sameDay(weekly, patch("weekly", int(weekly.Weekday()), weekly, false, false).NextRunOn)
}

// The panel sends the date it loaded, which may be from before today's posting.
func TestPauseAndResumeKeepTheStoredNextRun(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAccountingHandlerDB(t)
	require.NoError(t, db.AutoMigrate(&database.RecurringEntryTemplate{}))
	business := createAccountingHandlerBusiness(t, "0xStalePanelOwner")
	router := recurringTemplateRouter(t, business)
	posted := time.Now().UTC().Truncate(24 * time.Hour)
	next := posted.AddDate(0, 0, 7)
	tmpl := database.RecurringEntryTemplate{
		BusinessID: business.ID, EntryType: database.AccountingEntryTypeExpense, Category: "rent",
		AmountCents: 10000, Currency: "USD", Description: "Rent", Cadence: "weekly",
		AnchorDay: int(next.Weekday()), NextRunOn: next, Active: true,
	}
	require.NoError(t, db.Create(&tmpl).Error)
	patch := func(day time.Time, active bool) string {
		w := performAccountingRequest(t, router, http.MethodPatch,
			fmt.Sprintf("/inside/businesses/%d/accounting/recurring-templates/%d", business.ID, tmpl.ID),
			recurringTemplateBody("weekly", tmpl.AnchorDay, day.Format("2006-01-02"), active))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var row database.RecurringEntryTemplate
		require.NoError(t, db.First(&row, tmpl.ID).Error)
		require.Equal(t, active, row.Active)
		return row.NextRunOn.Format("2006-01-02")
	}
	require.Equal(t, next.Format("2006-01-02"), patch(posted, false), "pause")
	require.Equal(t, next.Format("2006-01-02"), patch(posted, true), "resume")
	later := next.AddDate(0, 0, 7)
	require.Equal(t, later.Format("2006-01-02"), patch(later, true), "an edit still moves the date")
}
