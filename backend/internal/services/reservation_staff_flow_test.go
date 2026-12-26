package services

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func setReservationStatus(t *testing.T, db *gorm.DB, id uint, status string) {
	t.Helper()
	require.NoError(t, db.Model(&database.TableReservation{}).Where("id = ?", id).Update("status", status).Error)
}

func reservationHistoryCount(t *testing.T, db *gorm.DB, id uint) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&database.ReservationStatusHistory{}).Where("reservation_id = ?", id).Count(&count).Error)
	return count
}

func bookForGuest(t *testing.T, service *ReservationService, businessID uint, at time.Time) *database.TableReservation {
	t.Helper()
	created, err := service.CreateReservation(businessID, CreateReservationInput{
		CustomerName: "Guest", CustomerPhone: "5550100300", CustomerEmail: "guest@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339),
	}, "customer", true)
	require.NoError(t, err)
	return created
}

// Cancel and no-show must not rewrite a visit that is already over.
func TestReservationFinishedRowsCannotBeCancelledOrMarkedNoShow(t *testing.T) {
	for _, status := range []string{"completed", "no_show", "cancelled"} {
		for _, transition := range []string{"cancel", "no_show"} {
			t.Run(status+" "+transition, func(t *testing.T) {
				db := setupHospitalityServiceTestDB(t)
				service := NewReservationService(db)
				business := createTestHospitalityBusiness(t, db, "finished-row")
				createTestTable(t, db, business.ID, "Main", 4)
				configureReservationSettings(t, business.ID, nil)
				reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
				setReservationStatus(t, db, reservation.ID, status)
				before := reservationHistoryCount(t, db, reservation.ID)
				service.now = func() time.Time { return reservation.ReservationTime.Add(3 * time.Hour) }

				_, err := service.TransitionReservation(business.ID, reservation.ID, transition, ReservationTransitionInput{}, "host")
				require.Error(t, err)

				var row database.TableReservation
				require.NoError(t, db.First(&row, reservation.ID).Error)
				assert.Equal(t, status, row.Status)
				assert.Nil(t, row.CancelledAt)
				assert.Equal(t, before, reservationHistoryCount(t, db, reservation.ID))
			})
		}
	}
}

// Correcting a detail of a past visit must not put it on the waitlist.
func TestReservationFinishedRowsAreNotMovedToTheWaitlist(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "finished-edit")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.AutoAssignTables = false
	})
	reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
	setReservationStatus(t, db, reservation.ID, "completed")
	partySize := 9
	updated, _, err := service.UpdateReservation(business.ID, reservation.ID, UpdateReservationInput{PartySize: &partySize}, "host")
	require.NoError(t, err)
	assert.Equal(t, "completed", updated.Status)
}

func TestReservationOpenRowsCanStillBeCancelled(t *testing.T) {
	for _, status := range []string{"pending", "confirmed", "waitlist", "seated"} {
		t.Run(status, func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			service := NewReservationService(db)
			business := createTestHospitalityBusiness(t, db, "open-row")
			createTestTable(t, db, business.ID, "Main", 4)
			configureReservationSettings(t, business.ID, nil)
			reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
			setReservationStatus(t, db, reservation.ID, status)

			updated, err := service.TransitionReservation(business.ID, reservation.ID, "cancel", ReservationTransitionInput{}, "host")
			require.NoError(t, err)
			assert.Equal(t, "cancelled", updated.Status)
		})
	}
}

// A late party the sweeper marked as a no-show is seated on its own booking,
// which must not keep the no-show details.
func TestReservationSeatingALateNoShowClearsTheNoShowDetails(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "late-no-show")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, nil)
	reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
	service.now = func() time.Time { return reservation.ReservationTime.Add(25 * time.Minute) }
	_, err := service.TransitionReservation(business.ID, reservation.ID, "no_show", ReservationTransitionInput{Reason: "late"}, "system")
	require.NoError(t, err)

	seated, err := service.TransitionReservation(business.ID, reservation.ID, "check_in", ReservationTransitionInput{}, "host")
	require.NoError(t, err)
	assert.Equal(t, "seated", seated.Status)
	assert.Nil(t, seated.CancelledAt)
	assert.Empty(t, seated.CancelledBy)
	assert.Empty(t, seated.CancellationReason)
}

