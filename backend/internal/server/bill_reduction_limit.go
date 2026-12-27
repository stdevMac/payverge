package server

import (
	"errors"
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

// ErrCodeOrderAlreadySent answers a higher quantity on a line whose order the
// kitchen already has.
const ErrCodeOrderAlreadySent = "order_already_sent"

// ErrCodeDeliveryLinkedOrder answers a change that would leave a delivery
// without a dish, and a second delivery of the same order. The delivery itself has
// to be cancelled.
const ErrCodeDeliveryLinkedOrder = "delivery_linked_order"

// respondOrderKeepsLine answers a bill edit that the line's order does not
// allow, and reports whether err was one.
func respondOrderKeepsLine(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, database.ErrOrderAlreadySent):
		RespondWithError(c, http.StatusConflict, ErrCodeOrderAlreadySent,
			"The kitchen already has this order. Add more as a new order")
	case errors.Is(err, database.ErrDeliveryLinkedCancel):
		RespondWithError(c, http.StatusConflict, ErrCodeDeliveryLinkedOrder,
			"This is the last dish of a delivery. Cancel the delivery instead")
	default:
		return false
	}
	return true
}

// respondUSDCNeedsBill answers a change that would leave less on a bill than the
// USDC payments guests have opened for it, and reports whether err was one.
func respondUSDCNeedsBill(c *gin.Context, err error) bool {
	if !errors.Is(err, database.ErrOnlineCheckoutInProgress) {
		return false
	}
	RespondOnlinePaymentInProgress(c, err,
		"A guest is paying this bill in USDC. Wait for that payment, or try again in about half an hour")
	return true
}

const managerRequiredMessage = "Ask a manager to remove this"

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
