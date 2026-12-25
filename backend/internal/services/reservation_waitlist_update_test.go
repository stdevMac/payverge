package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestUpdateReservationAssignsWaitlistPositionsSequentially(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "waitlist-update-pos")
	createTestTable(t, db, business.ID, "Only", 2)
	configureReservationSettings(t, business.ID, nil)

	fullAt := nextDayAt(19, 0)
	_, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName:    "Filler Guest",
		CustomerPhone:   "5550000001",
		CustomerEmail:   "filler@example.com",
		PartySize:       2,
		ReservationTime: fullAt.Format(time.RFC3339),
		Source:          "staff",
	}, "host", false)
	require.NoError(t, err)

	createAt := func(name, phone, email string, hour, minute int) uint {
		t.Helper()
		created, createErr := service.CreateReservation(business.ID, CreateReservationInput{
			CustomerName:    name,
			CustomerPhone:   phone,
			CustomerEmail:   email,
			PartySize:       2,
			ReservationTime: nextDayAt(hour, minute).Format(time.RFC3339),
			Source:          "staff",
		}, "host", false)
		require.NoError(t, createErr)
		require.NotNil(t, created.TableID)
		require.Equal(t, "confirmed", created.Status)
		return created.ID
	}

	firstID := createAt("Ada Guest", "5550000002", "ada@example.com", 12, 0)
	secondID := createAt("Bea Guest", "5550000003", "bea@example.com", 15, 0)

	full := fullAt.Format(time.RFC3339)
	move := func(id uint) *int {
		t.Helper()
		updated, _, updateErr := service.UpdateReservation(business.ID, id, UpdateReservationInput{
			ReservationTime: &full,
			ClearTable:      true,
		}, "host")
		require.NoError(t, updateErr)
		require.Equal(t, "waitlist", updated.Status)
		require.Nil(t, updated.TableID)
		require.NotNil(t, updated.WaitlistPosition)
		return updated.WaitlistPosition
	}

	assert.Equal(t, 1, *move(firstID))
	assert.Equal(t, 2, *move(secondID))
}

// The guest cancels between the host's read and the host's write.
func TestUpdateReservationDoesNotReviveACancelledBooking(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "edit-vs-cancel")
	createTestTable(t, db, business.ID, "Only", 4)
	configureReservationSettings(t, business.ID, nil)
	created, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Ada Guest", CustomerPhone: "5550000001", CustomerEmail: "ada@example.com",
		PartySize: 2, ReservationTime: nextDayAt(19, 0).Format(time.RFC3339), Source: "staff",
	}, "host", false)
	require.NoError(t, err)

	service.now = func() time.Time {
		require.NoError(t, db.Model(&database.TableReservation{}).
			Where("id = ?", created.ID).Update("status", "cancelled").Error)
		return time.Now()
	}
	party := 3
	_, _, err = service.UpdateReservation(business.ID, created.ID, UpdateReservationInput{PartySize: &party}, "host")
	require.ErrorIs(t, err, database.ErrReservationStatusConflict)
	var saved database.TableReservation
	require.NoError(t, db.First(&saved, created.ID).Error)
	require.Equal(t, "cancelled", saved.Status)
}