// Promoting with a chosen table only depends on that table. The auto-assign
// search skips tables marked as not reservable for guests or in use, which
// staff may still pick by hand.
func TestReservationPromoteWaitlistOntoAChosenTable(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "promote-chosen")
	table := createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, nil)
	// At noon: a booking late in the evening would run past midnight.
	noon := time.Now().UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	service.now = func() time.Time { return noon }
	at := noon.Add(time.Hour)
	holder := bookForGuest(t, service, business.ID, at)
	waiting, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Waiting", CustomerPhone: "5550100301", CustomerEmail: "waiting@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339),
	}, "customer", true)
	require.NoError(t, err)
	require.Equal(t, "waitlist", waiting.Status)

	// While the slot is taken the choice is refused.
	_, err = service.TransitionReservation(business.ID, waiting.ID, "promote_waitlist", ReservationTransitionInput{TableID: &table.ID}, "host")
	require.Error(t, err)

	_, err = service.TransitionReservation(business.ID, holder.ID, "cancel", ReservationTransitionInput{}, "host")
	require.NoError(t, err)
	// The previous party still sits there: no automatic candidate, but the
	// host may knowingly pick the table.
	require.NoError(t, db.Create(&database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "PROMOTE-1",
		Status: database.BillStatusOpen, Items: "[]",
	}).Error)
	promoted, err := service.TransitionReservation(business.ID, waiting.ID, "promote_waitlist", ReservationTransitionInput{
		TableID: &table.ID, AllowOccupiedTableOverride: true,
	}, "host")
	require.NoError(t, err)
	assert.Equal(t, "confirmed", promoted.Status)
	require.NotNil(t, promoted.TableID)
	assert.Equal(t, table.ID, *promoted.TableID)
	assert.Nil(t, promoted.WaitlistPosition)
	assert.NotNil(t, promoted.ConfirmedAt)
}

func TestReservationPromoteOnlyFromTheWaitlist(t *testing.T) {
	for _, status := range []string{"cancelled", "no_show", "seated", "completed", "confirmed", "pending"} {
		for _, withTable := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s table=%v", status, withTable), func(t *testing.T) {
				db := setupHospitalityServiceTestDB(t)
				service := NewReservationService(db)
				business := createTestHospitalityBusiness(t, db, "promote-stale")
				createTestTable(t, db, business.ID, "Main", 4)
				other := createTestTable(t, db, business.ID, "Other", 4)
				configureReservationSettings(t, business.ID, nil)
				reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
				setReservationStatus(t, db, reservation.ID, status)
				var before, after database.TableReservation
				require.NoError(t, db.First(&before, reservation.ID).Error)
				history := reservationHistoryCount(t, db, reservation.ID)

				input := ReservationTransitionInput{}
				if withTable {
					input.TableID = &other.ID
				}
				_, err := service.TransitionReservation(business.ID, reservation.ID, "promote_waitlist", input, "host")
				require.ErrorIs(t, err, database.ErrReservationStatusConflict)

				require.NoError(t, db.First(&after, reservation.ID).Error)
				assert.Equal(t, before, after)
				assert.Equal(t, history, reservationHistoryCount(t, db, reservation.ID))
			})
		}
	}
}

