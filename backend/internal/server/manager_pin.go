package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Error codes returned by the manager-PIN middleware. The frontend looks at
// the `code` field on the 4xx body to decide whether to prompt for a PIN
// (`pin_required`) or surface an "incorrect PIN" toast (`pin_invalid`).
const (
	ErrCodePinRequired = "pin_required"
	ErrCodePinInvalid  = "pin_invalid"
	// ErrCodePinNotSet means the person has the power but no PIN yet. The
	// dashboard offers to set the first one there and repeats the action.
	ErrCodePinNotSet = "pin_not_set"
)

// managerPinHeader is the HTTP header the frontend sets after collecting a
// PIN. Kept lowercase here to match the Go `http.Header` canonical-key form
// used by Gin's `GetHeader`.
const managerPinHeader = "X-Manager-Pin"

// compVoidAuditContextKey carries the `*database.CompVoidAudit` stub that the
// middleware seeded into the request context. Downstream handlers can fill
// in fields like AmountCents or TargetID before flushing, but the row is
// already persisted by the middleware itself (tamper-evident = write first).
const compVoidAuditContextKey = "comp_void_audit_entry"

// managerPinThrottle is the process-wide DB-backed PIN lockout. Installed
// once from main via SetManagerPinThrottle; nil disables lockout (tests/dev
// that never call the setter behave exactly as before this change).
var managerPinThrottle *auththrottle.Throttle

// managerPinThrottleKind namespaces PIN attempts in the auth_attempts table.
const managerPinThrottleKind = "manager_pin"

// SetManagerPinThrottle installs the lockout backend. Call once at startup.
func SetManagerPinThrottle(t *auththrottle.Throttle) { managerPinThrottle = t }

// managerPinPrincipal is the per-staff lockout key. Brute-force ceiling is
// per manager identity, so a single attacker switching IPs still hits one
// shared counter.
func managerPinPrincipal(staffID uint) string {
	return "staff:" + strconv.FormatUint(uint64(staffID), 10)
}

// RequireManagerPIN gates sensitive bill operations (comps, voids, refunds)
// behind a per-staff PIN. The behavior matrix is:
//
//   - Web3 / OAuth business owners: no PIN check. They already authenticate
//     end-to-end and have unrestricted authority over their own business.
//   - Staff with a configured PIN hash: must supply `X-Manager-Pin`; bcrypt
//     mismatch returns 403 with code `pin_invalid`. Missing header → 403
//     with code `pin_required`.
//   - Staff without a PIN hash yet: refused with code `pin_not_set`. Without a
//     PIN nothing tells the manager from whoever picked up their tablet. The
//     exception is a bill line and a person who may only take off dishes the
//     kitchen has not accepted: the handler refuses everything sensitive, so
//     they go on and the audit row is marked `pin_present=false`.
//
// On every accepted call we synchronously append a row to `comp_void_audit`
// with the supplied `targetType` / `action`. When the handler then refuses the
// action, the row stays as `<action>_refused`. The middleware does NOT know
// the bill-item ID or amount yet; the downstream handler can decorate the
// stub via UpdateCompVoidAudit(c, ...) before the response is written.
func RequireManagerPIN(targetType, action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		entry := &database.CompVoidAudit{
			TargetType: targetType,
			Action:     action,
			IPAddress:  c.ClientIP(),
			UserAgent:  c.GetHeader("User-Agent"),
		}

		// Best-effort: derive business_id from the URL when present so the
		// audit row is queryable by business even if the handler bails out
		// later. Falls back to 0 (caller can patch in UpdateCompVoidAudit).
		if rawBiz := extractBusinessID(c); rawBiz != "" {
			if bizID, err := strconv.ParseUint(rawBiz, 10, 64); err == nil {
				entry.BusinessID = uint(bizID)
			}
		}

		// `target_id` comes from URL params when available — handlers can
		// also overwrite via UpdateCompVoidAudit (e.g. for refund flows that
		// thread the payment ID separately).
		for _, key := range []string{"item_id", "bill_id", "payment_id"} {
			if v := strings.TrimSpace(c.Param(key)); v != "" {
				entry.TargetID = v
				break
			}
		}

		// Owners (web3 / OAuth) bypass the PIN — they're the highest authority
		// on the business and we don't want to invent a separate flow for them.
		// We still log the audit row so the trail covers them too.
		if c.GetString("token_type") != "staff" {
			runAudited(c, entry)
			return
		}

		limitedByHandler := targetType == "bill_item" && BillReductionLimitFor(c) != database.ReductionUnlimited
		if passStaffPin(c, entry, limitedByHandler) {
			runAudited(c, entry)
		}
	}
}

