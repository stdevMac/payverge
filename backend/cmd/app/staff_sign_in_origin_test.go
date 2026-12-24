package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// Another website must not be able to sign a visitor in as its own staff
// member, while the instance's own pages and API clients still can.
func TestStaffSignInRoutes_RequireTrustedOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	clearCORSPublicURLEnv(t)
	t.Setenv("ENV", "production")

	routes := []string{"accept-invitation", "request-login-code", "verify-login-code", "redeem-sign-in-link"}
	for _, tc := range []struct {
		name, publicURL, allowedOrigins, origin, referer string
		refused                                          bool
	}{
		{name: "another site", publicURL: "https://pos.example.com", origin: "https://evil.example", refused: true},
		{name: "sandboxed page", publicURL: "https://pos.example.com", origin: "null", refused: true},
		{name: "another site, Referer only", publicURL: "https://pos.example.com", referer: "https://evil.example/a", refused: true},
		{name: "own page, also behind a proxy", publicURL: "https://pos.example.com", origin: "https://pos.example.com"},
		{name: "own page on another port", publicURL: "https://pos.example.com:8443", origin: "https://pos.example.com:8443"},
		{name: "LAN address", publicURL: "https://192.168.1.20", origin: "https://192.168.1.20"},
		{name: "extra allowed origin", publicURL: "https://pos.example.com", allowedOrigins: "https://staff.example.com", origin: "https://staff.example.com"},
		{name: "API client without Origin", publicURL: "https://pos.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PUBLIC_URL", tc.publicURL)
			router := gin.New()
			registerStaffSignInRoutes(router.Group("/api/v1"), resolveAllowedOrigins(tc.allowedOrigins), func(*gin.Context) {})
			for _, route := range routes {
				// An invalid body: a request that passes the guard gets 400.
				req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/"+route, strings.NewReader("{"))
				req.Header.Set("Content-Type", "text/plain")
				if tc.origin != "" {
					req.Header.Set("Origin", tc.origin)
				}
				if tc.referer != "" {
					req.Header.Set("Referer", tc.referer)
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if tc.refused {
					assert.Equal(t, http.StatusForbidden, w.Code, route)
					assert.Contains(t, w.Body.String(), "origin_not_allowed", route)
				} else {
					assert.Equal(t, http.StatusBadRequest, w.Code, "%s: %s", route, w.Body.String())
				}
			}
		})
	}
}
