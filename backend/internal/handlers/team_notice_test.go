package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// These cover who is told when a shift, a coverage request or a time entry changes.

func addStaffForNotice(t *testing.T, name string) uint {
	t.Helper()
	s := database.Staff{BusinessID: 1, Email: name + "@notice.test", Name: name, Role: "server", IsActive: true}
	require.NoError(t, database.GetDB().Create(&s).Error)
	return s.ID
}

// takeNotices returns "title|body" of the person's notices and clears them.
func takeNotices(t *testing.T, staffID uint) []string {
	t.Helper()
	var rows []database.StaffNotification
	require.NoError(t, database.GetDB().Where("staff_id = ?", staffID).Order("id").Find(&rows).Error)
	require.NoError(t, database.GetDB().Where("staff_id = ?", staffID).Delete(&database.StaffNotification{}).Error)
	var out []string
	for _, r := range rows {
		out = append(out, r.Title+"|"+r.Body)
	}
	return out
}

func countEvents(ch <-chan events.BusinessEvent, eventType string) int {
	n := 0
	for {
		select {
		case ev := <-ch:
			if ev.Type == eventType {
				n++
			}
		case <-time.After(100 * time.Millisecond):
			return n
		}
	}
}

func TestEditingPublishedShiftTellsThePeopleAffected(t *testing.T) {
	do, cleanup := newScheduleTestServer(t)
	defer cleanup()
	g := database.GetDB()
	require.NoError(t, g.AutoMigrate(&database.User{}, &database.StaffNotification{}))
	posID, ana := seedScheduleHandlerBiz(t)
	ben := addStaffForNotice(t, "ben")
	mgr := scheduleTestActor{role: "manager", staffID: 999}
	d := database.GetDBWrapper()

	week := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 7)
	sched, err := d.GetOrCreateDraftSchedule(1, week, 999)
	require.NoError(t, err)
	mkShift := func(day int) database.Shift {
		start := week.AddDate(0, 0, day).Add(9 * time.Hour)
		sh := database.Shift{BusinessID: 1, ScheduleID: sched.ID, PositionID: posID, StaffID: &ana, StartsAt: start, EndsAt: start.Add(8 * time.Hour), CreatedByStaffID: 999}
		require.NoError(t, d.CreateShift(&sh))
		return sh
	}
	sh := mkShift(0)
	url := fmt.Sprintf("/b/1/shifts/%d", sh.ID)
	date := sh.StartsAt.Format("2006-01-02")

	// A draft edit is nobody's business yet.
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{"staff_id": ben}).Code)
	require.Empty(t, takeNotices(t, ana))
	require.Empty(t, takeNotices(t, ben))
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{"staff_id": ana}).Code)

	_, _, err = d.PublishSchedule(1, sched.ID, 999)
	require.NoError(t, err)

	// The editor sends every field, so an unchanged assignment and time stay silent.
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{
		"staff_id": ana, "starts_at": sh.StartsAt, "ends_at": sh.EndsAt, "break_minutes": 45, "notes": "x",
	}).Code)
	require.Empty(t, takeNotices(t, ana))

	// Moved: the assignee hears the new time.
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{"starts_at": sh.StartsAt.Add(-2 * time.Hour)}).Code)
	require.Equal(t, []string{"Shift changed|Your shift is now on " + date + ", 07:00-17:00"}, takeNotices(t, ana))

	// Reassigned: both the new and the previous person hear it.
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{"staff_id": ben}).Code)
	require.Equal(t, []string{"Shift scheduled|You're on for " + date}, takeNotices(t, ben))
	require.Equal(t, []string{"Shift removed|Your shift on " + date + " was removed"}, takeNotices(t, ana))

	// Unassigned.
	require.Equal(t, http.StatusOK, do(mgr, http.MethodPatch, url, map[string]interface{}{"staff_id": 0}).Code)
	require.Len(t, takeNotices(t, ben), 1)

	// Deleted: open screens refresh and the assignee hears it.
	gone := mkShift(1)
	ch, _, cancelSub := events.GetHub().SubscribeWithReplayTopic(1, 0, "shift.updated")
	defer cancelSub()
	require.Equal(t, http.StatusOK, do(mgr, http.MethodDelete, fmt.Sprintf("/b/1/shifts/%d", gone.ID), nil).Code)
	require.Equal(t, []string{"Shift removed|Your shift on " + gone.StartsAt.Format("2006-01-02") + " was removed"}, takeNotices(t, ana))
	require.Equal(t, 1, countEvents(ch, "shift.updated"))

	// Tidying up a shift that is over tells nobody.
	past := mkShift(2)
	over := time.Now().UTC().AddDate(0, 0, -14)
	require.NoError(t, g.Model(&past).Updates(map[string]interface{}{"starts_at": over, "ends_at": over.Add(8 * time.Hour)}).Error)
	require.Equal(t, http.StatusOK, do(mgr, http.MethodDelete, fmt.Sprintf("/b/1/shifts/%d", past.ID), nil).Code)
	require.Empty(t, takeNotices(t, ana))
}

