package runtimecontrol

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/middleware"
)

// Middleware applies global maintenance/read-only controls and narrow feature
// switches before handlers can create side effects.
func Middleware(service *Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isReadMethod(c.Request.Method) || isRecoveryPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		session := isSessionRoute(c.Request.Method, c.Request.URL.Path)
		for _, key := range []ControlKey{ControlMaintenance, ControlReadOnly} {
			enabled, err := service.Enabled(c.Request.Context(), key)
			if err != nil {
				unverified(c, key, err)
				return
			}
			if enabled {
				if session {
					c.Set(middleware.ContextWritesPaused, true)
					continue
				}
				block(c, key)
				return
			}
		}
		if key, ok := featureControlForPath(c.Request.URL.Path); ok {
			enabled, err := service.Enabled(c.Request.Context(), key)
			if err != nil {
				unverified(c, key, err)
				return
			}
			if !enabled {
				block(c, key)
				return
			}
		}
		c.Next()
	}
}

func isReadMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func isRecoveryPath(path string) bool {
	return strings.HasPrefix(path, "/api/v1/health") || strings.HasPrefix(path, "/api/v1/admin/runtime-controls") || strings.HasPrefix(path, "/api/v1/webhooks/")
}

// sessionRoutes are the POST routes that open, renew or end a session of an
// existing account. They stay reachable during maintenance and read-only mode:
// access tokens live 15 minutes, so blocking them locks out the admin who has to
// switch the mode off. Exact paths only. Anything that creates or changes an
// account (register, password reset, wallet link, accept-invitation) stays
// blocked, and sign-in checks ContextWritesPaused before creating a wallet user.
var sessionRoutes = map[string]struct{}{
	"/api/v1/auth/refresh":              {},
	"/api/v1/auth/login":                {},
	"/api/v1/auth/challenge":            {},
	"/api/v1/auth/signin":               {},
	"/api/v1/auth/logout":               {},
	"/api/v1/auth/signout":              {},
	"/api/v1/staff/request-login-code":  {},
	"/api/v1/staff/verify-login-code":   {},
	"/api/v1/staff/redeem-sign-in-link": {},
	"/api/v1/staff/logout":              {},
	"/api/v1/customer/refresh":          {},
	"/api/v1/customer/logout":           {},
}

func isSessionRoute(method, path string) bool {
	_, ok := sessionRoutes[path]
	return ok && method == http.MethodPost
}

// isPublicDeliveryOrder matches the guest delivery checkout. Operator delivery
// routes live under /api/v1/inside/ and must keep working.
func isPublicDeliveryOrder(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return strings.HasPrefix(path, "/api/v1/businesses/") &&
		(strings.HasSuffix(path, "/delivery/orders") || strings.HasSuffix(path, "/delivery/quote"))
}

func featureControlForPath(path string) (ControlKey, bool) {
	switch {
	case strings.Contains(path, "/guest/table/") && strings.Contains(path, "/order"),
		isPublicDeliveryOrder(path):
		return ControlGuestOrders, true
	case strings.Contains(path, "/upload"):
		return ControlUploads, true
	case strings.Contains(path, "/fiscal/"):
		return ControlFiscal, true
	case strings.Contains(path, "/ai/") || strings.Contains(path, "/ai-"):
		return ControlAI, true
	case strings.Contains(path, "payment") || strings.Contains(path, "/checkout") || strings.Contains(path, "/crypto-quote"):
		return ControlPayments, true
	default:
		return "", false
	}
}

// block refuses a write that a control switches off. The code reaches the client
// so it can say so; which control it was stays in the server log.
func block(c *gin.Context, key ControlKey) {
	middleware.AllowPublicServerError(c, middleware.PublicServerErrorRuntimeControl)
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
		"code":    middleware.PublicServerErrorRuntimeControl,
		"error":   middleware.RuntimeControlDisabledMessage,
		"control": key,
	})
}

// unverified refuses a write whose control could not be read. That is an outage,
// not a switched-off feature, so it keeps the generic 503.
func unverified(c *gin.Context, key ControlKey, err error) {
	_ = c.Error(fmt.Errorf("read runtime control %s: %w", key, err))
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"code": "SERVICE_UNAVAILABLE", "error": "Service temporarily unavailable"})
}
