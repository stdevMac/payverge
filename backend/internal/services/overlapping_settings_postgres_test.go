//go:build integration_postgres

package services

import (
	"context"
	"sync"
	"testing"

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
