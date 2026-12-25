package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/middleware"
)

// newGuestLimiterMirrorRouter mirrors the production wiring in main.go for the
// public guest surface: the global per-IP limiter wraps everything, the shared
// guestTableReadLimiter guards every public read per table, guestQuoteLimiter the
// cart's price quotes, and guestOrderRateLimiter the guest create/pay writes. Route paths and limiter placement are
// copied from main.go's publicRoutes block; the budgets come from the SAME
// middleware constants main.go uses, so a rebalance there is exercised here.
func newGuestLimiterMirrorRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	global := middleware.NewSimpleRateLimiter(ctx, middleware.GlobalRequestsPerMinute)
	guestTableReadLimiter := middleware.NewGuestReadLimiter(ctx, middleware.GuestTableReadRequestsPerMinute,
		middleware.GuestReadCeiling(middleware.GlobalRequestsPerMinute, middleware.GuestTableReadRequestsPerMinute))
	guestQuoteLimiter := guestTableReadLimiter.WithBudget(ctx,
		middleware.GuestTableQuoteRequestsPerMinute, middleware.GuestQuoteRequestsPerMinute)
	guestOrderRateLimiter := guestTableReadLimiter.WithBudget(ctx,
		middleware.GuestOrderTableBudget(middleware.GuestOrderWriteRequestsPerMinute), middleware.GuestOrderWriteRequestsPerMinute)

	// Codes that start with PROBE do not exist.
	ok := func(c *gin.Context) {
		if strings.HasPrefix(c.Param("code"), "PROBE") {
			middleware.MarkUnknownGuestCode(c)
			c.Status(http.StatusNotFound)
			return
		}
		c.Status(http.StatusOK)
	}

	r := gin.New()
	r.Use(global.RateLimit())
	pub := r.Group("/api/v1/")
	{
		pub.GET("/guest/table/:code", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/bill", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/business", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/menu", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/events", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/service-call", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/guest/table/:code/loyalty-rate", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/currencies", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/languages", guestTableReadLimiter.RateLimit(), ok)
		pub.GET("/business/:customUrl", guestTableReadLimiter.RateLimit(), ok)

		pub.POST("/guest/table/:code/bill", guestOrderRateLimiter.RateLimit(), ok)
		pub.POST("/guest/table/:code/order", guestOrderRateLimiter.RateLimit(), ok)
		pub.POST("/guest/table/:code/order/quote", guestQuoteLimiter.RateLimit(), ok)
		pub.POST("/guest/table/:code/service-call", guestOrderRateLimiter.RateLimit(), ok)
	}
	return r
}

