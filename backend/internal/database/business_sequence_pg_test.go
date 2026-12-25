//go:build integration_postgres

package database

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every venue counts its own bills and orders 1, 2, 3…, also when many are
// made at the same moment, and a bill that is not saved leaves no gap.
func TestBillAndOrderNumbersCountPerVenue_Postgres(t *testing.T) {
	pg := startGenesisPostgres(t)
	prev := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(prev) })

	venues := []uint{seedGenesisBusiness(t, pg.DB, "numbers-a"), seedGenesisBusiness(t, pg.DB, "numbers-b")}
	const perVenue = 12
	var wg sync.WaitGroup
	errs := make(chan error, 2*perVenue*len(venues))
	for i := 0; i < perVenue; i++ {
		for _, businessID := range venues {
			wg.Add(1)
			go func() {
				defer wg.Done()
				bill := &Bill{BusinessID: businessID, Status: BillStatusOpen}
				if err := CreateBill(bill, []BillItem{}); err != nil {
					errs <- err
					return
				}
				errs <- CreateOrderTx(pg.DB, &Order{BillID: bill.ID, BusinessID: businessID, Status: "pending", CreatedBy: "guest"}, []OrderItem{})
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var want []string
	for n := 1; n <= perVenue; n++ {
		want = append(want, fmt.Sprint(n))
	}
	for _, businessID := range venues {
		var bills, orders []string
		require.NoError(t, pg.DB.Raw(`SELECT display_number::text FROM bills WHERE business_id = ? ORDER BY bills.display_number`, businessID).Scan(&bills).Error)
		require.NoError(t, pg.DB.Raw(`SELECT order_number FROM orders WHERE business_id = ? ORDER BY order_number::int`, businessID).Scan(&orders).Error)
		assert.Equal(t, want, bills)
		assert.Equal(t, want, orders)
	}

	tx := pg.DB.Begin()
	require.NoError(t, CreateBillTx(tx, &Bill{BusinessID: venues[0], Status: BillStatusOpen}, []BillItem{}))
	require.NoError(t, tx.Rollback().Error)
	next := &Bill{BusinessID: venues[0], Status: BillStatusOpen}
	require.NoError(t, CreateBill(next, []BillItem{}))
	require.NotNil(t, next.DisplayNumber)
	assert.EqualValues(t, perVenue+1, *next.DisplayNumber)

	id, err := BillIDByDisplayNumber(venues[0], perVenue+1)
	require.NoError(t, err)
	assert.Equal(t, next.ID, id)
	_, err = BillIDByDisplayNumber(venues[1], perVenue+1)
	assert.Error(t, err, "another venue's number")
}
