package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// The dashboard leaves out the message about a payment its own person has just
// recorded. It knows that payment by the key it sent, never by the bill: a
// colleague may take money on the same bill in the same minute.
func TestMarkAlternativePayment_AnnouncesTheKeyOfTheRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPaymentRegressionDB(t)
	ownerID := uint(7)
	business := createPaymentRegressionBusiness(t, "client-key", &ownerID, "owner@example.com")
	openPaymentRegressionCashSession(t, business.ID)
	bill := createPaymentRegressionBill(t, business.ID, 50)
	pending := &database.AlternativePayment{
		BillID: bill.ID, ParticipantAddr: "guest", Amount: 1250,
		PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	require.NoError(t, database.GetDB().Create(pending).Error)

	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "user")
		c.Set("user_id", ownerID)
		c.Set("email", "owner@example.com")
		c.Next()
	})
	router.POST("/inside/bills/:bill_id/alternative-payment", handler.MarkAlternativePayment)
	eventCh, _, cancelEvents := events.GetHub().SubscribeWithReplayTopic(business.ID, 0)
	defer cancelEvents()

	pay := func(key string, extra map[string]any) map[string]any {
		t.Helper()
		body := map[string]any{
			"participant_address": "guest", "amount": "12.50",
			"payment_method": "cash", "business_confirmation": true,
		}
		for k, v := range extra {
			body[k] = v
		}
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/inside/bills/%d/alternative-payment", bill.ID), bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		deadline := time.After(2 * time.Second)
		for {
			select {
			case evt := <-eventCh:
				if evt.Type != "payment.received" {
					continue
				}
				var data map[string]any
				require.NoError(t, json.Unmarshal(evt.Data, &data))
				return data
			case <-deadline:
				t.Fatal("payment.received was not announced")
			}
		}
	}

	require.Equal(t, "confirm-key", pay("confirm-key", map[string]any{"request_id": pending.ID})["client_key"])
	require.Equal(t, "manual-key", pay("manual-key", map[string]any{"amount": "10.00"})["client_key"])
	require.NotContains(t, pay("", map[string]any{"amount": "9.00"}), "client_key")
	require.NotContains(t, pay(strings.Repeat("x", 129), map[string]any{"amount": "8.00"}), "client_key")

	var alerts []database.OperationalAlert
	require.NoError(t, database.GetDB().
		Where("alert_type = ?", database.OperationalAlertTypePaymentReceived).
		Order("id").Find(&alerts).Error)
	require.Len(t, alerts, 4)
	require.Contains(t, string(alerts[0].Metadata), `"client_key":"confirm-key"`)
	require.Contains(t, string(alerts[1].Metadata), `"client_key":"manual-key"`)
}