// Choosing a table in the edit form is the same decision as the table buttons:
// the party is confirmed and the table is held.
func TestReservationEditGivingAWaitlistedPartyATableConfirmsIt(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "edit-promote")
	table := createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, nil)
	at := nextDayAt(20, 0)
	book := func(phone string) *database.TableReservation {
		t.Helper()
		created, err := service.CreateReservation(business.ID, CreateReservationInput{
			CustomerName: "Guest", CustomerPhone: phone, CustomerEmail: "guest@example.test",
			PartySize: 2, ReservationTime: at.Format(time.RFC3339),
		}, "customer", true)
		require.NoError(t, err)
		return created
	}
	holder := book("5550100300")
	waiting := book("5550100301")
	require.Equal(t, "waitlist", waiting.Status)
	notes := "Window"

	// Other edits leave the party waiting, and a taken table is refused.
	updated, _, err := service.UpdateReservation(business.ID, waiting.ID, UpdateReservationInput{Notes: &notes}, "host")
	require.NoError(t, err)
	assert.Equal(t, "waitlist", updated.Status)
	_, _, err = service.UpdateReservation(business.ID, waiting.ID, UpdateReservationInput{TableID: &table.ID}, "host")
	require.Error(t, err)

	_, err = service.TransitionReservation(business.ID, holder.ID, "cancel", ReservationTransitionInput{}, "host")
	require.NoError(t, err)
	partySize := 3
	updated, prior, err := service.UpdateReservation(business.ID, waiting.ID, UpdateReservationInput{
		TableID: &table.ID, PartySize: &partySize,
	}, "host")
	require.NoError(t, err)
	assert.Equal(t, "waitlist", prior.Status)
	assert.Equal(t, "confirmed", updated.Status)
	assert.Equal(t, 3, updated.PartySize)
	assert.Equal(t, "Window", updated.Notes)
	require.NotNil(t, updated.TableID)
	assert.Equal(t, table.ID, *updated.TableID)
	assert.NotNil(t, updated.ConfirmedAt)
	assert.NotNil(t, updated.AssignedAt)
	assert.Nil(t, updated.WaitlistPosition)

	assert.Equal(t, "waitlist", book("5550100302").Status, "the table is held")
}

// The guest was promised an answer by a deadline. Picking a table for the
// request is not an answer, so the request must still expire.
func TestReservationPendingRequestStillExpiresAfterATableIsAssigned(t *testing.T) {
	assign := map[string]func(s *ReservationService, businessID, id, tableID uint) error{
		"assign table": func(s *ReservationService, businessID, id, tableID uint) error {
			_, err := s.TransitionReservation(businessID, id, "assign_table", ReservationTransitionInput{TableID: &tableID}, "host")
			return err
		},
		"edit": func(s *ReservationService, businessID, id, _ uint) error {
			partySize := 3
			_, _, err := s.UpdateReservation(businessID, id, UpdateReservationInput{PartySize: &partySize}, "host")
			return err
		},
	}
	for name, run := range assign {
		t.Run(name, func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}))
			service := NewReservationService(db)
			business := createTestHospitalityBusiness(t, db, "pending-assign")
			table := createTestTable(t, db, business.ID, "Main", 4)
			settings := configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
				settings.ApprovalMode = database.ReservationApprovalManual
				settings.AutoAssignTables = false
			})
			reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0).AddDate(0, 0, 5))
			require.Equal(t, "pending", reservation.Status)
			settings.AutoAssignTables = true
			require.NoError(t, database.UpdateReservationSettings(settings))

			require.NoError(t, run(service, business.ID, reservation.ID, table.ID))
			var row database.TableReservation
			require.NoError(t, db.First(&row, reservation.ID).Error)
			require.Equal(t, "pending", row.Status)
			require.NotNil(t, row.TableID)

			require.NoError(t, db.Model(&row).UpdateColumn("created_at", time.Now().UTC().Add(-25*time.Hour)).Error)
			declined, err := NewReservationApprovalSweeper().ProcessExpiredApprovalRequests()
			require.NoError(t, err)
			assert.Equal(t, 1, declined)
		})
	}
}

func TestReservationConfirmStampsTheAssignedTable(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "pending-confirm")
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.ApprovalMode = database.ReservationApprovalManual
	})
	reservation := bookForGuest(t, service, business.ID, nextDayAt(20, 0))
	require.NotNil(t, reservation.TableID)
	require.Nil(t, reservation.AssignedAt)
	confirmed, err := service.TransitionReservation(business.ID, reservation.ID, "confirm", ReservationTransitionInput{}, "host")
	require.NoError(t, err)
	assert.NotNil(t, confirmed.AssignedAt)
}

