package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func issueStaffSignInLink(t *testing.T, businessID, staffID uint, setup func(*gin.Context)) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{
		{Key: "id", Value: fmt.Sprint(businessID)},
		{Key: "staffId", Value: fmt.Sprint(staffID)},
	}
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	setup(c)
	CreateStaffSignInLink(c)
	return w
}

func signInLinkToken(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var body struct {
		URL string `json:"sign_in_url"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	_, token, found := strings.Cut(body.URL, "/staff/login#staff_sign_in=")
	require.True(t, found, body.URL)
	return token
}

func postStaffJSON(t *testing.T, handler gin.HandlerFunc, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	handler(c)
	return w
}

func resetStaffLoginGuard(t *testing.T) {
	t.Helper()
	orig := staffLoginGuard
	staffLoginGuard = newStaffLoginClientGuard(time.Minute, staffLoginPerClientMaxFailures)
	t.Cleanup(func() { staffLoginGuard = orig })
}

func TestStaffSignInLink_OwnerIssuesSingleUseAuditedLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	resetStaffLoginGuard(t)

	business := createOwnedBusiness(t, "0xOwnerLink", "Link Venue")
	other := createOwnedBusiness(t, "0xOtherOwner", "Other Venue")
	staff := createStaffMember(t, business.ID, "waiter@example.com", "Waiter")
	// The same person works elsewhere: the link must not offer that venue.
	createStaffMember(t, other.ID, "waiter@example.com", "Waiter")
	owner := func(c *gin.Context) { c.Set("address", business.OwnerAddress) }

	first := signInLinkToken(t, issueStaffSignInLink(t, business.ID, staff.ID, owner))
	token := signInLinkToken(t, issueStaffSignInLink(t, business.ID, staff.ID, owner))

	var stored []database.StaffLoginCode
	require.NoError(t, database.GetDB().Find(&stored).Error)
	require.WithinDuration(t, time.Now().Add(time.Hour), stored[len(stored)-1].ExpiresAt, time.Minute,
		"a link travels by chat, so it outlives a six-digit code")
	for _, row := range stored {
		require.NotContains(t, row.Code, token, "the token must be stored hashed")
		// The stored value must be useless on the emailed-code route.
		w := postStaffJSON(t, VerifyLoginCode, map[string]any{"email": staff.Email, "code": row.Code, "business_id": business.ID})
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	}
	var audits []database.RBACAuditLog
	require.NoError(t, database.GetDB().Where("staff_id = ? AND action = ?", staff.ID, database.RBACActionSignInLinkIssued).Find(&audits).Error)
	require.Len(t, audits, 2)
	require.Equal(t, business.OwnerAddress, audits[0].ChangedBy)
	require.Equal(t, business.ID, audits[0].BusinessID)

	w := postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": first})
	require.Equal(t, http.StatusBadRequest, w.Code, "a new link replaces the earlier one")

	w = postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": token})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var body struct {
		Staff struct {
			ID         uint `json:"id"`
			BusinessID uint `json:"business_id"`
		} `json:"staff"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, staff.ID, body.Staff.ID)
	require.Equal(t, business.ID, body.Staff.BusinessID)
	require.Contains(t, strings.Join(w.Header().Values("Set-Cookie"), ";"), "staff_token=")

	w = postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": token})
	require.Equal(t, http.StatusBadRequest, w.Code, "replay")
}

