package handlers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A payment ends what staff were told about an unpaid bill. A refund that a
// cancel asked for just before the payment was announced is still owed.
func TestPaymentLeavesTheRefundAlertOfItsBill(t *testing.T) {
	db := setupPaymentRegressionDB(t)
	require.NoError(t, db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := createPaymentRegressionBusiness(t, "refund-alert", nil, "refund-alert@test.local")
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "REFUND-1", Status: database.BillStatusPaid, Items: "[]", TotalAmount: 100, PaidAmount: 300}
	require.NoError(t, db.Create(bill).Error)
	want := map[database.OperationalAlertType]database.OperationalAlertStatus{
		database.OperationalAlertTypePaymentRefundReview: database.OperationalAlertStatusOpen,
		database.OperationalAlertTypePaymentRequested:    database.OperationalAlertStatusResolved,
	}
	for alertType := range want {
		require.NoError(t, db.Create(&database.OperationalAlert{BusinessID: business.ID, AlertType: alertType,
			ResourceType: database.OperationalAlertResourceTypeBill, ResourceID: int64(bill.ID),
			Priority: database.OperationalAlertPriorityHigh, Status: database.OperationalAlertStatusOpen, Title: "T"}).Error)
	}

	createPaymentReceivedOperationalAlert(context.Background(), bill, 1, nil)

	for alertType, status := range want {
		var alert database.OperationalAlert
		require.NoError(t, db.Where("resource_type = ? AND alert_type = ?", database.OperationalAlertResourceTypeBill, alertType).First(&alert).Error)
		require.Equal(t, status, alert.Status, alertType)
	}
}