func TestApprovalSweeperDeclinesInTheBookingLanguage(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}))
	provider := installCaptureEmailServer(t)
	business := createTestHospitalityBusiness(t, db, "decline-language")
	require.NoError(t, db.Model(business).Update("default_language", "es").Error)
	now := time.Now().UTC()
	for _, language := range []string{"en", "es"} {
		row := seedApprovalSweeperReservation(t, db, business.ID, "pending", now.AddDate(0, 0, 7), now.Add(-25*time.Hour))
		require.NoError(t, db.Model(row).UpdateColumns(map[string]any{
			"language": language, "customer_email": language + "@example.test",
		}).Error)
	}

	declined, err := NewReservationApprovalSweeper().ProcessExpiredApprovalRequests()
	require.NoError(t, err)
	require.Equal(t, 2, declined)
	require.Len(t, provider.sent, 2)
	for _, message := range provider.sent {
		spanish := strings.Contains(fmt.Sprint(message.To), "es@example.test")
		assert.Equal(t, spanish, strings.Contains(fmt.Sprintf("%+v", message), " de "+spanishMonths[now.AddDate(0, 0, 7).Month()-1]), "%v", message.To)
	}
}

// The date picker offers whole days, so the last one is bookable until it ends.
func TestReservationLastBookableDayIsBookableAllDay(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "last-day")
	require.NoError(t, db.Model(business).Update("timezone", "America/New_York").Error)
	createTestTable(t, db, business.ID, "Main", 4)
	configureReservationSettings(t, business.ID, nil)
	location, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	service.now = func() time.Time { return time.Date(2026, 6, 10, 14, 0, 0, 0, location) }
	lastDay := time.Date(2026, 7, 10, 0, 0, 0, 0, location)

	availability, err := service.GetPublicAvailability(publicBusinessForTest(t, business.ID), lastDay, 2)
	require.NoError(t, err)
	open := map[string]int{}
	for _, slot := range availability.AvailableSlots {
		open[slot.Time] = slot.AvailableTables
	}
	evening := lastDay.Add(20 * time.Hour)
	assert.Equal(t, 1, open[evening.UTC().Format(time.RFC3339)])
	assert.Equal(t, "confirmed", bookForGuest(t, service, business.ID, evening).Status)

	_, err = service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Too early", CustomerPhone: "5550100302", CustomerEmail: "early@example.test",
		PartySize: 2, ReservationTime: lastDay.AddDate(0, 0, 1).Format(time.RFC3339),
	}, "customer", true)
	assert.ErrorContains(t, err, "days in advance")
}