func guestSweepRequest(t *testing.T, r *gin.Engine, method, path, ip string) int {
	t.Helper()
	var body *strings.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	req.RemoteAddr = ip + ":51000"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

// worstMinuteOfOneGuest is the 52 reads counted in
// TestGuestRateLimit_RealisticDiningSweepReachesBill.
func worstMinuteOfOneGuest(code string) []string {
	reads := make([]string, 0, 52)
	for nav := 0; nav < 4; nav++ {
		reads = append(reads,
			"/api/v1/guest/table/"+code,
			"/api/v1/guest/table/"+code+"/business",
			"/api/v1/guest/table/"+code+"/menu",
			"/api/v1/guest/table/"+code+"/bill",
			"/api/v1/currencies",
			"/api/v1/languages",
			"/api/v1/guest/table/"+code+"/loyalty-rate",
		)
	}
	for i := 0; i < 12; i++ {
		if i%2 == 0 {
			reads = append(reads, "/api/v1/guest/table/"+code+"/menu")
		} else {
			reads = append(reads, "/api/v1/guest/table/"+code+"/bill")
		}
	}
	for i := 0; i < 4; i++ {
		reads = append(reads, "/api/v1/guest/table/"+code+"/events")
	}
	for i := 0; i < 4; i++ {
		reads = append(reads, "/api/v1/guest/table/"+code+"/bill")
	}
	for i := 0; i < 4; i++ {
		reads = append(reads, "/api/v1/guest/table/"+code+"/service-call")
	}
	return reads
}

// TestGuestRateLimit_RealisticDiningSweepReachesBill replays issue #814: a
// normal guest click sweep (table home, menu cards, status/event refreshes)
// followed by viewing and creating the bill must NOT trip the guest read
// limiter. The sweep models the worst single minute of a party of ten at one
// table — venue Wi-Fi NATs every phone at the venue behind ONE public IP, so
// the per-IP budget is shared by the whole party:
//
//	per guest, worst minute:
//	  4 page navigations x 7 reads (table, business, menu, status,
//	                                currencies, languages, loyalty-rate) = 28
//	  12 menu/status refreshes while browsing cards                     = 12
//	  4 SSE /events reconnects (proxy idle timeouts)                    =  4
//	  4 bill recovery polls (useGuestBillSync RECOVERY_POLL_MS=15s)     =  4
//	  4 service-call status checks                                      =  4
//	  -> 52 reads; x10 guests on the shared NAT IP = 520 reads/minute
//
// then the paying guest loads the bill page (3 reads) and creates the bill
// (1 write). Every request must clear both the route limiter and the global
// production limiter without a single 429.
//
// Scope of the guarantee: this covers the party-of-ten sweep above (~524
// requests/minute). A larger party reaches its table's read budget first, not
// the global limiter (middleware.GlobalRequestsPerMinute).
func TestGuestRateLimit_RealisticDiningSweepReachesBill(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)

	const venueNATIP = "203.0.113.7" // one public IP for the whole party
	code := "M03Y18GB3P"

	perGuestReads := func() []string { return worstMinuteOfOneGuest(code) }

	limited := []string{}
	for guest := 0; guest < 10; guest++ {
		for _, path := range perGuestReads() {
			if status := guestSweepRequest(t, r, http.MethodGet, path, venueNATIP); status == http.StatusTooManyRequests {
				limited = append(limited, fmt.Sprintf("guest %d GET %s", guest, path))
			}
		}
	}
	require.Emptyf(t, limited,
		"a realistic dining sweep (10 guests behind one venue NAT IP, %d reads) must not be rate limited; got %d x 429 (first: %v). Guest read budget is middleware.GuestTableReadRequestsPerMinute=%d",
		10*52, len(limited), limited, middleware.GuestTableReadRequestsPerMinute)

	// The paying guest now opens the bill page and creates/pays the bill —
	// the exact flow issue #814 saw blocked by 429 "we're a bit busy".
	for _, path := range []string{
		"/api/v1/guest/table/" + code,
		"/api/v1/guest/table/" + code + "/bill",
		"/api/v1/guest/table/" + code + "/business",
	} {
		status := guestSweepRequest(t, r, http.MethodGet, path, venueNATIP)
		require.Equalf(t, http.StatusOK, status,
			"GET %s must succeed for a diner paying an open check after normal browsing", path)
	}
	status := guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/"+code+"/bill", venueNATIP)
	require.Equal(t, http.StatusOK, status,
		"POST /guest/table/:code/bill must succeed for a diner paying an open check after normal browsing")
}

// Twelve phones at one table in a lively minute: each changes page six times
// (table, menu, bill in turn, the reads frontend guestReads.test.tsx pins) and
// ten orders are sent and accepted, which every phone hears about. Half as many
// again must fit, and the staff on the same address still work.
func TestGuestRateLimit_TwelveLivelyPhonesAtOneTable(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	r.POST("/api/v1/inside/businesses/:id/bills/:bill_id/close", func(c *gin.Context) { c.Status(http.StatusOK) })
	const venue = "203.0.113.30"
	const table = "/api/v1/guest/table/PARTY12"
	pages := [][]string{
		{"", "/bill", "/events", "/service-call"},
		{"", "/bill", "/events", "/service-call"},
		{"/bill", "/events", "/service-call"},
	}
	reads := 0
	get := func(path string) {
		reads++
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, path, venue), "read %d: %s", reads, path)
	}
	for range 12 {
		for change := range 6 {
			for _, path := range pages[change%3] {
				get(table + path)
			}
		}
		for range 20 { // sent and accepted
			get(table + "/bill")
		}
		for range 6 { // a waiter was called
			get(table + "/service-call")
		}
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, table+"/order", venue))
	}
	require.LessOrEqual(t, reads*3/2, middleware.GuestTableReadRequestsPerMinute, "leave room for reloads")
	for i := range 600 {
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, "/api/v1/inside/businesses/1/bills/7/close", venue), "staff request %d", i+1)
	}
}

