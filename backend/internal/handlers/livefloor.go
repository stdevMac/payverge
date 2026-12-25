package handlers

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/reporting"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// Live-floor row statuses. The board answers "who is actually on the floor right
// now, and who should be?" for a business's day. All money-free.
const (
	liveFloorOnClock   = "on_clock"  // has an open punch (working)
	liveFloorDone      = "done"      // worked this shift and left (came and went)
	liveFloorScheduled = "scheduled" // shift hasn't started (or within grace), no punch yet
	liveFloorLate      = "late"      // shift started (past grace), still no punch
	liveFloorNoShow    = "no_show"   // shift ended, never punched in
)

// liveFloorLateGraceMinutes is how long after a shift's start a staffer who
// hasn't clocked in is still "scheduled" before flipping to "late". A small
// grace avoids flagging someone the instant their shift ticks over.
const liveFloorLateGraceMinutes = 5

// liveFloorRow is one person on (or expected on) the floor. StaffName is filled
// by the handler from a batched name map. ShiftID/ShiftStart/ShiftEnd are nil
// for a staffer clocked in without a scheduled shift. LateMinutes is set only
// for the "late" status. No money fields (staff surface).
type liveFloorRow struct {
	StaffID     uint       `json:"staff_id"`
	StaffName   string     `json:"staff_name"`
	Status      string     `json:"status"`
	ShiftID     *uint      `json:"shift_id,omitempty"`
	ShiftStart  *time.Time `json:"shift_start,omitempty"`
	ShiftEnd    *time.Time `json:"shift_end,omitempty"`
	ClockInAt   *time.Time `json:"clock_in_at,omitempty"`
	LateMinutes int        `json:"late_minutes,omitempty"`
}

// liveFloorSummary is the at-a-glance count the board badges from. Sums to
// len(rows).
type liveFloorSummary struct {
	OnClock   int `json:"on_clock"`
	Scheduled int `json:"scheduled"`
	Late      int `json:"late"`
	NoShow    int `json:"no_show"`
	Done      int `json:"done"`
}

// computeLiveFloor derives the live-floor rows from a day's assigned shifts and
// time entries. Pure (no DB, no wall clock) and driven by an explicit now so it
// is deterministic under test. lateGrace is how long past a shift's start a
// no-punch staffer stays "scheduled" before "late". A punch counts for a shift
// only when their times meet, so a night that runs past midnight never marks the
// next evening. One row per assigned shift plus one row per staffer clocked in
// WITHOUT a shift on the board. Rows are
// ordered deterministically: scheduled shifts by (start, staff), then the
// unscheduled on-clock extras by staff. Money-free.
func computeLiveFloor(shifts []database.Shift, entries []database.TimeEntry, now time.Time, lateGrace time.Duration) []liveFloorRow {
	open := map[uint]*database.TimeEntry{}     // each person's open punch
	punches := map[uint][]database.TimeEntry{} // all of them
	for i := range entries {
		e := &entries[i]
		punches[e.StaffID] = append(punches[e.StaffID], *e)
		if e.ClockOutAt == nil || e.Status == database.TimeEntryStatusOpen {
			open[e.StaffID] = e
		}
	}
	current := map[uint]*database.Shift{} // the shift each open punch belongs to
	for staffID, e := range open {
		current[staffID] = shiftForOpenPunch(shifts, staffID, e.ClockInAt, now)
	}

	rows := make([]liveFloorRow, 0, len(shifts))
	for i := range shifts {
		sh := &shifts[i]
		if sh.StaffID == nil {
			continue // open (unassigned) shift — nobody on the floor
		}
		staffID := *sh.StaffID
		shiftID := sh.ID
		row := liveFloorRow{StaffID: staffID, ShiftID: &shiftID, ShiftStart: &sh.StartsAt, ShiftEnd: &sh.EndsAt}
		switch {
		case current[staffID] == sh:
			row.Status = liveFloorOnClock
			row.ClockInAt = &open[staffID].ClockInAt
		case workedDuring(punches[staffID], sh, now, lateGrace):
			row.Status = liveFloorDone
		case now.Before(sh.StartsAt):
			row.Status = liveFloorScheduled
		case !now.Before(sh.EndsAt): // now >= end
			row.Status = liveFloorNoShow
		case now.Before(sh.StartsAt.Add(lateGrace)):
			row.Status = liveFloorScheduled // still within grace
		default:
			row.Status = liveFloorLate
			row.LateMinutes = int(now.Sub(sh.StartsAt).Minutes())
		}
		rows = append(rows, row)
	}

	// Anyone clocked in without a shift on the board is still on the floor —
	// surface them so the manager's headcount is complete. Collect + sort by
	// staff id for deterministic ordering (map iteration is unordered).
	var extras []uint
	for staffID := range open {
		if current[staffID] == nil {
			extras = append(extras, staffID)
		}
	}
	sort.Slice(extras, func(i, j int) bool { return extras[i] < extras[j] })
	for _, staffID := range extras {
		rows = append(rows, liveFloorRow{StaffID: staffID, Status: liveFloorOnClock, ClockInAt: &open[staffID].ClockInAt})
	}
	return rows
}

