package database

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBusinessHasPaidBill(t *testing.T) {
	setupTestDB(t)

	has, err := BusinessHasPaidBill(4242)
	require.NoError(t, err)
	assert.False(t, has, "no bills → false")

	require.NoError(t, db.Create(&Bill{BusinessID: 4242, Status: BillStatusOpen, BillNumber: "OPEN-1"}).Error)
	has, err = BusinessHasPaidBill(4242)
	require.NoError(t, err)
	assert.False(t, has, "open bills don't count")

	require.NoError(t, db.Create(&Bill{BusinessID: 4242, Status: BillStatusPaid, BillNumber: "PAID-1"}).Error)
	has, err = BusinessHasPaidBill(4242)
	require.NoError(t, err)
	assert.True(t, has)
}

func TestBusinessHasOrder(t *testing.T) {
	setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&Order{}))

	has, err := BusinessHasOrder(4242)
	require.NoError(t, err)
	assert.False(t, has, "no orders → false")

	require.NoError(t, db.Create(&Order{BusinessID: 4243, BillID: 1, OrderNumber: "OTHER"}).Error)
	has, err = BusinessHasOrder(4242)
	require.NoError(t, err)
	assert.False(t, has, "another venue's order doesn't count")

	require.NoError(t, db.Create(&Order{BusinessID: 4242, BillID: 2, OrderNumber: "REJECTED", Status: OrderStatusOrderCancelled}).Error)
	has, err = BusinessHasOrder(4242)
	require.NoError(t, err)
	assert.False(t, has, "a rejected order leaves nothing to approve or pay")

	require.NoError(t, db.Create(&Order{BusinessID: 4242, BillID: 2, OrderNumber: "MINE", Status: OrderStatusPending}).Error)
	has, err = BusinessHasOrder(4242)
	require.NoError(t, err)
	assert.True(t, has, "a pending order counts: it has been placed")
}
