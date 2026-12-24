package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// BenchmarkPaymentRateLimitGuestRoute measures the limiter on the guest payment
// route, mostly on its rejecting path as a flood would hit it.
func BenchmarkPaymentRateLimitGuestRoute(b *testing.B) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/guest/bill/:bill_token/plugin-payment", PaymentRateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodPost, "/guest/bill/tok-a/plugin-payment", nil)
	req.RemoteAddr = "203.0.113.40:5555"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
}
