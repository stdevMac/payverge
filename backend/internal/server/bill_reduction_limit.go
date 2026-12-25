package server

import (
	"net/http"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
)

// ErrCodeManagerRequired tells the dashboard that this person may not take the
// dish off the bill and has to ask a manager. A PIN does not change the answer.
const ErrCodeManagerRequired = "manager_required"

// ErrCodeOrderBillNotOpen tells the dashboard that a waiting order can no longer
// be approved, because its bill was paid or closed meanwhile.
const ErrCodeOrderBillNotOpen = "order_bill_not_open"

const managerRequiredMessage = "Ask a manager to remove this dish"

// BillReductionLimitFor returns what the caller may take off a bill. Owners,
// platform admins, managers and staff with bills:refund are not limited. Every
// route that can lower a bill passes the result to the database function that
// holds the bill's lock.
func BillReductionLimitFor(c *gin.Context) database.BillReductionLimit {
	if c.GetString("token_type") != "staff" || hasPlatformAdminRole(c) {
		return database.ReductionUnlimited // the route verified the owner
	}
	if c.GetString("staff_role") == string(database.StaffRoleManager) {
		return database.ReductionUnlimited
	}
	can, _ := ResolveContextEventPermissions(c)
	if can == nil {
		return database.ReductionBeforeKitchen
	}
	if can(string(PermBillsRefund)) {
		return database.ReductionUnlimited
	}
	// A cook refuses dishes that ran out. Someone who also takes payments or
	// edits bills does not get that.
	if can(string(PermOrdersKitchen)) && !can(string(PermBillsPayment)) &&
		!can(string(PermBillsItems)) && !can(string(PermBillsWrite)) {
		return database.ReductionByKitchen
	}
	return database.ReductionBeforeKitchen
}

// RespondManagerRequired answers a request that BillReductionLimitFor refused.
func RespondManagerRequired(c *gin.Context) {
	RespondWithError(c, http.StatusForbidden, ErrCodeManagerRequired, managerRequiredMessage)
}