// TestGuestRateLimit_AbusiveReadFloodStillLimited keeps the security property:
// a single IP hammering the guest read surface far beyond any realistic dining
// pattern must still be throttled by the shared per-IP read limiter.
func TestGuestRateLimit_AbusiveReadFloodStillLimited(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)

	const attackerIP = "198.51.100.99"
	okCount := 0
	sawLimited := false
	const flood = 1500
	ceiling := middleware.GuestReadCeiling(middleware.GlobalRequestsPerMinute, middleware.GuestTableReadRequestsPerMinute)
	for i := 0; i < flood; i++ {
		// Rotate over real tables: each has its own budget, so the ceiling per
		// IP must end the flood.
		path := fmt.Sprintf("/api/v1/guest/table/TABLE%03d/menu", i%40)
		switch guestSweepRequest(t, r, http.MethodGet, path, attackerIP) {
		case http.StatusOK:
			okCount++
		case http.StatusTooManyRequests:
			sawLimited = true
		}
	}
	assert.True(t, sawLimited, "an abusive %d-request read flood from one IP must see 429s", flood)
	assert.LessOrEqualf(t, okCount, ceiling, "the ceiling per IP must cap successful abuse requests at %d", ceiling)

	oneTable := 0
	for i := 0; i < flood; i++ {
		if guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/T1/menu", "198.51.100.98") == http.StatusOK {
			oneTable++
		}
	}
	assert.Equal(t, middleware.GuestTableReadRequestsPerMinute, oneTable, "one table keeps to its own budget")
}

// A full dining room behind one public address (guests-5): several parties
// order and pay in the same minute, and nobody is refused.
func TestGuestRateLimit_SeveralTablesShareOneAddress(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.8"
	for guest := 0; guest < 12; guest++ {
		code := fmt.Sprintf("TABLE%02d", guest%6)
		for _, path := range worstMinuteOfOneGuest(code) {
			require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, path, venue), "guest %d GET %s", guest, path)
		}
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/"+code+"/order", venue))
	}
}

// One phone stuck in a reload loop uses up its own table's budget and leaves the
// rest of the ceiling per address to the other tables.
func TestGuestRateLimit_OneBusyTableLeavesTheOthersAlone(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.9"
	last := http.StatusOK
	for i := 0; i < 2*middleware.GuestTableReadRequestsPerMinute; i++ {
		last = guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/T1/bill", venue)
	}
	require.Equal(t, http.StatusTooManyRequests, last)
	left := middleware.GuestReadCeiling(middleware.GlobalRequestsPerMinute, middleware.GuestTableReadRequestsPerMinute) - middleware.GuestTableReadRequestsPerMinute
	require.GreaterOrEqual(t, left, 300)
	for i := 0; i < left; i++ {
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/T2/bill", venue), "read %d of the next table", i+1)
	}
}

// Guessing table codes stays slow, whatever code comes next, and does not lock
// out the tables already open on the same Wi-Fi.
func TestGuestRateLimit_GuessingTableCodesIsStopped(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.10"
	require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/SEATED/bill", venue))
	answered := 0
	for i := 0; i < 500; i++ {
		if guestSweepRequest(t, r, http.MethodGet, fmt.Sprintf("/api/v1/guest/table/PROBE%05d", i), venue) == http.StatusNotFound {
			answered++
		}
	}
	require.Equal(t, middleware.UnknownGuestCodesPerMinute, answered)
	require.Equal(t, http.StatusTooManyRequests, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/REAL", venue),
		"a lucky guess is refused too, or the guesser would learn it exists")
	require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/SEATED/bill", venue))
	require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/REAL", "203.0.113.11"))
}

