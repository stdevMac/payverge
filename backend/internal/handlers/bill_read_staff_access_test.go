package handlers

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// staffBillRouter mounts the bill payment routes with the middleware main.go
// gives them, for one staff session.
func staffBillRouter(role database.StaffRole, businessID uint) *gin.Engine {
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "staff")
		c.Set("staff_id", uint(7))
		c.Set("staff_name", "Floor Staff")
		c.Set("staff_role", string(role))
		c.Set("staff_business_id", businessID)
		c.Set("staff_custom_permissions", "")
		c.Next()
	})
	access := server.RequireBillBusinessAccess()
	read := server.RoleBasedAccessMiddleware(string(server.PermBillsRead))
	pay := server.RoleBasedAccessMiddleware(string(server.PermBillsPayment))
	refund := server.RoleBasedAccessMiddleware(string(server.PermBillsRefund))
	router.GET("/bills/:bill_id/payment-breakdown", access, read, handler.GetBillPaymentBreakdown)
	router.GET("/bills/:bill_id/pending-alternative-payments", access, read, handler.GetPendingAlternativePayments)
	router.GET("/bills/:bill_id/audit", access, read, handler.GetBillAuditLog)
	router.POST("/bills/:bill_id/alternative-payment", access, pay, handler.MarkAlternativePayment)
	router.POST("/bills/:bill_id/pending-alternative-payments/:request_id/reject", access, pay, handler.RejectPendingAlternativePayment)
	router.POST("/bills/:bill_id/void", access, refund, handler.VoidBill)
	router.POST("/bills/:bill_id/refund", access, refund, handler.RefundBillPayment)
	return router
}

func setupStaffBillReadTest(t *testing.T) (*database.Business, *database.Bill, *database.AlternativePayment) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupPaymentRegressionDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.CompVoidAudit{}))
	server.InitializeRBAC(database.GetDBWrapper())

	ownerID := uint(51)
	business := createPaymentRegressionBusiness(t, "staff-bill-read", &ownerID, "owner@example.com")
	bill := createPaymentRegressionBill(t, business.ID, 20)
	pending := &database.AlternativePayment{
		BillID: bill.ID, ParticipantAddr: "guest", ParticipantName: "Guest", Amount: 500,
		PaymentMethod: database.PaymentMethodCard, Status: database.AltPaymentStatusPending,
	}
	require.NoError(t, database.GetDB().Create(pending).Error)
	require.NoError(t, database.GetDB().Create(&database.CompVoidAudit{
		BusinessID: business.ID, TargetType: "bill", TargetID: fmt.Sprint(bill.ID), Action: "refund",
		Reason: "cold food", IPAddress: "203.0.113.9", UserAgent: "ManagerPhone/1.0",
	}).Error)
	return business, bill, pending
}

func TestStaffWithBillsReadCanLoadBillPayments(t *testing.T) {
	business, bill, pending := setupStaffBillReadTest(t)
	base := fmt.Sprintf("/bills/%d", bill.ID)

	for _, role := range []database.StaffRole{
		database.StaffRoleManager, database.StaffRoleServer, database.StaffRoleHost, database.StaffRoleKitchen,
	} {
		t.Run(string(role), func(t *testing.T) {
			router := staffBillRouter(role, business.ID)

			resp := performPaymentRegressionRequest(t, router, http.MethodGet, base+"/payment-breakdown", nil)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), `"breakdown"`)

			resp = performPaymentRegressionRequest(t, router, http.MethodGet, base+"/pending-alternative-payments", nil)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), fmt.Sprintf(`"id":%d`, pending.ID))

			resp = performPaymentRegressionRequest(t, router, http.MethodGet, base+"/audit", nil)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), "cold food")
			require.NotContains(t, resp.Body.String(), "203.0.113.9")
			require.NotContains(t, resp.Body.String(), "ManagerPhone")

			// Void and refund stay owner-only.
			for _, action := range []string{"/void", "/refund"} {
				resp = performPaymentRegressionRequest(t, router, http.MethodPost, base+action, map[string]any{"reason": "not allowed"})
				require.Equal(t, http.StatusForbidden, resp.Code, action+resp.Body.String())
			}
		})
	}
}

func TestStaffOfAnotherBusinessCannotLoadBillPayments(t *testing.T) {
	_, bill, _ := setupStaffBillReadTest(t)
	other := createPaymentRegressionBusiness(t, "staff-bill-read-other", nil, "other@example.com")
	router := staffBillRouter(database.StaffRoleManager, other.ID)

	for _, path := range []string{"payment-breakdown", "pending-alternative-payments", "audit"} {
		resp := performPaymentRegressionRequest(t, router, http.MethodGet, fmt.Sprintf("/bills/%d/%s", bill.ID, path), nil)
		require.Equal(t, http.StatusForbidden, resp.Code, path+resp.Body.String())
	}

	// The handler checks the business itself, without the route middleware.
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	bare := gin.New()
	bare.Use(func(c *gin.Context) {
		c.Set("token_type", "staff")
		c.Set("staff_role", string(database.StaffRoleManager))
		c.Set("staff_business_id", other.ID)
		c.Next()
	})
	bare.GET("/bills/:bill_id/payment-breakdown", handler.GetBillPaymentBreakdown)
	resp := performPaymentRegressionRequest(t, bare, http.MethodGet, fmt.Sprintf("/bills/%d/payment-breakdown", bill.ID), nil)
	require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
}

func TestServerListsAndRejectsGuestRequestHostCannot(t *testing.T) {
	business, bill, pending := setupStaffBillReadTest(t)
	reject := fmt.Sprintf("/bills/%d/pending-alternative-payments/%d/reject", bill.ID, pending.ID)
	confirm := fmt.Sprintf("/bills/%d/alternative-payment", bill.ID)

	for _, role := range []database.StaffRole{database.StaffRoleHost, database.StaffRoleKitchen} {
		for _, path := range []string{reject, confirm} {
			resp := performPaymentRegressionRequest(t, staffBillRouter(role, business.ID), http.MethodPost, path, map[string]any{})
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
		}
	}

	resp := performPaymentRegressionRequest(t, staffBillRouter(database.StaffRoleServer, business.ID), http.MethodPost, reject, map[string]any{})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
}
