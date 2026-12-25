package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/middleware"
)

// staffLoginCodeTTL is how long an emailed login code stays valid.
const staffLoginCodeTTL = 10 * time.Minute

// staffSignInLinkTTL is how long a manager-issued sign-in link stays valid. It
// travels by chat and may wait to be read, so it outlives a six-digit code: the
// token cannot be guessed, works once, and dies with any newer link, role change
// or removal.
const staffSignInLinkTTL = time.Hour

// RedeemStaffSignInLinkRequest is the body of POST /staff/redeem-sign-in-link.
type RedeemStaffSignInLinkRequest struct {
	Token string `json:"token" binding:"required,max=200"`
}

// CreateStaffSignInLink issues a single-use sign-in link for one active staff
// member, so a venue without an email provider can still let staff back in: the
// issuer hands the link over in person or by chat, like an invitation link.
//
// The link signs in to this business's staff row only. An emailed code proves
// the mailbox and may offer every venue the person works at; a manager of one
// venue must not be able to reach another. The token is stored hashed, is
// returned only here, and the audit entry is written in the same transaction.
func CreateStaffSignInLink(c *gin.Context) {
	business, ok := requireBusinessAccess(c, "id")
	if !ok {
		return
	}
	staffID, err := strconv.ParseUint(c.Param("staffId"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid staff ID"})
		return
	}

	db := database.GetDBWrapper()
	staff, err := db.StaffService.GetByID(uint(staffID))
	if err != nil || staff.BusinessID != business.ID {
		c.JSON(http.StatusNotFound, gin.H{"error": "Staff member not found"})
		return
	}
	if !staff.IsActive {
		c.JSON(http.StatusConflict, gin.H{"error": "This staff member is not active", "code": "STAFF_INACTIVE"})
		return
	}
	if !canIssueStaffSignInLink(c, staff) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Cannot create a sign-in link for this staff member"})
		return
	}

	secret, err := generateSecureToken(32)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create sign-in link"})
		return
	}
	// The version is part of the hashed token, so removing the member or
	// changing their access also voids a link that is still outstanding.
	token := fmt.Sprintf("%d.%s", staff.AuthzVersion, secret)
	expiresAt := time.Now().Add(staffSignInLinkTTL)
	if err := db.StaffLoginCodeService.CreateSignInLink(staff, token, expiresAt, database.RBACAuditLog{
		ChangedBy: staffSignInLinkIssuer(c),
		IPAddress: c.ClientIP(),
		UserAgent: c.GetHeader("User-Agent"),
	}); err != nil {
		log.Printf("[StaffAuth] Failed to create sign-in link for staff %d: %v", staff.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create sign-in link"})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, gin.H{
		"staff_id": staff.ID,
		// A fragment never reaches server logs or Referer headers.
		"sign_in_url":        fmt.Sprintf("%s/staff/login#staff_sign_in=%s", config.FrontendBaseURL(), token),
		"expires_at":         expiresAt,
		"expires_in_minutes": int(staffSignInLinkTTL / time.Minute),
	})
}

// canIssueStaffSignInLink applies the invitation hierarchy rule, and refuses a
// staff actor whose target can do something the actor cannot: signing in as that
// person would otherwise hand the actor the extra permission. That covers the
// target's role defaults too, because the owner may have denied one of them to
// the actor. Owners have no staff_role on the context and may issue for anyone
// in the business.
func canIssueStaffSignInLink(c *gin.Context, target *database.Staff) bool {
	actorRole, isStaff := c.Get("staff_role")
	if !isStaff {
		return true
	}
	role, _ := actorRole.(string)
	if !CanManageRole(database.StaffRole(role), target.Role) {
		return false
	}
	targetDenies, err := loadStaffPermissionDenies(target.ID)
	if err != nil {
		log.Printf("[StaffAuth] Failed to load denies for staff %d: %v", target.ID, err)
		return false
	}
	granted := parseCustomPermissions(target.CustomPermissions)
	for _, permission := range StaffRolePermissions[target.Role] {
		granted = append(granted, string(permission))
	}
	return actorCoversPermissions(c, granted, targetDenies)
}