func TestCopyWeekIntoPublishedWeekTellsEachPersonOnce(t *testing.T) {
	do, cleanup := newScheduleTestServer(t)
	defer cleanup()
	g := database.GetDB()
	require.NoError(t, g.AutoMigrate(&database.User{}, &database.StaffNotification{}))
	posID, ana := seedScheduleHandlerBiz(t)
	mgr := scheduleTestActor{role: "manager", staffID: 999}
	d := database.GetDBWrapper()

	from := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 7)
	src, err := d.GetOrCreateDraftSchedule(1, from, 999)
	require.NoError(t, err)
	for day := 0; day < 2; day++ {
		start := from.AddDate(0, 0, day).Add(9 * time.Hour)
		require.NoError(t, d.CreateShift(&database.Shift{BusinessID: 1, ScheduleID: src.ID, PositionID: posID, StaffID: &ana, StartsAt: start, EndsAt: start.Add(8 * time.Hour), CreatedByStaffID: 999}))
	}
	copyInto := func(to time.Time) {
		w := do(mgr, http.MethodPost, "/b/1/schedule/copy-week", map[string]interface{}{
			"from_week": from.Format("2006-01-02"), "to_week": to.Format("2006-01-02"), "only_empty_days": true,
		})
		require.Equal(t, http.StatusOK, w.Code)
	}
	ch, _, cancelSub := events.GetHub().SubscribeWithReplayTopic(1, 0, "schedule.published")
	defer cancelSub()

	copyInto(from.AddDate(0, 0, 14)) // a draft week stays quiet
	require.Empty(t, takeNotices(t, ana))
	require.Zero(t, countEvents(ch, "schedule.published"))

	to := from.AddDate(0, 0, 7)
	dest, err := d.GetOrCreateDraftSchedule(1, to, 999)
	require.NoError(t, err)
	_, _, err = d.PublishSchedule(1, dest.ID, 999)
	require.NoError(t, err)
	copyInto(to)
	require.Equal(t, []string{"Schedule posted|Your week of " + to.Format("2006-01-02") + " is ready"}, takeNotices(t, ana))
	require.Equal(t, 1, countEvents(ch, "schedule.published"))
}

