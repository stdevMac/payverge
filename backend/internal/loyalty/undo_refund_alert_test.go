package loyalty

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A bill holds more than its total while an order waits, and an alert asks for
// the difference. Undoing a redemption makes the bill dearer, so less is too much.
func TestUndoRedemptionLowersTheRefundAlert(t *testing.T) {
	const businessID, customerID uint = 3, 7
	for paid, want := range map[int64]string{1800: "", 2300: "Refund the guest 300¢"} {
		db := setupLoyaltyTestDB(t)
		require.NoError(t, db.AutoMigrate(&database.DeliveryOrder{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
		redeemer := customerID
		seedMember(t, db, customerID, businessID, 0)
		bill := seedRedeemedBill(t, db, businessID, "UNDO-ALERT", &redeemer, 500)
		require.NoError(t, db.Model(bill).Updates(map[string]any{"paid_amount": paid, "status": database.BillStatusPartial, "display_number": 41}).Error)
		alert := database.OperationalAlert{BusinessID: businessID, AlertType: database.OperationalAlertTypePaymentRefundReview,
			ResourceType: database.OperationalAlertResourceTypeBill, ResourceID: int64(bill.ID), Status: database.OperationalAlertStatusOpen,
			Priority: database.OperationalAlertPriorityHigh, Title: "Cancelled order left the bill overpaid",
			Body: "Cancelled order items were taken off bill 41."}
		require.NoError(t, db.Create(&alert).Error)

		require.NoError(t, UndoRedemption(db, customerID, bill.ID, businessID))

		require.NoError(t, db.First(&alert, alert.ID).Error)
		if want == "" {
			require.Equal(t, database.OperationalAlertStatusResolved, alert.Status)
			continue
		}
		require.Equal(t, database.OperationalAlertStatusOpen, alert.Status)
		require.Contains(t, alert.Body, want)
		require.Contains(t, alert.Body, "bill 41.")
		require.Contains(t, string(alert.Metadata), `"display_number":41`)
		require.Contains(t, string(alert.Metadata), `"bill_number":"UNDO-ALERT"`)
	}
}
