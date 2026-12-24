package health

import "testing"

func TestOverallHealthNeverHidesAWorseState(t *testing.T) {
	for _, tc := range []struct{ db, system, want string }{
		{"healthy", "healthy", "healthy"},
		{"healthy", "degraded", "degraded"},
		{"unhealthy", "healthy", "unhealthy"},
		{"unhealthy", "degraded", "unhealthy"},
	} {
		if got := overallHealth(HealthCheck{Status: tc.db}, HealthCheck{Status: tc.system}); got != tc.want {
			t.Errorf("db=%s system=%s: got %s, want %s", tc.db, tc.system, got, tc.want)
		}
	}
}
