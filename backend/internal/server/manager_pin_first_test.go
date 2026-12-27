package server

import (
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
	"github.com/stdevmac/payverge/backend/internal/session"
)

// Whoever holds the unlocked tablet of a manager without a PIN must not be able
// to take money back.
func TestMoneyActionsAreRefusedToStaffWithoutAPin(t *testing.T) {
	business := newReductionVenue(t)
	manager := reductionStaff(t, business, database.StaffRoleManager)
	refunds := reductionStaff(t, business, database.StaffRoleServer, "bills:refund")
	for _, action := range []struct{ target, action string }{
		{"bill", "void"}, {"bill", "refund"}, {"crypto_refund", "request"},
		{"crypto_refund", "approve"}, {"crypto_refund", "reject"}, {"crypto_refund", "submit"},
		{"bill_item", "void"},
	} {
		call := func(staff *database.Staff) (int, string, bool) {
			ran := false
			r := gin.New()
			r.Use(asReductionStaff(staff))
			r.POST("/bills/:bill_id", RequireManagerPIN(action.target, action.action), func(c *gin.Context) { ran = true })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/bills/1", nil))
			return w.Code, w.Body.String(), ran
		}
		for _, staff := range []*database.Staff{manager, refunds} {
			code, body, ran := call(staff)
			require.Equal(t, http.StatusForbidden, code, "%+v %s", action, body)
			require.Contains(t, body, `"pin_not_set"`)
			require.False(t, ran)
			var done int64
			require.NoError(t, database.GetDB().Model(&database.CompVoidAudit{}).Where("action = ?", action.action).Count(&done).Error)
			require.Zero(t, done, "nothing happened, so nothing is filed as done")
		}
		code, _, ran := call(nil) // the owner
		require.Equal(t, http.StatusOK, code)
		require.True(t, ran)
		require.NoError(t, database.GetDB().Where("1 = 1").Delete(&database.CompVoidAudit{}).Error)
	}
}

