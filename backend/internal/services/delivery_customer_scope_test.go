package services

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func seedDeliveryGuest(t *testing.T, db *gorm.DB, email string) database.Customer {
	t.Helper()
	guest := database.Customer{Name: "Vera Vecina", Phone: "5550001111", Email: email, IsActive: true}
	require.NoError(t, db.Create(&guest).Error)
	return guest
}

// A venue must not be able to name any guest of the server by number: the order
// used to answer with that guest's name, phone and email.
func TestCreateDeliveryOrderRefusesAGuestOfAnotherVenue(t *testing.T) {
	db := setupDeliveryPerfTestDB(t, nil)
	require.NoError(t, db.AutoMigrate(&database.Customer{}, &database.CustomerBusiness{}, &database.DeliverySettings{},
		&database.DeliveryStatusHistory{}, &database.Plugin{}, &database.BusinessPlugin{}))
	venue, other := uint(1), uint(2)
	require.NoError(t, db.Create(&database.Business{ID: venue, BusinessId: "venue", Name: "Venue"}).Error)
	require.NoError(t, db.Create(&database.Business{ID: other, BusinessId: "other", Name: "Other"}).Error)
	mine, foreign, gone, unknown := seedDeliveryGuest(t, db, "mine@x.test"), seedDeliveryGuest(t, db, "foreign@x.test"), seedDeliveryGuest(t, db, "gone@x.test"), uint(9999)
	for _, link := range []database.CustomerBusiness{
		{CustomerID: mine.ID, BusinessID: venue, IsActive: true},
		{CustomerID: foreign.ID, BusinessID: other, IsActive: true},
		{CustomerID: gone.ID, BusinessID: venue, IsActive: true},
	} {
		require.NoError(t, db.Create(&link).Error)
	}
	require.NoError(t, db.Model(&database.CustomerBusiness{}).Where("customer_id = ?", gone.ID).Update("is_active", false).Error)

	svc := NewDeliveryService(db, nil)
	create := func(customerID *uint, number string) (*database.DeliveryOrder, error) {
		bill := database.Bill{BusinessID: venue, BillNumber: number, Status: database.BillStatusOpen, Items: "[]"}
		require.NoError(t, db.Create(&bill).Error)
		return svc.CreateDeliveryOrder(CreateDeliveryOrderRequest{
			BusinessID: venue, BillID: bill.ID, CustomerID: customerID, CustomerName: "Walk In", CustomerPhone: "5559998888",
			DeliveryAddress: database.DeliveryAddress{Street: "1 Main", City: "Anywhere", Country: "US"},
		})
	}
	for name, id := range map[string]*uint{"another venue": &foreign.ID, "left the venue": &gone.ID, "nobody": &unknown} {
		_, err := create(id, name)
		require.ErrorIs(t, err, ErrDeliveryScopedNotFound, name)
	}
	var stored int64
	require.NoError(t, db.Model(&database.DeliveryOrder{}).Count(&stored).Error)
	require.Zero(t, stored)

	order, err := create(&mine.ID, "linked")
	require.NoError(t, err)
	require.Equal(t, mine.ID, *order.CustomerID)
	_, err = create(nil, "no guest")
	require.NoError(t, err)
}

// Rows written before the check can hold the number of any guest. No read may
// answer with that person.
func TestDeliveryReadsNeverShowTheLinkedGuest(t *testing.T) {
	db := setupDeliveryAccessTestDB(t)
	order := seedDeliveryWithAllRelations(t, db)
	foreign := seedDeliveryGuest(t, db, "foreign@x.test")
	require.NoError(t, db.Model(&database.DeliveryOrder{}).Where("id = ?", order.ID).Update("customer_id", foreign.ID).Error)
	svc := NewDeliveryService(db, nil)

	detail, err := svc.GetDeliveryOrderByBusiness(order.BusinessID, order.ID)
	require.NoError(t, err)
	list, err := svc.GetBusinessDeliveries(order.BusinessID, DeliveryListParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, list.Deliveries, 1)
	// Even a caller that loads the relation cannot send it.
	loaded := *detail
	loaded.Customer = &foreign
	for name, answer := range map[string]any{"detail": detail, "list": list, "loaded": loaded} {
		raw, err := json.Marshal(answer)
		require.NoError(t, err)
		for _, secret := range []string{foreign.Name, foreign.Phone, foreign.Email} {
			require.NotContains(t, string(raw), secret, name)
		}
	}
}
