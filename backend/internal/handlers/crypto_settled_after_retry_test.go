package handlers

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A verified transfer could not be recorded, so staff were told. The guest's page
// tries again and it is: that alert ends, also when the bill is not paid in full,
// and the alert about another transfer stays.
func TestRetryThatSettlesEndsItsOwnAlert(t *testing.T) {
	for name, total := range map[string]float64{"whole bill": 30, "part of the bill": 90} {
		t.Run(name, func(t *testing.T) {
			f := newPayerBindingFixture(t, "settled-retry")
			db := database.GetDB()
			other := createPaymentRegressionBill(t, f.business.ID, 30)
			bill := createPaymentRegressionBill(t, f.business.ID, total)
			hashes := map[uint]string{}
			quotes := map[uint]issuedBindingQuote{}
			for _, b := range []*database.Bill{other, bill} {
				quotes[b.ID] = f.quote(b, 30)
				hashes[b.ID] = f.chain.send("retry-"+b.BillNumber, bindingGuestA, bindingVenueWallet, quotes[b.ID].USDMicrounits)
			}
			require.NoError(t, db.Exec("CREATE TRIGGER no_payments BEFORE INSERT ON payments BEGIN SELECT RAISE(ABORT, 'disk full'); END").Error)
			for _, b := range []*database.Bill{other, bill} {
				require.NotEqual(t, http.StatusOK, f.pay(b, 30, hashes[b.ID], quotes[b.ID].QuoteToken).Code)
				require.Len(t, f.reviewAlerts(b), 1)
			}
			require.NoError(t, db.Exec("DROP TRIGGER no_payments").Error)

			w := f.pay(bill, 30, hashes[bill.ID], quotes[bill.ID].QuoteToken)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, database.OperationalAlertStatusResolved, f.reviewAlerts(bill)[0].Status)
			require.Equal(t, database.OperationalAlertStatusOpen, f.reviewAlerts(other)[0].Status)
		})
	}
}
