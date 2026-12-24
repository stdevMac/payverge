//go:build integration_postgres

package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// Orders reference their zone and driver through foreign keys without an ON
// DELETE action, which SQLite does not enforce in the unit tests.
func TestDeliverySettingsAndDriverRemoval_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })

	business := &database.Business{
		BusinessId: "delivery-removal-pg", Name: "Removal",
		OwnerAddress:   "0x1111111111111111111111111111111111111111",
		SettlementAddr: "0x2222222222222222222222222222222222222222",
		TippingAddr:    "0x3333333333333333333333333333333333333333",
		Timezone:       "UTC", IsActive: true, BusinessPageEnabled: true,
	}
	require.NoError(t, pg.DB.Create(business).Error)
	svc := NewDeliveryService(pg.DB, nil)

	// First save: false and 0 are stored as sent, and the draft zone stays off.
	dto, err := svc.UpdateDeliverySettingsDTO(business.ID, UpdateDeliverySettingsInput{
		DeliveryEnabled:             deliveryTestPtr(true),
		InHouseDeliveryEnabled:      deliveryTestPtr(true),
		DeliveryHoursSameAsBusiness: deliveryTestPtr(false),
		DeliveryStartTime:           deliveryTestPtr("18:00"),
		DeliveryEndTime:             deliveryTestPtr("22:00"),
		MaxConcurrentDeliveries:     deliveryTestPtr(0),
		Zones: &[]UpdateDeliveryZoneInput{
			cityZoneInput("Centro", "Rosario", 1, true),
			cityZoneInput("Draft", "Cordoba", 2, false),
		},
	})
	require.NoError(t, err)
	require.False(t, dto.DeliveryHoursSameAsBusiness)
	require.Zero(t, dto.MaxConcurrentDeliveries)
	require.Len(t, dto.Zones, 2)
	var zoneID uint
	for _, zone := range dto.Zones {
		require.Equal(t, zone.Name == "Centro", zone.IsActive, zone.Name)
		if zone.Name == "Centro" {
			zoneID = zone.ID
		}
	}

	driver := database.DeliveryDriver{BusinessID: business.ID, Name: "Past", Phone: "1", IsAvailable: true, IsActive: true}
	require.NoError(t, svc.CreateDriver(&driver))
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "REMOVAL-1", Status: database.BillStatusPaid}
	require.NoError(t, pg.DB.Omit("table_id").Create(bill).Error)
	order := database.DeliveryOrder{BusinessID: business.ID, BillID: bill.ID, ZoneID: &zoneID, DriverID: &driver.ID,
		DeliveryNumber: "DEL-REMOVAL-1", Status: database.DeliveryStatusDelivered}
	require.NoError(t, pg.DB.Create(&order).Error)

	dto, err = svc.UpdateDeliverySettingsDTO(business.ID, UpdateDeliverySettingsInput{
		InHouseDeliveryEnabled: deliveryTestPtr(false),
		Zones:                  &[]UpdateDeliveryZoneInput{},
	})
	require.NoError(t, err)
	require.Empty(t, dto.Zones)

	require.NoError(t, svc.DeleteDriverByBusiness(business.ID, driver.ID))
	roster, err := svc.GetBusinessDrivers(business.ID)
	require.NoError(t, err)
	require.Empty(t, roster)

	var stored database.DeliveryOrder
	require.NoError(t, pg.DB.First(&stored, order.ID).Error)
	require.Nil(t, stored.ZoneID)
	require.NotNil(t, stored.DriverID)
}
