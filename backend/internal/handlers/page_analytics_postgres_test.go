package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/analytics"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func pageAnalyticsRouter(db *database.DB) *gin.Engine {
	handler := NewPageAnalyticsHandler(analytics.NewPageAnalyticsService(db))
	router := gin.New()
	router.POST("/page-view", handler.TrackPageView)
	router.POST("/interaction", handler.TrackInteraction)
	router.POST("/conversion", handler.TrackConversion)
	router.GET("/summary", handler.GetAnalyticsSummary)
	return router
}

func postAnalytics(t testing.TB, router http.Handler, path string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

// SQLite ignores column lengths and keeps time zones, so both faults only show
// on the production schema.
func TestPageAnalyticsOnPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	database.SetTestDB(pg.DB)
	router := pageAnalyticsRouter(database.GetDBWrapper())

	t.Run("values longer than their columns are cut, not lost", func(t *testing.T) {
		long := strings.Repeat("é", 5000)
		w := postAnalytics(t, router, "/page-view", map[string]any{
			"session_id": "long-" + long, "page": "/" + long, "referrer": long, "user_agent": long,
			"country": long, "city": long, "device_type": long, "browser": long, "os": long, "locale": "ca-ES-valencia",
		})
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		w = postAnalytics(t, router, "/interaction", map[string]any{
			"session_id": long, "page": long, "event_type": long, "event_category": long, "event_label": long, "event_value": long,
		})
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		w = postAnalytics(t, router, "/conversion", map[string]any{
			"session_id": long, "conversion_type": long, "metadata": long,
		})
		require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	})

	t.Run("top pages show the reported time on the page", func(t *testing.T) {
		for path, body := range map[string]map[string]any{
			"/page-view":   {"session_id": "dwell", "page": "/dwell"},
			"/interaction": {"session_id": "dwell", "page": "/next", "event_type": "page_duration", "event_label": "/dwell", "event_value": `{"duration":90}`},
		} {
			w := postAnalytics(t, router, path, body)
			require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
		}
		junk := postAnalytics(t, router, "/interaction", map[string]any{"session_id": "dwell", "page": "/next", "event_type": "page_duration", "event_label": "/dwell", "event_value": "junk"})
		require.Equal(t, http.StatusCreated, junk.Code, junk.Body.String())
		today := time.Now().UTC().Truncate(24 * time.Hour)
		summary, err := analytics.NewPageAnalyticsService(database.GetDBWrapper()).GetAnalyticsSummary(today, today)
		require.NoError(t, err)
		for _, page := range summary.TopPages {
			if page.Page == "/dwell" {
				require.InDelta(t, 90, page.AverageDuration, 1e-6)
				return
			}
		}
		t.Fatal("/dwell is missing from the top pages")
	})

	// The server's own zone is covered by TestAnalyticsSummaryDefaultRangeIsUTC.
	// Do not swap time.Local here: each Track* call leaves a goroutine updating
	// the session summary, and its time.Now() races with the swap under -race.
	t.Run("times are stored in UTC", func(t *testing.T) {
		for path, extra := range map[string]map[string]any{
			"/page-view":   {"page": "/tz"},
			"/interaction": {"page": "/tz", "event_type": "click"},
			"/conversion":  {"conversion_type": "signup"},
		} {
			for session, sent := range map[string]string{"tz-server": "", "tz-client": "2026-12-01T23:30:00-03:00"} {
				body := map[string]any{"session_id": session}
				for key, value := range extra {
					body[key] = value
				}
				if sent != "" {
					body["timestamp"] = sent
				}
				w := postAnalytics(t, router, path, body)
				require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
			}
		}
		for _, table := range []string{"page_views", "user_interactions", "conversion_events"} {
			var skew float64
			require.NoError(t, pg.DB.Raw(`SELECT ABS(EXTRACT(EPOCH FROM ("timestamp" - (now() AT TIME ZONE 'UTC')))) FROM `+table+` WHERE session_id = 'tz-server'`).Scan(&skew).Error)
			require.Less(t, skew, 60.0, table)
			var client string
			require.NoError(t, pg.DB.Raw(`SELECT to_char("timestamp", 'YYYY-MM-DD HH24:MI') FROM `+table+` WHERE session_id = 'tz-client'`).Scan(&client).Error)
			require.Equal(t, "2026-12-02 02:30", client, table)
		}
	})
}

// The default summary range must use the stored zone, or a server west of UTC
// would leave the newest hours out.
func TestAnalyticsSummaryDefaultRangeIsUTC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.Equal(t, time.UTC, eventTimestamp(time.Time{}).Location())
	require.Equal(t, time.UTC, eventTimestamp(time.Now()).Location())
	start, end := defaultAnalyticsRange()
	require.Equal(t, time.UTC, start.Location())
	require.Equal(t, time.UTC, end.Location())
}

func BenchmarkTrackPageView(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	db := setupPageAnalyticsTestDB(b)
	router := pageAnalyticsRouter(db)
	b.ReportAllocs()
	for b.Loop() {
		w := postAnalytics(b, router, "/page-view", map[string]any{
			"session_id": "bench", "page": "/menu", "referrer": "https://example.com/", "locale": "es-AR",
		})
		if w.Code != http.StatusCreated {
			b.Fatal(w.Body.String())
		}
	}
}