// ActorMayAssignRole reports whether the caller holds everything a person with
// this role would hold once their own denies are applied. A manager the owner
// denied a permission could otherwise reach it by inviting an account, or
// moving someone, into a lower role that has it by default. Owners have no
// staff_role on the context and always may.
func ActorMayAssignRole(c *gin.Context, role database.StaffRole, targetDenies []string) bool {
	if _, isStaff := c.Get("staff_role"); !isStaff {
		return true
	}
	granted := make([]string, 0, len(StaffRolePermissions[role]))
	for _, permission := range StaffRolePermissions[role] {
		granted = append(granted, string(permission))
	}
	return actorCoversPermissions(c, granted, targetDenies)
}

// actorCoversPermissions reports whether the staff actor holds every permission
// that granted minus targetDenies gives someone.
func actorCoversPermissions(c *gin.Context, granted, targetDenies []string) bool {
	if rbacMiddleware == nil {
		return false
	}
	targetCan := func(permission string) bool {
		return rbacMiddleware.hasPermission(granted, permission) &&
			!denyMatches(targetDenies, permission) && !IsOwnerOnlyPermission(permission)
	}
	needed := make([]string, 0, len(granted))
	for _, permission := range granted {
		if targetCan(permission) {
			needed = append(needed, permission)
		}
	}
	if !rbacMiddleware.checkStaffPermissions(c, needed) {
		return false
	}
	// A wildcard grant (bills:*) on both sides passes the check above even when
	// the actor is denied one permission inside it.
	actorID, _ := c.Get("staff_id")
	for _, denied := range rbacMiddleware.getPermissionDenies(c, actorID) {
		if targetCan(denied) {
			return false
		}
	}
	return true
}

func staffSignInLinkIssuer(c *gin.Context) string {
	for _, key := range []string{"staff_email", "address", "email"} {
		if value := strings.TrimSpace(c.GetString(key)); value != "" {
			return value
		}
	}
	return "unknown"
}

// RedeemStaffSignInLink exchanges a manager-issued sign-in link for a staff
// session. Every failure returns the same 400, so it reveals nothing about
// which staff members exist.
func RedeemStaffSignInLink(c *gin.Context) {
	var req RedeemStaffSignInLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondBindError(c, err)
		return
	}
	// Same per-client attempt budget as login codes. There is no identity-wide
	// lockout here: the token is 256 random bits, and a stranger who locks an
	// email out by guessing codes must not also block its sign-in links.
	guardKey := staffLoginGuardKey(middleware.ClientRateLimitKey(c), "sign-in-link")
	if !staffLoginGuard.reserve(guardKey) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many attempts. Try again later."})
		return
	}
	invalid := func() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired sign-in link", "code": "SIGN_IN_LINK_INVALID"})
	}

	token := strings.TrimSpace(req.Token)
	db := database.GetDBWrapper()
	link, err := db.StaffLoginCodeService.GetActiveSignInLink(token)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		invalid()
		return
	}
	if err != nil {
		log.Printf("[StaffAuth] Failed to look up sign-in link: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to sign in"})
		return
	}
	staff := &link.Staff
	version, _, _ := strings.Cut(token, ".")
	if !staff.IsActive || version != strconv.Itoa(staff.AuthzVersion) {
		invalid()
		return
	}

	prepared, err := prepareStaffLoginSession(c, staff)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create session"})
		return
	}
	consumed, err := db.StaffLoginCodeService.ConsumeByID(link.ID)
	if err != nil || !consumed {
		revokePreparedStaffLoginSession(prepared)
		if err != nil {
			log.Printf("[StaffAuth] Failed to consume sign-in link: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to sign in"})
			return
		}
		invalid()
		return
	}
	staffLoginGuard.reset(guardKey)
	finishStaffLoginResponse(c, staff, prepared)
}
