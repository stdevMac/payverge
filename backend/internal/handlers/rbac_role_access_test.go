package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// A manager must not reach a permission the owner denied them by moving someone
// into a lower role that has it by default.
func TestChangeStaffRole_DeniedActorCannotAssignRoleWithPermission(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupRBACLimitDB(t)
	require.NoError(t, db.GetGorm().AutoMigrate(&database.StaffPermissionDeny{}, &database.StaffMembership{}))
	server.InitializeRBAC(db)

	const perm = "bills:payment"
	require.Contains(t, permissionStrings(server.RolePermissions(database.StaffRoleServer)), perm)
	require.NotContains(t, permissionStrings(server.RolePermissions(database.StaffRoleHost)), perm)

	const owner = "0xownerroleaccess"
	business := &database.Business{
		BusinessId: "biz-role-access", Name: "Role Access", OwnerAddress: owner,
		SettlementAddr:  "0x1111111111111111111111111111111111111111",
		TippingAddr:     "0x2222222222222222222222222222222222222222",
		DefaultCurrency: "USD", IsActive: true,
	}
	require.NoError(t, db.GetGorm().Create(business).Error)
	manager := &database.Staff{BusinessID: business.ID, Email: "ana@example.com", Name: "Ana",
		Role: database.StaffRoleManager, IsActive: true, InvitedBy: owner}
	require.NoError(t, db.GetGorm().Create(manager).Error)
	h := NewRBACHandlers(db)

	for i, tc := range []struct {
		name, actor, newRole string
		denies               []string
		targetDenied         bool
		want                 int
	}{
		{name: "denied it", actor: "manager", newRole: "server", denies: []string{perm}, want: http.StatusForbidden},
		{name: "denied the category", actor: "manager", newRole: "server", denies: []string{"bills:*"}, want: http.StatusForbidden},
		{name: "role without it", actor: "manager", newRole: "host", denies: []string{perm}, want: http.StatusOK},
		{name: "target is denied it too", actor: "manager", newRole: "server", denies: []string{perm}, targetDenied: true, want: http.StatusOK},
		{name: "no deny", actor: "manager", newRole: "server", denies: []string{}, want: http.StatusOK},
		{name: "owner", actor: "owner", newRole: "server", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := &database.Staff{BusinessID: business.ID, Email: fmt.Sprintf("cook-%d@example.com", i),
				Name: "Cook", Role: database.StaffRoleKitchen, IsActive: true, InvitedBy: owner}
			require.NoError(t, db.GetGorm().Create(target).Error)
			if tc.targetDenied {
				require.NoError(t, db.GetGorm().Create(&database.StaffPermissionDeny{BusinessID: business.ID,
					StaffID: target.ID, Permission: perm, CreatedBy: owner, Reason: "seed"}).Error)
			}
			router := gin.New()
			router.Use(func(c *gin.Context) {
				if tc.actor == "owner" {
					c.Set("token_type", "web3")
					c.Set("address", owner)
					return
				}
				c.Set("token_type", "staff")
				c.Set("staff_id", manager.ID)
				c.Set("staff_role", "manager")
				c.Set("staff_business_id", business.ID)
				c.Set("staff_email", manager.Email)
				c.Set("staff_custom_permissions", "")
				c.Set("staff_permission_denies", tc.denies)
			})
			router.PUT("/inside/businesses/:id/staff/:staffId/role", h.ChangeStaffRole)
			req := httptest.NewRequest(http.MethodPut,
				fmt.Sprintf("/inside/businesses/%d/staff/%d/role", business.ID, target.ID),
				strings.NewReader(`{"new_role":"`+tc.newRole+`"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, tc.want, w.Code, w.Body.String())

			var after database.Staff
			require.NoError(t, db.GetGorm().First(&after, target.ID).Error)
			if tc.want == http.StatusOK {
				require.Equal(t, tc.newRole, string(after.Role))
			} else {
				require.Equal(t, database.StaffRoleKitchen, after.Role)
				require.Contains(t, w.Body.String(), server.ErrCodeStaffRoleExceedsAccess)
			}
		})
	}
}
