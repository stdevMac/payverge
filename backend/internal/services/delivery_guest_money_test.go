package services

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// What is billed is in the billing currency, and a guest who paid part owes the rest.
func TestAcceptedCashEmail_AsksForWhatIsStillOwed(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	mail := &mockNotificationDispatcher{}
	svc := NewDeliveryService(db, newTestNotificationManager(mail))
	business := createTestHospitalityBusiness(t, db, t.Name())
	require.NoError(t, db.Model(business).Updates(map[string]interface{}{"default_currency": "ARS", "display_currency": "USD"}).Error)
	bill, order, _ := seedDeliveryTripleWithEmail(t, svc, business.ID, 2400000)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("paid_amount", 400000).Error)

	_, err := svc.AcceptDeliveryByOrder(business.ID, order.ID, "staff:1", database.DeliveryPaymentCashOnDelivery)
	require.NoError(t, err)
	require.NotEmpty(t, mail.notifications)
	require.Contains(t, mail.notifications[0].Description, "ARS 20000.00")
}

func TestCancellationEmail_TellsAPayingGuestAboutTheirMoney(t *testing.T) {
	for name, tc := range map[string]struct {
		paid   int64
		locale string
		want   string
	}{
		"paid":    {170000, "en", "We received ARS 1700.00 from you. The restaurant will contact you about that amount."},
		"spanish": {170000, "es", "Recibimos ARS 1700.00 de tu parte."},
		"unpaid":  {0, "en", ""},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupHospitalityServiceTestDB(t)
			mail := &mockNotificationDispatcher{}
			svc := NewDeliveryService(db, newTestNotificationManager(mail))
			business := createTestHospitalityBusiness(t, db, t.Name())
			require.NoError(t, db.Model(business).Updates(map[string]interface{}{"default_currency": "ARS", "display_currency": "USD"}).Error)
			bill, _, delivery := seedDeliveryTripleWithEmail(t, svc, business.ID, 170000)
			require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("paid_amount", tc.paid).Error)
			require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", delivery.ID).Update("customer_locale", tc.locale).Error)

			require.NoError(t, svc.CancelDeliveryOrder(delivery.ID, "out of stock", "staff:1"))

			require.NotEmpty(t, mail.notifications)
			body := mail.notifications[0].Description
			require.Contains(t, body, "out of stock")
			if tc.want == "" {
				require.False(t, strings.Contains(body, "ARS"), body)
				return
			}
			require.Contains(t, body, tc.want)
		})
	}
}
