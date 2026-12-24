package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestNotReservableTableIsLeftOutOfReservationsUnlessStaffNameIt(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "not-reservable")
	bar := createTestTable(t, db, business.ID, "Bar", 2)
	require.NoError(t, db.Model(bar).Update("is_reservable", false).Error)
	dining := createTestTable(t, db, business.ID, "Dining", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.AllowWaitlist = false
	})
	at := nextDayAt(20, 0)
	slotTables := func() int {
		t.Helper()
		availability, err := service.GetPublicAvailability(publicBusinessForTest(t, business.ID), at, 2)
		require.NoError(t, err)
		for _, slot := range availability.AvailableSlots {
			if slot.Time == at.UTC().Format(time.RFC3339) {
				return slot.AvailableTables
			}
		}
		t.Fatalf("slot %s not offered", at)
		return 0
	}

	assert.Equal(t, 1, slotTables(), "guests are only offered the dining table")
	options, err := service.GetTableOptions(business.ID, at, 90, 2, 0)
	require.NoError(t, err)
	for _, option := range options {
		assert.True(t, option.ReservationAvailable, option.Name)
		assert.Equal(t, option.ID == dining.ID, option.Recommended, option.Name)
		if option.ID == bar.ID {
			assert.Equal(t, "not_reservable", option.ConflictReason)
		}
	}

	// Automatic assignment skips the smaller bar table.
	first := bookForGuest(t, service, business.ID, at)
	require.NotNil(t, first.TableID)
	assert.Equal(t, dining.ID, *first.TableID)
	assert.Equal(t, 0, slotTables())
	guest := CreateReservationInput{
		CustomerName: "Second", CustomerPhone: "5550100301", CustomerEmail: "second@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339),
	}
	_, err = service.CreateReservation(business.ID, guest, "customer", true)
	require.ErrorContains(t, err, "no availability")

	// Staff can still choose it, and later edit and confirm that booking.
	guest.TableID = &bar.ID
	staff, err := service.CreateReservation(business.ID, guest, "host", false)
	require.NoError(t, err)
	assert.Equal(t, bar.ID, *staff.TableID)
	later := at.Add(4 * time.Hour).Format(time.RFC3339)
	moved, _, err := service.UpdateReservation(business.ID, staff.ID, UpdateReservationInput{
		TableID: &bar.ID, ReservationTime: &later,
	}, "host")
	require.NoError(t, err)
	assert.Equal(t, bar.ID, *moved.TableID)
}

func TestUnassignedBookingIsHeldAgainstReservableTablesOnly(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "not-reservable-hold")
	bar := createTestTable(t, db, business.ID, "Bar", 2)
	require.NoError(t, db.Model(bar).Update("is_reservable", false).Error)
	createTestTable(t, db, business.ID, "Dining", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.AutoAssignTables = false
		settings.AllowWaitlist = false
	})
	at := nextDayAt(20, 0)
	require.Nil(t, bookForGuest(t, service, business.ID, at).TableID)
	_, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Second", CustomerPhone: "5550100301", CustomerEmail: "second@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339),
	}, "customer", true)
	require.Error(t, err)
}
