package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func TestTimeclockAnswersNotFoundForAShiftOfAnotherVenue(t *testing.T) {
	do, cleanup := newTimeclockTestServer(t)
	defer cleanup()
	mgrID, serverID := seedTimeclockHandlerBiz(t)

	w := do(tcTestActor{role: "server", staffID: serverID}, http.MethodPost, "/b/1/me/clock-in", map[string]any{"shift_id": 999})
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	w = do(tcTestActor{role: "manager", staffID: mgrID}, http.MethodPost, "/b/1/time-entries", map[string]any{
		"staff_id": serverID, "shift_id": 999, "clock_in_at": "2026-01-05T10:00:00Z", "clock_out_at": "2026-01-05T12:00:00Z",
	})
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func TestCoverageSwapAnswersNotFoundForAPersonOfAnotherVenue(t *testing.T) {
	do, cleanup := newCoverageTestServer(t, 5, "server", "staff")
	defer cleanup()
	staffID := uint(5)
	require.NoError(t, database.GetDB().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	require.NoError(t, database.GetDB().Create(&database.Shift{ID: 10, BusinessID: 1, ScheduleID: 1, PositionID: 9, StaffID: &staffID, Status: database.ShiftStatusFilled, CreatedByStaffID: 1}).Error)
	w := do(http.MethodPost, "/b/1/shifts/10/swap", map[string]any{"kind": "swap", "target": "specific", "target_staff_id": 999})
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}

func TestCreatePrinterRefusesAFallbackOfAnotherVenue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, venue := setupPrinterHandlerTestDB(t)
	_, other := setupPrinterHandlerTestDB(t)
	router := gin.New()
	router.POST("/businesses/:id/printers", NewPrinterHandlers(db).CreatePrinter)
	printer := func(businessID uint) database.Printer {
		p := database.Printer{BusinessID: businessID, Name: "Bar", Role: "bar", Transport: "browser", PaperWidthMM: 80, CodePage: "CP858", Enabled: true}
		require.NoError(t, db.Create(&p).Error)
		return p
	}
	for want, fallback := range map[int]database.Printer{http.StatusNotFound: printer(other.ID), http.StatusCreated: printer(venue.ID)} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, fmt.Sprintf("/businesses/%d/printers", venue.ID),
			strings.NewReader(fmt.Sprintf(`{"name":"Front","role":"bill","fallback_printer_id":%d}`, fallback.ID))))
		require.Equal(t, want, w.Code, w.Body.String())
	}
}

func TestCreateDeliveryOrderAnswersNotFoundForAnUnknownGuest(t *testing.T) {
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	bill := createTestBill(t, business.ID)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(fmt.Sprintf(
		`{"bill_id":%d,"customer_id":4242,"customer_name":"A","customer_phone":"555","delivery_address":{"street":"1 Main","city":"X","country":"US"}}`, bill.ID)))
	c.Set("token_type", "staff")

	NewDeliveryHandler(services.NewDeliveryService(database.GetDB(), nil)).CreateDeliveryOrder(c)

	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "customer is not connected to this business")
}
