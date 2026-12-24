package accounting

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEnumerateBusinessDays(t *testing.T) {
	santiago, err := time.LoadLocation("America/Santiago")
	require.NoError(t, err)
	at := func(month time.Month, day, hour int) time.Time {
		return time.Date(2026, month, day, hour, 0, 0, 0, santiago)
	}
	// 6 September 2026 starts at 01:00 in Chile.
	require.Equal(t, []string{"2026-09-04", "2026-09-05", "2026-09-06", "2026-09-07"},
		enumerateBusinessDays(at(9, 4, 0).UTC(), at(9, 8, 0).UTC(), santiago))
	require.Equal(t, []string{"2026-09-05"},
		enumerateBusinessDays(at(9, 5, 0).UTC(), at(9, 6, 1).UTC(), santiago))
	// Presets such as "year" end now, not at midnight.
	require.Equal(t, []string{"2026-01-01"}, enumerateBusinessDays(at(1, 1, 0), at(1, 1, 9), santiago))
	require.Equal(t, []string{"2026-01-01", "2026-01-02", "2026-01-03"},
		enumerateBusinessDays(at(1, 1, 0), at(1, 3, 9), santiago))
	require.Empty(t, enumerateBusinessDays(at(1, 1, 0), at(1, 1, 0), santiago))
}
