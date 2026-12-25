package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A guest whose money went back must not go on reading "Paid". Only a settled
// bill with a real refund says so; a bill closed short of its total does not.
func TestGetBillByNumberPublic_ReportsRefundedAmount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPublicGuestTableHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Payment{}, &database.AlternativePayment{}))
	business := createSensitiveGuestTableBusiness(t, "RFND01")
	table := createGuestPublicTable(t, business.ID, "RFND01")

	for name, tc := range map[string]struct {
		status  database.BillStatus
		paid    int64
		payment *database.Payment
		amount  int64
		cash    database.AlternativePaymentStatus
		want    any
	}{
		"cash given back in full":   {status: database.BillStatusPaid, amount: 16500, cash: database.AltPaymentStatusRefunded, want: 165.0},
		"one of two payments back":  {status: database.BillStatusPaid, paid: 10000, cash: database.AltPaymentStatusRefunded, want: 65.0},
		"part of a card payment":    {status: database.BillStatusPaid, paid: 14000, payment: &database.Payment{Status: database.PaymentStatusConfirmed, ProviderRefundedCents: 2500}, want: 25.0},
		"paid in full":              {status: database.BillStatusPaid, paid: 16500, cash: database.AltPaymentStatusConfirmed},
		"refunded, then paid again": {status: database.BillStatusPaid, paid: 16500, cash: database.AltPaymentStatusRefunded},
		"refunded, closed unpaid":   {status: database.BillStatusClosed, amount: 2000, cash: database.AltPaymentStatusRefunded, want: 20.0},
		"card payment back in full": {status: database.BillStatusPaid, payment: &database.Payment{Amount: 16500, Status: database.PaymentStatusRefunded}, want: 165.0},
		"closed short, no refund":   {status: database.BillStatusClosed, paid: 10000, cash: database.AltPaymentStatusConfirmed},
		"open after a refund":       {status: database.BillStatusOpen, cash: database.AltPaymentStatusRefunded},
	} {
		t.Run(name, func(t *testing.T) {
			bill := &database.Bill{
				BusinessID: business.ID, TableID: table.ID,
				BillNumber: fmt.Sprintf("B-refund-%d", time.Now().UnixNano()),
				Items:      "[]", TotalAmount: 16500, PaidAmount: tc.paid, Status: tc.status,
				SettlementAddr: business.SettlementAddr, TippingAddr: business.TippingAddr,
			}
			require.NoError(t, db.Create(bill).Error)
			if tc.payment != nil {
				tc.payment.BillID = bill.ID
				tc.payment.TxHash = fmt.Sprintf("stripe:%d", bill.ID)
				require.NoError(t, db.Create(tc.payment).Error)
			}
			if tc.cash != "" {
				if tc.amount == 0 {
					tc.amount = 6500
				}
				require.NoError(t, db.Create(&database.AlternativePayment{
					BillID: bill.ID, PaymentMethod: database.PaymentMethodCash, Amount: tc.amount, Status: tc.cash,
				}).Error)
			}

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Params = gin.Params{{Key: "bill_token", Value: bill.PublicToken}}
			c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
			GetBillByNumberPublic(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var body struct {
				Bill map[string]any `json:"bill"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			assert.Equal(t, tc.want, body.Bill["refunded_amount"])
		})
	}
}