// A guest whose response got lost sends the same request again and must get
// the booking that was saved, not a second table.
func TestReservationGuestRetryReturnsTheSavedBooking(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "guest-retry")
	connectTelegramForReservationTests(t, db, business.ID)
	createTestTable(t, db, business.ID, "One", 4)
	createTestTable(t, db, business.ID, "Two", 4)
	configureReservationSettings(t, business.ID, nil)
	at := nextDayAt(20, 0)
	input := CreateReservationInput{
		CustomerName: "Guest", CustomerPhone: "5550100300", CustomerEmail: "guest@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339), SpecialRequests: "Window",
	}
	book := func(mutate func(*CreateReservationInput), isGuest bool) *database.TableReservation {
		t.Helper()
		next := input
		if mutate != nil {
			mutate(&next)
		}
		created, err := service.CreateReservation(business.ID, next, "customer", isGuest)
		require.NoError(t, err)
		return created
	}
	first := book(nil, true)
	retry := book(func(in *CreateReservationInput) { in.CustomerEmail = "Guest@Example.test " }, true)
	assert.Equal(t, first.ID, retry.ID)
	var deliveries int64
	require.NoError(t, db.Model(&database.PluginNotificationDelivery{}).
		Where("event_type = ?", PluginEventReservationCreated).Count(&deliveries).Error)
	assert.EqualValues(t, 1, deliveries)

	// Anything that is not the same request is its own booking. The code and
	// details of the first one must not go to somebody who only knows the email.
	for name, mutate := range map[string]func(*CreateReservationInput){
		"name":    func(in *CreateReservationInput) { in.CustomerName = "Other" },
		"phone":   func(in *CreateReservationInput) { in.CustomerPhone = "5550100399" },
		"party":   func(in *CreateReservationInput) { in.PartySize = 3 },
		"time":    func(in *CreateReservationInput) { in.ReservationTime = at.Add(-3 * time.Hour).Format(time.RFC3339) },
		"request": func(in *CreateReservationInput) { in.SpecialRequests = "High chair" },
	} {
		assert.NotEqual(t, first.ID, book(mutate, true).ID, name)
	}
	assert.NotEqual(t, first.ID, book(nil, false).ID, "staff may enter the same party twice")

	setReservationStatus(t, db, first.ID, "cancelled")
	assert.NotEqual(t, first.ID, book(nil, true).ID, "a cancelled booking is not handed back")
}

func TestReservationGuestRetryExpires(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "guest-retry-expiry")
	createTestTable(t, db, business.ID, "One", 4)
	createTestTable(t, db, business.ID, "Two", 4)
	configureReservationSettings(t, business.ID, nil)
	at := nextDayAt(20, 0)
	first := bookForGuest(t, service, business.ID, at)
	require.NoError(t, db.Model(first).UpdateColumn("created_at", time.Now().UTC().Add(-time.Hour)).Error)
	assert.NotEqual(t, first.ID, bookForGuest(t, service, business.ID, at).ID)
}

// BenchmarkGuestReservationCreateSQLite is the storefront booking write path.
func BenchmarkGuestReservationCreateSQLite(b *testing.B) {
	db := setupReminderProjectionDB(b, logger.Default.LogMode(logger.Silent))
	require.NoError(b, db.AutoMigrate(
		&database.Table{}, &database.BusinessOperatingHours{}, &database.BusinessOperatingException{},
		&database.ReservationStatusHistory{}, &database.Bill{}, &database.BusinessPlugin{}, &database.Plugin{},
	))
	business := &database.Business{BusinessId: "bench-create", OwnerAddress: "bench", Name: "Bench", Timezone: "UTC", IsActive: true}
	require.NoError(b, db.Create(business).Error)
	for day := 0; day < 7; day++ {
		require.NoError(b, db.Create(&database.BusinessOperatingHours{BusinessID: business.ID, DayOfWeek: day, OpenTime: "00:00", CloseTime: "00:00"}).Error)
	}
	for i := 0; i < 20; i++ {
		require.NoError(b, db.Create(&database.Table{BusinessID: business.ID, TableCode: fmt.Sprintf("B%d", i), Name: "B", Capacity: 4, IsActive: true, IsReservable: true}).Error)
	}
	require.NoError(b, db.Create(&database.ReservationSettings{
		BusinessID: business.ID, Enabled: true, MaxAdvanceDays: 30, MinPartySize: 1, MaxPartySize: 20,
		DefaultDuration: 90, SlotIntervalMinutes: 30, AutoAssignTables: true, AllowWaitlist: true,
		ApprovalMode: database.ReservationApprovalAuto, ExternalPartnerLinks: database.JSONRawMessage("[]"),
	}).Error)
	service := NewReservationService(db)
	input := CreateReservationInput{
		CustomerName: "Guest", CustomerPhone: "5550100300", CustomerEmail: "guest@example.test",
		PartySize: 2, ReservationTime: nextDayAt(20, 0).Format(time.RFC3339),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := service.CreateReservation(business.ID, input, "customer", true); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		require.NoError(b, db.Exec("DELETE FROM table_reservations").Error)
		b.StartTimer()
	}
}

