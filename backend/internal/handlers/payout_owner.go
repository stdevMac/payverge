package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// errCodeOwnerRequired tells the dashboard that no staff permission opens this.
const errCodeOwnerRequired = "owner_required"

// refuseStaffPayoutChange stops staff, whatever their role, from choosing the
// account that guests' money goes to. It writes the error response and returns
// true when it refuses.
func refuseStaffPayoutChange(c *gin.Context) bool {
	if c.GetString("token_type") != "staff" {
		return false
	}
	server.RespondWithError(c, http.StatusForbidden, errCodeOwnerRequired, "Only the owner can change how the restaurant gets paid")
	return true
}

func refuseStaffPluginChange(c *gin.Context, plugin *database.Plugin) bool {
	return plugin.Category == database.PluginCategoryPayment && refuseStaffPayoutChange(c)
}
