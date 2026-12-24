package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
)

type reservationFlowFixture struct {
	t        *testing.T
	business *database.Business
	settings *database.ReservationSettings
	slot     time.Time
	mails    []string
}

func newReservationFlowFixture(t *testing.T) *reservationFlowFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := setupStaffHandlerTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&database.Table{}, &database.TableReservation{}, &database.ReservationSettings{},
		&database.ReservationStatusHistory{}, &database.BusinessOperatingHours{}, &database.Bill{},
		&database.OperationalAlert{},
	))
	f := &reservationFlowFixture{t: t, business: createBusinessHandlerTestBusiness(t, "0xOwnerFlow", "biz-reservation-flow")}
	for day := 0; day < 7; day++ {
		require.NoError(t, db.Create(&database.BusinessOperatingHours{
			BusinessID: f.business.ID, DayOfWeek: day, OpenTime: "00:00", CloseTime: "00:00",
		}).Error)
	}
	require.NoError(t, db.Create(&database.Table{
		BusinessID: f.business.ID, TableCode: "T1", Name: "T1", Capacity: 4, IsActive: true, IsReservable: true,
	}).Error)
	f.settings = &database.ReservationSettings{
		BusinessID: f.business.ID, Enabled: true, MaxAdvanceDays: 30, MinPartySize: 1, MaxPartySize: 20,
		DefaultDuration: 90, SlotIntervalMinutes: 30, AutoAssignTables: true, AllowWaitlist: true,
		ApprovalMode: database.ReservationApprovalAuto, SendConfirmationEmail: true,
		ExternalPartnerLinks: database.JSONRawMessage("[]"),
	}
	require.NoError(t, db.Create(f.settings).Error)
	day := time.Now().UTC().AddDate(0, 0, 2)
	f.slot = time.Date(day.Year(), day.Month(), day.Day(), 15, 0, 0, 0, time.UTC)

	original := reservationApprovalEmailHook
	reservationApprovalEmailHook = func(kind string, _ *database.TableReservation, _ *database.Business) {
		f.mails = append(f.mails, kind)
	}
	t.Cleanup(func() { reservationApprovalEmailHook = original })
	return f
}

func (f *reservationFlowFixture) call(handler gin.HandlerFunc, params gin.Params, body map[string]any) (int, map[string]any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(f.t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = append(gin.Params{{Key: "id", Value: fmt.Sprint(f.business.ID)}}, params...)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	handler(c)
	response := map[string]any{}
	require.NoError(f.t, json.Unmarshal(w.Body.Bytes(), &response), w.Body.String())
	return w.Code, response
}

func (f *reservationFlowFixture) create(overrides map[string]any) (int, map[string]any) {
	f.t.Helper()
	body := map[string]any{
		"customer_name": "Phone Guest", "customer_phone": "5550100400", "customer_email": "guest@example.com",
		"party_size": 2, "reservation_time": f.slot.Format(time.RFC3339), "source": "staff",
	}
	for key, value := range overrides {
		body[key] = value
	}
	return f.call(CreateReservation, nil, body)
}

func (f *reservationFlowFixture) mutate(handler gin.HandlerFunc, id uint, body map[string]any) (int, map[string]any) {
	f.t.Helper()
	params := gin.Params{{Key: "reservationId", Value: fmt.Sprint(id)}}
	code, response := f.call(ClaimReservation, params, map[string]any{})
	require.Equal(f.t, http.StatusOK, code, response)
	return f.call(handler, params, body)
}

func TestStaffBookingEmailsTheGuest(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     map[string]any
		disabled bool
		want     []string
	}{
		{name: "confirmed", want: []string{"confirmed"}},
		{name: "no table fits", body: map[string]any{"party_size": 10}, want: []string{"waitlist"}},
		{name: "setting off", disabled: true},
		{name: "no address", body: map[string]any{"customer_email": ""}},
		{name: "unusable address", body: map[string]any{"customer_email": "guest@nowhere"}},
		{name: "party already here", body: map[string]any{
			"reservation_time": time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReservationFlowFixture(t)
			if tc.disabled {
				require.NoError(t, database.GetDB().Model(f.settings).Update("send_confirmation_email", false).Error)
			}
			code, response := f.create(tc.body)
			require.Equal(t, http.StatusCreated, code, response)
			assert.Equal(t, tc.want, f.mails)
		})
	}
}