func TestCoverageDecisionsTellEveryoneInvolved(t *testing.T) {
	do, cleanup := newCoverageTestServer(t, 0, "", "web3")
	defer cleanup()
	g := database.GetDB()
	require.NoError(t, g.AutoMigrate(&database.User{}, &database.StaffNotification{}))
	require.NoError(t, g.Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	ana, ben, cat := addStaffForNotice(t, "ana"), addStaffForNotice(t, "ben"), addStaffForNotice(t, "cat")
	for _, id := range []uint{ana, ben, cat} {
		require.NoError(t, g.Create(&database.StaffPosition{BusinessID: 1, StaffID: id, PositionID: 9}).Error)
	}
	start := time.Now().UTC().Add(48 * time.Hour)
	shift := func(id uint, staff *uint, status string) {
		at := start.AddDate(0, 0, int(id)-10) // each on its own day, so nobody is double-booked
		require.NoError(t, g.Create(&database.Shift{ID: id, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: staff, Status: status, Published: true, StartsAt: at, EndsAt: at.Add(4 * time.Hour), CreatedByStaffID: 1}).Error)
	}
	swap := func(id, shiftID uint, kind string, acceptor *uint) {
		require.NoError(t, g.Create(&database.ShiftSwapRequest{ID: id, BusinessID: 1, ShiftID: shiftID, RequestingStaffID: ana, AcceptingStaffID: acceptor, Kind: kind, Status: database.SwapStatusPendingApproval}).Error)
	}
	decide := func(id uint, kind, decision string) {
		w := do(http.MethodPost, fmt.Sprintf("/b/1/swaps/%d/decision", id), map[string]interface{}{"kind": kind, "decision": decision})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	const decided = "Coverage update|Your coverage request was updated"
	const offer = "Shift up for grabs|A shift needs coverage — tap to pick it up"

	shift(10, &ana, database.ShiftStatusFilled)
	swap(1, 10, database.SwapKindSwap, &ben)
	decide(1, "swap", "approve")
	require.Equal(t, []string{decided}, takeNotices(t, ana))
	require.Equal(t, []string{"Shift scheduled|You're on for " + start.Format("2006-01-02")}, takeNotices(t, ben))

	shift(11, &ana, database.ShiftStatusFilled)
	swap(2, 11, database.SwapKindSwap, &ben)
	decide(2, "swap", "deny")
	require.Equal(t, []string{decided}, takeNotices(t, ben))
	takeNotices(t, ana)

	// The client decides give-ups with kind=swap too. Only an approved one is on offer.
	shift(12, &ana, database.ShiftStatusFilled)
	swap(3, 12, database.SwapKindGiveup, nil)
	decide(3, "swap", "deny")
	require.Empty(t, takeNotices(t, ben))
	swap(4, 12, database.SwapKindGiveup, nil)
	decide(4, "swap", "approve")
	require.Equal(t, []string{offer}, takeNotices(t, ben))
	require.Equal(t, []string{offer}, takeNotices(t, cat))
	require.Equal(t, []string{decided, decided}, takeNotices(t, ana), "the requester is not offered their own shift")

	// Approving one claim turns the others down.
	shift(13, nil, database.ShiftStatusOpen)
	require.NoError(t, g.Create(&database.OpenShiftClaim{ID: 1, BusinessID: 1, ShiftID: 13, ClaimingStaffID: ben, Status: database.OpenClaimStatusPending}).Error)
	require.NoError(t, g.Create(&database.OpenShiftClaim{ID: 2, BusinessID: 1, ShiftID: 13, ClaimingStaffID: cat, Status: database.OpenClaimStatusPending}).Error)
	decide(1, "open_claim", "approve")
	require.Equal(t, []string{decided}, takeNotices(t, ben))
	require.Equal(t, []string{decided}, takeNotices(t, cat))
}

func TestOnlyASwapIsOfferedToCoworkersStraightAway(t *testing.T) {
	do, cleanup := newCoverageTestServer(t, 1, "server", "staff")
	defer cleanup()
	g := database.GetDB()
	require.NoError(t, g.AutoMigrate(&database.User{}, &database.StaffNotification{}))
	require.NoError(t, g.Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	ana, ben := addStaffForNotice(t, "ana"), addStaffForNotice(t, "ben")
	require.Equal(t, uint(1), ana)
	for _, id := range []uint{ana, ben} {
		require.NoError(t, g.Create(&database.StaffPosition{BusinessID: 1, StaffID: id, PositionID: 9}).Error)
	}
	start := time.Now().UTC().Add(48 * time.Hour)
	require.NoError(t, g.Create(&database.Shift{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: &ana, Status: database.ShiftStatusFilled, Published: true, StartsAt: start, EndsAt: start.Add(4 * time.Hour), CreatedByStaffID: 1}).Error)

	require.Equal(t, http.StatusCreated, do(http.MethodPost, "/b/1/shifts/10/swap", map[string]interface{}{"kind": "giveup"}).Code)
	require.Empty(t, takeNotices(t, ben), "there is nothing to pick up until a manager approves")
	require.Equal(t, http.StatusCreated, do(http.MethodPost, "/b/1/shifts/10/swap", map[string]interface{}{"kind": "swap"}).Code)
	require.Len(t, takeNotices(t, ben), 1)
}

func TestRejectedHoursTellTheStaffMember(t *testing.T) {
	do, cleanup := newTimeclockTestServer(t)
	defer cleanup()
	require.NoError(t, database.GetDB().AutoMigrate(&database.User{}, &database.StaffNotification{}))
	mgrID, serverID := seedTimeclockHandlerBiz(t)
	in := time.Now().UTC().Add(-30 * time.Hour)
	out := in.Add(8 * time.Hour)
	e, err := database.GetDBWrapper().CreateManualEntry(1, serverID, nil, in, &out, 0, "")
	require.NoError(t, err)
	w := do(tcTestActor{role: "manager", staffID: mgrID}, http.MethodPost, fmt.Sprintf("/b/1/timesheets/%d/reject", e.ID), map[string]interface{}{"reason": "clock-out looks wrong"})
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, []string{"Hours not approved|Your hours for " + in.Format("2006-01-02") + " were not approved. Details are in Hours."}, takeNotices(t, serverID))
}

// Hours still waiting for someone never age out of the review queue.
func TestTimesheetQueueKeepsOldUnresolvedEntries(t *testing.T) {
	do, cleanup := newTimeclockTestServer(t)
	defer cleanup()
	mgrID, serverID := seedTimeclockHandlerBiz(t)
	for i, status := range []string{database.TimeEntryStatusPendingReview, database.TimeEntryStatusRejected, database.TimeEntryStatusApproved} {
		in := time.Now().UTC().AddDate(0, 0, -100+i)
		out := in.Add(8 * time.Hour)
		require.NoError(t, database.GetDB().Create(&database.TimeEntry{BusinessID: 1, StaffID: serverID, ClockInAt: in, ClockOutAt: &out, Status: status}).Error)
	}
	for query, want := range map[string]int64{"": 1, "&status=pending_review": 1, "&status=rejected": 1, "&status=approved": 0, "&from=" + time.Now().UTC().AddDate(0, 0, -50).Format("2006-01-02"): 0} {
		w := do(tcTestActor{role: "manager", staffID: mgrID}, http.MethodGet, "/b/1/timesheets?limit=20"+query, nil)
		require.Equal(t, http.StatusOK, w.Code)
		var resp struct {
			Total int64          `json:"total"`
			Data  []timeEntryDTO `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, want, resp.Total, query)
		require.Len(t, resp.Data, int(want), query)
	}
}

// Cancelling is the third way a taken swap ends: whoever took it is told.
func TestCancellingATakenSwapTellsTheCoworker(t *testing.T) {
	do, cleanup := newCoverageTestServer(t, 1, "server", "staff")
	defer cleanup()
	g := database.GetDB()
	require.NoError(t, g.AutoMigrate(&database.User{}, &database.StaffNotification{}))
	require.NoError(t, g.Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	ana, ben := addStaffForNotice(t, "ana"), addStaffForNotice(t, "ben")
	require.Equal(t, uint(1), ana)
	start := time.Now().UTC().Add(48 * time.Hour)
	require.NoError(t, g.Create(&database.Shift{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: &ana, Status: database.ShiftStatusFilled, Published: true, StartsAt: start, EndsAt: start.Add(4 * time.Hour), CreatedByStaffID: 1}).Error)
	for id, acceptor := range map[uint]*uint{1: &ben, 2: nil} {
		require.NoError(t, g.Create(&database.ShiftSwapRequest{ID: id, BusinessID: 1, ShiftID: 10, RequestingStaffID: ana, AcceptingStaffID: acceptor, Kind: database.SwapKindSwap, Status: database.SwapStatusPendingApproval}).Error)
		w := do(http.MethodPost, fmt.Sprintf("/b/1/coverage/%d/cancel", id), map[string]interface{}{"kind": "swap"})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	require.Equal(t, []string{"Coverage update|Your coverage request was updated"}, takeNotices(t, ben))
	require.Empty(t, takeNotices(t, ana))
}