// BenchmarkPublicAvailabilitySQLite is the storefront slot list for one day.
func BenchmarkPublicAvailabilitySQLite(b *testing.B) {
	db := setupReminderProjectionDB(b, logger.Default.LogMode(logger.Silent))
	require.NoError(b, db.AutoMigrate(
		&database.Table{}, &database.BusinessOperatingHours{}, &database.BusinessOperatingException{}, &database.Bill{},
	))
	business := &database.Business{BusinessId: "bench-slots", OwnerAddress: "bench", Name: "Bench", Timezone: "UTC", IsActive: true}
	require.NoError(b, db.Create(business).Error)
	for day := 0; day < 7; day++ {
		require.NoError(b, db.Create(&database.BusinessOperatingHours{BusinessID: business.ID, DayOfWeek: day, OpenTime: "00:00", CloseTime: "00:00"}).Error)
	}
	for i := 0; i < 20; i++ {
		require.NoError(b, db.Create(&database.Table{BusinessID: business.ID, TableCode: fmt.Sprintf("S%d", i), Name: "S", Capacity: 4, IsActive: true, IsReservable: true}).Error)
	}
	require.NoError(b, db.Create(&database.ReservationSettings{
		BusinessID: business.ID, Enabled: true, MaxAdvanceDays: 30, MinPartySize: 1, MaxPartySize: 20,
		DefaultDuration: 90, SlotIntervalMinutes: 30, AutoAssignTables: true, ExternalPartnerLinks: database.JSONRawMessage("[]"),
	}).Error)
	service := NewReservationService(db)
	at := nextDayAt(20, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := service.GetPublicAvailability(business, at, 2); err != nil {
			b.Fatal(err)
		}
	}
}

// With the covers limit reached there may be free tables, so "no table is
// available" sends the host looking for one that would not help.
func TestReservationWithoutRoomForCoversSaysSo(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	service := NewReservationService(db)
	business := createTestHospitalityBusiness(t, db, "covers-reason")
	createTestTable(t, db, business.ID, "Main", 4)
	createTestTable(t, db, business.ID, "Side", 4)
	configureReservationSettings(t, business.ID, func(settings *database.ReservationSettings) {
		settings.MaxCoversPerSlot = 2
	})
	noon := time.Now().UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	service.now = func() time.Time { return noon }
	at := noon.Add(15 * time.Minute)
	bookForGuest(t, service, business.ID, at)
	waiting, err := service.CreateReservation(business.ID, CreateReservationInput{
		CustomerName: "Waiting", CustomerPhone: "5550100301", CustomerEmail: "waiting@example.test",
		PartySize: 2, ReservationTime: at.Format(time.RFC3339),
	}, "customer", true)
	require.NoError(t, err)
	require.Equal(t, "waitlist", waiting.Status)

	covers := humanizeReservationReason("covers_limit")
	for _, action := range []string{"promote_waitlist", "assign_table", "confirm", "check_in"} {
		_, err = service.TransitionReservation(business.ID, waiting.ID, action, ReservationTransitionInput{}, "host")
		assert.EqualError(t, err, covers, action)
	}

	settings, err := database.GetReservationSettings(business.ID)
	require.NoError(t, err)
	settings.AllowWaitlist = false
	require.NoError(t, database.UpdateReservationSettings(settings))
	partySize := 3
	_, _, err = service.UpdateReservation(business.ID, waiting.ID, UpdateReservationInput{PartySize: &partySize}, "host")
	assert.EqualError(t, err, covers)

	// Without the limit it is the tables again.
	settings.MaxCoversPerSlot = 0
	require.NoError(t, database.UpdateReservationSettings(settings))
	require.NoError(t, db.Model(&database.Table{}).Where("business_id = ?", business.ID).Update("is_reservable", false).Error)
	_, err = service.TransitionReservation(business.ID, waiting.ID, "promote_waitlist", ReservationTransitionInput{}, "host")
	assert.EqualError(t, err, "no available table to promote waitlist reservation")
}
