package server

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/middleware"
	"github.com/stdevmac/payverge/backend/internal/session"
)

// Codes returned when staff with refund power set their own first PIN.
const (
	// ErrCodePinProofRequired asks for an emailed sign-in code next to the PIN.
	ErrCodePinProofRequired = "pin_proof_required"
	ErrCodePinProofInvalid  = "pin_proof_invalid"
)

// firstPinSignInWindow is how long after signing in a person may set their first
// PIN without another proof. Renewing a session keeps its row and its age.
const firstPinSignInWindow = 15 * time.Minute

// pinGuardsMoney reports whether this person's PIN stands between a stranger
// with their tablet and a void, a refund or a dish taken off after the kitchen
// accepted it. When it cannot be known, it does.
func pinGuardsMoney(staff *database.Staff) bool {
	if staff.Role == database.StaffRoleManager {
		return true
	}
	if rbacMiddleware == nil {
		return true
	}
	granted := parseCustomPermissions(staff.CustomPermissions)
	for _, permission := range StaffRolePermissions[staff.Role] {
		granted = append(granted, string(permission))
	}
	var held []string
	for _, permission := range []Permission{PermBillsRefund, PermRefundsCryptoRequest, PermRefundsCryptoApprove} {
		if rbacMiddleware.hasPermission(granted, string(permission)) {
			held = append(held, string(permission))
		}
	}
	if len(held) == 0 {
		return false
	}
	denies, err := loadStaffPermissionDenies(staff.ID)
	if err != nil {
		log.Printf("[ManagerPIN] Failed to load denies for staff %d: %v", staff.ID, err)
		return true
	}
	for _, permission := range held {
		if !denyMatches(denies, permission) {
			return true
		}
	}
	return false
}

// pinMissing reports whether this person will be stopped at the first void or
// refund because they have no PIN yet.
func pinMissing(staff *database.Staff) bool {
	return staff.IsActive && strings.TrimSpace(staff.PinHash) == "" && pinGuardsMoney(staff)
}

// confirmFirstPin decides whether staff may set their own first PIN. If the PIN
// guards money, holding the unlocked tablet is not enough: they signed in with a
// code or link a moment ago, or they type a code from their own mailbox. It
// writes the error response when it refuses.
func confirmFirstPin(c *gin.Context, staff *database.Staff, loginCode string) bool {
	if !pinGuardsMoney(staff) || signedInMomentsAgo(c) {
		return true
	}
	if loginCode == "" {
		RespondWithError(c, http.StatusForbidden, ErrCodePinProofRequired,
			"Confirm it is you with a code sent to your email, or ask the owner to set your PIN")
		return false
	}
	return consumeStaffEmailCode(c, staff, loginCode)
}

// signedInMomentsAgo reports whether this session began with a code or link
// within firstPinSignInWindow. A Google sign-in does not count: on a device that
// remembers the account it takes one tap.
func signedInMomentsAgo(c *gin.Context) bool {
	sessionID := c.GetUint("staff_session_id")
	if session.GlobalStore == nil || sessionID == 0 {
		return false
	}
	sess, err := session.GlobalStore.Get(sessionID)
	if err != nil {
		return false
	}
	if sess.Provider != "staff_code" && sess.Provider != "staff_invite" {
		return false
	}
	return time.Since(sess.CreatedAt) < firstPinSignInWindow
}

// consumeStaffEmailCode uses up a code from POST /staff/request-login-code. Its
// guesses count toward the same limits as signing in with one.
func consumeStaffEmailCode(c *gin.Context, staff *database.Staff, code string) bool {
	locked := func() bool {
		RespondWithError(c, http.StatusTooManyRequests, ErrCodeRateLimited, "Too many attempts. Try again later.")
		return false
	}
	failed := func(what string, err error) bool {
		log.Printf("[ManagerPIN] %s for staff %d: %v", what, staff.ID, err)
		RespondWithError(c, http.StatusInternalServerError, ErrCodeInternal, "Failed to set PIN")
		return false
	}
	guardKey := staffLoginGuardKey(middleware.ClientRateLimitKey(c), staff.Email)
	if !staffLoginGuard.reserve(guardKey) {
		return locked()
	}
	db := database.GetDBWrapper()
	memberships, err := db.StaffService.GetActiveByEmail(staff.Email)
	if err != nil {
		return failed("load memberships", err)
	}
	ids := make([]uint, len(memberships))
	for i := range memberships {
		ids[i] = memberships[i].ID
	}
	allowed, err := db.StaffService.ReserveLoginAttempt(ids)
	if err != nil {
		return failed("reserve code attempt", err)
	}
	if !allowed {
		return locked()
	}
	consumed := false
	if len(code) == 6 { // a sign-in link is stored in the same table
		if consumed, err = db.StaffLoginCodeService.ConsumeActiveCodesByStaffAndCode(staff.ID, code); err != nil {
			return failed("use emailed code", err)
		}
	}
	if !consumed {
		if err := db.StaffService.BurnCodesIfLoginLocked(ids); err != nil {
			log.Printf("[ManagerPIN] burn codes for staff %d: %v", staff.ID, err)
		}
		RespondWithError(c, http.StatusForbidden, ErrCodePinProofInvalid, "Wrong or expired code")
		return false
	}
	staffLoginGuard.reset(guardKey)
	for _, id := range ids {
		if err := db.StaffService.ResetLoginAttempts(id); err != nil {
			log.Printf("[ManagerPIN] reset login attempts for staff %d: %v", id, err)
		}
	}
	return true
}

// BillReduction names a change that can take dishes off a bill, for the audit.
type BillReduction struct {
	BusinessID uint
	TargetType string
	TargetID   string
	Action     string
	Reason     string
}

// ReduceBill runs change with what the caller may take off a bill. For managers
// and staff with bills:refund it first tries what any waiter may do. Only when
// that is not enough does it ask for their PIN, file the change in
// comp_void_audit and repeat it without a limit. So a waiting order needs no
// PIN, and an accepted one cannot be removed from an unlocked tablet.
//
// change must do nothing when it returns database.ErrReductionNeedsManager.
// answered is true when the response is already written: by the PIN step, or
// because the change has to wait for a USDC payment.
func ReduceBill(c *gin.Context, what BillReduction, change func(limit database.BillReductionLimit) error) (answered bool, err error) {
	limit := BillReductionLimitFor(c)
	if limit != database.ReductionUnlimited || c.GetString("token_type") != "staff" || hasPlatformAdminRole(c) {
		err := change(limit)
		return respondUSDCNeedsBill(c, err), err
	}
	if err := change(database.ReductionBeforeKitchen); !errors.Is(err, database.ErrReductionNeedsManager) {
		return respondUSDCNeedsBill(c, err), err
	}
	entry := &database.CompVoidAudit{
		BusinessID: what.BusinessID,
		TargetType: what.TargetType,
		TargetID:   what.TargetID,
		Action:     what.Action,
		Reason:     what.Reason,
		IPAddress:  c.ClientIP(),
		UserAgent:  c.GetHeader("User-Agent"),
	}
	if !passStaffPin(c, entry, false) {
		return true, nil
	}
	persistAudit(c, entry)
	if err := change(database.ReductionUnlimited); err != nil {
		markAuditRefused(c, entry)
		return respondUSDCNeedsBill(c, err), err
	}
	return false, nil
}
