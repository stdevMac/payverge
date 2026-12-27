//go:build integration_postgres

package services

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func TestOverlappingDeliveryAndStaffChanges(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })

	business := &database.Business{BusinessId: "overlap-svc", OwnerAddress: "0x1", Name: "Overlap", IsActive: true}
	require.NoError(t, pg.DB.Create(business).Error)
	together := func(calls ...func() error) {
		errs := make([]error, len(calls))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, call := range calls {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; errs[i] = call() }()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
	}

	// The first save creates the row, so this also covers two first saves.
	delivery := NewDeliveryService(pg.DB, nil)
	prep, limit, note := 55, 7, "Ring twice"
	save := func(input UpdateDeliverySettingsInput) func() error {
		return func() error { _, err := delivery.UpdateDeliverySettingsDTO(business.ID, input); return err }
	}
	together(
		save(UpdateDeliverySettingsInput{EstimatedPrepTime: &prep}),
		save(UpdateDeliverySettingsInput{MaxConcurrentDeliveries: &limit}),
		save(UpdateDeliverySettingsInput{DeliveryInstructions: &note}),
	)
	settings, err := delivery.GetDeliverySettings(business.ID)
	require.NoError(t, err)
	require.Equal(t, prep, settings.EstimatedPrepTime)
	require.Equal(t, limit, settings.MaxConcurrentDeliveries)
	require.Equal(t, note, settings.DeliveryInstructions)

	// Zones changed, added and removed at once by windows that loaded [A, B].
	centro, norte := cityZoneInput("Centro", "Rosario", 1, true), cityZoneInput("Norte", "Cordoba", 2, true)
	loaded, err := delivery.UpdateDeliverySettingsDTO(business.ID, UpdateDeliverySettingsInput{Zones: &[]UpdateDeliveryZoneInput{centro, norte}})
	require.NoError(t, err)
	ids := map[string]uint{}
	for _, zone := range loaded.Zones {
		ids[zone.Name] = zone.ID
	}
	centro.ID, centro.DeliveryFee = deliveryTestPtr(int(ids["Centro"])), 7
	together(
		save(UpdateDeliverySettingsInput{Zones: &[]UpdateDeliveryZoneInput{centro}, RemovedZoneIDs: &[]uint{}}),
		save(UpdateDeliverySettingsInput{Zones: &[]UpdateDeliveryZoneInput{cityZoneInput("Sur", "Salta", 3, true)}, RemovedZoneIDs: &[]uint{}}),
		save(UpdateDeliverySettingsInput{RemovedZoneIDs: &[]uint{ids["Norte"]}}),
	)
	after, err := delivery.GetDeliverySettingsDTO(business.ID, false)
	require.NoError(t, err)
	fees := map[string]float64{}
	for _, zone := range after.Zones {
		fees[zone.Name] = zone.DeliveryFee
	}
	require.Equal(t, map[string]float64{"Centro": 7, "Sur": 0}, fees)

	// Page content saved by several editors at once.
	day := func(d int, open string) []database.BusinessOperatingHours {
		return []database.BusinessOperatingHours{{DayOfWeek: d, OpenTime: open, CloseTime: "22:00"}}
	}
	closure := func(d int) []database.BusinessOperatingException {
		return []database.BusinessOperatingException{{ExceptionDate: time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC), IsClosed: true}}
	}
	feature := func(title string) func() error {
		return func() error {
			_, err := database.ChangeBusinessSpecialFeatures(business.ID, []database.BusinessSpecialFeature{{Title: title, IsActive: true}}, nil)
			return err
		}
	}
	design := func(change func(*database.BusinessDesignSettings)) func() error {
		return func() error {
			return database.ChangeBusinessDesign(business.ID, func(d *database.BusinessDesignSettings) error { change(d); return nil })
		}
	}
	for range 2 { // the second round replaces what is there
		together(
			func() error { return database.ChangeBusinessOperatingHours(business.ID, day(1, "09:00"), nil) },
			func() error { return database.ChangeBusinessOperatingHours(business.ID, day(1, "09:00"), nil) },
			func() error { return database.ChangeBusinessOperatingHours(business.ID, day(2, "10:00"), nil) },
			func() error { return database.ChangeBusinessOperatingExceptions(business.ID, closure(1), nil) },
			func() error { return database.ChangeBusinessOperatingExceptions(business.ID, closure(1), nil) },
			func() error { return database.ChangeBusinessOperatingExceptions(business.ID, closure(2), nil) },
		)
	}
	together(feature("Wifi"), feature("Patio"),
		design(func(d *database.BusinessDesignSettings) { d.PrimaryColor = "#111111" }),
		design(func(d *database.BusinessDesignSettings) { d.ShowImages = false }),
	)
	hours, err := database.GetBusinessOperatingHours(business.ID)
	require.NoError(t, err)
	require.Len(t, hours, 2)
	closures, err := database.GetBusinessOperatingExceptions(business.ID)
	require.NoError(t, err)
	require.Len(t, closures, 2)
	features, err := database.GetBusinessSpecialFeatures(business.ID)
	require.NoError(t, err)
	require.Len(t, features, 2)
	require.Equal(t, 1, features[1].DisplayOrder)
	styled, err := database.GetBusinessByID(business.ID)
	require.NoError(t, err)
	require.Equal(t, "#111111", styled.DesignSettings.PrimaryColor)
	require.False(t, styled.DesignSettings.ShowImages)

	// A role change must not bring back somebody removed at the same moment.
	rbac := NewRBACService(database.GetDBWrapper())
	for range 5 {
		staff := &database.Staff{BusinessID: business.ID, Name: "Ana", Email: "ana@example.test", Role: database.StaffRoleServer, IsActive: true}
		require.NoError(t, pg.DB.Create(staff).Error)
		together(
			func() error { return rbac.DeactivateStaff(staff.ID, "owner", "left") },
			func() error { return rbac.ChangeStaffRole(staff.ID, database.StaffRoleKitchen, "owner", "moved") },
			func() error { return rbac.GrantCustomPermission(staff.ID, "print:bill", "owner", "") },
		)
		var saved database.Staff
		require.NoError(t, pg.DB.First(&saved, staff.ID).Error)
		require.False(t, saved.IsActive)
		require.Equal(t, database.StaffRoleKitchen, saved.Role)
		require.Contains(t, saved.CustomPermissions, "print:bill")
		require.NoError(t, pg.DB.Exec("DELETE FROM rbac_audit_logs; DELETE FROM staff_memberships").Error)
		require.NoError(t, pg.DB.Unscoped().Delete(&saved).Error)
	}
}