// liveFloorEarlyClockIn is how long before a shift someone may clock in and
// still be counted on it.
const liveFloorEarlyClockIn = 4 * time.Hour

// shiftForOpenPunch picks the one shift an open punch belongs to: the latest one
// that has started, otherwise the next one that starts soon. nil means the
// person is working without a shift on the board.
func shiftForOpenPunch(shifts []database.Shift, staffID uint, clockIn, now time.Time) *database.Shift {
	if now.Before(clockIn) {
		now = clockIn
	}
	var started, next *database.Shift
	for i := range shifts {
		sh := &shifts[i]
		if sh.StaffID == nil || *sh.StaffID != staffID || !sh.EndsAt.After(clockIn) {
			continue
		}
		if !sh.StartsAt.After(now) {
			if started == nil || sh.StartsAt.After(started.StartsAt) {
				started = sh
			}
		} else if sh.StartsAt.Sub(clockIn) <= liveFloorEarlyClockIn && (next == nil || sh.StartsAt.Before(next.StartsAt)) {
			next = sh
		}
	}
	if started != nil {
		return started
	}
	return next
}

// workedDuring reports whether any punch belongs to the shift. One that began with
// it counts however short it was. One from earlier must cover more than slack of
// it, so a few minutes of overrun never count for the next shift.
func workedDuring(punches []database.TimeEntry, sh *database.Shift, now time.Time, slack time.Duration) bool {
	for _, p := range punches {
		from, to := p.ClockInAt, now
		if p.ClockOutAt != nil {
			to = *p.ClockOutAt
		}
		if from.Before(sh.StartsAt) {
			from = sh.StartsAt
		}
		if to.After(sh.EndsAt) {
			to = sh.EndsAt
		}
		worked := to.Sub(from)
		if worked > slack || worked > 0 && !p.ClockInAt.Before(sh.StartsAt.Add(-slack)) {
			return true
		}
	}
	return false
}

// summarizeLiveFloor tallies the rows by status for the board badge.
func summarizeLiveFloor(rows []liveFloorRow) liveFloorSummary {
	var s liveFloorSummary
	for _, r := range rows {
		switch r.Status {
		case liveFloorOnClock:
			s.OnClock++
		case liveFloorScheduled:
			s.Scheduled++
		case liveFloorLate:
			s.Late++
		case liveFloorNoShow:
			s.NoShow++
		case liveFloorDone:
			s.Done++
		}
	}
	return s
}

