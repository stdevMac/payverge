package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Every lower role must stay a subset of the manager defaults, or a manager
// without any deny could no longer invite for it.
func TestActorMayAssignRole_ManagerDefaultsCoverLowerRoles(t *testing.T) {
	setupStaffHandlerTestDB(t)
	c, _ := makeTestContext(http.MethodPost, "/", nil)
	c.Set("staff_role", string(database.StaffRoleManager))
	c.Set("staff_id", uint(1))
	c.Set("staff_custom_permissions", "")
	c.Set("staff_permission_denies", []string{})
	for _, role := range []database.StaffRole{database.StaffRoleServer, database.StaffRoleHost, database.StaffRoleKitchen} {
		require.True(t, ActorMayAssignRole(c, role, nil), string(role))
	}
}

// A permission the owner denied to a manager must not come back through an
// account the manager invites, or through an invitation link they can copy.
func TestInvitations_DeniedManagerCannotHandOutThePermission(t *testing.T) {
	setupStaffHandlerTestDB(t)
	const owner = "0xOwnerRoleAccess"
	business := createOwnedBusiness(t, owner, "role-access")
	manager := createStaffMember(t, business.ID, "ana@example.com", "Ana")
	denied := string(PermBillsPayment)
	require.Contains(t, StaffRolePermissions[database.StaffRoleServer], PermBillsPayment)
	require.NotContains(t, StaffRolePermissions[database.StaffRoleKitchen], PermBillsPayment)

	// A former server whose own deny survives a re-invite.
	former := createStaffMember(t, business.ID, "former@example.com", "Former")
	require.NoError(t, database.GetDB().Model(former).Updates(map[string]any{
		"role": database.StaffRoleServer, "is_active": false,
	}).Error)
	require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{
		StaffID: former.ID, BusinessID: business.ID, Permission: denied,
	}).Error)

	asManager := func(denies ...string) func(*gin.Context) {
		return func(c *gin.Context) {
			c.Set("token_type", "staff")
			c.Set("staff_id", manager.ID)
			c.Set("staff_role", string(database.StaffRoleManager))
			c.Set("staff_business_id", business.ID)
			c.Set("staff_custom_permissions", "")
			c.Set("staff_permission_denies", denies)
		}
	}
	asOwner := func(c *gin.Context) { c.Set("address", owner) }
	call := func(h gin.HandlerFunc, actor func(*gin.Context), invitationID uint, body any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		c, w := makeTestContext(http.MethodPost, "/", gin.Params{
			{Key: "id", Value: business.BusinessId}, {Key: "invitationId", Value: fmt.Sprint(invitationID)},
		})
		c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
		c.Request.Header.Set("Content-Type", "application/json")
		actor(c)
		h(c)
		return w
	}
	invite := func(actor func(*gin.Context), email, role string) *httptest.ResponseRecorder {
		return call(InviteStaff, actor, 0, map[string]string{"email": email, "name": "New", "role": role})
	}
	requireRefused := func(w *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), ErrCodeStaffRoleExceedsAccess)
	}

	requireRefused(invite(asManager(denied), "a@example.com", "server"))
	requireRefused(invite(asManager("bills:*"), "a@example.com", "server"))
	var count int64
	require.NoError(t, database.GetDB().Model(&database.StaffInvitation{}).Count(&count).Error)
	require.Zero(t, count)

	require.Equal(t, http.StatusCreated, invite(asManager(denied), "b@example.com", "kitchen").Code)
	require.Equal(t, http.StatusCreated, invite(asManager(), "c@example.com", "server").Code)
	require.Equal(t, http.StatusCreated, invite(asManager(denied), "former@example.com", "server").Code,
		"the former member's own deny survives, so the role does not hand it out")
	require.Equal(t, http.StatusCreated, invite(asOwner, "d@example.com", "server").Code)

	var ownerInvite database.StaffInvitation
	require.NoError(t, database.GetDB().Where("email = ?", "d@example.com").First(&ownerInvite).Error)
	requireRefused(call(GetInvitationLink, asManager(denied), ownerInvite.ID, nil))
	requireRefused(call(ResendInvitation, asManager(denied), ownerInvite.ID, nil))
	require.Equal(t, http.StatusOK, call(GetInvitationLink, asManager(), ownerInvite.ID, nil).Code)
	require.Equal(t, http.StatusOK, call(RevokeInvitation, asManager(denied), ownerInvite.ID, nil).Code,
		"withdrawing access is always fine")
}
