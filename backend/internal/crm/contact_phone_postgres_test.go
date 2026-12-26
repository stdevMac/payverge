//go:build integration_postgres

package crm

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// The phone search, the save and the export on the production schema.
func TestContactPhone_Postgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	prev := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(prev) })

	svc := NewService(pg.DB)
	customer, _, venue := richOptedOutCustomer(t, svc)
	require.Zero(t, searchTotal(t, svc, venue.ID, "5555 0001"))

	var link database.CustomerBusiness
	require.NoError(t, pg.DB.Where("business_id = ?", venue.ID).First(&link).Error)
	require.NoError(t, setContactPhone(pg.DB, link.ID, "600 111"))
	require.EqualValues(t, 1, searchTotal(t, svc, venue.ID, "600 111"))
	var exported []string
	require.NoError(t, svc.ExportBusinessCustomers(venue.ID, func(row CustomerExportRow) error {
		exported = append(exported, row.Phone)
		return nil
	}))
	require.Equal(t, []string{"600 111"}, exported)

	require.NoError(t, pg.DB.Model(&database.CustomerPreferences{}).Where("customer_id = ?", customer.ID).
		Update("share_data_with_businesses", true).Error)
	require.EqualValues(t, 1, searchTotal(t, svc, venue.ID, "5555 0001"))

	require.NoError(t, svc.DeleteCustomerAccount(customer.ID))
	require.Nil(t, contactPhoneOf(t, pg.DB, venue.ID))
}
