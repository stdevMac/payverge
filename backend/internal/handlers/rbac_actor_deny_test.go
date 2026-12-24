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

// A permission the owner denied to a manager must stay out of the manager's
// reach through other accounts: they may neither grant it nor lift its deny.
func TestStaffPermissionHandlers_DeniedActorCannotGrantOrLift(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupRBACLimitDB(t)
	require.NoError(t, db.GetGorm().AutoMigrate(&database.StaffPermissionDeny{}, &database.StaffMembership{}))
	server.InitializeRBAC(db)

	const perm = "financial:read"
	require.Contains(t, permissionStrings(server.RolePermissions(database.StaffRoleManager)), perm)

	const owner = "0xowneractordeny"
	business := &database.Business{
		BusinessId: "biz-actor-deny", Name: "Actor Deny", OwnerAddress: owner,
		SettlementAddr:  "0x1111111111111111111111111111111111111111",
		TippingAddr:     "0x2222222222222222222222222222222222222222",
		DefaultCurrency: "USD", IsActive: true,
	}
	require.NoError(t, db.GetGorm().Create(business).Error)
	manager := &database.Staff{BusinessID: business.ID, Email: "ana@example.com", Name: "Ana",
		Role: database.StaffRoleManager, IsActive: true, InvitedBy: owner}
	require.NoError(t, db.GetGorm().Create(manager).Error)

	h := NewRBACHandlers(db)
	cases := []struct {
		name    string
		actor   string
		denies  []string
		custom  string
		allowed bool
	}{
		{name: "manager denied it", actor: "manager", denies: []string{perm}},
		{name: "manager denied the category", actor: "manager", denies: []string{"financial:*"}},
		{name: "an extra grant does not beat the deny", actor: "manager", denies: []string{perm}, custom: `["financial:*"]`},
		{name: "manager without a deny", actor: "manager", denies: []string{}, allowed: true},
		{name: "manager denied something else", actor: "manager", denies: []string{"menu:write"}, allowed: true},
		{name: "owner", actor: "owner", allowed: true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := &database.Staff{BusinessID: business.ID, Email: fmt.Sprintf("server-%d@example.com", i),
				Name: "Server", Role: database.StaffRoleServer, IsActive: true, InvitedBy: owner}
			require.NoError(t, db.GetGorm().Create(target).Error)
			require.NoError(t, db.GetGorm().Create(&database.StaffPermissionDeny{BusinessID: business.ID,
				StaffID: target.ID, Permission: perm, CreatedBy: owner, Reason: "seed"}).Error)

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
				c.Set("staff_custom_permissions", tc.custom)
				c.Set("staff_permission_denies", tc.denies)
			})
			router.POST("/inside/businesses/:id/staff/:staffId/permissions", h.GrantCustomPermission)
			router.DELETE("/inside/businesses/:id/staff/:staffId/permission-denies", h.RemovePermissionDeny)
			call := func(method, path, perm string) int {
				req := httptest.NewRequest(method,
					fmt.Sprintf("/inside/businesses/%d/staff/%d/%s", business.ID, target.ID, path),
					strings.NewReader(`{"permission":"`+perm+`","reason":"test"}`))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				return w.Code
			}

			want, wantDenies := http.StatusForbidden, int64(1)
			if tc.allowed {
				want, wantDenies = http.StatusOK, 0
			}
			require.Equal(t, http.StatusBadRequest, call(http.MethodPost, "permissions", "god:mode"), "no such permission")
			require.Equal(t, want, call(http.MethodPost, "permissions", perm))
			require.Equal(t, want, call(http.MethodDelete, "permission-denies", perm))

			var after database.Staff
			require.NoError(t, db.GetGorm().First(&after, target.ID).Error)
			require.Equal(t, tc.allowed, strings.Contains(after.CustomPermissions, perm))
			require.Equal(t, wantDenies, countDenies(t, db, target.ID))
		})
	}
}
