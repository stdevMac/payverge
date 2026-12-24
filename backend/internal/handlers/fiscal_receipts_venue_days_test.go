package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestListReceiptsFiltersByVenueDays(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, migrateFiscalHandlerDB(db))
	previous := database.GetDB()
	database.SetTestDB(db)
	t.Cleanup(func() { database.SetTestDB(previous) })
	ba, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	require.NoError(t, db.Create(&database.Business{ID: 1, Name: "BA", Timezone: ba.String()}).Error)
	for i, at := range []time.Time{time.Date(2026, 11, 30, 22, 0, 0, 0, ba), time.Date(2026, 12, 15, 13, 0, 0, 0, ba), time.Date(2026, 12, 31, 22, 0, 0, 0, ba)} {
		n := uint(i + 1)
		require.NoError(t, db.Create(&database.FiscalReceipt{ID: n, BusinessID: 1, SettingsID: 1, BillID: n, Country: "AR", Provider: "arca", Action: fiscal.ActionIssueReceipt, ReceiptType: "factura_b", TotalAmountCents: 1000, Currency: "ARS", Status: database.FiscalStatusAuthorized, CreatedAt: at.UTC()}).Error)
	}
	r := gin.New()
	r.GET("/businesses/:id/fiscal/receipts", NewFiscalHandlers(fiscal.NewService(db, fiscal.NewProviderRegistry())).ListReceipts)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/businesses/1/fiscal/receipts?page=1&start=2026-12-01&end=2026-12-31", nil))
	var out struct {
		Receipts []struct {
			ID uint `json:"id"`
		} `json:"receipts"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	ids := make([]uint, 0, len(out.Receipts))
	for _, receipt := range out.Receipts {
		ids = append(ids, receipt.ID)
	}
	require.ElementsMatch(t, []uint{2, 3}, ids, "15 December and the evening of 31 December")
}