func TestReservationEditIntoTheWaitlistTellsTheGuest(t *testing.T) {
	f := newReservationFlowFixture(t)
	require.NoError(t, database.GetDB().Model(f.settings).Update("auto_assign_tables", false).Error)
	_, created := f.create(nil)
	require.Equal(t, "confirmed", created["status"])
	require.Nil(t, created["table_id"])
	f.mails = nil

	code, updated := f.mutate(UpdateReservation, uint(created["id"].(float64)), map[string]any{"party_size": 10})
	require.Equal(t, http.StatusOK, code, updated)
	require.Equal(t, "waitlist", updated["status"])
	assert.Equal(t, []string{"waitlist"}, f.mails)
}

func TestReservationEditGivingAWaitlistedPartyATableEmailsTheGuest(t *testing.T) {
	for _, tc := range []struct {
		name     string
		disabled bool
		want     []string
	}{
		{name: "setting on", want: []string{"confirmed"}},
		{name: "setting off", disabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReservationFlowFixture(t)
			_, holder := f.create(nil)
			_, waiting := f.create(map[string]any{"customer_phone": "5550100499"})
			require.Equal(t, "waitlist", waiting["status"])
			code, response := f.mutate(CancelReservation, uint(holder["id"].(float64)), map[string]any{})
			require.Equal(t, http.StatusOK, code, response)
			if tc.disabled {
				require.NoError(t, database.GetDB().Model(f.settings).Update("send_confirmation_email", false).Error)
			}
			f.mails = nil

			code, updated := f.mutate(UpdateReservation, uint(waiting["id"].(float64)), map[string]any{"table_id": holder["table_id"]})
			require.Equal(t, http.StatusOK, code, updated)
			assert.Equal(t, "confirmed", updated["status"])
			assert.Equal(t, tc.want, f.mails)
		})
	}
}

// The host's screen may still show a waitlist place the guest already gave up.
func TestReservationPromoteAfterTheGuestCancelledSendsNothing(t *testing.T) {
	f := newReservationFlowFixture(t)
	_, holder := f.create(nil)
	_, waiting := f.create(map[string]any{"customer_phone": "5550100499"})
	require.Equal(t, "waitlist", waiting["status"])
	id := uint(waiting["id"].(float64))
	for _, cancelled := range []uint{id, uint(holder["id"].(float64))} {
		require.NoError(t, database.GetDB().Model(&database.TableReservation{}).Where("id = ?", cancelled).Update("status", "cancelled").Error)
	}
	f.mails = nil

	code, response := f.mutate(PromoteWaitlistReservation, id, map[string]any{"table_id": holder["table_id"]})
	assert.Equal(t, http.StatusConflict, code)
	assert.Equal(t, "reservation_status_conflict", response["code"])
	assert.Empty(t, f.mails)
	var row database.TableReservation
	require.NoError(t, database.GetDB().First(&row, id).Error)
	assert.Equal(t, "cancelled", row.Status)
}

