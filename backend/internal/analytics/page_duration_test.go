package analytics

import (
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/models"

	"github.com/stretchr/testify/require"
)

// page_duration is emitted by the frontend as an interaction event
// (event_type=page_duration, event_value={"duration":N}). It must roll into
// session_summaries.total_duration so AverageSessionTime is not structurally
// zero platform-wide.
func TestPageDurationRollsIntoSessionAverage(t *testing.T) {
	db := setupSessionSummaryTestDB(t, nil)
	s := NewPageAnalyticsService(db)

	base := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	// Seed a session via page view with zero duration (page-view rows never
	// carried dwell time — the duration travels on the interaction event).
	require.NoError(t, s.updateSessionSummary(mkPageView("sess-dur", "/pricing", base, 0, "desktop", "US")))

	ix := &models.UserInteraction{
		SessionID:     "sess-dur",
		Page:          "/pricing",
		EventType:     "page_duration",
		EventCategory: "engagement",
		EventLabel:    "/pricing",
		EventValue:    `{"duration": 45}`,
		Timestamp:     base.Add(45 * time.Second),
	}
	require.NoError(t, s.applyPageDurationFromInteraction(ix))

	// Second page dwell
	ix2 := &models.UserInteraction{
		SessionID:     "sess-dur",
		Page:          "/features",
		EventType:     "page_duration",
		EventCategory: "engagement",
		EventLabel:    "/features",
		EventValue:    `{"duration": 30}`,
		Timestamp:     base.Add(90 * time.Second),
	}
	require.NoError(t, s.applyPageDurationFromInteraction(ix2))

	var totalDuration int
	require.NoError(t, db.GetGorm().Raw(
		`SELECT total_duration FROM session_summaries WHERE session_id = ?`, "sess-dur",
	).Scan(&totalDuration).Error)
	require.Equal(t, 75, totalDuration, "page_duration events must accumulate on session total_duration")

	// Platform average session time must be non-zero once sessions have dwell.
	summary, err := s.GetAnalyticsSummary(base.Add(-time.Hour), base.Add(time.Hour))
	require.NoError(t, err)
	require.Greater(t, summary.AverageSessionTime, 0.0,
		"AverageSessionTime must roll up page_duration into a non-zero average")
	require.InDelta(t, 75.0, summary.AverageSessionTime, 1e-6)
}

func TestPageDurationIgnoresNonDurationEvents(t *testing.T) {
	db := setupSessionSummaryTestDB(t, nil)
	s := NewPageAnalyticsService(db)
	base := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	require.NoError(t, s.updateSessionSummary(mkPageView("sess-click", "/home", base, 0, "desktop", "US")))

	ix := &models.UserInteraction{
		SessionID:  "sess-click",
		Page:       "/home",
		EventType:  "click",
		EventValue: `{"duration": 99}`,
		Timestamp:  base,
	}
	require.NoError(t, s.applyPageDurationFromInteraction(ix))

	var totalDuration int
	require.NoError(t, db.GetGorm().Raw(
		`SELECT total_duration FROM session_summaries WHERE session_id = ?`, "sess-click",
	).Scan(&totalDuration).Error)
	require.Equal(t, 0, totalDuration)
}

// Top Pages shows the time reported for each page, whatever page the visitor had
// moved on to when the event was sent.
func TestTopPagesAverageTimeComesFromPageDurationEvents(t *testing.T) {
	db := setupSessionSummaryTestDB(t, nil)
	s := NewPageAnalyticsService(db)
	at := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	for _, page := range []string{"/dashboard", "/dashboard", "/b/demo"} {
		require.NoError(t, db.GetGorm().Exec(`INSERT INTO page_views (session_id, page, timestamp, duration) VALUES ('s', ?, ?, 0)`, page, at).Error)
	}
	for _, e := range []struct {
		kind, value string
		at          time.Time
	}{
		{"page_duration", `{"duration":45}`, at},
		{"page_duration", `{"duration": 75}`, at},
		{"page_duration", `not json`, at},
		{"page_duration", `{"duration":-5}`, at},
		{"click", `{"duration":999}`, at},
		{"page_duration", `{"duration":999}`, at.AddDate(0, 0, -2)},
	} {
		require.NoError(t, db.GetGorm().Exec(`INSERT INTO user_interactions (session_id, page, event_type, event_label, event_value, timestamp) VALUES ('s', '/b/demo', ?, '/dashboard', ?, ?)`, e.kind, e.value, e.at).Error)
	}

	pages := s.getTopPages(at.Add(-time.Hour), at.Add(time.Hour))
	require.Len(t, pages, 2)
	require.Equal(t, "/dashboard", pages[0].Page)
	require.InDelta(t, 60, pages[0].AverageDuration, 1e-6)
	require.Zero(t, pages[1].AverageDuration, "no time was reported for this page")
}
