package handlers

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const exportPagingRows = 1200 // more than two export pages

func exportPagingRouter(business *database.Business) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", business.OwnerAddress)
		c.Set("business_owner_address", business.OwnerAddress)
		c.Next()
	})
	handler := NewAccountingHandler(database.GetDBWrapper())
	router.GET("/inside/businesses/:id/entries.csv", handler.ExportEntriesCSV)
	router.GET("/inside/businesses/:id/payroll.csv", handler.ExportPayrollRunsCSV)
	return router
}

// seedExportPagingEntries spreads the rows over 40 tied timestamps, in an order
// that does not follow the ids.
func seedExportPagingEntries(tb testing.TB, businessID uint) {
	tb.Helper()
	entries := make([]database.ManualLedgerEntry, exportPagingRows)
	for i := range entries {
		entries[i] = database.ManualLedgerEntry{
			BusinessID: businessID, EntryType: database.AccountingEntryTypeExpense, Category: "rent",
			Amount: 100, Currency: "USD", Description: "row", Reference: fmt.Sprintf("ref-%d", i),
			OccurredAt: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, i*7%40),
		}
	}
	require.NoError(tb, database.GetDB().CreateInBatches(&entries, 100).Error)
}

func TestExportEntriesCSV_EveryRowOnceAcrossPages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPagingOwner")
	seedExportPagingEntries(t, business.ID)

	w := performAccountingRequest(t, exportPagingRouter(business), http.MethodGet,
		fmt.Sprintf("/inside/businesses/%d/entries.csv?start=2026-01-01&end=2026-12-31", business.ID), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	require.NoError(t, err)
	rows = rows[1:]
	require.Len(t, rows, exportPagingRows)
	seen := map[string]bool{}
	for i, row := range rows {
		require.False(t, seen[row[4]], "duplicate %s", row[4])
		seen[row[4]] = true
		if i > 0 {
			require.LessOrEqual(t, row[0], rows[i-1][0], "newest first")
		}
	}
}

func TestExportPayrollRunsCSV_EveryRowOnceAcrossPages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAccountingHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPayrollPagingOwner")
	runs := make([]database.PayrollRun, exportPagingRows)
	for i := range runs {
		day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i*7%40)
		runs[i] = database.PayrollRun{BusinessID: business.ID, PeriodStart: day, PeriodEnd: day,
			Status: database.PayrollRunStatusDraft, Currency: "USD", GrossTotal: int64(i + 1)}
	}
	require.NoError(t, database.GetDB().CreateInBatches(&runs, 100).Error)

	w := performAccountingRequest(t, exportPagingRouter(business), http.MethodGet,
		fmt.Sprintf("/inside/businesses/%d/payroll.csv?start=2026-01-01&end=2026-12-31", business.ID), nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		require.False(t, seen[row[4]], "duplicate %s", row[4])
		seen[row[4]] = true
	}
	require.Len(t, seen, exportPagingRows)
}

// BenchmarkExportEntriesCSV exports 1,200 ledger entries (three pages).
func BenchmarkExportEntriesCSV(b *testing.B) {
	gin.SetMode(gin.TestMode)
	business := setupExportPagingBench(b)
	router := exportPagingRouter(business)
	path := fmt.Sprintf("/inside/businesses/%d/entries.csv?start=2026-01-01&end=2026-12-31", business.ID)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		serveExportPagingBench(b, router, path)
	}
}

func setupExportPagingBench(b *testing.B) *database.Business {
	b.Helper()
	dsn := fmt.Sprintf("file:bench_export_%d?mode=memory&cache=shared", time.Now().UnixNano())
	gormDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(b, err)
	sqlDB, err := gormDB.DB()
	require.NoError(b, err)
	sqlDB.SetMaxOpenConns(1)
	prev := database.GetDB()
	database.SetTestDB(gormDB)
	b.Cleanup(func() { database.SetTestDB(prev) })
	require.NoError(b, gormDB.AutoMigrate(&database.Business{}, &database.ManualLedgerEntry{}))
	business := &database.Business{BusinessId: "bench-export", Name: "Bench Export", OwnerAddress: "0xBenchExport", DefaultCurrency: "USD"}
	require.NoError(b, gormDB.Create(business).Error)
	seedExportPagingEntries(b, business.ID)
	return business
}

func serveExportPagingBench(b *testing.B, router *gin.Engine, path string) {
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != http.StatusOK {
		b.Fatalf("status %d", w.Code)
	}
}
