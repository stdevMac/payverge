package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
)

type reminderTestProvider struct {
	recipients []string
	panicOn    string
}

func (p *reminderTestProvider) Send(_ context.Context, msg emails.EmailMessage) error {
	to := fmt.Sprint(msg.To)
	if p.panicOn != "" && to == fmt.Sprint([]string{p.panicOn}) {
		panic("provider bug")
	}
	p.recipients = append(p.recipients, to)
	return nil
}

func newReminderTestService(t *testing.T, provider emails.EmailProvider) *ReservationReminderService {
	t.Helper()
	previous := emails.EmailServerInstance
	t.Cleanup(func() { emails.EmailServerInstance = previous })
	server, err := emails.NewEmailServer(provider, "noreply@example.com", "updates@example.com", "../../email/templates")
	require.NoError(t, err)
	return &ReservationReminderService{emailServer: server}
}

func seedReminderReservation(t *testing.T, businessID uint, tableID *uint, code string, at time.Time) database.TableReservation {
	t.Helper()
	row := database.TableReservation{
		BusinessID: businessID, TableID: tableID,
		CustomerName: "Guest " + code, CustomerEmail: code + "@example.com",
		PartySize: 2, ReservationTime: at, Duration: 90,
		Status: "confirmed", Source: "staff", ConfirmationCode: code,
	}
	require.NoError(t, database.GetDB().Create(&row).Error)
	return row
}

// Venues without auto-assignment confirm bookings that have no table. Such a
// row must get its reminder and must not take the rest of the pass down.
func TestReservationReminderWithoutTable(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := createTestHospitalityBusiness(t, db, "reminder-no-table")
	table := createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.SendReminderEmail = true
		settings.ReminderHoursBefore = 24
	})
	seedReminderReservation(t, business.ID, nil, "NOTABLE00001", time.Now().Add(2*time.Hour))
	seedReminderReservation(t, business.ID, &table.ID, "WITHTABLE001", time.Now().Add(3*time.Hour))

	provider := &reminderTestProvider{}
	processed, sent, errCount := newReminderTestService(t, provider).processBusinessReservations(business)

	assert.Equal(t, 2, processed)
	assert.Equal(t, 2, sent)
	assert.Zero(t, errCount)
	assert.Len(t, provider.recipients, 2)
}

// Turning reservations off stops new bookings. Guests who already hold one
// still get their reminder.
func TestReservationReminderSentAfterReservationsAreTurnedOff(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	seed := func(name string, email string, reminders bool) {
		business := createTestHospitalityBusiness(t, db, name)
		settings := configureReservationSettings(t, business.ID, nil)
		require.NoError(t, db.Model(settings).Updates(map[string]any{
			"enabled": false, "send_reminder_email": reminders, "reminder_hours_before": 24,
		}).Error)
		row := seedReminderReservation(t, business.ID, nil, name, time.Now().Add(2*time.Hour))
		require.NoError(t, db.Model(&row).Update("customer_email", email).Error)
	}
	seed("OFFVENUE0001", "due@example.com", true)
	seed("NOREMINDERS1", "off@example.com", false)
	seed("NOADDRESS001", "", true)

	provider := &reminderTestProvider{}
	service := newReminderTestService(t, provider)
	require.NoError(t, service.ProcessUpcomingReservations())
	assert.Equal(t, []string{"[due@example.com]"}, provider.recipients)

	due, err := service.getBusinessesWithRemindersDue()
	require.NoError(t, err)
	assert.Empty(t, due, "a venue with nothing left to remind about is not loaded")
}

// The outbox retries for a day, so the reminder must carry the moment it stops
// being useful.
func TestReservationReminderExpiresAtTheReservationTime(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := createTestHospitalityBusiness(t, db, "reminder-expiry")
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.SendReminderEmail = true
		settings.ReminderHoursBefore = 24
	})
	at := time.Now().Add(3 * time.Hour)
	seedReminderReservation(t, business.ID, nil, "EXPIRES00001", at)

	provider := &captureEmailProvider{}
	_, sent, errCount := newReminderTestService(t, provider).processBusinessReservations(business)
	require.Equal(t, 1, sent)
	require.Zero(t, errCount)
	require.Len(t, provider.sent, 1)
	require.NotNil(t, provider.sent[0].ExpiresAt)
	assert.WithinDuration(t, at, *provider.sent[0].ExpiresAt, time.Millisecond)
}

