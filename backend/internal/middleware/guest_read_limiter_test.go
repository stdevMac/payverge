package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGuestReadLimiterSaysWhenToRetry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewGuestReadLimiter(t.Context(), 2, 10)
	r := gin.New()
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.GET("/guest/table/:code", limiter.RateLimit(), ok)
	r.GET("/business/:customUrl", limiter.RateLimit(), ok)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	require.Equal(t, http.StatusOK, get("/guest/table/a").Code)
	// The first request was 40 seconds ago: its place is free in 20.
	for _, visitor := range limiter.perScope.visitors {
		visitor.requests[0] = time.Now().Add(-40 * time.Second)
	}
	require.Equal(t, http.StatusOK, get("/guest/table/a").Code)
	refused := get("/guest/table/a")
	require.Equal(t, http.StatusTooManyRequests, refused.Code)
	seconds, err := strconv.Atoi(refused.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.InDelta(t, 20, seconds, 1)
	require.Equal(t, http.StatusOK, get("/guest/table/b").Code)

	// Venue names are not tables: made-up ones share one budget.
	require.Equal(t, http.StatusOK, get("/business/x").Code)
	require.Equal(t, http.StatusOK, get("/business/y").Code)
	require.Equal(t, http.StatusTooManyRequests, get("/business/z").Code)
}

func TestGuestReadLimiterForgetsUnknownCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewGuestReadLimiter(context.Background(), 5, 1000)
	r := gin.New()
	r.GET("/guest/table/:code", limiter.RateLimit(), func(c *gin.Context) {
		MarkUnknownGuestCode(c)
		c.Status(http.StatusNotFound)
	})
	for i := range 200 {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/guest/table/"+strconv.Itoa(i), nil))
	}
	require.Empty(t, limiter.perScope.visitors, "guessed codes must not fill the memory")
}

func TestGuestReadCeiling(t *testing.T) {
	require.Equal(t, 720, GuestReadCeiling(GlobalRequestsPerMinute, GuestTableReadRequestsPerMinute))
	require.Equal(t, 900, GuestReadCeiling(1200, 900), "an operator's own table budget is never cut")
}
