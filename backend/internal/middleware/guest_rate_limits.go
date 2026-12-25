package middleware

// Guest-facing public route budgets, per client IP per rolling minute.
//
// These are the single source of truth for the shared guest limiters wired in
// cmd/app/main.go (guestTableReadLimiter / guestQuoteLimiter /
// guestOrderRateLimiter). They are
// named constants (not inline literals) so the behavioral regression tests in
// cmd/app can replay a realistic dining session against the exact production
// budget and fail loudly when a rebalance breaks either direction:
// legitimate dining must pass, abuse must still be limited.
const (
	// GuestTableReadRequestsPerMinute is the budget per client IP and table for
	// the public guest reads: /guest/table/:code{,/bill,/business,/menu,/events,
	// /service-call,/loyalty-rate}. /guest/bill/:bill_token/orders counts per
	// bill, and reads without a code (/currencies, /languages, the
	// /business/:customUrl storefront reads, ...) per route. See
	// GuestReadLimiter, also for the ceiling per IP over all of them.
	//
	// It must cover a whole table (#814), and restaurant Wi-Fi shows one public
	// IP for every phone. A page change costs a phone 3 or 4 of these reads
	// (frontend guestReads.test.tsx pins them), an order event one, polling a
	// few. Twelve lively phones that change page every ten seconds while ten
	// orders go through need about 600 a minute; the rest is room for reloads,
	// lost connections and phones on an older version of the page. At 600 ten
	// phones were refused. The budget is per table so that one table cannot use
	// up the venue's: a quarter of GuestReadCeiling is always left for the others.
	//
	// Refused requests still count against GlobalRequestsPerMinute, which is
	// shared with the staff on the same address and leaves room for both.
	GuestTableReadRequestsPerMinute = 900

	// UnknownGuestCodesPerMinute is how many reads per client IP may name a
	// table code that does not exist. A guest with an old QR code
	// makes a handful; a program guessing codes makes thousands. Quotes and
	// orders for such codes count here too.
	UnknownGuestCodesPerMinute = 30

	// GuestOrderWriteRequestsPerMinute is the budget per client IP, over all
	// tables, for unauthenticated guest create/pay routes (order, bill create,
	// service call, split holds/execute, crypto quote/payment, email receipt,
	// fiscal customer, receipt PDF). One table may use half of it
	// (GuestOrderTableBudget), so one abusive phone cannot stop the orders of
	// the others on the venue's Wi-Fi. These are taps, not background polling,
	// so it stays far tighter than the read budget.
	GuestOrderWriteRequestsPerMinute = 240

	// GuestQuoteRequestsPerMinute and GuestTableQuoteRequestsPerMinute are the
	// budgets per client IP, and per client IP and table, for price quotes. The
	// cart asks for a price after every change, so quotes are kept apart from
	// orders: a room full of carts must not stop anyone from ordering. One table
	// keeps the 120 a minute it had when the whole address shared them, for a
	// large party that fills its carts at the same time.
	GuestQuoteRequestsPerMinute      = 300
	GuestTableQuoteRequestsPerMinute = 120

	// GlobalRequestsPerMinute is the default per-IP ceiling over the whole API
	// (GLOBAL_RATE_LIMIT_REQUESTS_PER_MINUTE). It runs before authentication, so
	// guests, staff devices and dashboards on the venue's Wi-Fi share it: it
	// must stay well above the guest budgets, or busy guests lock staff out of
	// payments and the kitchen screen. At 300 it did. Guests at the limit of all
	// their budgets together leave 660 a minute to the staff.
	GlobalRequestsPerMinute = 2400

	// StaffAuthRequestsPerMinute and StaffAuthBurst are the defaults of the
	// per-IP limit on staff sign-in. A code sign-in is two calls and a whole
	// shift signs in from one address. Guessing a code is bounded per email in
	// server.VerifyLoginCode, not here.
	StaffAuthRequestsPerMinute = 30
	StaffAuthBurst             = 10

	// SessionRefreshRequestsPerMinute and SessionRefreshBurst limit session
	// renewal per IP, apart from sign-in: every tablet in a venue renews within
	// seconds of opening time. Keyed by IP, not by the refresh cookie, which is
	// unverified here, so made-up tokens cannot get a fresh allowance each.
	SessionRefreshRequestsPerMinute = 60
	SessionRefreshBurst             = 20
)
