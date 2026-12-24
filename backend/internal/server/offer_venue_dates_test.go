package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/reporting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Offer dates are calendar days in the venue's timezone: the offer runs from the
// first local instant of the start day to the last local instant of the end day.
func TestOfferDatesAreVenueCalendarDays(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, business := newParrillaOffersDB(t)

	send := func(method, start, end string, offerID uint) (int, database.Offer) {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		body := fmt.Sprintf(`{"name":"Fiestas","discount_type":"percentage","discount_value":10,"applicable_to":"all","start_date":%q,"end_date":%q}`, start, end)
		ctx.Request = httptest.NewRequest(method, "/offers", strings.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "offerId", Value: fmt.Sprint(offerID)}}
		if method == http.MethodPut {
			UpdateOffer(ctx)
		} else {
			CreateOffer(ctx)
		}
		var stored database.Offer
		if recorder.Code < 300 {
			var payload struct {
				ID uint `json:"id"`
			}
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &payload))
			require.NoError(t, db.First(&stored, payload.ID).Error)
		}
		return recorder.Code, stored
	}
	activeAt := func(zone string, y, m, d, hour, minute int) bool {
		t.Helper()
		at := time.Date(y, time.Month(m), d, hour, minute, 0, 0, database.ResolveLocation(zone))
		offers, err := database.GetActiveOffersByBusinessIDAt(business.ID, at.UTC(), zone)
		require.NoError(t, err)
		return len(offers) == 1
	}

	var offerID uint
	for i, zone := range []string{"America/Argentina/Buenos_Aires", "Asia/Tokyo", "UTC"} {
		require.NoError(t, db.Model(business).Update("timezone", zone).Error)
		method := http.MethodPut
		if i == 0 {
			method = http.MethodPost
		}
		code, stored := send(method, "2026-12-01", "2026-12-31", offerID)
		require.Less(t, code, 300, zone)
		offerID = stored.ID

		require.False(t, activeAt(zone, 2026, 11, 30, 23, 59), "%s: evening before the start day", zone)
		require.True(t, activeAt(zone, 2026, 12, 1, 0, 0), "%s: start of the first day", zone)
		require.True(t, activeAt(zone, 2026, 12, 31, 23, 59), "%s: last evening", zone)
		require.False(t, activeAt(zone, 2027, 1, 1, 0, 0), "%s: day after", zone)
	}

	// API clients that send exact instants keep them.
	_, stored := send(http.MethodPut, "2026-12-01T15:00:00Z", "2026-12-31T20:00:00Z", offerID)
	require.True(t, stored.StartDate.Equal(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)))
	require.True(t, stored.EndDate.Equal(time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)))

	code, _ := send(http.MethodPut, "2026-12-02", "2026-12-01", offerID)
	require.Equal(t, http.StatusBadRequest, code)
	code, _ = send(http.MethodPut, "2026-12-02", "2026-12-02", offerID)
	require.Less(t, code, 300, "a one-day offer")
}

// Santiago skips 00:00-01:00 on 2026-09-06.
func TestVenueDayStartWhenMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	start := reporting.DayStart(time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC), loc)
	require.Equal(t, "2026-09-06 01:00", start.Format("2006-01-02 15:04"))
}
