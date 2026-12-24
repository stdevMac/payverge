package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// A manual fiscal request that queues nothing answers with a code the dashboard
// translates, never 202.
func TestFiscalHandlersManualRequestsReportWhenNothingIsQueued(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, migrateFiscalHandlerDB(db))
	require.NoError(t, db.Create(&database.Bill{ID: 88, BusinessID: 1, BillNumber: "PV-88", Status: database.BillStatusOpen, Items: "[]", TotalAmount: 2400}).Error)
	require.NoError(t, db.Create(&database.FiscalReceipt{
		ID: 51, BusinessID: 1, SettingsID: 1, BillID: 44, Country: "AR", Provider: "arca",
		Action: fiscal.ActionIssueReceipt, ReceiptType: "factura_b", TotalAmountCents: 2400,
		Currency: "ARS", Status: database.FiscalStatusAuthorized,
	}).Error)

	h := NewFiscalHandlers(fiscal.NewService(db, fiscal.NewProviderRegistry()))
	r := gin.New()
	r.POST("/businesses/:id/fiscal/receipts/issue", h.IssueReceipt)
	r.POST("/businesses/:id/fiscal/receipts/:receiptId/credit", h.CreditNote)
	post := func(path, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/businesses/1/fiscal/receipts/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var envelope struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope), w.Body.String())
		return w.Code, envelope.Code
	}
	check := func(wantStatus int, wantCode, path, body string) {
		t.Helper()
		status, code := post(path, body)
		require.Equal(t, wantStatus, status)
		require.Equal(t, wantCode, code)
	}

	check(http.StatusConflict, server.ErrCodeFiscalNotConfigured, "issue", `{"bill_id":88}`)
	require.NoError(t, db.Create(&database.BusinessFiscalSettings{
		BusinessID: 1, Country: "AR", Provider: "arca", Mode: database.FiscalModeManual, Environment: "sandbox", SetupStatus: "valid",
	}).Error)
	check(http.StatusBadRequest, server.ErrCodeFiscalBillNotPaid, "issue", `{"bill_id":88}`)

	check(http.StatusAccepted, "", "51/credit", `{"reason":"dish 1","amount_cents":1000,"request_id":"a"}`)
	check(http.StatusAccepted, "", "51/credit", `{"reason":"dish 2","amount_cents":1000,"request_id":"b"}`)
	check(http.StatusConflict, server.ErrCodeFiscalCreditNoteAlreadyQueued, "51/credit", `{"reason":"dish 2","amount_cents":1000}`)
	check(http.StatusBadRequest, "", "51/credit", `{"reason":"x","request_id":"`+strings.Repeat("a", 65)+`"}`)
	for environment, code := range map[string]string{
		"sandbox": server.ErrCodeFiscalTestInvoice, "production": server.ErrCodeFiscalInvoiceOtherIssuer,
	} {
		require.NoError(t, db.Model(&database.FiscalReceipt{}).Where("id = 51").
			Updates(map[string]any{"environment": environment, "issuer_tax_id": "20111111112"}).Error)
		check(http.StatusConflict, code, "51/credit", `{"reason":"dish 3","amount_cents":100,"request_id":"c"}`)
	}
	var jobs int64
	require.NoError(t, db.Model(&database.FiscalJob{}).Count(&jobs).Error)
	require.Equal(t, int64(2), jobs)
}
