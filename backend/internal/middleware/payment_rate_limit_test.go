package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const venueIP = "203.0.113.40"

func paymentLimitCaller(method, route string, limiter gin.HandlerFunc) func(path, ip string) int {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Handle(method, route, limiter, func(c *gin.Context) { c.Status(http.StatusOK) })
	return func(path, ip string) int {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = ip + ":5555"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
}

// The real guest route carries a bill token and no business param.
func TestPaymentRateLimit_GuestRouteSeparatesBillsBehindOneIP(t *testing.T) {
	call := paymentLimitCaller(http.MethodPost, "/guest/bill/:bill_token/plugin-payment", PaymentRateLimit())

	for range paymentPerBillBurst {
		require.Equal(t, http.StatusOK, call("/guest/bill/tok-a/plugin-payment", venueIP))
	}
	require.Equal(t, http.StatusOK, call("/guest/bill/tok-b/plugin-payment", venueIP))
	require.Equal(t, http.StatusTooManyRequests, call("/guest/bill/tok-a/plugin-payment", venueIP))
	require.Equal(t, http.StatusTooManyRequests, call("/guest/bill/tok-a/plugin-payment", "198.51.100.8"),
		"the per-bill budget holds across client IPs")
}

// Friends splitting one bill on their own mobile data share the bill's bucket.
func TestPaymentRateLimit_SplitPartyCanAllPayAtOnce(t *testing.T) {
	call := paymentLimitCaller(http.MethodPost, "/guest/bill/:bill_token/plugin-payment", PaymentRateLimit())
	for guest := range 8 {
		require.Equal(t, http.StatusOK, call("/guest/bill/tok-a/plugin-payment", fmt.Sprintf("198.51.100.%d", guest+1)))
	}
}

func TestPaymentRateLimit_CeilingStopsBillTokenRotation(t *testing.T) {
	call := paymentLimitCaller(http.MethodPost, "/guest/bill/:bill_token/plugin-payment", PaymentRateLimit())

	allowed := 0
	for i := range 100 {
		if call(fmt.Sprintf("/guest/bill/tok-%d/plugin-payment", i), venueIP) == http.StatusOK {
			allowed++
		}
	}
	require.GreaterOrEqual(t, allowed, paymentPerIPBurst)
	require.Less(t, allowed, 2*paymentPerIPBurst)
	require.Equal(t, http.StatusOK, call("/guest/bill/tok-other/plugin-payment", "198.51.100.8"))
}

func TestPaymentStatusRateLimit_AllowsPollingAndStopsFloods(t *testing.T) {
	route := "/guest/bill/:bill_token/plugin-payment/:payment_id/status"
	path := "/guest/bill/%s/plugin-payment/%s/status"

	call := paymentLimitCaller(http.MethodGet, route, PaymentStatusRateLimit())
	for table := range 5 {
		for range 4 {
			require.Equal(t, http.StatusOK, call(fmt.Sprintf(path, fmt.Sprintf("tok-%d", table), "pay"), venueIP),
				"tables polling from one venue IP must not throttle each other")
		}
	}

	limited := false
	for range 3 * paymentStatusPerPaymentBurst {
		limited = limited || call(fmt.Sprintf(path, "tok-hot", "pay"), venueIP) == http.StatusTooManyRequests
	}
	require.True(t, limited, "one payment must not be polled without limit")

	rotated := paymentLimitCaller(http.MethodGet, route, PaymentStatusRateLimit())
	allowed := 0
	for i := range 4 * paymentStatusPerIPBurst {
		if rotated(fmt.Sprintf(path, "tok", fmt.Sprintf("pay-%d", i)), venueIP) == http.StatusOK {
			allowed++
		}
	}
	require.Less(t, allowed, 3*paymentStatusPerIPBurst, "rotating payment ids must hit the IP ceiling")
}

func TestPaymentReturnRateLimit_SeparatesPaymentsBehindOneIP(t *testing.T) {
	call := paymentLimitCaller(http.MethodGet, "/paypal/return", PaymentReturnRateLimit())
	for i := range 10 {
		require.Equal(t, http.StatusOK, call(fmt.Sprintf("/paypal/return?bill_id=%d&token=ORDER%d", i, i), venueIP))
	}

	allowed := 0
	for range 4 * paymentReturnPerPaymentBurst {
		if call("/paypal/return?bill_id=77&token=HOT", venueIP) == http.StatusOK {
			allowed++
		}
	}
	require.LessOrEqual(t, allowed, paymentReturnPerPaymentBurst+1)
	require.Equal(t, http.StatusOK, call("/paypal/return?bill_id=77&token=HOT", "198.51.100.8"),
		"a stranger must not be able to spend a guest's redirect budget")

	rotated := paymentLimitCaller(http.MethodGet, "/paypal/return", PaymentReturnRateLimit())
	allowed = 0
	for i := range 5 * paymentReturnPerIPBurst {
		if rotated(fmt.Sprintf("/paypal/return?bill_id=%d", i), venueIP) == http.StatusOK {
			allowed++
		}
	}
	require.Less(t, allowed, 3*paymentReturnPerIPBurst)
}
