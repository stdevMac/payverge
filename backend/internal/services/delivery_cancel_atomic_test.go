package services

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A delivery is called off with its order and its bill, or not at all. Whatever
// fails, the next try finds everything as it was.
func TestCallingOffADeliveryIsAllOrNothing(t *testing.T) {
	errBroken := errors.New("disk is full")
	for name, tc := range map[string]struct {
		table string
		write func(updates map[string]any) bool
	}{
		"the order is not saved":       {"orders", func(updates map[string]any) bool { return updates["status"] == database.OrderStatusOrderCancelled }},
		"the bill is not written off":  {"bills", func(updates map[string]any) bool { return updates["status"] == database.BillStatusAbandoned }},
		"the driver is not free again": {"delivery_drivers", func(updates map[string]any) bool { return updates["status"] == database.DriverStatusOnline }},
	} {
		t.Run(name, func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			bill, order, delivery := seedDeliveryTriple(t, svc, businessID)
			driver := database.DeliveryDriver{BusinessID: businessID, Name: "D", Phone: "1", IsAvailable: true, IsActive: true}
			require.NoError(t, svc.CreateDriver(&driver))
			require.NoError(t, svc.db.Model(&driver).Updates(map[string]any{"status": database.DriverStatusBusy, "current_delivery_id": delivery.ID}).Error)
			require.NoError(t, svc.db.Model(&delivery).Updates(map[string]any{"status": database.DeliveryStatusAssigned, "driver_id": driver.ID}).Error)

			broken := true
			require.NoError(t, svc.db.Callback().Update().Before("gorm:update").Register("test:broken", func(tx *gorm.DB) {
				if updates, ok := tx.Statement.Dest.(map[string]any); broken && ok && tx.Statement.Table == tc.table && tc.write(updates) {
					_ = tx.AddError(errBroken)
				}
			}))
			require.ErrorIs(t, svc.UpdateDeliveryStatus(delivery.ID, database.DeliveryStatusFailed, nil, "driver:1"), errBroken)
			require.NoError(t, svc.db.First(&delivery, delivery.ID).Error)
			require.Equal(t, database.DeliveryStatusAssigned, delivery.Status)
			require.NoError(t, svc.db.First(&order, order.ID).Error)
			require.Equal(t, database.OrderStatusPending, order.Status)
			require.Equal(t, database.BillStatusOpen, loadTestBill(t, svc.db, bill.ID).Status)
			require.NoError(t, svc.db.First(&driver, driver.ID).Error)
			require.Equal(t, database.DriverStatusBusy, driver.Status)
			var steps int64
			require.NoError(t, svc.db.Model(&database.DeliveryStatusHistory{}).Where("delivery_order_id = ?", delivery.ID).Count(&steps).Error)
			require.Zero(t, steps)
			broken = false

			require.NoError(t, svc.UpdateDeliveryStatus(delivery.ID, database.DeliveryStatusFailed, nil, "driver:1"))
			require.NoError(t, svc.db.First(&order, order.ID).Error)
			require.Equal(t, database.OrderStatusOrderCancelled, order.Status)
			require.Equal(t, database.BillStatusAbandoned, loadTestBill(t, svc.db, bill.ID).Status)
			require.NoError(t, svc.db.First(&driver, driver.ID).Error)
			require.Equal(t, database.DriverStatusOnline, driver.Status)
		})
	}
}

// A guest can report a transfer for a few minutes after the last moment it can
// be sent. The sweep waits for that too, as staff have to.
func TestExpire_WaitsForTheReportOfTheLastTransfer(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	require.NoError(t, svc.db.AutoMigrate(&database.CryptoPaymentQuote{}))
	bill, _, delivery := seedExpiredUnpaidPrepayAccept(t, svc, businessID)
	now, cents := time.Now().UTC(), int64(1700)
	quote := database.CryptoPaymentQuote{BillID: bill.ID, BusinessID: businessID, ChainID: 8453, BillCents: &cents, SubmittedAt: &now,
		PaymentMethod: "usdc_payment", ExactMicrounits: 2, Status: database.CryptoPaymentQuoteStatusActive,
		ExpiresAt: now.Add(-database.CryptoQuoteLateTransferGrace - time.Minute)}
	require.NoError(t, svc.db.Create(&quote).Error)
	status := func() database.DeliveryStatus {
		require.NoError(t, svc.ExpireUnpaidDeliveries())
		var stored database.DeliveryOrder
		require.NoError(t, svc.db.First(&stored, delivery.ID).Error)
		return stored.Status
	}
	require.Equal(t, database.DeliveryStatusConfirmed, status())
	require.NoError(t, svc.db.Model(&quote).Update("expires_at", now.Add(-10*time.Minute)).Error)
	require.Equal(t, database.DeliveryStatusCancelled, status())
}
