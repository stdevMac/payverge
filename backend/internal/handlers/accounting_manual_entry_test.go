package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func manualEntryRouter(t *testing.T, owner string) (*gin.Engine, string, *database.Business) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	// The cost of goods in the P&L reads what was sold and its recipes.
	setupMenuEngineeringDB(t)
	business := createAccountingHandlerBusiness(t, owner)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", owner)
		c.Set("business_owner_address", owner)
		c.Next()
	})
	h := NewAccountingHandler(database.GetDBWrapper())
	const base = "/inside/businesses/:id/accounting"
	write := server.RoleBasedAccessMiddleware("financial:write")
	router.POST(base+"/entries", write, h.CreateManualEntry)
	router.GET(base+"/entries/export.csv", write, h.ExportEntriesCSV)
	router.GET(base+"/profit-loss/export.csv", write, h.ExportProfitLossCSV)
	router.POST(base+"/categories", write, h.CreateAccountingCategory)
	router.PATCH(base+"/categories/:categoryId", write, h.UpdateAccountingCategory)
	router.POST(base+"/payroll-runs", write, h.CreatePayrollRun)
	return router, fmt.Sprintf("/inside/businesses/%d/accounting", business.ID), business
}

func manualEntryBody(category, entryType, reference string) map[string]any {
	return map[string]any{
		"entry_type": entryType, "category": category, "amount": 250,
		"occurred_at": "2026-05-10T12:00:00Z", "description": "Policy", "reference": reference,
	}
}

func TestCreateManualEntryAcceptsTheBusinessOwnCategories(t *testing.T) {
	router, base, _ := manualEntryRouter(t, "0xCustomCategory")
	post := func(path string, body map[string]any) (int, string) {
		w := performAccountingRequest(t, router, http.MethodPost, base+path, body)
		return w.Code, w.Body.String()
	}

	code, body := post("/entries", manualEntryBody("ins_1", "expense", ""))
	require.Equal(t, http.StatusBadRequest, code, body)
	require.Contains(t, body, "invalid expense category")

	code, body = post("/categories", map[string]any{"key": "Ins_1", "label": "Insurance & permits", "entry_type": "expense"})
	require.Equal(t, http.StatusCreated, code, body)
	code, body = post("/entries", manualEntryBody("ins_1", "expense", ""))
	require.Equal(t, http.StatusCreated, code, body)
	// It is an expense category only.
	code, body = post("/entries", manualEntryBody("ins_1", "income", ""))
	require.Equal(t, http.StatusBadRequest, code, body)

	// Archived: no new entries, and exports still name the old ones.
	w := performAccountingRequest(t, router, http.MethodPatch, base+"/categories/1", map[string]any{"key": "ins_1", "label": "Insurance & permits", "entry_type": "expense", "active": false})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	code, body = post("/entries", manualEntryBody("ins_1", "expense", ""))
	require.Equal(t, http.StatusBadRequest, code, body)
	code, body = post("/entries", manualEntryBody("rent", "expense", ""))
	require.Equal(t, http.StatusCreated, code, body)

	for _, path := range []string{"/entries/export.csv", "/profit-loss/export.csv"} {
		w := performAccountingRequest(t, router, http.MethodGet, base+path+"?start=2026-05-01&end=2026-05-31", nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "Insurance & permits", path)
		require.NotContains(t, w.Body.String(), "ins_1", path)
		require.Contains(t, w.Body.String(), "rent", path)
	}
}

func TestCreateManualEntryHidesDatabaseErrorsAndReservesRecurringReferences(t *testing.T) {
	router, base, _ := manualEntryRouter(t, "0xEntryErrors")

	w := performAccountingRequest(t, router, http.MethodPost, base+"/entries", manualEntryBody("rent", "expense", " recurring:7:2026-05-01"))
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "recurring template")

	require.NoError(t, database.GetDB().Migrator().DropTable(&database.ManualLedgerEntry{}))
	w = performAccountingRequest(t, router, http.MethodPost, base+"/entries", manualEntryBody("rent", "expense", ""))
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	require.NotContains(t, strings.ToLower(w.Body.String()), "manual_ledger_entries")

	// A failed category lookup is not reported as an invalid category.
	require.NoError(t, database.GetDB().Migrator().DropTable(&database.AccountingCategory{}))
	w = performAccountingRequest(t, router, http.MethodPost, base+"/entries", manualEntryBody("insurance", "expense", ""))
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
}

// Amounts are in the venue's currency: a salary above one million is ordinary in
// ARS, COP, PYG, VND or IDR.
func TestAccountingAcceptsAmountsOfHighDenominationCurrencies(t *testing.T) {
	router, base, business := manualEntryRouter(t, "0xLargeAmounts")
	entry := manualEntryBody("rent", "expense", "")
	entry["amount"] = 250_000_000
	w := performAccountingRequest(t, router, http.MethodPost, base+"/entries", entry)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	run := func(lines int, line map[string]any) int {
		items := make([]map[string]any, lines)
		for i := range items {
			items[i] = map[string]any{"payee_type": "contractor", "payee_name": "Ana"}
			for k, v := range line {
				items[i][k] = v
			}
		}
		w := performAccountingRequest(t, router, http.MethodPost, base+"/payroll-runs", map[string]any{
			"period_start": "2026-05-01", "period_end": "2026-05-31", "line_items": items,
		})
		return w.Code
	}
	require.Equal(t, http.StatusBadRequest, run(1, map[string]any{"gross_amount": 1e12}))
	require.Equal(t, http.StatusBadRequest, run(1, map[string]any{"gross_amount": 100, "deduction_amount": -1}))
	require.Equal(t, http.StatusBadRequest, run(1001, map[string]any{"gross_amount": 100}))
	// The largest run allowed does not overflow.
	require.Equal(t, http.StatusCreated, run(1000, map[string]any{"gross_amount": 1e11, "bonus_amount": 1e11, "deduction_amount": 1_500_000}))
	var saved database.PayrollRun
	require.NoError(t, database.GetDB().Where("business_id = ?", business.ID).First(&saved).Error)
	require.Equal(t, int64(1000)*(2*10_000_000_000_000-150_000_000), saved.NetTotal)
}
