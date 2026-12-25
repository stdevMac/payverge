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
	require.Equal(t, 1200, GuestReadCeiling(GlobalRequestsPerMinute, GuestTableReadRequestsPerMinute))
	require.Equal(t, 900, GuestReadCeiling(1200, 900), "an operator's own table budget is never cut")
}

// Guests at the limit of every budget still leave the staff room on the shared
// address.
func TestGuestBudgetsLeaveRoomForStaff(t *testing.T) {
	guests := GuestReadCeiling(GlobalRequestsPerMinute, GuestTableReadRequestsPerMinute) +
		GuestQuoteRequestsPerMinute + GuestOrderWriteRequestsPerMinute
	require.GreaterOrEqual(t, GlobalRequestsPerMinute-guests, 300)
}

// Quotes and orders share the count of unknown codes with the reads.
func TestGuestLimiterWithBudgetSharesUnknownCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reads := NewGuestReadLimiter(t.Context(), 5, 1000)
	orders := reads.WithBudget(t.Context(), 2, 1000)
	r := gin.New()
	handler := func(c *gin.Context) {
		if c.Param("code") != "SEATED" && c.Param("code") != "REAL" {
			MarkUnknownGuestCode(c)
			c.Status(http.StatusNotFound)
			return
		}
		c.Status(http.StatusOK)
	}
	r.GET("/guest/table/:code", reads.RateLimit(), handler)
	r.POST("/guest/table/:code/order", orders.RateLimit(), handler)
	do := func(method, path string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code
	}
	require.Equal(t, http.StatusOK, do(http.MethodGet, "/guest/table/SEATED"))
	for i := range UnknownGuestCodesPerMinute {
		require.Equal(t, http.StatusNotFound, do(http.MethodPost, "/guest/table/x"+strconv.Itoa(i)+"/order"))
	}
	require.Equal(t, http.StatusTooManyRequests, do(http.MethodPost, "/guest/table/one-more/order"))
	require.Equal(t, http.StatusTooManyRequests, do(http.MethodPost, "/guest/table/REAL/order"))
	require.Equal(t, http.StatusTooManyRequests, do(http.MethodGet, "/guest/table/one-more"))
	require.Equal(t, http.StatusOK, do(http.MethodPost, "/guest/table/SEATED/order"), "the seated table's first order")
	require.Len(t, orders.perScope.visitors, 1, "guessed codes must not fill the memory")
}

// Bill tokens cannot be guessed. A phone that uses up the unknown table codes of
// the Wi-Fi must not stop a guest whose bill was not read before from paying.
func TestGuessedCodesDoNotStopPayments(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reads := NewGuestReadLimiter(t.Context(), 100, 1000)
	pay := reads.WithBudget(t.Context(), 100, 1000)
	r := gin.New()
	unknown := func(c *gin.Context) { MarkUnknownGuestCode(c); c.Status(http.StatusNotFound) }
	r.GET("/guest/table/:code", reads.RateLimit(), unknown)
	r.GET("/guest/bill/:bill_token/orders", reads.RateLimit(), unknown)
	r.POST("/guest/bill/:bill_token/pay", pay.RateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
	do := func(method, path string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code
	}
	// A page left open on an old bill is no guess either.
	for range 2 * UnknownGuestCodesPerMinute {
		require.Equal(t, http.StatusNotFound, do(http.MethodGet, "/guest/bill/old/orders"))
	}
	require.Equal(t, http.StatusNotFound, do(http.MethodGet, "/guest/table/x"))
	for i := range UnknownGuestCodesPerMinute {
		do(http.MethodGet, "/guest/table/x"+strconv.Itoa(i))
	}
	require.Equal(t, http.StatusTooManyRequests, do(http.MethodGet, "/guest/table/one-more"))
	require.Equal(t, http.StatusOK, do(http.MethodPost, "/guest/bill/new/pay"))
}

// A code that the address budget refused was never looked up, so it is still a
// guess afterwards. A table that was open before stays known.
func TestGuestLimiterRefusedCodeStaysUnknown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewGuestReadLimiter(t.Context(), 1000, UnknownGuestCodesPerMinute+1)
	r := gin.New()
	r.GET("/guest/table/:code", limiter.RateLimit(), func(c *gin.Context) {
		if c.Param("code") != "SEATED" {
			MarkUnknownGuestCode(c)
			c.Status(http.StatusNotFound)
			return
		}
		c.Status(http.StatusOK)
	})
	get := func(code string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/guest/table/"+code, nil))
		return w.Code
	}
	require.Equal(t, http.StatusOK, get("SEATED"))
	for i := range UnknownGuestCodesPerMinute {
		require.Equal(t, http.StatusNotFound, get("x"+strconv.Itoa(i)))
	}
	// Guesses while only the address budget is used up.
	for _, visitor := range limiter.unknown.visitors {
		visitor.requests = nil
	}
	require.Equal(t, http.StatusTooManyRequests, get("SEATED"))
	for i := range UnknownGuestCodesPerMinute + 5 {
		require.Equal(t, http.StatusTooManyRequests, get("y"+strconv.Itoa(i)))
	}
	require.Len(t, limiter.perScope.visitors, 1, "only the seated table is known")

	// A minute later the address may ask again, for the usual number of guesses.
	for _, visitor := range limiter.perIP.visitors {
		visitor.requests = nil
	}
	require.Equal(t, http.StatusOK, get("SEATED"))
	for i := range UnknownGuestCodesPerMinute {
		require.Equal(t, http.StatusNotFound, get("y"+strconv.Itoa(i)))
	}
	for _, visitor := range limiter.perIP.visitors {
		visitor.requests = nil
	}
	require.Equal(t, http.StatusTooManyRequests, get("y"+strconv.Itoa(UnknownGuestCodesPerMinute)))
	require.Equal(t, http.StatusOK, get("SEATED"))
}

// "t1" and "T1" open the same table, so they share its budget.
func TestGuestTableBudgetIgnoresLetterCase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := NewGuestReadLimiter(t.Context(), 2, 1000)
	r := gin.New()
	r.GET("/guest/table/:code", limiter.RateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
	codes := []int{}
	for _, code := range []string{"ab1", "Ab1", "aB1"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/guest/table/"+code, nil))
		codes = append(codes, w.Code)
	}
	require.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}, codes)
}