// A panic while sending one reminder must release that claim (so the next pass
// retries it) and leave the other bookings unaffected.
func TestReservationReminderPanicReleasesClaim(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	business := createTestHospitalityBusiness(t, db, "reminder-panic")
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.SendReminderEmail = true
		settings.ReminderHoursBefore = 24
	})
	table := createTestTable(t, db, business.ID, "Main", 4)
	broken := seedReminderReservation(t, business.ID, &table.ID, "PANIC0000001", time.Now().Add(2*time.Hour))
	healthy := seedReminderReservation(t, business.ID, &table.ID, "HEALTHY00001", time.Now().Add(5*time.Hour))

	provider := &reminderTestProvider{panicOn: broken.CustomerEmail}
	processed, sent, errCount := newReminderTestService(t, provider).processBusinessReservations(business)

	assert.Equal(t, 2, processed)
	assert.Equal(t, 1, sent)
	assert.Equal(t, 1, errCount)
	var row database.TableReservation
	require.NoError(t, db.First(&row, broken.ID).Error)
	assert.False(t, row.ReminderSent, "the claim of a failed send must be released")
	var healthyRow database.TableReservation
	require.NoError(t, db.First(&healthyRow, healthy.ID).Error)
	assert.True(t, healthyRow.ReminderSent)
}

// Every slot the availability endpoint offers must be bookable, including the
// ones after midnight of an overnight window whose next day is closed.
func TestReservationOvernightSlotsAreBookable(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "reservation-overnight")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.DefaultDuration = 60
		settings.SlotIntervalMinutes = 60
	})
	require.NoError(t, db.Where("business_id = ?", business.ID).Delete(&database.BusinessOperatingHours{}).Error)
	require.NoError(t, db.Create(&database.BusinessOperatingHours{
		BusinessID: business.ID, DayOfWeek: int(time.Friday), OpenTime: "22:00", CloseTime: "02:00",
	}).Error)

	friday := nextWeekdayAt(time.Friday, 22, 0)
	book := func(at time.Time) error {
		_, err := service.CreateReservation(business.ID, CreateReservationInput{
			CustomerName: "Night Guest", CustomerPhone: "5550100202", CustomerEmail: "night@example.test",
			PartySize: 2, ReservationTime: at.Format(time.RFC3339), Source: "customer",
		}, "customer", true)
		return err
	}

	availability, err := service.GetPublicAvailability(publicBusinessForTest(t, business.ID), friday, 2)
	require.NoError(t, err)
	offered := 0
	for _, slot := range availability.AvailableSlots {
		if slot.AvailableTables == 0 {
			continue
		}
		offered++
		at, err := time.Parse(time.RFC3339, slot.Time)
		require.NoError(t, err)
		assert.NoError(t, book(at), "offered slot %s must be bookable", slot.Time)
	}
	assert.Equal(t, 4, offered, "22:00, 23:00, 00:00 and 01:00")

	closing := friday.Add(4 * time.Hour)
	assert.ErrorContains(t, book(closing.Add(-30*time.Minute)), "closed", "a stay past closing must be rejected")
	assert.ErrorContains(t, book(closing), "closed")
	assert.ErrorContains(t, book(closing.Add(10*time.Hour)), "closed")
}

type bufferRaiseFixture struct {
	service       *ReservationService
	businessID    uint
	tableID       uint
	first, second *database.TableReservation
}

// newBufferRaiseFixture books one table back to back with no buffer, then
// raises the buffer so both stored bookings overlap under the new setting.
func newBufferRaiseFixture(t *testing.T) *bufferRaiseFixture {
	t.Helper()
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "buffer-raise")
	table := createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.AllowCancellation = true
		settings.CancellationDeadline = 0
	})
	start := nextDayAt(18, 0)
	book := func(at time.Time) *database.TableReservation {
		created, err := service.CreateReservation(business.ID, CreateReservationInput{
			CustomerName: "Guest", PartySize: 2, TableID: &table.ID,
			ReservationTime: at.Format(time.RFC3339), Source: "staff",
		}, "host", false)
		require.NoError(t, err)
		return created
	}
	f := &bufferRaiseFixture{service: service, businessID: business.ID, tableID: table.ID}
	f.first = book(start)
	f.second = book(start.Add(90 * time.Minute))
	settings, err := database.GetReservationSettings(business.ID)
	require.NoError(t, err)
	settings.ServiceBufferMinutes = 15
	require.NoError(t, database.UpdateReservationSettings(settings))
	return f
}

