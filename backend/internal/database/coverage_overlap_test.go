package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

// Mateo (5) has a shift, Sol (6) already works another one at the same hours.
func seedOverlap(t testing.TB, start time.Time, takenStatus string) {
	t.Helper()
	require.NoError(t, db.Create(&Business{ID: 1, BusinessId: "biz-1"}).Error)
	require.NoError(t, db.Create(&StaffPosition{BusinessID: 1, StaffID: 6, PositionID: 9}).Error)
	mateo, sol := uint(5), uint(6)
	require.NoError(t, db.Create(&[]Shift{
		{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: &mateo, Status: ShiftStatusFilled, StartsAt: start, EndsAt: start.Add(8 * time.Hour)},
		{ID: 11, BusinessID: 1, ScheduleID: 1, PositionID: 9, Status: ShiftStatusOpen, StartsAt: start, EndsAt: start.Add(8 * time.Hour)},
		{ID: 20, BusinessID: 1, ScheduleID: 1, PositionID: 8, StaffID: &sol, Status: takenStatus, StartsAt: start.Add(-2 * time.Hour), EndsAt: start.Add(time.Hour)},
		// Back to back is no overlap.
		{ID: 12, BusinessID: 1, ScheduleID: 1, PositionID: 9, Status: ShiftStatusOpen, StartsAt: start.Add(-6 * time.Hour), EndsAt: start.Add(-2 * time.Hour)},
	}).Error)
	require.NoError(t, db.Create(&ShiftSwapRequest{ID: 1, BusinessID: 1, ShiftID: 10, RequestingStaffID: 5, Kind: SwapKindSwap, Status: SwapStatusOpen}).Error)
}

func shiftOwner(t testing.TB, id uint) uint {
	t.Helper()
	var shift Shift
	require.NoError(t, db.First(&shift, id).Error)
	if shift.StaffID == nil {
		return 0
	}
	return *shift.StaffID
}

func TestTakingAShiftDoesNotDoubleBookSilently(t *testing.T) {
	d := newCoverageTestDB(t)
	seedOverlap(t, time.Now().UTC().Add(48*time.Hour).Truncate(time.Hour), ShiftStatusFilled)

	open, err := d.ListOpenCoverage(1, 6, false)
	require.NoError(t, err)
	doubleBooks := map[uint]bool{}
	for _, item := range open.OpenShifts {
		doubleBooks[item.ShiftID] = item.DoubleBooks
	}
	require.Equal(t, map[uint]bool{11: true, 12: false}, doubleBooks)
	require.Len(t, open.SwapInbox, 1)
	require.True(t, open.SwapInbox[0].DoubleBooks)

	_, err = d.AcceptSwap(1, 1, 6, false, "staff:6")
	require.ErrorIs(t, err, ErrShiftOverlap)
	_, err = d.ClaimOpenShift(1, 11, 6, false, "staff:6")
	require.ErrorIs(t, err, ErrShiftOverlap)
	_, err = d.ClaimOpenShift(1, 12, 6, false, "staff:6")
	require.NoError(t, err, "one shift ends as the other starts")

	swap, err := d.AcceptSwap(1, 1, 6, true, "staff:6")
	require.NoError(t, err)
	claim, err := d.ClaimOpenShift(1, 11, 6, true, "staff:6")
	require.NoError(t, err)

	queue, err := d.ListOpenCoverage(1, 0, true)
	require.NoError(t, err)
	require.Len(t, queue.PendingApprovals.Swaps, 1)
	require.True(t, queue.PendingApprovals.Swaps[0].DoubleBooks)
	require.Len(t, queue.PendingApprovals.Claims, 2)
	require.False(t, queue.PendingApprovals.Claims[0].DoubleBooks)
	require.True(t, queue.PendingApprovals.Claims[1].DoubleBooks)

	_, err = d.DecideSwap(1, swap.ID, 99, true, false, "mgr:99")
	require.ErrorIs(t, err, ErrShiftOverlap)
	require.Equal(t, uint(5), shiftOwner(t, 10))
	_, err = d.DecideSwap(1, swap.ID, 99, true, true, "mgr:99")
	require.NoError(t, err)
	require.Equal(t, uint(6), shiftOwner(t, 10))

	_, err = d.DecideClaim(1, claim.ID, 99, true, false, "mgr:99")
	require.ErrorIs(t, err, ErrShiftOverlap)
	require.Zero(t, shiftOwner(t, 11))
	_, err = d.DecideClaim(1, claim.ID, 99, false, false, "mgr:99")
	require.NoError(t, err, "a refusal needs no warning")
}

