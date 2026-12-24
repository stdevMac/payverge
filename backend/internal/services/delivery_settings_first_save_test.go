package services

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func deliveryTestPtr[T any](v T) *T { return &v }

func cityZoneInput(name, city string, priority int, active bool) UpdateDeliveryZoneInput {
	return UpdateDeliveryZoneInput{
		Name: name, EstimatedTime: 20, Priority: priority, IsActive: active,
		Boundaries: json.RawMessage(`{"cities":["` + city + `"]}`),
	}
}

// The first save creates the row. "Not the business hours" and "no limit" are
// zero values and must be stored as sent.
func TestDeliverySettingsFirstSaveKeepsCustomHoursAndNoLimit(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	dto, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		DeliveryEnabled:             deliveryTestPtr(true),
		DeliveryHoursSameAsBusiness: deliveryTestPtr(false),
		DeliveryStartTime:           deliveryTestPtr("18:00"),
		DeliveryEndTime:             deliveryTestPtr("22:00"),
		MaxConcurrentDeliveries:     deliveryTestPtr(0),
	})
	require.NoError(t, err)
	require.False(t, dto.DeliveryHoursSameAsBusiness)
	require.Equal(t, "18:00", dto.DeliveryStartTime)
	require.Zero(t, dto.MaxConcurrentDeliveries)
}

func TestDeliverySettingsFirstSaveWithoutHoursUsesBusinessHours(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	dto, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		DeliveryEnabled: deliveryTestPtr(true),
	})
	require.NoError(t, err)
	require.True(t, dto.DeliveryHoursSameAsBusiness)
}

func TestNewInactiveDeliveryZoneStaysInactive(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	dto, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		DeliveryEnabled:             deliveryTestPtr(true),
		InHouseDeliveryEnabled:      deliveryTestPtr(true),
		DeliveryHoursSameAsBusiness: deliveryTestPtr(false),
		DeliveryStartTime:           deliveryTestPtr("00:00"),
		DeliveryEndTime:             deliveryTestPtr("00:00"),
		Zones: &[]UpdateDeliveryZoneInput{
			cityZoneInput("Live", "Rosario", 1, true),
			// Same priority on purpose: only two active zones may not share one.
			cityZoneInput("Draft", "Cordoba", 1, false),
		},
	})
	require.NoError(t, err)
	active := map[string]bool{}
	for _, zone := range dto.Zones {
		active[zone.Name] = zone.IsActive
	}
	require.Equal(t, map[string]bool{"Live": true, "Draft": false}, active)

	quote, err := svc.QuoteDelivery(businessID, DeliveryQuoteRequest{
		OrderSubtotal:   50,
		DeliveryAddress: database.DeliveryAddress{Street: "Calle 123", City: "Cordoba"},
	})
	require.NoError(t, err)
	require.False(t, quote.Eligible)
	require.Equal(t, "zone_unavailable", quote.ReasonCode)
}

// The foreign key itself is proved by TestDeliverySettingsAndDriverRemoval_Postgres.
func TestRemovedDeliveryZoneIsUnlinkedFromItsOrders(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	dto, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		Zones: &[]UpdateDeliveryZoneInput{
			cityZoneInput("Centro", "Rosario", 1, true),
			cityZoneInput("Norte", "Cordoba", 2, true),
		},
	})
	require.NoError(t, err)
	var orderIDs []uint
	for i := range dto.Zones {
		order := database.DeliveryOrder{BusinessID: businessID, BillID: uint(i + 1), ZoneID: &dto.Zones[i].ID,
			DeliveryNumber: "DEL-ZONE-" + dto.Zones[i].Name, Status: database.DeliveryStatusDelivered}
		require.NoError(t, svc.db.Create(&order).Error)
		orderIDs = append(orderIDs, order.ID)
	}
	var before []database.DeliveryOrder
	require.NoError(t, svc.db.Order("id").Find(&before, orderIDs).Error)

	kept := cityZoneInput(dto.Zones[0].Name, "Rosario", 1, true)
	kept.ID = deliveryTestPtr(int(dto.Zones[0].ID))
	_, err = svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{Zones: &[]UpdateDeliveryZoneInput{kept}})
	require.NoError(t, err)
	var after []database.DeliveryOrder
	require.NoError(t, svc.db.Order("id").Find(&after, orderIDs).Error)
	require.NotNil(t, after[0].ZoneID, "the order of a kept zone keeps it")
	require.Nil(t, after[1].ZoneID)
	require.True(t, before[1].UpdatedAt.Equal(after[1].UpdatedAt), "a settings save must not touch an old order's updated_at")

	_, err = svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{Zones: &[]UpdateDeliveryZoneInput{}})
	require.NoError(t, err)
	after = nil
	require.NoError(t, svc.db.Order("id").Find(&after, orderIDs).Error)
	require.Nil(t, after[0].ZoneID)
}

func TestRemoveDriverWithHistoryHidesDriverAndKeepsPerformance(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	past := database.DeliveryDriver{BusinessID: businessID, Name: "Past", Phone: "1", IsAvailable: true, IsActive: true, Status: database.DriverStatusOnline}
	fresh := database.DeliveryDriver{BusinessID: businessID, Name: "Fresh", Phone: "2", IsAvailable: true, IsActive: true}
	require.NoError(t, svc.db.Create(&past).Error)
	require.NoError(t, svc.db.Create(&fresh).Error)
	require.NoError(t, svc.db.Create(&database.DeliveryOrder{BusinessID: businessID, BillID: 1, DriverID: &past.ID,
		DeliveryNumber: "DEL-DRIVER-PAST", Status: database.DeliveryStatusDelivered}).Error)

	require.NoError(t, svc.DeleteDriverByBusiness(businessID, past.ID))
	require.NoError(t, svc.DeleteDriverByBusiness(businessID, fresh.ID))

	roster, err := svc.GetBusinessDrivers(businessID)
	require.NoError(t, err)
	require.Empty(t, roster)
	available, err := svc.GetAvailableDrivers(businessID)
	require.NoError(t, err)
	require.Empty(t, available)

	var stored []database.DeliveryDriver
	require.NoError(t, svc.db.Where("business_id = ?", businessID).Find(&stored).Error)
	require.Len(t, stored, 1, "a driver without deliveries is really deleted")
	require.False(t, stored[0].IsActive)
	require.False(t, stored[0].IsAvailable)
	require.Equal(t, database.DriverStatusOffline, stored[0].Status)

	performance, err := svc.ListDriverPerformance(businessID)
	require.NoError(t, err)
	require.Len(t, performance, 1)
	require.Equal(t, "Past", performance[0].DriverName)
	require.Equal(t, 1, performance[0].CompletedAllTime)
	require.False(t, performance[0].IsActive)
}

func TestCreateDriverKeepsUnavailable(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	driver := database.DeliveryDriver{BusinessID: businessID, Name: "Sam", Phone: "1", IsAvailable: false}
	require.NoError(t, svc.CreateDriver(&driver))
	require.False(t, driver.IsAvailable)
	stored, err := svc.GetDriverByBusiness(businessID, driver.ID)
	require.NoError(t, err)
	require.False(t, stored.IsAvailable)
}
