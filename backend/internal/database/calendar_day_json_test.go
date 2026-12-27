package database

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// These columns name a calendar day as its UTC midnight. A server whose clock
// runs behind UTC read them in its own zone, so clients that take the date from
// the text saw the day before.
func TestCalendarDaysKeepTheirDateOnAServerBehindUTC(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, gdb.AutoMigrate(&PayrollRun{}, &Schedule{}, &ShiftNote{}, &ChecklistRun{}))
	// SQLite gives a time back in the zone it was written in, as Postgres does
	// with the zone of the server.
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC).In(time.FixedZone("BA", -3*3600))
	require.NoError(t, gdb.Create(&PayrollRun{BusinessID: 1, PeriodStart: day, PeriodEnd: day.AddDate(0, 0, 6)}).Error)
	require.NoError(t, gdb.Create(&Schedule{BusinessID: 1, WeekStart: day}).Error)
	require.NoError(t, gdb.Create(&ShiftNote{BusinessID: 1, ForDate: day}).Error)
	require.NoError(t, gdb.Create(&ChecklistRun{BusinessID: 1, ForDate: day}).Error)

	for name, tc := range map[string]struct {
		row  any
		want map[string]string
	}{
		"payroll run":   {&PayrollRun{}, map[string]string{"period_start": "2026-12-21T00:00:00Z", "period_end": "2026-12-27T00:00:00Z"}},
		"schedule":      {&Schedule{}, map[string]string{"week_start": "2026-12-21T00:00:00Z"}},
		"shift note":    {&ShiftNote{}, map[string]string{"for_date": "2026-12-21T00:00:00Z"}},
		"checklist run": {&ChecklistRun{}, map[string]string{"for_date": "2026-12-21T00:00:00Z"}},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, gdb.First(tc.row).Error)
			raw, err := json.Marshal(tc.row)
			require.NoError(t, err)
			var got map[string]any
			require.NoError(t, json.Unmarshal(raw, &got))
			for key, want := range tc.want {
				require.Equal(t, want, got[key], key)
			}
		})
	}
}

// The zone of the server is the one Postgres times are read in.
func TestPayrollDatesOnAServerBehindUTC_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gdb := startGenesisPostgres(t).DB
	local := time.Local
	time.Local = time.FixedZone("BA", -3*3600)
	t.Cleanup(func() { time.Local = local })
	run := PayrollRun{BusinessID: seedGenesisBusiness(t, gdb, "payroll-zone"), Status: PayrollRunStatusDraft,
		PeriodStart: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
	require.NoError(t, gdb.Create(&run).Error)
	var runs []PayrollRun
	require.NoError(t, gdb.Where("id = ?", run.ID).Find(&runs).Error)
	raw, err := json.Marshal(runs)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"period_start":"2026-12-21T00:00:00Z","period_end":"2026-12-27T00:00:00Z"`)
}
