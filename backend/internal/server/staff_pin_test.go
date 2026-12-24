package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"
)

func setupStaffPinTest(t *testing.T) (*database.Business, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := setupStaffHandlerTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.AuthAttempt{}))
	SetManagerPinThrottle(auththrottle.New(db, auththrottle.Config{MaxAttempts: 3}))
	t.Cleanup(func() { SetManagerPinThrottle(nil) })

	router := gin.New()
	owner := router.Group("/owner", func(c *gin.Context) { c.Set("address", "0xPinOwner") })
	owner.POST("/staff/:staff_id/pin", RequireOperationalBusiness(), SetStaffPin)
	staff := router.Group("/inside", HybridAuthenticationMiddleware())
	staff.POST("/staff/:staff_id/pin", RequireOperationalBusiness(), SetStaffPin)
	return createOwnedBusiness(t, "0xPinOwner", "PIN Biz"), router
}

func pinStaff(t *testing.T, businessID uint, email string, role database.StaffRole) *database.Staff {
	t.Helper()
	staff := createStaffMember(t, businessID, email, email)
	require.NoError(t, database.GetDB().Model(staff).Update("role", role).Error)
	staff.Role = role
	return staff
}

// postPin sends the request as actor, or as the owner when actor is nil.
func postPin(t *testing.T, router *gin.Engine, actor, target *database.Staff, body string) (int, string) {
	t.Helper()
	prefix := "/owner"
	if actor != nil {
		prefix = "/inside"
	}
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s/staff/%d/pin", prefix, target.ID), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if actor != nil {
		req.AddCookie(&http.Cookie{Name: "staff_token", Value: generateStaffTokenWithSession(t, actor)})
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var resp struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp.Code
}

func pinAudit(t *testing.T, staffID uint) []database.RBACAuditLog {
	t.Helper()
	var rows []database.RBACAuditLog
	require.NoError(t, database.GetDB().Where("staff_id = ?", staffID).Order("id").Find(&rows).Error)
	return rows
}

func TestSetStaffPin_SelfServiceNeedsCurrentPinToChange(t *testing.T) {
	business, router := setupStaffPinTest(t)
	server := pinStaff(t, business.ID, "server@example.com", database.StaffRoleServer)

	status, _ := postPin(t, router, server, server, `{"pin":"1234"}`)
	require.Equal(t, http.StatusOK, status)

	status, code := postPin(t, router, server, server, `{"pin":"5678"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, ErrCodeCurrentPinRequired, code)

	status, code = postPin(t, router, server, server, `{"pin":"5678","current_pin":"0000"}`)
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, ErrCodeCurrentPinInvalid, code)
	require.NoError(t, database.VerifyStaffPin(server.ID, "1234"))

	status, _ = postPin(t, router, server, server, `{"pin":"5678","current_pin":"1234"}`)
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, database.VerifyStaffPin(server.ID, "5678"))

	rows := pinAudit(t, server.ID)
	require.Len(t, rows, 2, "only successful changes are audited")
	for _, row := range rows {
		require.Equal(t, database.RBACActionPinSet, row.Action)
		require.Equal(t, business.ID, row.BusinessID)
		require.Equal(t, "server@example.com", row.ChangedBy)
		require.NotContains(t, fmt.Sprintf("%+v", row), "5678")
	}
}

// Guessing the current PIN locks the account out; the owner's reset lifts it.
func TestSetStaffPin_WrongCurrentPinLocksOutUntilReset(t *testing.T) {
	business, router := setupStaffPinTest(t)
	server := pinStaff(t, business.ID, "server@example.com", database.StaffRoleServer)
	require.NoError(t, database.SetStaffPin(server.ID, "1234"))

	for i := 0; i < 3; i++ {
		status, _ := postPin(t, router, server, server, `{"pin":"5678","current_pin":"0000"}`)
		require.Equal(t, http.StatusForbidden, status)
	}
	status, code := postPin(t, router, server, server, `{"pin":"5678","current_pin":"1234"}`)
	require.Equal(t, http.StatusTooManyRequests, status)
	require.Equal(t, ErrCodeRateLimited, code)

	status, _ = postPin(t, router, nil, server, `{"pin":"4321"}`)
	require.Equal(t, http.StatusOK, status)
	status, _ = postPin(t, router, server, server, `{"pin":"5678","current_pin":"4321"}`)
	require.Equal(t, http.StatusOK, status)

	rows := pinAudit(t, server.ID)
	require.Len(t, rows, 2)
	require.Equal(t, database.RBACActionPinReset, rows[0].Action)
	require.Equal(t, "0xPinOwner", rows[0].ChangedBy)
}

func TestSetStaffPin_ResetAuthorization(t *testing.T) {
	business, router := setupStaffPinTest(t)
	other := createOwnedBusiness(t, "0xOtherPinOwner", "Other PIN Biz")
	manager := pinStaff(t, business.ID, "manager@example.com", database.StaffRoleManager)
	peer := pinStaff(t, business.ID, "peer@example.com", database.StaffRoleManager)
	server := pinStaff(t, business.ID, "server@example.com", database.StaffRoleServer)
	host := pinStaff(t, business.ID, "host@example.com", database.StaffRoleHost)
	foreign := pinStaff(t, other.ID, "foreign@example.com", database.StaffRoleServer)
	denied := pinStaff(t, business.ID, "denied@example.com", database.StaffRoleManager)
	require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{
		StaffID: denied.ID, BusinessID: business.ID, Permission: string(PermStaffInvite),
	}).Error)

	for _, tc := range []struct {
		name          string
		actor, target *database.Staff
		want          int
	}{
		{"manager resets a server", manager, server, http.StatusOK},
		{"manager cannot reset another manager", manager, peer, http.StatusForbidden},
		{"server cannot reset a host", server, host, http.StatusForbidden},
		{"manager cannot reach another business", manager, foreign, http.StatusForbidden},
		{"manager denied staff:invite cannot reset", denied, host, http.StatusForbidden},
		{"owner cannot reach another business", nil, foreign, http.StatusForbidden},
		{"owner resets a manager", nil, peer, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := postPin(t, router, tc.actor, tc.target, `{"pin":"2468"}`)
			require.Equal(t, tc.want, status)
			hasPin, err := database.StaffHasPin(tc.target.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want == http.StatusOK, hasPin)
		})
	}

	require.NoError(t, database.GetDB().Model(server).Update("is_active", false).Error)
	status, code := postPin(t, router, nil, server, `{"pin":"1357"}`)
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "STAFF_INACTIVE", code)
	require.NoError(t, database.VerifyStaffPin(server.ID, "2468"))
}