// LiveFloor returns the manager live-floor board for a business's day (the
// business-local calendar day by default; ?date=YYYY-MM-DD overrides it, parsed
// in the business timezone). It reports who is on the clock, scheduled, running
// late, a no-show, or done — computed from that day's published assigned shifts
// and time entries, relative to the real current time. timeclock:manage gated.
// Money-free. Envelope: {"success":true,"data":{"date","rows","summary"}}.
func (h *TimeclockHandler) LiveFloor(c *gin.Context) {
	businessID, ok := parseBusinessID(c)
	if !ok {
		return
	}
	biz, err := h.db.GetBusinessByID(businessID)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to load business")
		return
	}
	loc := database.ResolveBusinessLocation(biz)
	now := time.Now().In(loc)

	// Day window in the business calendar. ?date overrides the day being viewed;
	// status is still computed relative to the real now.
	dayRef := now
	if q := strings.TrimSpace(c.Query("date")); q != "" {
		if parsed, perr := reporting.ParseDay(q, loc); perr == nil {
			dayRef = parsed
		}
	}
	dayStart := reporting.DayStart(dayRef, loc)
	dayEnd := reporting.AddDays(dayStart, 1)

	// Only this venue-week's published roster can create late/no-show rows.
	// Leftover published=true shifts from another week's schedule were
	// inventing tardies when Horario showed 0 turnos and nobody was punched in.
	shifts, err := h.publishedShiftsForLiveFloor(businessID, dayStart, dayEnd)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to load shifts")
		return
	}
	entries, err := h.db.ListEntriesForDay(businessID, dayStart, dayEnd)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to load time entries")
		return
	}

	rows := computeLiveFloor(shifts, entries, now, time.Duration(liveFloorLateGraceMinutes)*time.Minute)

	// Batch-resolve names for every staffer on the board (single query, no N+1).
	ids := make([]uint, 0, len(rows))
	seen := map[uint]bool{}
	for _, r := range rows {
		if !seen[r.StaffID] {
			seen[r.StaffID] = true
			ids = append(ids, r.StaffID)
		}
	}
	names, err := h.db.StaffNamesByIDs(businessID, ids)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to load staff")
		return
	}
	for i := range rows {
		rows[i].StaffName = names[rows[i].StaffID]
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"date":    dayStart.Format("2006-01-02"),
		"rows":    rows,
		"summary": summarizeLiveFloor(rows),
	}})
}

// weekStartUTCMidnight is the schedules.week_start value (UTC date) for the
// venue-local calendar day, aligned to weekStartDay (0=Sun..6=Sat).
func weekStartUTCMidnight(localDay time.Time, weekStartDay int) time.Time {
	if weekStartDay < 0 || weekStartDay > 6 {
		weekStartDay = 1
	}
	dow := int(localDay.Weekday())
	back := (dow - weekStartDay + 7) % 7
	start := localDay.AddDate(0, 0, -back)
	return time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
}

func shiftOverlapsDay(sh database.Shift, dayStart, dayEnd time.Time) bool {
	return sh.StartsAt.Before(dayEnd) && sh.EndsAt.After(dayStart)
}

// publishedShiftsForLiveFloor returns assigned, published, filled shifts from
// THIS week's published schedule that overlap [dayStart, dayEnd). On the first
// day of the week, last week's shifts that run past midnight count too. An empty
// or draft week yields no scheduled rows (open punches still surface as extras).
func (h *TimeclockHandler) publishedShiftsForLiveFloor(businessID uint, dayStart, dayEnd time.Time) ([]database.Shift, error) {
	weekStartDay := 1
	if settings, err := h.db.GetOrCreateBusinessScheduleSettings(businessID); err == nil && settings != nil {
		weekStartDay = settings.WeekStartDay
	}
	weekStart := weekStartUTCMidnight(dayStart, weekStartDay)
	shifts, err := h.publishedWeekShifts(businessID, weekStart)
	if err != nil {
		return nil, err
	}
	if dayStart.Weekday() == weekStart.Weekday() {
		lastWeek, err := h.publishedWeekShifts(businessID, weekStart.AddDate(0, 0, -7))
		if err != nil {
			return nil, err
		}
		overnight := make([]database.Shift, 0, len(shifts)+1)
		for _, sh := range lastWeek {
			// Only the evening before; anything later is a leftover of that week.
			if sh.StartsAt.Before(dayStart) {
				overnight = append(overnight, sh)
			}
		}
		shifts = append(overnight, shifts...)
	}
	return shiftsOnFloor(shifts, dayStart, dayEnd), nil
}

// publishedWeekShifts returns a week's shifts, none unless the week is published.
func (h *TimeclockHandler) publishedWeekShifts(businessID uint, weekStart time.Time) ([]database.Shift, error) {
	sched, shifts, err := h.db.GetScheduleForWeek(businessID, weekStart)
	if err != nil || sched == nil || sched.Status != database.ScheduleStatusPublished {
		return nil, err
	}
	return shifts, nil
}

// shiftsOnFloor keeps the published, filled shifts that overlap the day.
func shiftsOnFloor(weekShifts []database.Shift, dayStart, dayEnd time.Time) []database.Shift {
	out := make([]database.Shift, 0, len(weekShifts))
	for _, sh := range weekShifts {
		if !sh.Published || sh.StaffID == nil || sh.Status != database.ShiftStatusFilled {
			continue
		}
		if !shiftOverlapsDay(sh, dayStart, dayEnd) {
			continue
		}
		out = append(out, sh)
	}
	return out
}
