package middleware

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// unknownGuestCodeKey marks a request whose table code or bill token does not
// exist, set by the handler that looked it up.
const unknownGuestCodeKey = "unknown_guest_code"

// MarkUnknownGuestCode tells GuestReadLimiter that this request asked for a
// table code or bill token that does not exist.
func MarkUnknownGuestCode(c *gin.Context) { c.Set(unknownGuestCodeKey, true) }

// GuestReadLimiter limits the public guest routes: the reads, and through
// WithBudget also quotes and orders. Every phone on a venue's
// Wi-Fi has the same address, so one shared budget let a few busy tables lock
// out the rest (guests-5). It keeps three:
//
//   - per client IP and table code (or bill token, or route for reads without
//     one): one table cannot use up another table's budget.
//   - per client IP over all of them: a flood that rotates codes still ends.
//   - per client IP, only for table codes that do not exist: guessing stays slow.
//     While it is used up, tables already open from that address keep working.
//     Bill tokens are random and too long to guess, so they are left out: a
//     phone that guesses must not stop others on the same Wi-Fi from paying.
type GuestReadLimiter struct {
	perScope *SimpleRateLimiter
	perIP    *SimpleRateLimiter
	unknown  *SimpleRateLimiter
	// parent is set on a limiter made with WithBudget: a code its reads have
	// already found is not a guess here either.
	parent *GuestReadLimiter
}

// NewGuestReadLimiter builds the limiter; see GuestReadCeiling for perIP.
func NewGuestReadLimiter(ctx context.Context, perScope, perIP int) *GuestReadLimiter {
	return &GuestReadLimiter{
		perScope: NewSimpleRateLimiter(ctx, perScope),
		perIP:    NewSimpleRateLimiter(ctx, perIP),
		unknown:  NewSimpleRateLimiter(ctx, UnknownGuestCodesPerMinute),
	}
}

// WithBudget returns a limiter for other guest routes, with budgets of its own
// per table and per address. Codes that do not exist are counted together with
// l's, so guessing gets no second allowance on the other routes.
func (l *GuestReadLimiter) WithBudget(ctx context.Context, perScope, perIP int) *GuestReadLimiter {
	return &GuestReadLimiter{
		perScope: NewSimpleRateLimiter(ctx, perScope),
		perIP:    NewSimpleRateLimiter(ctx, perIP),
		unknown:  l.unknown,
		parent:   l,
	}
}

// knows reports whether key was already served, so it is not a guessed code.
func (l *GuestReadLimiter) knows(key string) bool {
	return l.perScope.has(key) || (l.parent != nil && l.parent.knows(key))
}

// GuestReadCeiling is how many guest reads one address may make a minute over
// all tables: half of the whole API's budget, so that guests alone cannot use up
// what the staff on the same Wi-Fi need. Raising either budget raises it.
func GuestReadCeiling(globalPerMinute, perScopePerMinute int) int {
	return max(globalPerMinute/2, perScopePerMinute)
}

// GuestOrderTableBudget is how much of an address's order budget one table may
// use: half, so that the other tables can still order.
func GuestOrderTableBudget(perIPPerMinute int) int {
	return max(perIPPerMinute/2, 1)
}

// RateLimit is the middleware for one public guest route.
func (l *GuestReadLimiter) RateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := ClientRateLimitKey(c)
		// Upper case, because "t1" and "T1" open the same table: spelling a code
		// differently must not give a phone another table's budget.
		code := strings.ToUpper(c.Param("code"))
		scope := code
		if scope == "" {
			scope = c.Param("bill_token")
		}
		if scope == "" {
			// Not the parameter: made-up venue names must not each get a budget.
			scope = c.FullPath()
		}
		key := ip + "|" + limiterKeyPart(scope)

		// Before the table budget, which remembers this code.
		known := l.knows(key)
		if code != "" && l.unknown.isFull(ip) && !known {
			refuseGuest(c, l.unknown.retryAfter(ip))
			return
		}
		// The table first: what it is refused must not count against the others.
		if !l.perScope.isAllowed(key) {
			refuseGuest(c, l.perScope.retryAfter(key))
			return
		}
		if !l.perIP.isAllowed(ip) {
			if !known {
				// Nobody looked this code up, so it still counts as a guess.
				l.perScope.forget(key)
			}
			refuseGuest(c, l.perIP.retryAfter(ip))
			return
		}

		c.Next()

		if c.GetBool(unknownGuestCodeKey) {
			if code != "" {
				l.unknown.isAllowed(ip)
			}
			l.perScope.forget(key)
		}
	}
}

func refuseGuest(c *gin.Context, wait time.Duration) {
	recordPaymentRequestRateLimited(c)
	seconds := max(1, int(math.Ceil(wait.Seconds())))
	c.Header("Retry-After", strconv.Itoa(seconds))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error":       "Rate limit exceeded. Please try again later.",
		"retry_after": seconds,
	})
}

func (rl *SimpleRateLimiter) visitor(key string) *Visitor {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.visitors[key]
}

func (rl *SimpleRateLimiter) has(key string) bool { return rl.visitor(key) != nil }

func (rl *SimpleRateLimiter) forget(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.visitors, key)
}

// isFull reports whether key has no request left, without using one.
func (rl *SimpleRateLimiter) isFull(key string) bool { return rl.retryAfter(key) > 0 }

// retryAfter is how long until key may make another request, 0 when it may now.
func (rl *SimpleRateLimiter) retryAfter(key string) time.Duration {
	visitor := rl.visitor(key)
	if visitor == nil {
		return 0
	}
	visitor.mu.Lock()
	defer visitor.mu.Unlock()
	if len(visitor.requests) < rl.rate {
		return 0
	}
	// The oldest of the last `rate` requests is the one whose end frees a place.
	return max(0, time.Until(visitor.requests[len(visitor.requests)-rl.rate].Add(rl.window)))
}
