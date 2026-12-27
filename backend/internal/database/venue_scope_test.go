package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// An ID in a request is only a number: it must belong to the venue before it is
// stored.
func TestTimeEntriesRefuseAShiftOfAnotherVenue(t *testing.T) {
	d := newTimeEntryTestDB(t)
	staffID := seedTimeEntryBusiness(t, 1)
	seedTimeEntryBusiness(t, 2)
	require.NoError(t, db.Create(&Shift{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, Status: ShiftStatusOpen, CreatedByStaffID: 1}).Error)
	require.NoError(t, db.Create(&Shift{ID: 20, BusinessID: 2, ScheduleID: 2, PositionID: 9, Status: ShiftStatusOpen, CreatedByStaffID: 1}).Error)
	in := time.Now().Add(-5 * time.Hour)
	out := in.Add(time.Hour)

	for _, foreign := range []uint{20, 999} {
		_, err := d.ClockIn(1, staffID, ptrU(foreign))
		require.ErrorIs(t, err, ErrShiftNotFound)
		_, err = d.CreateManualEntry(1, staffID, ptrU(foreign), in, &out, 0, "")
		require.ErrorIs(t, err, ErrShiftNotFound)
	}
	_, err := d.CreateManualEntry(1, staffID, ptrU(10), in, &out, 0, "")
	require.NoError(t, err)
	entry, err := d.ClockIn(1, staffID, ptrU(10))
	require.NoError(t, err)
	require.Equal(t, uint(10), *entry.ShiftID)
}

func TestRequestSwapRefusesATargetOfAnotherVenue(t *testing.T) {
	d := newCoverageTestDB(t)
	require.NoError(t, db.Create(&[]Staff{
		{ID: 6, BusinessID: 1, Email: "six@x.test", Name: "Six", Role: StaffRoleServer, IsActive: true},
		{ID: 7, BusinessID: 2, Email: "seven@x.test", Name: "Seven", Role: StaffRoleServer, IsActive: true},
	}).Error)
	require.NoError(t, db.Create(&Shift{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: ptrU(5), Status: ShiftStatusFilled, CreatedByStaffID: 1}).Error)

	for _, target := range []string{SwapTargetSpecific, SwapTargetAllInRole} {
		_, err := d.RequestSwap(1, 10, 5, SwapKindSwap, target, ptrU(7), "staff:5")
		require.ErrorIs(t, err, ErrStaffNotFound)
	}
	swap, err := d.RequestSwap(1, 10, 5, SwapKindSwap, SwapTargetSpecific, ptrU(6), "staff:5")
	require.NoError(t, err)
	require.Equal(t, uint(6), *swap.TargetStaffID)
}
