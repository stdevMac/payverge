//go:build integration_postgres

package services

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The count of the list and the refusal of a guest run on the production schema.
func TestDeliveryItemCountAndGuestScopePostgres(t *testing.T) {
	v := newMoneyRaceVenue(t)
	_, bill := v.openBill(t)
	svc := NewDeliveryService(v.db, nil)
	request := CreateDeliveryOrderRequest{
		BusinessID: v.business.ID, BillID: bill.ID, CustomerName: "Walk In", CustomerPhone: "5559998888",
		DeliveryAddress: database.DeliveryAddress{Street: "1 Main", City: "Anywhere", Country: "US"},
	}
	stranger := database.Customer{Name: "Vera", Email: "vera@x.test", IsActive: true}
	require.NoError(t, v.db.Create(&stranger).Error)
	request.CustomerID = &stranger.ID
	_, err := svc.CreateDeliveryOrder(request)
	require.ErrorIs(t, err, ErrDeliveryScopedNotFound)
	request.CustomerID = nil
	order, err := svc.CreateDeliveryOrder(request)
	require.NoError(t, err)

	count := func() int {
		list, err := svc.GetBusinessDeliveries(v.business.ID, DeliveryListParams{Limit: 10})
		require.NoError(t, err)
		require.Len(t, list.Deliveries, 1)
		require.NotNil(t, list.Deliveries[0].ItemCount)
		detail, err := svc.GetDeliveryOrder(order.ID)
		require.NoError(t, err)
		require.Equal(t, list.Deliveries[0].ItemCount, detail.ItemCount)
		return *detail.ItemCount
	}
	require.Equal(t, 1, count())
	require.NoError(t, v.db.Model(&database.BillItem{}).Where("bill_id = ?", bill.ID).Update("quantity", 3).Error)
	require.Equal(t, 3, count())
	require.NoError(t, v.db.Where("bill_id = ?", bill.ID).Delete(&database.BillItem{}).Error)
	require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("items", "[]").Error)
	require.Equal(t, 0, count())
}
