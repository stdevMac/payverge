package runtimecontrol

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/middleware"
)

func TestMiddlewareMaintenancePreservesHealthAndAdminRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := New(newRuntimeControlTestDB(t))
	require.NoError(t, svc.SetControl(t.Context(), SetControlInput{
		Key: ControlMaintenance, Enabled: true, Owner: "platform", Reason: "drill",
		ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
	}))
	r := gin.New()
	r.Use(Middleware(svc))
	r.GET("/api/v1/health/live", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.PUT("/api/v1/admin/runtime-controls/payments", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/api/v1/inside/businesses/1/menu", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodGet, "/api/v1/health/live").Code)
	require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodPut, "/api/v1/admin/runtime-controls/payments").Code)
	require.Equal(t, http.StatusServiceUnavailable, runtimeRequest(r, http.MethodPost, "/api/v1/inside/businesses/1/menu").Code)
}

func TestMiddlewareFeatureSwitchesBlockOnlyNewAttempts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := New(newRuntimeControlTestDB(t))
	for _, key := range []ControlKey{ControlPayments, ControlFiscal, ControlAI, ControlUploads, ControlGuestOrders} {
		require.NoError(t, svc.SetControl(t.Context(), SetControlInput{
			Key: key, Enabled: false, Owner: "launch", Reason: "drill",
			ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
		}))
	}
	r := gin.New()
	r.Use(Middleware(svc))
	for _, path := range []string{
		"/api/v1/guest/bill/token/plugin-payment",
		"/api/v1/inside/businesses/1/fiscal/receipts/issue",
		"/api/v1/inside/businesses/1/ai/director/ask",
		"/api/v1/inside/businesses/1/uploads",
		"/api/v1/guest/table/code/order",
		"/api/v1/businesses/1/delivery/orders",
		"/api/v1/businesses/1/delivery/quote",
	} {
		r.POST(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		require.Equal(t, http.StatusServiceUnavailable, runtimeRequest(r, http.MethodPost, path).Code, path)
	}
	// Staff keep handling the delivery orders that already exist.
	for _, path := range []string{
		"/api/v1/inside/businesses/1/delivery/orders",
		"/api/v1/inside/businesses/1/delivery/orders/7/accept",
	} {
		r.POST(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodPost, path).Code, path)
	}
	// Provider callbacks reconcile prior attempts and remain available.
	r.POST("/api/v1/webhooks/stripe", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodPost, "/api/v1/webhooks/stripe").Code)
}

func TestMiddlewareReadOnlyPreservesReadsAndBlocksMutations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := New(newRuntimeControlTestDB(t))
	require.NoError(t, svc.SetControl(t.Context(), SetControlInput{
		Key: ControlReadOnly, Enabled: true, Owner: "platform", Reason: "incident",
		ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
	}))
	r := gin.New()
	r.Use(Middleware(svc))
	r.GET("/api/v1/inside/businesses/1/menu", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.POST("/api/v1/inside/businesses/1/menu", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodGet, "/api/v1/inside/businesses/1/menu").Code)
	require.Equal(t, http.StatusServiceUnavailable, runtimeRequest(r, http.MethodPost, "/api/v1/inside/businesses/1/menu").Code)
}

// The admin who has to end maintenance must be able to sign in and renew a
// 15-minute session while it is on. Nothing else may slip through with them.
func TestMiddlewarePausedWritesStillAllowSessions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	allowed := []string{
		"/api/v1/auth/refresh", "/api/v1/auth/login", "/api/v1/auth/challenge", "/api/v1/auth/signin",
		"/api/v1/auth/logout", "/api/v1/auth/signout",
		"/api/v1/staff/request-login-code", "/api/v1/staff/verify-login-code",
		"/api/v1/staff/redeem-sign-in-link", "/api/v1/staff/logout",
		"/api/v1/customer/refresh", "/api/v1/customer/logout",
	}
	require.Len(t, sessionRoutes, len(allowed), "a new exemption needs a decision here")
	blocked := []string{
		"/api/v1/auth/register", "/api/v1/auth/demo/login", "/api/v1/auth/wallet/link",
		"/api/v1/auth/password/reset", "/api/v1/auth/password/reset-request",
		"/api/v1/auth/email/verify", "/api/v1/auth/email/resend-verification",
		"/api/v1/auth/email/correct",
		"/api/v1/auth/login/extra", "/api/v1/auth/refresh-all", "/api/v1/auth/refresh/",
		"/api/v1/inside/auth/login", "/api/v1/staff/accept-invitation",
		"/api/v1/crm/register", "/api/v1/crm/login",
		"/api/v1/customer/connect-business", "/api/v1/inside/businesses/1/staff/invite",
		"/api/v1/admin/users",
	}
	for _, key := range []ControlKey{ControlMaintenance, ControlReadOnly} {
		t.Run(string(key), func(t *testing.T) {
			svc := New(newRuntimeControlTestDB(t))
			require.NoError(t, svc.SetControl(t.Context(), SetControlInput{
				Key: key, Enabled: true, Owner: "platform", Reason: "upgrade",
				ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
			}))
			r := gin.New()
			r.Use(Middleware(svc))
			r.NoRoute(func(c *gin.Context) {
				require.True(t, c.GetBool(middleware.ContextWritesPaused), "handlers must know that writes are paused")
				c.Status(http.StatusNoContent)
			})
			for _, path := range allowed {
				require.Equal(t, http.StatusNoContent, runtimeRequest(r, http.MethodPost, path).Code, path)
				for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
					require.Equal(t, http.StatusServiceUnavailable, runtimeRequest(r, method, path).Code, method+" "+path)
				}
			}
			for _, path := range blocked {
				require.Equal(t, http.StatusServiceUnavailable, runtimeRequest(r, http.MethodPost, path).Code, path)
			}
		})
	}
}

func runtimeRequest(r http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	r.ServeHTTP(w, req)
	return w
}

// Behind the global 5xx sanitizer a switched-off control must stay
// recognisable, and an unreadable control table must not claim to be one.
func TestMiddlewareBlockSurvivesErrorSanitizer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newRuntimeControlTestDB(t)
	svc := New(db)
	require.NoError(t, svc.SetControl(t.Context(), SetControlInput{
		Key: ControlFiscal, Enabled: false, Owner: "launch", Reason: "drill",
		ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
	}))
	r := gin.New()
	r.Use(middleware.ErrorSanitizer(), Middleware(svc))
	const path = "/api/v1/inside/businesses/1/fiscal/settings"
	r.PUT(path, func(c *gin.Context) { c.Status(http.StatusNoContent) })

	w := runtimeRequest(r, http.MethodPut, path)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.JSONEq(t, `{"code":"RUNTIME_CONTROL_DISABLED","error":"`+middleware.RuntimeControlDisabledMessage+`"}`, w.Body.String())

	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	w = runtimeRequest(r, http.MethodPut, path)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.JSONEq(t, `{"code":"SERVICE_UNAVAILABLE","error":"Service temporarily unavailable"}`, w.Body.String())
}
