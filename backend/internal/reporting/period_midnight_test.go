package reporting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Chile skips 00:00-01:00 on 6 September 2026.
func TestWindowsWhenMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	at := func(day, hour int) time.Time { return time.Date(2026, 9, day, hour, 0, 0, 0, loc) }
	evening := func(day int) time.Time { return at(day, 20) }

	for _, tc := range []struct {
		period     string
		now        time.Time
		start, end time.Time
	}{
		{"today", evening(5), at(5, 0), at(6, 1)},
		{"today", evening(6), at(6, 1), at(7, 0)},
		{"yesterday", evening(6), at(5, 0), at(6, 1)},
		{"yesterday", evening(7), at(6, 1), at(7, 0)},
		{"7d", evening(12), at(6, 1), evening(12)},
	} {
		w, err := ResolveWindowAt(tc.period, nil, nil, loc, tc.now)
		require.NoError(t, err)
		require.True(t, w.Start.Equal(tc.start), "%s on %s starts %s", tc.period, tc.now, w.Start.In(loc))
		require.True(t, w.End.Equal(tc.end), "%s on %s ends %s", tc.period, tc.now, w.End.In(loc))
	}

	today, err := ResolveWindowAt("today", nil, nil, loc, evening(7))
	require.NoError(t, err)
	prior := PriorWindow(today)
	require.True(t, prior.Start.Equal(at(6, 1)), "%s", prior.Start.In(loc))
	require.True(t, prior.End.Equal(at(7, 0)), "%s", prior.End.In(loc))

	day, err := ParseDay("2026-09-06", loc)
	require.NoError(t, err)
	require.True(t, day.Equal(at(6, 1)))
	require.True(t, AddDays(at(5, 0), 1).Equal(at(6, 1)))
}

// A service day that starts at 04:00 keeps doing so around the change.
func TestServiceDayWhenMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	w, err := ResolveWindowAt("today", nil, nil, loc, time.Date(2026, 9, 6, 2, 0, 0, 0, loc), 240)
	require.NoError(t, err)
	require.True(t, w.Start.Equal(time.Date(2026, 9, 5, 4, 0, 0, 0, loc)), "%s", w.Start.In(loc))
	require.True(t, w.End.Equal(time.Date(2026, 9, 6, 4, 0, 0, 0, loc)), "%s", w.End.In(loc))
}
