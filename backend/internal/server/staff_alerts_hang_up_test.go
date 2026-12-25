package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// goneClient is the request of a client that hung up after it was sent.
func goneClient(t *testing.T, body string, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = params
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(gone)
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func alertStatuses(t *testing.T, businessID uint, alertType database.OperationalAlertType) []database.OperationalAlertStatus {
	t.Helper()
	var statuses []database.OperationalAlertStatus
	require.NoError(t, database.GetDB().Model(&database.OperationalAlert{}).
		Where("business_id = ? AND alert_type = ?", businessID, alertType).Pluck("status", &statuses).Error)
	return statuses
}

// A guest who calls and pockets the phone still gets a waiter: the stored call
// must also ring.
func TestServiceCallRingsWhenThePhoneHangsUpDuringCommit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupServiceCallTestDB(t)
	business := createOwnedBusiness(t, "0xOwnerCallHangUp", "Call Hang Up")
	table := createServiceCallTable(t, business.ID, "T1", "CALLHANGUP")
	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "alert.created")
	defer cancel()

	phone, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "code", Value: table.TableCode}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"reason":"water"}`)).WithContext(phone)
	c.Request.Header.Set("Content-Type", "application/json")
	restore := testdb.HangUpDuringCommit(t, database.GetDB(), hangUp)
	CreateServiceCallByTableCode(c)
	restore()

	require.Error(t, phone.Err(), "the phone hung up")
	require.Len(t, alertStatuses(t, business.ID, database.OperationalAlertTypeServiceCall), 1)
	require.Len(t, stream, 1, "the stored call rings")
}

func TestCreateBillAlertWhenTheTabletHangsUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	business, counter, bundle := setupBusinessBillOrderabilityTest(t, database.InventoryAvailabilityModeManual)
	c, w := goneClient(t, fmt.Sprintf(
		`{"counter_id":%d,"items":[{"name":%q,"menu_item_id":"bundle:%d","quantity":1,"item_type":"bundle","bundle_id":%d}]}`,
		counter.ID, bundle.Name, bundle.ID, bundle.ID),
		gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}})
	c.Set("address", business.OwnerAddress)
	CreateBill(c)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Len(t, alertStatuses(t, business.ID, database.OperationalAlertTypeBillNew), 1)
}

// A booking raises its alert, and the answer of staff ends it, whether or not
// the client waits.
func TestReservationAlertsWhenTheClientHangsUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPublicBusinessHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createPublicBusinessRouteTestBusiness(t, "hang-up-booking", true, true)
	booking := database.TableReservation{
		BusinessID: business.ID, CustomerName: "Guest", PartySize: 2, Status: "pending",
		ReservationTime: time.Now().Add(48 * time.Hour), ConfirmationCode: "HANGUP",
	}
	require.NoError(t, db.Create(&booking).Error)

	c, _ := goneClient(t, "", nil)
	createReservationOperationalAlert(c, &booking)
	require.Equal(t, []database.OperationalAlertStatus{database.OperationalAlertStatusOpen},
		alertStatuses(t, business.ID, database.OperationalAlertTypeReservationApproval))

	for _, status := range []string{"confirmed", "cancelled"} {
		require.NoError(t, db.Model(&database.OperationalAlert{}).Where("business_id = ?", business.ID).
			Update("status", database.OperationalAlertStatusOpen).Error)
		booking.Status = status
		c, _ := goneClient(t, "", nil)
		resolveReservationOperationalAlert(c, &booking)
		require.Equal(t, []database.OperationalAlertStatus{database.OperationalAlertStatusResolved},
			alertStatuses(t, business.ID, database.OperationalAlertTypeReservationApproval), status)
	}
}

// Cancelling ends the alert that asked staff to approve the order.
func TestGuestCancelOrderEndsTheAlertWhenThePhoneHangsUp(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupCancelTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createOwnedBusiness(t, "0xOwnerCancelHangUp", "Cancel Hang Up")
	table := &database.Table{BusinessID: business.ID, Name: "T1", TableCode: "cancel-hang-up", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := createCancelTestBill(t, business.ID, table.ID)
	order := createCancelTestOrder(t, business.ID, bill.ID, database.OrderStatusPending)
	require.NoError(t, db.Create(&database.OperationalAlert{
		BusinessID: business.ID, AlertType: database.OperationalAlertTypeOrderNew,
		ResourceType: database.OperationalAlertResourceTypeOrder, ResourceID: int64(order.ID),
		Status: database.OperationalAlertStatusOpen, LastEventAt: time.Now(),
	}).Error)

	c, w := goneClient(t, `{"reason":"changed my mind"}`, gin.Params{
		{Key: "code", Value: table.TableCode}, {Key: "orderId", Value: fmt.Sprint(order.ID)},
	})
	GuestCancelOrder(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []database.OperationalAlertStatus{database.OperationalAlertStatusResolved},
		alertStatuses(t, business.ID, database.OperationalAlertTypeOrderNew))
}