// TestGuestRateLimit_AbusiveWriteFloodStillLimited pins the guest write budget.
func TestGuestRateLimit_AbusiveWriteFloodStillLimited(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)

	const attackerIP = "198.51.100.100"
	okCount := 0
	sawLimited := false
	const flood = 200
	for i := 0; i < flood; i++ {
		switch guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/M03Y18GB3P/order", attackerIP) {
		case http.StatusOK:
			okCount++
		case http.StatusTooManyRequests:
			sawLimited = true
		}
	}
	assert.True(t, sawLimited, "an abusive %d-request write flood from one IP must see 429s", flood)
	assert.Equal(t, middleware.GuestOrderTableBudget(middleware.GuestOrderWriteRequestsPerMinute), okCount, "one table keeps to its share")

	// Rotating over real tables meets the ceiling per address.
	okCount = 0
	for i := 0; i < 2*middleware.GuestOrderWriteRequestsPerMinute; i++ {
		if guestSweepRequest(t, r, http.MethodPost, fmt.Sprintf("/api/v1/guest/table/T%d/order", i%20), "198.51.100.101") == http.StatusOK {
			okCount++
		}
	}
	assert.Equal(t, middleware.GuestOrderWriteRequestsPerMinute, okCount)
}

// A full restaurant behind one address (busy-night-1): 40 tables build a cart
// and order in the same minute. Every cart change asks for a price.
func TestGuestRateLimit_FullRestaurantOrdersBehindOneAddress(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.20"
	for table := 0; table < 40; table++ {
		code := fmt.Sprintf("/api/v1/guest/table/TABLE%02d", table)
		for change := 0; change < 7; change++ {
			require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, code+"/order/quote", venue), "table %d, cart change %d", table, change)
		}
		for _, tap := range []string{"/bill", "/order", "/order", "/service-call"} {
			require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, code+tap, venue), "table %d %s", table, tap)
		}
	}
}

// One phone that floods quotes and orders loses its own table's share only.
func TestGuestRateLimit_OneAbusivePhoneLeavesTheOtherTablesOrdering(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.21"
	for i := 0; i < 400; i++ {
		guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/BAD/order/quote", venue)
		guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/BAD/order", venue)
	}
	require.Equal(t, http.StatusTooManyRequests, guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/BAD/order", venue))
	for table := 0; table < 30; table++ {
		code := fmt.Sprintf("/api/v1/guest/table/GOOD%02d", table)
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, code+"/order/quote", venue))
		require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, code+"/order", venue))
	}
}

// Orders and quotes are no second way to guess table codes.
func TestGuestRateLimit_GuessingCodesWithOrdersIsStopped(t *testing.T) {
	r := newGuestLimiterMirrorRouter(t)
	const venue = "203.0.113.22"
	require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodGet, "/api/v1/guest/table/SEATED/menu", venue))
	answered := 0
	for i := 0; i < 300; i++ {
		for _, path := range []string{"", "/order", "/order/quote"} {
			method := http.MethodPost
			if path == "" {
				method = http.MethodGet
			}
			if guestSweepRequest(t, r, method, fmt.Sprintf("/api/v1/guest/table/PROBE%05d%s", i, path), venue) == http.StatusNotFound {
				answered++
			}
		}
	}
	require.Equal(t, middleware.UnknownGuestCodesPerMinute, answered)
	require.Equal(t, http.StatusOK, guestSweepRequest(t, r, http.MethodPost, "/api/v1/guest/table/SEATED/order", venue),
		"a seated table can still order")
}

