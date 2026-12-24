package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The delivery lists use updated_at, so claim bookkeeping must not move it.
func TestDeliveryClaimWritesKeepUpdatedAt(t *testing.T) {
	db := setupDeliveryClaimTestDB(t)
	businessID, deliveryID := seedClaimDelivery(t, db)
	svc := NewDeliveryService(db, nil)
	staffID := uint(1)
	actor := ClaimActor{StaffID: &staffID, Name: "Ana", Role: "server"}
	before := time.Now().UTC().Add(-10 * time.Hour).Truncate(time.Second)
	require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", deliveryID).UpdateColumn("updated_at", before).Error)
	unchanged := func(step string) {
		t.Helper()
		var row database.DeliveryOrder
		require.NoError(t, db.First(&row, deliveryID).Error)
		require.True(t, row.UpdatedAt.Equal(before), "%s moved updated_at to %s", step, row.UpdatedAt)
	}

	_, _, err := svc.ClaimDeliveryOrder(businessID, deliveryID, actor, false)
	require.NoError(t, err)
	unchanged("claim")
	require.NoError(t, svc.TouchDeliveryClaim(businessID, deliveryID))
	unchanged("touch")
	require.NoError(t, svc.ReleaseDeliveryOrder(businessID, deliveryID, actor))
	unchanged("release")
	_, _, err = svc.ClaimDeliveryOrder(businessID, deliveryID, actor, false)
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", deliveryID).
		UpdateColumn("claimed_at", time.Now().Add(-time.Hour)).Error)
	require.NoError(t, svc.SweepStaleDeliveryClaims(businessID))
	unchanged("sweep")
	var row database.DeliveryOrder
	require.NoError(t, db.First(&row, deliveryID).Error)
	require.Nil(t, row.ClaimedAt)
}

// Finishing an order ends its claim. Repeating the call is still a no-op for
// the dispatcher instead of asking for a claim nobody can hold any more.
func TestFinishedDeliveryDropsItsClaim(t *testing.T) {
	for _, status := range []database.DeliveryStatus{
		database.DeliveryStatusDelivered, database.DeliveryStatusCancelled, database.DeliveryStatusFailed,
	} {
		t.Run(string(status), func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			_, order, delivery := seedDeliveryTriple(t, svc, businessID)
			require.NoError(t, svc.db.Model(&order).Update("status", database.OrderStatusApproved).Error)
			staffID := uint(1)
			actor := ClaimActor{StaffID: &staffID, Name: "Ana", Role: "server"}
			_, _, err := svc.ClaimDeliveryOrder(businessID, delivery.ID, actor, false)
			require.NoError(t, err)

			require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, status, nil, "staff:1"))
			var row database.DeliveryOrder
			require.NoError(t, svc.db.First(&row, delivery.ID).Error)
			require.Equal(t, status, row.Status)
			require.Nil(t, row.ClaimedAt)
			require.Nil(t, row.ClaimedByStaffID)
			require.Empty(t, row.ClaimedByName)
			require.Empty(t, row.ClaimedByRole)

			require.NoError(t, svc.AssertDeliveryClaimHeld(businessID, delivery.ID, actor))
			require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, status, nil, "staff:1"))
		})
	}
}

// Orders finished before the claim fix carry a later updated_at. The lists go by
// the time they were finished.
func TestGetBusinessDeliveries_FinishedOrdersKeepTheirDay(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	_, _, delivery := seedDeliveryTriple(t, svc, businessID)
	midnight := time.Now().UTC().Truncate(24 * time.Hour)
	lastNight, morning := midnight.Add(-20*time.Minute), midnight.Add(9*time.Hour)
	listed := func(since, until *time.Time) int64 {
		t.Helper()
		result, err := svc.GetBusinessDeliveries(businessID, DeliveryListParams{Since: since, Until: until})
		require.NoError(t, err)
		return result.Total
	}
	yesterday := midnight.Add(-24 * time.Hour)
	for status, column := range map[database.DeliveryStatus]string{
		database.DeliveryStatusDelivered: "actual_delivery_time",
		database.DeliveryStatusCancelled: "cancelled_at",
	} {
		require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).UpdateColumns(map[string]interface{}{
			"status": status, "actual_delivery_time": nil, "cancelled_at": nil, "updated_at": morning,
		}).Error)
		require.NoError(t, svc.db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).UpdateColumn(column, lastNight).Error)
		require.EqualValues(t, 1, listed(&yesterday, &midnight), "%s belongs to yesterday", status)
		require.Zero(t, listed(&midnight, nil), "%s is not today's", status)
	}
}