// passStaffPin checks the PIN of the staff member behind the request and notes
// them on the audit entry. When it returns false it has already answered the
// request. withoutPinOK lets a person who has no PIN go on.
func passStaffPin(c *gin.Context, entry *database.CompVoidAudit, withoutPinOK bool) bool {
	staffID := staffIDFromContext(c)
	if staffID == nil {
		RespondWithError(c, http.StatusForbidden, ErrCodeForbidden, "Staff identity is required for this action")
		c.Abort()
		return false
	}
	entry.StaffID = staffID

	hasPin, err := database.StaffHasPin(*staffID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		RespondWithError(c, http.StatusInternalServerError, ErrCodeForbidden, "Failed to verify manager PIN")
		c.Abort()
		return false
	}

	supplied := strings.TrimSpace(c.GetHeader(managerPinHeader))
	if !hasPin || supplied == "" {
		// Nothing to compare, but a locked staffer is still told so.
		if _, lerr := pinThrottleResult(*staffID, managerPinThrottleKind,
			managerPinThrottle.Check(c.Request.Context(), managerPinPrincipal(*staffID), managerPinThrottleKind)); lerr != nil {
			abortManagerPin(c, lerr)
			return false
		}
	}

	switch {
	case !hasPin && withoutPinOK:
		return true
	case !hasPin:
		RespondWithError(c, http.StatusForbidden, ErrCodePinNotSet, "Set your PIN first")
		c.Abort()
		return false
	case supplied == "":
		RespondWithError(c, http.StatusForbidden, ErrCodePinRequired, "Enter your own PIN")
		c.Abort()
		return false
	}

	if _, err := verifyThrottledPin(c.Request.Context(), *staffID, supplied, managerPinThrottleKind); err != nil {
		abortManagerPin(c, err)
		return false
	}
	entry.PinPresent = true
	return true
}

// abortManagerPin answers a request whose PIN was not accepted. Everything that
// is not a lockout, including ErrPinNotSet and database faults, is an invalid
// PIN to the caller.
func abortManagerPin(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errPinCheckUnavailable):
		RespondWithError(c, http.StatusTooManyRequests, ErrCodeRateLimited,
			"The PIN cannot be checked right now. Try again shortly.")
	case errors.Is(err, ErrKioskPinLocked):
		RespondWithError(c, http.StatusTooManyRequests, ErrCodeRateLimited,
			"Too many wrong PINs. Try again later.")
	default:
		RespondWithError(c, http.StatusForbidden, ErrCodePinInvalid, "Wrong PIN")
	}
	c.Abort()
}

// runAudited writes the audit row, runs the action and marks the row when the
// action was refused, so a refusal never reads as a void or refund. A 5xx keeps
// the action: money may have moved before it failed.
func runAudited(c *gin.Context, entry *database.CompVoidAudit) {
	persistAudit(c, entry)
	c.Next()
	status := c.Writer.Status()
	if entry.ID == 0 || status < http.StatusBadRequest || status >= http.StatusInternalServerError {
		return
	}
	markAuditRefused(c, entry)
}

func markAuditRefused(c *gin.Context, entry *database.CompVoidAudit) {
	if entry.ID == 0 {
		return
	}
	entry.Action += database.AuditRefusedSuffix
	if err := database.GetDB().Model(entry).Update("action", entry.Action).Error; err != nil {
		c.Error(err) //nolint:errcheck // best-effort observability
	}
}

// persistAudit writes the audit row and stashes a pointer in the request
// context so the downstream handler can patch in late-bound fields (amount,
// target_id) by calling UpdateCompVoidAudit.
func persistAudit(c *gin.Context, entry *database.CompVoidAudit) {
	if err := database.RecordCompVoidAudit(entry); err != nil {
		// Audit failures are logged but never block the action — we'd
		// rather have an unaudited void than a stuck terminal during a
		// service. The error log surfaces in observability tooling.
		c.Error(err) //nolint:errcheck // best-effort observability
		return
	}
	c.Set(compVoidAuditContextKey, entry)
}

// UpdateCompVoidAudit lets a downstream handler enrich the audit row that
// the middleware already persisted (e.g. once the bill-item amount or the
// canonical target_id is known). The function silently no-ops when the
// middleware did not stash a row (owners-with-failed-write, etc.).
func UpdateCompVoidAudit(c *gin.Context, mutate func(*database.CompVoidAudit)) {
	raw, exists := c.Get(compVoidAuditContextKey)
	if !exists {
		return
	}
	entry, ok := raw.(*database.CompVoidAudit)
	if !ok || entry == nil {
		return
	}
	mutate(entry)
	if err := database.GetDB().Save(entry).Error; err != nil {
		c.Error(err) //nolint:errcheck // best-effort observability
	}
}
