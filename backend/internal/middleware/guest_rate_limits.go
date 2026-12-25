package middleware

// Guest-facing public route budgets, per client IP per rolling minute.
//
// These are the single source of truth for the two shared guest limiters wired
// in cmd/app/main.go (guestTableReadLimiter / guestOrderRateLimiter). They are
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
	// It must cover a whole table (#814): a guest's worst minute is ~55 reads
	// (page navigations at ~7 reads each, menu refreshes, SSE reconnects, bill
	// recovery polls) and restaurant Wi-Fi shows one public IP for every phone.
	// That is also why the budget is per table: shared by the venue, five busy
	// phones locked out every other guest.
	//
	// Refused requests still count against GlobalRequestsPerMinute, which is
	// shared with the staff on the same address and leaves room for both.
	GuestTableReadRequestsPerMinute = 240

	// UnknownGuestCodesPerMinute is how many reads per client IP may name a
	// table code or bill token that does not exist. A guest with an old QR code
	// makes a handful; a program guessing codes makes thousands.
	UnknownGuestCodesPerMinute = 30

	// GuestOrderWriteRequestsPerMinute is the shared per-IP budget for
	// unauthenticated guest create/pay routes (order, bill create, service
	// call, split holds/execute, crypto quote/payment, email receipt, fiscal
	// customer/receipt). Writes are user-initiated taps, not background
	// polling, so this stays far tighter than the read budget.
	GuestOrderWriteRequestsPerMinute = 120

	// GlobalRequestsPerMinute is the default per-IP ceiling over the whole API
	// (GLOBAL_RATE_LIMIT_REQUESTS_PER_MINUTE). It runs before authentication, so
	// guests, staff devices and dashboards on the venue's Wi-Fi share it: it
	// must stay well above the guest budgets, or busy guests lock staff out of
	// payments and the kitchen screen. At 300 it did.
	GlobalRequestsPerMinute = 1200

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