func TestReservationRepeatedCancelAndNoShowChangeNothing(t *testing.T) {
	for i, tc := range []struct {
		status  string
		handler gin.HandlerFunc
		code    int
	}{
		{"cancelled", CancelReservation, http.StatusOK},
		{"no_show", MarkReservationNoShow, http.StatusOK},
		{"completed", CancelReservation, http.StatusBadRequest},
		{"completed", MarkReservationNoShow, http.StatusBadRequest},
	} {
		t.Run(fmt.Sprintf("%d %s", i, tc.status), func(t *testing.T) {
			f := newReservationFlowFixture(t)
			_, created := f.create(nil)
			id := uint(created["id"].(float64))
			require.NoError(t, database.GetDB().Model(&database.TableReservation{}).Where("id = ?", id).Updates(map[string]any{
				"status": tc.status, "reservation_time": time.Now().UTC().Add(-time.Hour),
			}).Error)

			code, response := f.mutate(tc.handler, id, map[string]any{})
			assert.Equal(t, tc.code, code, response)
			var row database.TableReservation
			require.NoError(t, database.GetDB().First(&row, id).Error)
			assert.Equal(t, tc.status, row.Status)
			assert.Nil(t, row.CancelledAt)
			var history int64
			require.NoError(t, database.GetDB().Model(&database.ReservationStatusHistory{}).Where("reservation_id = ?", id).Count(&history).Error)
			assert.EqualValues(t, 1, history)
		})
	}
}

func TestCancelEmailOnlyForBookingsTheGuestStillHolds(t *testing.T) {
	cancelled := &database.TableReservation{Status: "cancelled", CustomerEmail: "g@example.com"}
	assert.Equal(t, "cancelled", approvalOutcomeEmailKind("confirmed", cancelled))
	assert.Equal(t, "cancelled", approvalOutcomeEmailKind("waitlist", cancelled))
	for _, previous := range []string{"seated", "completed", "no_show", "cancelled"} {
		assert.Empty(t, approvalOutcomeEmailKind(previous, cancelled), previous)
	}
}

// The waitlist email must render without promising a table or a deadline.
func TestWaitlistEmailRenders(t *testing.T) {
	provider := &reservationFlowMailbox{sent: make(chan emails.EmailMessage, 1)}
	previous := emails.EmailServerInstance
	t.Cleanup(func() { emails.EmailServerInstance = previous })
	_, err := emails.NewEmailServer(provider, "noreply@example.com", "updates@example.com", reservationEmailTemplatesRoot(t))
	require.NoError(t, err)

	sendReservationApprovalOutcomeEmail("waitlist", &database.TableReservation{
		CustomerEmail: "g@example.com", Status: "waitlist", PartySize: 10, ReservationTime: time.Now().Add(48 * time.Hour),
	}, &database.Business{Name: "Bistro"})
	select {
	case message := <-provider.sent:
		assert.Contains(t, fmt.Sprintf("%+v", message), "Reservation request received")
	case <-time.After(5 * time.Second):
		t.Fatal("no email sent")
	}
}

type reservationFlowMailbox struct{ sent chan emails.EmailMessage }

func (m *reservationFlowMailbox) Send(_ context.Context, message emails.EmailMessage) error {
	m.sent <- message
	return nil
}

// A guest who sends the same booking twice gets one booking and the venue one
// alert.
func TestPublicReservationRetryIsAnnouncedOnce(t *testing.T) {
	f := newReservationFlowFixture(t)
	require.NoError(t, database.GetDB().Model(f.settings).Update("approval_mode", database.ReservationApprovalManual).Error)
	require.NoError(t, database.GetDB().Model(f.business).Updates(map[string]any{
		"custom_url": "flow-venue", "business_page_enabled": true,
	}).Error)
	book := func() map[string]any {
		code, response := f.call(CreatePublicReservation, gin.Params{{Key: "customUrl", Value: "flow-venue"}}, map[string]any{
			"customer_name": "Guest", "customer_phone": "5550100401", "customer_email": "guest@example.com",
			"party_size": 2, "reservation_time": f.slot.Format(time.RFC3339),
		})
		require.Equal(t, http.StatusCreated, code, response)
		return response
	}
	first, second := book(), book()
	assert.Equal(t, first["id"], second["id"])
	assert.Equal(t, first["confirmation_code"], second["confirmation_code"])
	assert.NotEmpty(t, second["approval_deadline"])
	var bookings int64
	require.NoError(t, database.GetDB().Model(&database.TableReservation{}).Count(&bookings).Error)
	assert.EqualValues(t, 1, bookings)
}
