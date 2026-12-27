//go:build integration_postgres

package database

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Two managers give the same person two overlapping shifts at the same moment:
// one of them gets the warning.
func TestTwoApprovalsForOnePersonSeeEachOther_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gdb := startGenesisPostgres(t).DB
	prev := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(prev) })
	d := GetDBWrapper()
	bizID := seedGenesisBusiness(t, gdb, "overlap")
	staff := &Staff{BusinessID: bizID, Email: "sol@overlap.test", Name: "Sol", Role: StaffRoleServer, IsActive: true}
	require.NoError(t, gdb.Create(staff).Error)
	position := &Position{BusinessID: bizID, Name: "Mozo", IsActive: true}
	require.NoError(t, gdb.Create(position).Error)
	schedule := &Schedule{BusinessID: bizID, WeekStart: NormalizeWeekStart(time.Now())}
	require.NoError(t, gdb.Create(schedule).Error)

	for round := range 12 {
		start := time.Now().UTC().AddDate(0, 0, round+1)
		var claims [2]*OpenShiftClaim
		for i := range claims {
			shift := &Shift{BusinessID: bizID, ScheduleID: schedule.ID, PositionID: position.ID, Status: ShiftStatusOpen,
				Published: true, StartsAt: start, EndsAt: start.Add(6 * time.Hour), CreatedByStaffID: staff.ID}
			require.NoError(t, gdb.Create(shift).Error)
			claims[i] = &OpenShiftClaim{BusinessID: bizID, ShiftID: shift.ID, ClaimingStaffID: staff.ID, Status: OpenClaimStatusPending}
			require.NoError(t, gdb.Create(claims[i]).Error)
		}
		var errs [2]error
		var wg sync.WaitGroup
		begin := make(chan struct{})
		for i := range claims {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-begin
				_, errs[i] = d.DecideClaim(bizID, claims[i].ID, 0, true, false, "owner")
			}()
		}
		close(begin)
		wg.Wait()
		require.True(t, (errs[0] == nil) != (errs[1] == nil), "%v / %v", errs[0], errs[1])
		require.ErrorIs(t, errors.Join(errs[0], errs[1]), ErrShiftOverlap)
	}
}