func TestStaffSignInLink_IssueAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	origRBAC := rbacMiddleware
	rbacMiddleware = &RBACMiddleware{}
	t.Cleanup(func() { rbacMiddleware = origRBAC })

	business := createOwnedBusiness(t, "0xOwnerAuthz", "Authz Venue")
	foreign := createOwnedBusiness(t, "0xForeign", "Foreign Venue")
	manager := createStaffMember(t, business.ID, "manager@example.com", "Manager")
	peer := createStaffMember(t, business.ID, "peer@example.com", "Peer")
	newServer := func(businessID uint, email, custom string) *database.Staff {
		s := createStaffMember(t, businessID, email, "Server")
		require.NoError(t, database.GetDB().Model(s).Updates(map[string]any{
			"role": database.StaffRoleServer, "custom_permissions": custom,
		}).Error)
		return s
	}
	plain := newServer(business.ID, "plain@example.com", "")
	elevated := newServer(business.ID, "elevated@example.com", `["bills:refund"]`)
	outside := newServer(foreign.ID, "outside@example.com", "")
	inactive := newServer(business.ID, "inactive@example.com", "")
	require.NoError(t, database.GetDB().Model(inactive).Update("is_active", false).Error)
	withoutPayment := newServer(business.ID, "nopayment@example.com", "")
	require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{
		StaffID: withoutPayment.ID, BusinessID: business.ID, Permission: string(PermBillsPayment),
	}).Error)
	wildcard := newServer(business.ID, "wildcard@example.com", `["fiscal:*"]`)
	host := newServer(business.ID, "host@example.com", "")
	require.NoError(t, database.GetDB().Model(host).Update("role", database.StaffRoleHost).Error)
	kitchen := newServer(business.ID, "kitchen@example.com", "")
	require.NoError(t, database.GetDB().Model(kitchen).Update("role", database.StaffRoleKitchen).Error)

	owner := func(c *gin.Context) { c.Set("address", business.OwnerAddress) }
	asManager := func(c *gin.Context) {
		c.Set("token_type", "staff")
		c.Set("staff_id", manager.ID)
		c.Set("staff_role", string(database.StaffRoleManager))
		c.Set("staff_email", manager.Email)
		c.Set("staff_business_id", business.ID)
		c.Set("staff_custom_permissions", "")
		c.Set("staff_permission_denies", []string{})
	}
	denied := func(custom string, denies ...string) func(*gin.Context) {
		return func(c *gin.Context) {
			asManager(c)
			c.Set("staff_custom_permissions", custom)
			c.Set("staff_permission_denies", denies)
		}
	}
	for _, tc := range []struct {
		name  string
		staff *database.Staff
		actor func(*gin.Context)
		want  int
	}{
		{"manager for server", plain, asManager, http.StatusCreated},
		{"manager for host", host, asManager, http.StatusCreated},
		{"manager for kitchen", kitchen, asManager, http.StatusCreated},
		{"manager denied a server default", plain, denied("", "bills:payment"), http.StatusForbidden},
		{"manager denied it by wildcard", plain, denied("", "bills:*"), http.StatusForbidden},
		{"manager and server both denied it", withoutPayment, denied("", "bills:payment"), http.StatusCreated},
		{"manager denied something servers lack too", plain, denied("", "staff:remove"), http.StatusCreated},
		{"manager with the same wildcard grant", wildcard, denied(`["fiscal:*"]`), http.StatusCreated},
		{"manager denied part of that wildcard", wildcard, denied(`["fiscal:*"]`, "fiscal:credit"), http.StatusForbidden},
		{"manager for peer", peer, asManager, http.StatusForbidden},
		{"manager for self", manager, asManager, http.StatusForbidden},
		{"manager for member with a grant the manager lacks", elevated, asManager, http.StatusForbidden},
		{"owner for that member", elevated, owner, http.StatusCreated},
		{"owner for another venue's staff", outside, owner, http.StatusNotFound},
		{"owner for inactive member", inactive, owner, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := issueStaffSignInLink(t, business.ID, tc.staff.ID, tc.actor)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			if tc.want != http.StatusCreated {
				require.NotContains(t, w.Body.String(), "staff_sign_in")
			}
		})
	}
}

func TestStaffSignInLink_RefusedAfterExpiryOrAccessChange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)

	business := createOwnedBusiness(t, "0xOwnerExpiry", "Expiry Venue")
	staff := createStaffMember(t, business.ID, "expiry@example.com", "Expiry")
	owner := func(c *gin.Context) { c.Set("address", business.OwnerAddress) }

	for name, change := range map[string]func() error{
		"expired": func() error {
			return database.GetDB().Model(&database.StaffLoginCode{}).Where("staff_id = ?", staff.ID).
				Update("expires_at", time.Now().Add(-time.Second)).Error
		},
		"access changed": func() error {
			return database.GetDB().Model(staff).Update("authz_version", 9).Error
		},
		"removed": func() error {
			return database.GetDB().Model(staff).Update("is_active", false).Error
		},
	} {
		t.Run(name, func(t *testing.T) {
			resetStaffLoginGuard(t)
			require.NoError(t, database.GetDB().Model(staff).Updates(map[string]any{"is_active": true, "authz_version": 1}).Error)
			token := signInLinkToken(t, issueStaffSignInLink(t, business.ID, staff.ID, owner))
			require.NoError(t, change())
			w := postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": token})
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
}

// A stranger can request codes for, or lock out, a known staff email. Neither
// may void a link the manager has just handed over.
func TestStaffSignInLink_SurvivesCodeRequestsAndLockout(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	resetStaffLoginGuard(t)
	origEmail := sendStaffLoginCodeEmail
	sendStaffLoginCodeEmail = func(*database.Staff, *database.Business, string) error { return nil }
	t.Cleanup(func() { sendStaffLoginCodeEmail = origEmail })

	business := createOwnedBusiness(t, "0xOwnerSurvive", "Survive Venue")
	staff := createStaffMember(t, business.ID, "survive@example.com", "Survive")
	token := signInLinkToken(t, issueStaffSignInLink(t, business.ID, staff.ID, func(c *gin.Context) {
		c.Set("address", business.OwnerAddress)
	}))

	require.Equal(t, http.StatusOK, postStaffJSON(t, RequestLoginCode, map[string]any{"email": staff.Email}).Code)
	require.NoError(t, database.GetDB().Model(staff).Update("login_code_locked_until", time.Now().Add(time.Minute)).Error)
	require.NoError(t, database.GetDBWrapper().StaffService.BurnCodesIfLoginLocked([]uint{staff.ID}))

	w := postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": token})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestStaffSignInLink_AttemptsAreLimitedPerClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	resetStaffLoginGuard(t)
	for i := 0; i < staffLoginPerClientMaxFailures; i++ {
		require.Equal(t, http.StatusBadRequest, postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": "1.nope"}).Code)
	}
	require.Equal(t, http.StatusTooManyRequests, postStaffJSON(t, RedeemStaffSignInLink, map[string]any{"token": "1.nope"}).Code)
}
