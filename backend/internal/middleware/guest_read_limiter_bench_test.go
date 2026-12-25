package middleware

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// BenchmarkGuestTableReadLimit measures what the limiters add to one guest read
// of a table route in a busy minute.
func BenchmarkGuestTableReadLimit(b *testing.B) {
	gin.SetMode(gin.TestMode)
	run := func(b *testing.B, limit gin.HandlerFunc) {
		r := gin.New()
		r.GET("/guest/table/:code/bill", limit, func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodGet, "/guest/table/M03Y18GB3P/bill", nil)
		req.RemoteAddr = "203.0.113.40:5555"
		w := httptest.NewRecorder()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			r.ServeHTTP(w, req)
		}
	}
	b.Run("before_per_ip", func(b *testing.B) {
		run(b, NewSimpleRateLimiter(context.Background(), math.MaxInt).RateLimit())
	})
	b.Run("after_per_table", func(b *testing.B) {
		run(b, NewGuestReadLimiter(context.Background(), math.MaxInt, math.MaxInt).RateLimit())
	})
	b.Run("orders_and_quotes", func(b *testing.B) {
		reads := NewGuestReadLimiter(context.Background(), math.MaxInt, math.MaxInt)
		run(b, reads.WithBudget(context.Background(), math.MaxInt, math.MaxInt).RateLimit())
	})
}
