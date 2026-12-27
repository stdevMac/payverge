package handlers

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func payrollErrorRouter(t *testing.T) (*gin.Engine, *database.Business) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPayrollErrors")
	h := NewAccountingHandler(database.GetDBWrapper())
	router := ownerRouter("0xPayrollErrors")
	router.POST("/b/:id/runs", h.CreatePayrollRun)
	router.GET("/b/:id/runs/:runId", h.GetPayrollRun)
	router.DELETE("/b/:id/runs/:runId", h.DeletePayrollRun)
	router.POST("/b/:id/runs/:runId/void", h.VoidPayrollRun)
	router.POST("/b/:id/runs/:runId/paid", h.MarkPayrollRunPaid)
	return router, business
}

func payrollLine(gross, bonus, deduction float64) map[string]any {
	return map[string]any{
		"period_start": "2026-03-01", "period_end": "2026-03-15",
		"line_items": []map[string]any{{"payee_type": "contractor", "payee_name": "Ana", "gross_amount": gross, "bonus_amount": bonus, "deduction_amount": deduction}},
	}
}

func TestPayrollRunWithOnlyABonus(t *testing.T) {
	router, business := payrollErrorRouter(t)
	path := fmt.Sprintf("/b/%d/runs", business.ID)
	for _, amounts := range [][3]float64{{0, 0, 0}, {0.001, 0, 0}, {0, 10, 20}} {
		w := performAccountingRequest(t, router, http.MethodPost, path, payrollLine(amounts[0], amounts[1], amounts[2]))
		require.Equal(t, http.StatusBadRequest, w.Code, amounts)
		require.Contains(t, w.Body.String(), "line_items[0]")
	}
	w := performAccountingRequest(t, router, http.MethodPost, path, payrollLine(-5, 50, 0))
	require.Equal(t, http.StatusBadRequest, w.Code)

	w = performAccountingRequest(t, router, http.MethodPost, path, payrollLine(0, 50, 0))
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var run database.PayrollRun
	require.NoError(t, database.GetDB().Where("business_id = ?", business.ID).First(&run).Error)
	require.EqualValues(t, 0, run.GrossTotal)
	require.EqualValues(t, 5000, run.NetTotal)
}

func TestPayrollErrorsKeepDatabaseTextPrivate(t *testing.T) {
	router, business := payrollErrorRouter(t)
	run := database.PayrollRun{BusinessID: business.ID, Status: database.PayrollRunStatusDraft,
		PeriodStart: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	require.NoError(t, database.GetDB().Create(&run).Error)
	routes := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/runs/%d", nil},
		{http.MethodPost, "/runs/%d/void", nil},
		{http.MethodPost, "/runs/%d/paid", nil},
		{http.MethodDelete, "/runs/%d", nil},
	}
	for _, route := range routes {
		w := performAccountingRequest(t, router, route.method, fmt.Sprintf("/b/%d"+route.path, business.ID, run.ID+99), route.body)
		require.Equal(t, http.StatusNotFound, w.Code, route.path)
		require.Contains(t, w.Body.String(), "payroll run not found")
	}
	w := performAccountingRequest(t, router, http.MethodPost, fmt.Sprintf("/b/%d/runs/%d/void", business.ID, run.ID), nil)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), "only paid payroll runs can be voided")

	check := func(method, path string, body any) {
		t.Helper()
		w := performAccountingRequest(t, router, method, path, body)
		require.Equal(t, http.StatusInternalServerError, w.Code, path)
		require.NotContains(t, w.Body.String(), "no such")
		require.NotContains(t, w.Body.String(), "payroll_runs")
	}
	// The people of the run cannot be read: that is not an invalid person.
	require.NoError(t, database.GetDB().Migrator().RenameColumn(&database.Staff{}, "name", "name_gone"))
	staffLine := payrollLine(10, 0, 0)
	staffLine["line_items"].([]map[string]any)[0]["payee_type"] = "staff"
	staffLine["line_items"].([]map[string]any)[0]["staff_id"] = 1
	check(http.MethodPost, fmt.Sprintf("/b/%d/runs", business.ID), staffLine)

	require.NoError(t, database.GetDB().Migrator().DropTable(&database.PayrollRun{}))
	check(http.MethodPost, fmt.Sprintf("/b/%d/runs", business.ID), payrollLine(10, 0, 0))
	for _, route := range routes {
		check(route.method, fmt.Sprintf("/b/%d"+route.path, business.ID, run.ID), route.body)
	}
}
