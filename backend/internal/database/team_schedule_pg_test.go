//go:build integration_postgres

package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

// Two managers work on the same week at once: a copy waits for whoever holds the
// schedule row, then goes by what that person left behind.
func TestCopyScheduleWeekWaitsForTheWeek_Postgres(t *testing.T) {
	pg := startGenesisPostgres(t)
	prev := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(prev) })
	d := GetDBWrapper()

	businessID := seedGenesisBusiness(t, pg.DB, "copy-week")
	pos := Position{BusinessID: businessID, Name: "Server", IsActive: true}
	require.NoError(t, db.Create(&pos).Error)
	st := Staff{BusinessID: businessID, Email: "sam@copy.test", Name: "Sam", Role: "server", IsActive: true}
	require.NoError(t, db.Create(&st).Error)
	fromWeek := time.Date(2026, 6, 29, 0, 0, 0, 0, time.UTC)
	src, err := d.GetOrCreateDraftSchedule(businessID, fromWeek, st.ID)
	require.NoError(t, err)
	require.NoError(t, d.CreateShift(&Shift{BusinessID: businessID, ScheduleID: src.ID, PositionID: pos.ID, StaffID: &st.ID,
		StartsAt: fromWeek.Add(9 * time.Hour), EndsAt: fromWeek.Add(17 * time.Hour), CreatedByStaffID: st.ID}))

	// copyWhileHeld starts copies while another transaction holds the week, lets
	// them reach it, applies change and commits.
	copyWhileHeld := func(toWeek time.Time, copies int, change map[string]interface{}) []Shift {
		dest, err := d.GetOrCreateDraftSchedule(businessID, toWeek, st.ID)
		require.NoError(t, err)
		tx := db.Begin()
		defer tx.Rollback()
		require.NoError(t, tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&Schedule{}, dest.ID).Error)
		if change != nil {
			require.NoError(t, tx.Model(&Schedule{}).Where("id = ?", dest.ID).Updates(change).Error)
		}
		done := make(chan error, copies)
		for range copies {
			go func() {
				_, err := d.CopyScheduleWeek(businessID, fromWeek, toWeek, st.ID, true)
				done <- err
			}()
		}
		require.Eventually(t, func() bool {
			var waiting int64
			err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting).Error
			return err == nil && waiting >= int64(copies)
		}, 10*time.Second, 20*time.Millisecond)
		require.NoError(t, tx.Commit().Error)
		for range copies {
			require.NoError(t, <-done)
		}
		_, shifts, err := d.GetScheduleForWeek(businessID, toWeek)
		require.NoError(t, err)
		return shifts
	}

	shifts := copyWhileHeld(fromWeek.AddDate(0, 0, 7), 1, map[string]interface{}{"status": ScheduleStatusPublished})
	require.Len(t, shifts, 1)
	require.True(t, shifts[0].Published, "the week went live first, so the copy is live too")
	require.Equal(t, ShiftStatusFilled, shifts[0].Status)

	shifts = copyWhileHeld(fromWeek.AddDate(0, 0, 14), 2, nil)
	require.Len(t, shifts, 1, "the second copy finds the day filled")
}

// The actual-cost aggregate groups by a computed rate, which Postgres checks more
// strictly than SQLite.
func TestGetApprovedWorkedMinutesUsesTheShiftPositionRate_Postgres(t *testing.T) {
	pg := startGenesisPostgres(t)
	prev := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(prev) })

	businessID := seedGenesisBusiness(t, pg.DB, "position-rates")
	st := Staff{BusinessID: businessID, Email: "ana@rates.test", Name: "Ana", Role: "server", IsActive: true}
	require.NoError(t, db.Create(&st).Error)
	in := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	out := in.Add(8 * time.Hour)
	for i, rate := range []int64{1000, 2000} {
		pos := Position{BusinessID: businessID, Name: []string{"Server", "Bartender"}[i], IsActive: true}
		require.NoError(t, db.Create(&pos).Error)
		require.NoError(t, db.Create(&StaffPosition{BusinessID: businessID, StaffID: st.ID, PositionID: pos.ID, PayRateCents: rate, IsPrimary: i == 0}).Error)
		start, end := in.AddDate(0, 0, i), out.AddDate(0, 0, i)
		sh := Shift{BusinessID: businessID, ScheduleID: 1, PositionID: pos.ID, StaffID: &st.ID, StartsAt: start, EndsAt: end, CreatedByStaffID: st.ID}
		require.NoError(t, db.Create(&sh).Error)
		require.NoError(t, db.Create(&TimeEntry{BusinessID: businessID, StaffID: st.ID, ShiftID: &sh.ID, ClockInAt: start, ClockOutAt: &end, Status: TimeEntryStatusApproved, Source: TimeEntrySourceStaffPunch}).Error)
	}
	rows, err := GetDBWrapper().GetApprovedWorkedMinutes(businessID, in, in.AddDate(0, 0, 7))
	require.NoError(t, err)
	require.ElementsMatch(t, []StaffWorkedMinutes{
		{StaffID: st.ID, Minutes: 480, RateCents: 1000},
		{StaffID: st.ID, Minutes: 480, RateCents: 2000},
	}, rows)
}

// Approving stores the rate of the shift's position in the same statement; a
// raise afterwards does not reach the approved week.
func TestApprovalKeepsThePayRate_Postgres(t *testing.T) {
	pg := startGenesisPostgres(t)
	prev := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(prev) })
	d := GetDBWrapper()

	businessID := seedGenesisBusiness(t, pg.DB, "approved-rate")
	st := Staff{BusinessID: businessID, Email: "ana@approved.test", Name: "Ana", Role: "server", IsActive: true}
	require.NoError(t, db.Create(&st).Error)
	pos := Position{BusinessID: businessID, Name: "Server", IsActive: true}
	require.NoError(t, db.Create(&pos).Error)
	require.NoError(t, db.Create(&StaffPosition{BusinessID: businessID, StaffID: st.ID, PositionID: pos.ID, PayRateCents: 1000, IsPrimary: true}).Error)
	in := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	out := in.Add(8 * time.Hour)
	sh := Shift{BusinessID: businessID, ScheduleID: 1, PositionID: pos.ID, StaffID: &st.ID, StartsAt: in, EndsAt: out, CreatedByStaffID: st.ID}
	require.NoError(t, db.Create(&sh).Error)
	entry := TimeEntry{BusinessID: businessID, StaffID: st.ID, ShiftID: &sh.ID, ClockInAt: in, ClockOutAt: &out, Status: TimeEntryStatusPendingReview, Source: TimeEntrySourceStaffPunch}
	require.NoError(t, db.Create(&entry).Error)

	// Nobody approves their own hours.
	manager := Staff{BusinessID: businessID, Email: "eva@approved.test", Name: "Eva", Role: "manager", IsActive: true}
	require.NoError(t, db.Create(&manager).Error)
	_, err := d.ApproveTimeEntry(businessID, entry.ID, manager.ID)
	require.NoError(t, err)
	require.NoError(t, db.Model(&StaffPosition{}).Where("staff_id = ?", st.ID).Update("pay_rate_cents", 5000).Error)
	rows, err := d.GetApprovedWorkedMinutes(businessID, in, in.AddDate(0, 0, 7))
	require.NoError(t, err)
	require.Equal(t, []StaffWorkedMinutes{{StaffID: st.ID, Minutes: 480, RateCents: 1000}}, rows)
}
