package handlers

import (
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

// Approved hours are paid, so nobody approves, edits or files their own.
func TestNobodyApprovesTheirOwnHours(t *testing.T) {
	do, cleanup := newTimeclockTestServer(t)
	defer cleanup()
	mgrID, serverID := seedTimeclockHandlerBiz(t)
	other := database.Staff{BusinessID: 1, Email: "m2@b1.test", Name: "Mgr 2", Role: "manager", IsActive: true}
	require.NoError(t, database.GetDB().Create(&other).Error)
	in := time.Now().UTC().Add(-9 * time.Hour).Truncate(time.Minute)
	out := in.Add(8 * time.Hour)
	entry := database.TimeEntry{BusinessID: 1, StaffID: mgrID, ClockInAt: in, ClockOutAt: &out, Source: "self", Status: database.TimeEntryStatusPendingReview}
	require.NoError(t, database.GetDB().Create(&entry).Error)

	self := tcTestActor{role: "manager", staffID: mgrID}
	another := tcTestActor{role: "manager", staffID: other.ID}
	hours := map[string]any{"clock_in_at": in.Add(-time.Hour), "clock_out_at": out, "break_minutes": 0, "note": ""}
	path := fmt.Sprintf("/b/1/timesheets/%d", entry.ID)
	filed := func(staffID uint, dayAgo int) map[string]any {
		shift := -time.Duration(dayAgo) * 24 * time.Hour
		return map[string]any{"staff_id": staffID, "clock_in_at": in.Add(shift), "clock_out_at": out.Add(shift)}
	}
	for _, w := range []struct {
		method, path string
		body         any
	}{{http.MethodPost, path + "/approve", nil}, {http.MethodPatch, path, hours}, {http.MethodPost, "/b/1/time-entries", filed(mgrID, 1)}} {
		got := do(self, w.method, w.path, w.body)
		require.Equal(t, http.StatusForbidden, got.Code, "%s %s: %s", w.method, w.path, got.Body.String())
		require.Contains(t, got.Body.String(), `"own_request"`)
	}
	var row database.TimeEntry
	require.NoError(t, database.GetDB().First(&row, entry.ID).Error)
	require.Equal(t, database.TimeEntryStatusPendingReview, row.Status)
	require.True(t, row.ClockInAt.Equal(in))

	require.Equal(t, http.StatusCreated, do(self, http.MethodPost, "/b/1/time-entries", filed(serverID, 1)).Code)
	require.Equal(t, http.StatusOK, do(another, http.MethodPatch, path, hours).Code)
	require.Equal(t, http.StatusOK, do(another, http.MethodPost, path+"/approve", nil).Code)
	// The owner has no staff row and approves for everybody.
	got := do(tcTestActor{role: "manager"}, http.MethodPost, "/b/1/time-entries", filed(mgrID, 2))
	require.Equal(t, http.StatusCreated, got.Code, got.Body.String())
}

func TestNobodyApprovesTheirOwnTimeOffOrShiftChange(t *testing.T) {
	setupHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Staff{}, &database.RBACAuditLog{}, &database.TimeOffRequest{}, &database.Shift{},
		&database.ShiftSwapRequest{}, &database.OpenShiftClaim{}, &database.PushSubscription{}, &database.User{}))
	business := createTestBusiness(t)
	staff := func(name string, role database.StaffRole) uint {
		row := database.Staff{BusinessID: business.ID, Email: name + "@x.test", Name: name, Role: role, IsActive: true, InvitedBy: "o"}
		require.NoError(t, db.Create(&row).Error)
		return row.ID
	}
	manager, another, waiter := staff("ana", database.StaffRoleManager), staff("leo", database.StaffRoleManager), staff("sam", database.StaffRoleServer)
	from, to := time.Now().UTC().Add(48*time.Hour), time.Now().UTC().Add(56*time.Hour)
	shift := func(owner *uint, status string) uint {
		// One day apart, so that nobody is double-booked.
		from, to = from.AddDate(0, 0, 1), to.AddDate(0, 0, 1)
		row := database.Shift{BusinessID: business.ID, StaffID: owner, StartsAt: from, EndsAt: to, Status: status}
		require.NoError(t, db.Create(&row).Error)
		return row.ID
	}

	timeOff := database.TimeOffRequest{BusinessID: business.ID, StaffID: manager, StartsAt: from, EndsAt: to, Status: database.TimeOffStatusPending}
	require.NoError(t, db.Create(&timeOff).Error)
	asked := database.ShiftSwapRequest{BusinessID: business.ID, ShiftID: shift(&manager, database.ShiftStatusFilled), RequestingStaffID: manager,
		AcceptingStaffID: &waiter, Kind: database.SwapKindSwap, Status: database.SwapStatusPendingApproval}
	require.NoError(t, db.Create(&asked).Error)
	taken := database.ShiftSwapRequest{BusinessID: business.ID, ShiftID: shift(&waiter, database.ShiftStatusFilled), RequestingStaffID: waiter,
		AcceptingStaffID: &manager, Kind: database.SwapKindSwap, Status: database.SwapStatusPendingApproval}
	require.NoError(t, db.Create(&taken).Error)
	claim := database.OpenShiftClaim{BusinessID: business.ID, ShiftID: shift(nil, database.ShiftStatusOpen), ClaimingStaffID: manager, Status: database.OpenClaimStatusPending}
	require.NoError(t, db.Create(&claim).Error)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		var id uint
		_, _ = fmt.Sscan(c.GetHeader("X-Staff"), &id)
		c.Set("token_type", "staff")
		c.Set("staff_role", "manager")
		c.Set("staff_id", id)
	})
	r.POST("/b/:id/time-off/:reqId/decision", NewAvailabilityHandler(database.GetDBWrapper()).DecideTimeOff)
	r.POST("/b/:id/swaps/:swapId/decision", NewCoverageHandler(database.GetDBWrapper()).Decide)
	decide := func(as uint, path, body string) (int, string) {
		req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("/b/%d/%s/decision", business.ID, path), strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Staff", fmt.Sprint(as))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, request := range []struct{ path, body string }{
		{fmt.Sprintf("time-off/%d", timeOff.ID), `{"approve":true}`},
		{fmt.Sprintf("swaps/%d", asked.ID), `{"kind":"swap","decision":"approve"}`},
		{fmt.Sprintf("swaps/%d", taken.ID), `{"kind":"swap","decision":"approve"}`},
		{fmt.Sprintf("swaps/%d", claim.ID), `{"kind":"open_claim","decision":"approve"}`},
	} {
		code, body := decide(manager, request.path, request.body)
		require.Equal(t, http.StatusForbidden, code, "%s: %s", request.path, body)
		require.Contains(t, body, `"own_request"`)
		code, body = decide(another, request.path, request.body)
		require.Equal(t, http.StatusOK, code, "%s: %s", request.path, body)
	}
}
