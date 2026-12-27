package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// Whoever records a cash payment has to know whether the drawer is open, and
// nothing about what is in it.
func TestCashDrawerStateForStaffWhoTakePayments(t *testing.T) {
	setupHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.CashRegisterSession{}, &database.CashRegisterMovement{}, &database.Staff{}, &database.StaffPermissionDeny{}, &database.StaffIdentity{}, &database.StaffMembership{}))
	business := createTestBusiness(t)

	current := func(role database.StaffRole, granted string) (int, map[string]any) {
		staff := &database.Staff{BusinessID: business.ID, Name: string(role), Email: string(role) + "@x.test", Role: role, IsActive: true, InvitedBy: "o", CustomPermissions: granted}
		require.NoError(t, db.Where("email = ?", staff.Email).FirstOrCreate(staff).Error)
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("token_type", "staff")
			c.Set("staff_role", string(role))
			c.Set("staff_business_id", business.ID)
			c.Set("staff_id", staff.ID)
		})
		r.GET("/businesses/:id/cash-register/current", server.RoleBasedAnyAccessMiddleware("cash_register:read", "bills:payment"), NewCashRegisterHandler(db).GetCurrent)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/businesses/%d/cash-register/current", business.ID), nil))
		body := map[string]any{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return w.Code, body
	}
	const takesPayments = `["bills:payment"]`

	code, body := current(database.StaffRoleHost, takesPayments)
	require.Equal(t, http.StatusOK, code, "%v", body)
	require.Equal(t, map[string]any{"session": nil}, body)

	require.NoError(t, db.Create(&database.CashRegisterSession{
		BusinessID: business.ID, Status: database.CashRegisterSessionStatusOpen, OpenedAt: time.Now(), OpeningFloatCents: 12300,
	}).Error)
	code, body = current(database.StaffRoleHost, takesPayments)
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, map[string]any{"session": map[string]any{"status": "open"}}, body)

	code, body = current(database.StaffRoleManager, "")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, "unassigned_cash_total")
	require.EqualValues(t, business.ID, body["session"].(map[string]any)["business_id"])

	code, _ = current(database.StaffRoleKitchen, "")
	require.Equal(t, http.StatusForbidden, code)
}