func TestReservationBufferIncreaseKeepsHeldSlotsManageable(t *testing.T) {
	// start is in the future at booking time; move the clock past it for the
	// transitions that need the reservation to have started.
	afterStart := func(f *bufferRaiseFixture) {
		f.service.now = func() time.Time { return f.first.ReservationTime.Add(20 * time.Minute) }
	}

	for _, transition := range []string{"confirm", "seat", "complete", "cancel", "no_show"} {
		t.Run("transition "+transition, func(t *testing.T) {
			f := newBufferRaiseFixture(t)
			afterStart(f)
			_, err := f.service.TransitionReservation(f.businessID, f.first.ID, transition, ReservationTransitionInput{}, "host")
			require.NoError(t, err)
		})
	}
	for _, status := range []string{"seated", "completed", "cancelled", "no_show"} {
		t.Run("status edit "+status, func(t *testing.T) {
			f := newBufferRaiseFixture(t)
			afterStart(f)
			updated, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{Status: &status}, "host")
			require.NoError(t, err)
			assert.Equal(t, status, updated.Status)
		})
	}
	t.Run("guest cancel", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		updated, changed, err := f.service.CancelReservationByCode(f.first.ConfirmationCode, "customer")
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, "cancelled", updated.Status)
	})
	t.Run("contact edit", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		phone := "5550100999"
		updated, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{CustomerPhone: &phone}, "host")
		require.NoError(t, err)
		assert.Equal(t, phone, updated.CustomerPhone)
	})
	for _, partySize := range []int{1, 4} {
		t.Run(fmt.Sprintf("party size edit to %d", partySize), func(t *testing.T) {
			f := newBufferRaiseFixture(t)
			updated, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{PartySize: &partySize}, "host")
			require.NoError(t, err)
			assert.Equal(t, partySize, updated.PartySize)
			require.NotNil(t, updated.TableID)
			assert.Equal(t, f.tableID, *updated.TableID)
		})
	}
	t.Run("party size edit while seating", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		afterStart(f)
		partySize, status := 3, "seated"
		updated, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{PartySize: &partySize, Status: &status}, "host")
		require.NoError(t, err)
		assert.Equal(t, partySize, updated.PartySize)
		assert.Equal(t, status, updated.Status)
	})
	t.Run("party size edit still honors the limits", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		resize := func(partySize int) error {
			_, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{PartySize: &partySize}, "host")
			return err
		}
		assert.ErrorContains(t, resize(5), "too small")
		assert.ErrorContains(t, resize(13), "party size must be between")

		// A second table seats an overlapping party of 2, so growing to 3
		// exceeds a limit of 4 covers and shrinking to 1 does not.
		other := createTestTable(t, database.GetDB(), f.businessID, "Side", 4)
		_, err := f.service.CreateReservation(f.businessID, CreateReservationInput{
			CustomerName: "Neighbour", PartySize: 2, TableID: &other.ID,
			ReservationTime: f.first.ReservationTime.Format(time.RFC3339), Source: "staff",
		}, "host", false)
		require.NoError(t, err)
		settings, err := database.GetReservationSettings(f.businessID)
		require.NoError(t, err)
		settings.MaxCoversPerSlot = 4
		require.NoError(t, database.UpdateReservationSettings(settings))
		assert.EqualError(t, resize(3), humanizeReservationReason("covers_limit"))
		assert.NoError(t, resize(1))
	})
	t.Run("moving onto the taken slot is still rejected", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		at := f.second.ReservationTime.Add(15 * time.Minute).Format(time.RFC3339)
		_, _, err := f.service.UpdateReservation(f.businessID, f.first.ID, UpdateReservationInput{ReservationTime: &at}, "host")
		require.Error(t, err)

		moved := *f.first
		moved.ReservationTime = f.second.ReservationTime
		require.ErrorIs(t, database.UpdateReservationTx(database.GetDB(), &moved, 15), database.ErrReservationSlotUnavailable)
	})
	t.Run("reactivating a released slot next to a held one is still rejected", func(t *testing.T) {
		f := newBufferRaiseFixture(t)
		_, err := f.service.TransitionReservation(f.businessID, f.first.ID, "cancel", ReservationTransitionInput{}, "host")
		require.NoError(t, err)
		_, err = f.service.TransitionReservation(f.businessID, f.first.ID, "confirm", ReservationTransitionInput{}, "host")
		require.Error(t, err)
	})
}

func TestReservationRescheduleRearmsReminder(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "reminder-rearm")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.ReminderHoursBefore = 24
	})
	start := nextDayAt(18, 0)
	service.now = func() time.Time { return start.Add(-10 * time.Hour) }
	created, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Guest", PartySize: 2, ReservationTime: start.Format(time.RFC3339), Source: "staff",
	}, "host", false)
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.TableReservation{}).Where("id = ?", created.ID).Update("reminder_sent", true).Error)

	phone := "5550100999"
	updated, _, err := service.UpdateReservation(business.ID, created.ID, UpdateReservationInput{CustomerPhone: &phone}, "host")
	require.NoError(t, err)
	assert.True(t, updated.ReminderSent, "a contact edit must not trigger a second reminder")

	soon := start.Add(2 * time.Hour).Format(time.RFC3339)
	updated, _, err = service.UpdateReservation(business.ID, created.ID, UpdateReservationInput{ReservationTime: &soon}, "host")
	require.NoError(t, err)
	assert.True(t, updated.ReminderSent, "the guest was reminded inside this lead window already")

	later := start.AddDate(0, 0, 5).Format(time.RFC3339)
	updated, _, err = service.UpdateReservation(business.ID, created.ID, UpdateReservationInput{ReservationTime: &later}, "host")
	require.NoError(t, err)
	assert.False(t, updated.ReminderSent, "the new date needs its own reminder")
}
