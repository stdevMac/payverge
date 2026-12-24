package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// FIND-060: floor handlers must not return raw err.Error() text to clients.
func TestTableFloorHandlers_NoRawErrErrorOnFailures(t *testing.T) {
	src, err := os.ReadFile("table_floor_handlers.go")
	require.NoError(t, err)
	require.NotContains(t, string(src), `gin.H{"error": err.Error()}`,
		"table floor handlers must not return raw err.Error() to clients (FIND-060)")
}

// #704 four Liberar arms: kitchen, pending-approval, and settle must stay
// distinct 409 codes so the host toast is not one English settle string.
func TestRespondFloorError_FourClearArms(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name string
		err  error
		code string
		body string
	}{
		{
			name: "kitchen_tickets_live",
			err:  database.ErrFloorLiveKitchenTickets,
			code: "kitchen_tickets_live",
			body: "kitchen is still working this table",
		},
		{
			name: "orders_pending_approval",
			err:  database.ErrFloorPendingOrders,
			code: "orders_pending_approval",
			body: "waiting for approval",
		},
		{
			name: "settle_required",
			err:  database.ErrFloorSettleRequired,
			code: "settle_required",
			body: "Settle or void the open check",
		},
		{
			name: "merge_payment_in_progress",
			err:  database.ErrFloorMergePaymentOnItsWay,
			code: "merge_payment_in_progress",
			body: "paying this check with crypto right now",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			respondFloorError(c, tc.err)
			require.Equal(t, http.StatusConflict, w.Code)

			var payload map[string]string
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
			assert.Equal(t, tc.code, payload["code"])
			assert.Contains(t, payload["error"], tc.body)
			if tc.code == "orders_pending_approval" {
				assert.NotContains(t, payload["error"], "kitchen")
			}
			if tc.code == "kitchen_tickets_live" {
				assert.NotEqual(t, "settle_required", payload["code"])
			}
		})
	}
}

// seatTableFixture is an owner-run floor with one free table. seat() posts to
// the real handler and book() assigns a confirmed booking to the table.
type seatTableFixture struct {
	business *database.Business
	table    *database.Table
}

func newSeatTableFixture(t *testing.T) seatTableFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gormDB := setupStaffHandlerTestDB(t)
	require.NoError(t, gormDB.AutoMigrate(
		&database.Table{},
		&database.Bill{},
		&database.BillHistoryEvent{},
		&database.Order{},
		&database.TableReservation{},
		&database.ReservationStatusHistory{},
		&database.ReservationSettings{},
	))
	const owner = "0xOwnerSeatTable"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-seat-table")
	table := &database.Table{BusinessID: business.ID, Name: "T1", TableCode: "SEAT-T1", Capacity: 4, IsActive: true}
	require.NoError(t, database.GetDB().Create(table).Error)
	return seatTableFixture{business: business, table: table}
}

func (f seatTableFixture) book(t *testing.T, startsIn time.Duration) *database.TableReservation {
	t.Helper()
	tableID := f.table.ID
	reservation := &database.TableReservation{
		BusinessID: f.business.ID, TableID: &tableID, CustomerName: "Booked Guest", PartySize: 2,
		ReservationTime: time.Now().UTC().Add(startsIn), Duration: 90, Status: "confirmed", Source: "staff",
		ConfirmationCode: fmt.Sprintf("SEAT-%d", startsIn),
	}
	require.NoError(t, database.GetDB().Create(reservation).Error)
	return reservation
}

func (f seatTableFixture) seat(t *testing.T, body string) (int, map[string]interface{}) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("address", f.business.OwnerAddress)
	c.Params = gin.Params{
		{Key: "id", Value: fmt.Sprintf("%d", f.business.ID)},
		{Key: "tableId", Value: fmt.Sprintf("%d", f.table.ID)},
	}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	SeatTable(c)
	var payload map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload), w.Body.String())
	return w.Code, payload
}

func (f seatTableFixture) reload(t *testing.T, id uint) database.TableReservation {
	t.Helper()
	var reservation database.TableReservation
	require.NoError(t, database.GetDB().First(&reservation, id).Error)
	return reservation
}

func TestSeatTable_LaterBookingDoesNotBlockWalkIn(t *testing.T) {
	f := newSeatTableFixture(t)
	reservation := f.book(t, 5*time.Hour)

	code, body := f.seat(t, `{"party_size":3}`)
	require.Equal(t, http.StatusCreated, code, "%v", body)
	assert.Equal(t, "seat_walk_in", body["action"])

	after := f.reload(t, reservation.ID)
	assert.Equal(t, "confirmed", after.Status)
	assert.Nil(t, after.ClaimedAt)
}

func TestSeatTable_StaleBookingDoesNotCaptureWalkIn(t *testing.T) {
	f := newSeatTableFixture(t)
	reservation := f.book(t, -26*time.Hour)

	code, body := f.seat(t, `{}`)
	require.Equal(t, http.StatusCreated, code, "%v", body)
	assert.Equal(t, "seat_walk_in", body["action"])
	assert.Equal(t, "confirmed", f.reload(t, reservation.ID).Status)
}

func TestSeatTable_WalkInFlagSkipsBookingThatIsDue(t *testing.T) {
	f := newSeatTableFixture(t)
	reservation := f.book(t, 10*time.Minute)

	code, body := f.seat(t, `{"walk_in":true}`)
	require.Equal(t, http.StatusCreated, code, "%v", body)
	assert.Equal(t, "seat_walk_in", body["action"])
	assert.Equal(t, "confirmed", f.reload(t, reservation.ID).Status)
}

func TestSeatTable_DueBookingIsCheckedIn(t *testing.T) {
	f := newSeatTableFixture(t)
	reservation := f.book(t, 10*time.Minute)
	f.book(t, 5*time.Hour)

	code, body := f.seat(t, `{}`)
	require.Equal(t, http.StatusOK, code, "%v", body)
	assert.Equal(t, "seat_reservation", body["action"])
	assert.Equal(t, "seated", f.reload(t, reservation.ID).Status)
}

func TestSeatTable_RefusedEarlyBookingStaysUnclaimed(t *testing.T) {
	f := newSeatTableFixture(t)
	reservation := f.book(t, 5*time.Hour)

	code, body := f.seat(t, fmt.Sprintf(`{"reservation_id":%d}`, reservation.ID))
	require.Equal(t, http.StatusBadRequest, code, "%v", body)
	assert.Equal(t, "reservation_arrival_window", body["code"])
	assert.Nil(t, f.reload(t, reservation.ID).ClaimedAt, "a refused seat must not leave the booking claimed")

	code, body = f.seat(t, fmt.Sprintf(`{"reservation_id":%d,"walk_in":true}`, reservation.ID))
	require.Equal(t, http.StatusBadRequest, code, "%v", body)
	assert.Equal(t, "invalid_seat_request", body["code"])
}
