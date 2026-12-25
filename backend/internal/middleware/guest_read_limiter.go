package middleware

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// unknownGuestCodeKey marks a request whose table code or bill token does not
// exist, set by the handler that looked it up.
const unknownGuestCodeKey = "unknown_guest_code"

// MarkUnknownGuestCode tells GuestReadLimiter that this request asked for a
// table code or bill token that does not exist.
func MarkUnknownGuestCode(c *gin.Context) { c.Set(unknownGuestCodeKey, true) }

// GuestReadLimiter limits the public guest reads. Every phone on a venue's
// Wi-Fi has the same address, so one shared budget let a few busy tables lock
// out the rest (guests-5). It keeps three:
//
//   - per client IP and table code (or bill token, or route for reads without
//     one): one table cannot use up another table's budget.
//   - per client IP over all of them: a flood that rotates codes still ends.
//   - per client IP, only for codes that do not exist: guessing stays slow. While
//     it is used up, tables already open from that address keep working.
type GuestReadLimiter struct {
	perScope *SimpleRateLimiter
	perIP    *SimpleRateLimiter
	unknown  *SimpleRateLimiter
}

// NewGuestReadLimiter builds the limiter; see GuestReadCeiling for perIP.
func NewGuestReadLimiter(ctx context.Context, perScope, perIP int) *GuestReadLimiter {
	return &GuestReadLimiter{
		perScope: NewSimpleRateLimiter(ctx, perScope),
		perIP:    NewSimpleRateLimiter(ctx, perIP),
		unknown:  NewSimpleRateLimiter(ctx, UnknownGuestCodesPerMinute),
	}
}

// GuestReadCeiling is how many guest reads one address may make a minute over
// all tables: 60% of the whole API's budget, so that guests alone cannot use up
// what the staff on the same Wi-Fi need. Raising either budget raises it.
func GuestReadCeiling(globalPerMinute, perScopePerMinute int) int {
	return max(globalPerMinute*6/10, perScopePerMinute)
}

// RateLimit is the middleware for one public guest read route.
func (l *GuestReadLimiter) RateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := ClientRateLimitKey(c)
		code := c.Param("code")
		if code == "" {
			code = c.Param("bill_token")
		}
		scope := code
		if code == "" {
			// Not the parameter: made-up venue names must not each get a budget.
			scope = c.FullPath()
		}
		key := ip + "|" + limiterKeyPart(scope)

		// Before the table budget, which would remember this code.
		if code != "" && l.unknown.isFull(ip) && !l.perScope.has(key) {
			refuseGuestRead(c, l.unknown.retryAfter(ip))
			return
		}
		// The table first: what it is refused must not count against the others.
		if !l.perScope.isAllowed(key) {
			refuseGuestRead(c, l.perScope.retryAfter(key))
			return
		}
		if !l.perIP.isAllowed(ip) {
			refuseGuestRead(c, l.perIP.retryAfter(ip))
			return
		}

		c.Next()

		if c.GetBool(unknownGuestCodeKey) {
			l.unknown.isAllowed(ip)
			l.perScope.forget(key)
		}
	}
}

func refuseGuestRead(c *gin.Context, wait time.Duration) {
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