// TestGuestRateLimit_MainGoUsesSharedConstants is the structural guard: main.go
// must construct the two shared guest limiters from the middleware constants
// (with env overrides), so the behavioral tests above exercise the real budget.
func TestGuestRateLimit_MainGoUsesSharedConstants(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)
	src, err := os.ReadFile(filepath.Join(wd, "main.go"))
	require.NoError(t, err, "expected to read main.go next to this test")
	body := string(src)

	require.Contains(t, body,
		`intEnv("GUEST_TABLE_READ_RATE_LIMIT_REQUESTS_PER_MINUTE", middleware.GuestTableReadRequestsPerMinute)`,
		"guestTableReadLimiter must be built from middleware.GuestTableReadRequestsPerMinute")
	require.Contains(t, body,
		`intEnv("GUEST_ORDER_RATE_LIMIT_REQUESTS_PER_MINUTE", middleware.GuestOrderWriteRequestsPerMinute)`,
		"guestOrderRateLimiter must be built from middleware.GuestOrderWriteRequestsPerMinute")
	require.Contains(t, body, `middleware.GuestOrderTableBudget(guestOrdersPerMinute), guestOrdersPerMinute)`)
	require.Contains(t, body, `middleware.GuestTableQuoteRequestsPerMinute, middleware.GuestQuoteRequestsPerMinute)`)
	require.Contains(t, body, `"/guest/table/:code/order/quote", guestQuoteLimiter.RateLimit(), server.QuoteGuestOrder)`)
	// The two guest limiter assignments must not regress to inline literals
	// (the pattern that let #814's 60/min budget hide from review). Other
	// limiters (analytics, space-scan) are out of scope here.
	require.Contains(t, body, `middleware.GuestReadCeiling(globalRequestsPerMinute, guestTableReadsPerMinute)`)
	inlineGuestRead := regexp.MustCompile(`guestTableReadLimiter\s*:=\s*middleware\.New\w+\(context\.Background\(\),\s*\d`)
	assert.False(t, inlineGuestRead.MatchString(body),
		"guestTableReadLimiter must not be built from an inline literal (use middleware.GuestTableReadRequestsPerMinute)")
	inlineGuestWrite := regexp.MustCompile(`guestOrderRateLimiter\s*:=\s*\S+\(context\.Background\(\),\s*\d`)
	assert.False(t, inlineGuestWrite.MatchString(body),
		"guestOrderRateLimiter must not be built from an inline literal (use middleware.GuestOrderWriteRequestsPerMinute)")
}

// TestGuestRateLimit_PublicReadRoutesThrottled pins the five public GETs that
// previously had no sibling limiter. Each path gets its own guestTableReadLimiter
// so a flood of one route cannot exhaust the bucket of another. The next request
// from the same IP is 429; a different IP still receives 200.
func TestGuestRateLimit_PublicReadRoutesThrottled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r := gin.New()
	pub := r.Group("/api/v1/")

	paths := []struct {
		pattern string
		example string
	}{
		{"/business/:customUrl/menu", "/api/v1/business/cafe/menu"},
		{"/guest/bill/:bill_token/orders", "/api/v1/guest/bill/tok123/orders"},
		{"/exchange-rate", "/api/v1/exchange-rate"},
		{"/convert", "/api/v1/convert"},
		{"/business/:customUrl/reservations/availability", "/api/v1/business/cafe/reservations/availability"},
	}
	for _, path := range paths {
		limiter := middleware.NewSimpleRateLimiter(ctx, middleware.GuestTableReadRequestsPerMinute)
		pub.GET(path.pattern, limiter.RateLimit(), ok)
	}

	for i, path := range paths {
		attacker := fmt.Sprintf("198.51.100.%d", i+1)
		var last int
		for n := 0; n < middleware.GuestTableReadRequestsPerMinute+1; n++ {
			last = guestSweepRequest(t, r, http.MethodGet, path.example, attacker)
		}
		assert.Equalf(t, http.StatusTooManyRequests, last,
			"GET %s must 429 once one IP exceeds GuestTableReadRequestsPerMinute", path.example)

		other := guestSweepRequest(t, r, http.MethodGet, path.example, fmt.Sprintf("203.0.113.%d", i+10))
		assert.Equalf(t, http.StatusOK, other,
			"GET %s from a different IP must still succeed", path.example)
	}
}