func TestWaiterWithoutAPinStillRemovesADishTheKitchenHasNotAccepted(t *testing.T) {
	business := newReductionVenue(t)
	waiter := reductionStaff(t, business, database.StaffRoleServer)
	bill, _ := reductionBill(t, business, database.OrderStatusPending)
	w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPatch,
		fmt.Sprintf("/bills/%d/items/%s", bill.ID, reductionLine(bill)), map[string]any{"void": true, "reason": "mistake"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

// staffSessionToken signs staff in the way provider does, age ago.
func staffSessionToken(t *testing.T, staff *database.Staff, provider string, age time.Duration) string {
	t.Helper()
	token := generateStaffTokenWithSession(t, staff)
	require.NoError(t, database.GetDB().Model(&session.UserSession{}).
		Where("session_token = ?", session.HashToken(token)).
		Updates(map[string]any{"provider": provider, "created_at": time.Now().Add(-age)}).Error)
	return token
}

func TestFirstPinOfSomebodyWithRefundPowerNeedsProof(t *testing.T) {
	business, router := setupStaffPinTest(t)
	manager := pinStaff(t, business.ID, "manager@example.com", database.StaffRoleManager)
	waiter := pinStaff(t, business.ID, "waiter@example.com", database.StaffRoleServer)
	refunds := pinStaff(t, business.ID, "refunds@example.com", database.StaffRoleServer)
	refunds.CustomPermissions = `["refunds:crypto:approve"]`
	require.NoError(t, database.GetDB().Model(refunds).Update("custom_permissions", refunds.CustomPermissions).Error)

	send := func(staff *database.Staff, token, body string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/inside/staff/%d/pin", staff.ID), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "staff_token", Value: token})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var resp struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return w.Code, resp.Code
	}
	code := func(staff *database.Staff, value string) {
		require.NoError(t, database.GetDB().Create(&database.StaffLoginCode{
			StaffID: staff.ID, Code: value, ExpiresAt: time.Now().Add(time.Minute),
		}).Error)
	}
	noPin := func(staff *database.Staff) {
		has, err := database.StaffHasPin(staff.ID)
		require.NoError(t, err)
		require.False(t, has)
	}

	for _, staff := range []*database.Staff{manager, refunds} {
		// An old session, and one that a tap on a remembered Google account opens.
		for _, token := range []string{
			staffSessionToken(t, staff, "staff_code", 16*time.Minute),
			staffSessionToken(t, staff, "google_staff", 0),
		} {
			status, reason := send(staff, token, `{"pin":"2468"}`)
			require.Equal(t, http.StatusForbidden, status)
			require.Equal(t, "pin_proof_required", reason)
			noPin(staff)
		}
		status, _ := send(staff, staffSessionToken(t, staff, "staff_code", time.Minute), `{"pin":"2468"}`)
		require.Equal(t, http.StatusOK, status, "somebody who just signed in")
		require.NoError(t, database.GetDB().Model(staff).Update("pin_hash", "").Error)
	}

	// In the middle of service: a code from the person's own mailbox.
	old := staffSessionToken(t, manager, "staff_code", 5*time.Hour)
	code(manager, "123456")
	code(waiter, "654321")
	for _, wrong := range []string{"000000", "654321", "12345", "link:abc"} {
		status, reason := send(manager, old, `{"pin":"2468","login_code":"`+wrong+`"}`)
		require.Equal(t, http.StatusForbidden, status, wrong)
		require.Equal(t, "pin_proof_invalid", reason)
		noPin(manager)
	}
	status, reason := send(manager, old, `{"pin":"2468","login_code":"123456"}`)
	require.Equal(t, http.StatusOK, status, reason)
	require.NoError(t, database.VerifyStaffPin(manager.ID, "2468"))
	rows := pinAudit(t, manager.ID)
	require.Equal(t, database.RBACActionPinSet, rows[len(rows)-1].Action)
	require.NoError(t, database.GetDB().Model(manager).Update("pin_hash", "").Error)
	status, reason = send(manager, old, `{"pin":"1357","login_code":"123456"}`)
	require.Equal(t, http.StatusForbidden, status, "a code works once")
	require.Equal(t, "pin_proof_invalid", reason)

	// The PIN of a waiter guards nothing but the kiosk.
	status, _ = send(waiter, staffSessionToken(t, waiter, "staff_code", 5*time.Hour), `{"pin":"8642"}`)
	require.Equal(t, http.StatusOK, status)
	// The owner always can.
	status, _ = postPin(t, router, nil, manager, `{"pin":"4321"}`)
	require.Equal(t, http.StatusOK, status)
}

func TestGuessingTheFirstPinCodeLocks(t *testing.T) {
	business, router := setupStaffPinTest(t)
	manager := pinStaff(t, business.ID, "guess@example.com", database.StaffRoleManager)
	token := staffSessionToken(t, manager, "staff_code", time.Hour)
	last := 0
	for range staffLoginPerClientMaxFailures + 1 {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/inside/staff/%d/pin", manager.ID), strings.NewReader(`{"pin":"2468","login_code":"111111"}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "staff_token", Value: token})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		last = w.Code
	}
	require.Equal(t, http.StatusTooManyRequests, last)
}

func TestTeamListTellsWhoStillNeedsAPin(t *testing.T) {
	business, _ := setupStaffPinTest(t)
	manager := pinStaff(t, business.ID, "manager@example.com", database.StaffRoleManager)
	withPin := pinStaff(t, business.ID, "with-pin@example.com", database.StaffRoleManager)
	require.NoError(t, database.SetStaffPin(withPin.ID, "2468"))
	waiter := pinStaff(t, business.ID, "waiter@example.com", database.StaffRoleServer)
	refunds := pinStaff(t, business.ID, "refunds@example.com", database.StaffRoleServer)
	denied := pinStaff(t, business.ID, "denied@example.com", database.StaffRoleServer)
	require.NoError(t, database.GetDB().Model(&database.Staff{}).Where("id IN ?", []uint{refunds.ID, denied.ID}).
		Update("custom_permissions", `["bills:*"]`).Error)
	require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{
		BusinessID: business.ID, StaffID: denied.ID, Permission: "bills:refund",
	}).Error)

	list := func(as gin.HandlerFunc) map[uint]bool {
		r := gin.New()
		r.GET("/businesses/:id/staff", as, GetBusinessStaff)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/businesses/%d/staff", business.ID), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp struct {
			Staff []struct {
				ID         uint `json:"id"`
				PinMissing bool `json:"pin_missing"`
			} `json:"staff"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		missing := map[uint]bool{}
		for _, s := range resp.Staff {
			if s.PinMissing {
				missing[s.ID] = true
			}
		}
		return missing
	}
	owner := func(c *gin.Context) { c.Set("token_type", "web3"); c.Set("address", "0xPinOwner") }
	require.Equal(t, map[uint]bool{manager.ID: true, refunds.ID: true}, list(owner))
	require.Equal(t, map[uint]bool{manager.ID: true, refunds.ID: true}, list(asReductionStaff(withPin)))
	require.Empty(t, list(asReductionStaff(waiter)), "not for everybody to know")
}