// A shift nobody published is the manager's secret: staff are not told, and the
// manager is warned when the request comes in.
func TestUnpublishedShiftOnlyWarnsTheManager(t *testing.T) {
	d := newCoverageTestDB(t)
	seedOverlap(t, time.Now().UTC().Add(48*time.Hour).Truncate(time.Hour), ShiftStatusPrivateDraft)

	open, err := d.ListOpenCoverage(1, 6, false)
	require.NoError(t, err)
	require.False(t, open.SwapInbox[0].DoubleBooks)
	_, err = d.AcceptSwap(1, 1, 6, false, "staff:6")
	require.NoError(t, err)

	queue, err := d.ListOpenCoverage(1, 0, true)
	require.NoError(t, err)
	require.True(t, queue.PendingApprovals.Swaps[0].DoubleBooks)
	_, err = d.DecideSwap(1, 1, 99, true, false, "mgr:99")
	require.ErrorIs(t, err, ErrShiftOverlap)
}

func TestOverlapIsPerVenueAndPerPerson(t *testing.T) {
	d := newCoverageTestDB(t)
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	seedOverlap(t, start, ShiftStatusFilled)
	other, sol := uint(7), uint(6)
	require.NoError(t, db.Model(&Shift{}).Where("id = 20").Update("staff_id", other).Error)
	require.NoError(t, db.Create(&Shift{ID: 30, BusinessID: 2, ScheduleID: 2, PositionID: 9, StaffID: &sol,
		Status: ShiftStatusFilled, StartsAt: start, EndsAt: start.Add(time.Hour)}).Error)
	_, err := d.AcceptSwap(1, 1, 6, false, "staff:6")
	require.NoError(t, err)
	_, err = d.DecideSwap(1, 1, 99, true, false, "mgr:99")
	require.NoError(t, err)
}

func TestCoverageListReadsTheShiftsOfTakersOnce(t *testing.T) {
	d := newCoverageTestDB(t)
	seedCoverageList(t, 40)
	for approver, lists := range map[bool]int{false: 2, true: 4} {
		capture := &sqlCapture{Interface: logger.Default.LogMode(logger.Silent)}
		db.Logger = capture
		_, err := d.ListOpenCoverage(1, 6, approver)
		require.NoError(t, err)
		require.Len(t, capture.matching("SELECT"), lists+1, "one read per list and one of the takers' shifts")
		require.Len(t, capture.matching("SELECT id, staff_id, starts_at, ends_at, status FROM"), 1)
	}
}

func seedCoverageList(t testing.TB, n int) {
	t.Helper()
	require.NoError(t, db.Create(&Business{ID: 1, BusinessId: "biz-1"}).Error)
	require.NoError(t, db.Create(&StaffPosition{BusinessID: 1, StaffID: 6, PositionID: 9}).Error)
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Hour)
	var shifts []Shift
	var claims []OpenShiftClaim
	for i := range n {
		at := start.Add(time.Duration(i) * 6 * time.Hour)
		open := Shift{ID: uint(1000 + i), BusinessID: 1, ScheduleID: 1, PositionID: 9, Status: ShiftStatusOpen, StartsAt: at, EndsAt: at.Add(6 * time.Hour)}
		shifts = append(shifts, open)
		claims = append(claims, OpenShiftClaim{BusinessID: 1, ShiftID: open.ID, ClaimingStaffID: uint(10 + i%10), Status: OpenClaimStatusPending})
	}
	for staff := uint(6); staff < 20; staff++ {
		for day := -300; day < 14; day++ {
			at, id := start.AddDate(0, 0, day), staff
			shifts = append(shifts, Shift{BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: &id, Status: ShiftStatusFilled, StartsAt: at, EndsAt: at.Add(8 * time.Hour)})
		}
	}
	require.NoError(t, db.CreateInBatches(&shifts, 500).Error)
	require.NoError(t, db.Create(&claims).Error)
}

func BenchmarkListOpenCoverageApprover(b *testing.B) {
	d := newCoverageTestDB(b)
	sqlDB, err := db.DB()
	require.NoError(b, err)
	defer sqlDB.Close() // the next run seeds a new database
	seedCoverageList(b, 40)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := d.ListOpenCoverage(1, 6, true); err != nil {
			b.Fatal(err)
		}
	}
}
