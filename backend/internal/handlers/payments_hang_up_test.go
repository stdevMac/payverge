package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// hangUpWhenSaved lets the client of every request go as soon as the request
// has written to the table.
func hangUpWhenSaved(t *testing.T, table string) gin.HandlerFunc {
	t.Helper()
	hangUp := func() {}
	saved := func(tx *gorm.DB) {
		if tx.Statement.Table == table {
			hangUp()
		}
	}
	callbacks := database.GetDB().Callback()
	require.NoError(t, callbacks.Create().After("gorm:create").Register("hang_up", saved))
	require.NoError(t, callbacks.Update().After("gorm:update").Register("hang_up", saved))
	return func(c *gin.Context) {
		client, cancel := context.WithCancel(c.Request.Context())
		defer cancel()
		hangUp = cancel
		c.Request = c.Request.WithContext(client)
		c.Next()
		require.Error(t, client.Err(), "the client hung up")
	}
}

// A guest who asks to pay a share in cash gets the cashier, and the cashier's
// answer closes the request and reports the money, whether or not the devices
// wait for their answers.
func TestCashierRequestAlertsWhenTheClientsHangUp(t *testing.T) {
	for _, answer := range []string{"confirm", "reject"} {
		t.Run(answer, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			setupPaymentRegressionDB(t)
			ownerID := uint(24)
			business := createPaymentRegressionBusiness(t, "hang-up-cashier-"+answer, &ownerID, "owner@example.com")
			openPaymentRegressionCashSession(t, business.ID)
			bill := createPaymentRegressionBill(t, business.ID, 20)
			share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
				BillID: bill.ID, GuestSessionID: "hang-up-guest", DisplayName: "Alex", Mode: database.BillSplitModeCustom,
				AmountCents: 500, IdempotencyKey: "hang-up-hold", HoldTTL: 5 * time.Minute, Now: time.Now().UTC(),
			})
			require.NoError(t, err)

			handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
			hungUp := hangUpWhenSaved(t, "alternative_payments")
			guest := gin.New()
			guest.Use(hungUp)
			guest.POST("/guest/bill/:bill_token/request-alternative-payment", handler.RequestAlternativePayment)
			asked := performPaymentRegressionRequestWithGuestSession(t, guest, http.MethodPost,
				fmt.Sprintf("/guest/bill/%s/request-alternative-payment", bill.PublicToken), map[string]any{
					"amount": "5.00", "payment_method": "cash", "participant_name": "Alex", "split_share_id": share.ID,
				}, "hang-up-guest")
			require.Equal(t, http.StatusOK, asked.Code, asked.Body.String())
			var request database.AlternativePayment
			require.NoError(t, database.GetDB().Where("bill_id = ?", bill.ID).First(&request).Error)
			require.Equal(t, database.OperationalAlertStatusOpen, loadPaymentRequestedAlert(t, request.ID).Status)

			staff := gin.New()
			staff.Use(hungUp, func(c *gin.Context) {
				c.Set("token_type", "user")
				c.Set("user_id", ownerID)
				c.Set("email", "owner@example.com")
				c.Next()
			})
			staff.POST("/confirm/:bill_id", handler.MarkAlternativePayment)
			staff.POST("/reject/:bill_id/:request_id", handler.RejectPendingAlternativePayment)
			var answered *httptest.ResponseRecorder
			if answer == "confirm" {
				answered = performPaymentRegressionRequest(t, staff, http.MethodPost, fmt.Sprintf("/confirm/%d", bill.ID), map[string]any{
					"request_id": request.ID, "participant_address": "guest", "amount": "5.00",
					"payment_method": "cash", "business_confirmation": true,
				})
			} else {
				answered = performPaymentRegressionRequest(t, staff, http.MethodPost,
					fmt.Sprintf("/reject/%d/%d", bill.ID, request.ID), map[string]any{"reason": "no change"})
			}
			require.Equal(t, http.StatusOK, answered.Code, answered.Body.String())
			require.Equal(t, database.OperationalAlertStatusResolved, loadPaymentRequestedAlert(t, request.ID).Status)
			if answer == "confirm" {
				var received int64
				require.NoError(t, database.GetDB().Model(&database.OperationalAlert{}).
					Where("alert_type = ? AND resource_id = ?", database.OperationalAlertTypePaymentReceived, request.ID).Count(&received).Error)
				require.EqualValues(t, 1, received)
			}
		})
	}
}

// A cancelled delivery stops ringing although the tablet is gone.
func TestCancelDeliveryEndsTheAlertWhenTheTabletHangsUp(t *testing.T) {
	setupHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createTestBusiness(t)
	bill := createTestBill(t, business.ID)
	delivery := createTestDeliveryOrder(t, business.ID, bill.ID)
	alert := database.OperationalAlert{
		BusinessID: business.ID, AlertType: database.OperationalAlertTypeDeliveryNew,
		ResourceType: database.OperationalAlertResourceTypeDelivery, ResourceID: int64(delivery.ID),
		Status: database.OperationalAlertStatusOpen, LastEventAt: time.Now(),
	}
	require.NoError(t, db.Create(&alert).Error)
	claimTestDelivery(t, business.ID, delivery.ID, 9)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "delivery_id", Value: fmt.Sprint(delivery.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason":"Out of stock"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("staff_id", uint(9))
	c.Set("staff_name", "Test Staff")
	c.Set("staff_role", "server")
	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	c.Request = c.Request.WithContext(gone)
	NewDeliveryHandler(services.NewDeliveryService(db, nil)).CancelDeliveryOrder(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, db.First(&alert, alert.ID).Error)
	require.Equal(t, database.OperationalAlertStatusResolved, alert.Status)
}
