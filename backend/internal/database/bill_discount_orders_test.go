package database

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupDiscountOrders(t testing.TB) []BillItem {
	t.Helper()
	setupBillHistoryDB(t, 0)
	require.NoError(t, db.AutoMigrate(&Order{}))
	require.NoError(t, db.Create(&[]Order{
		{ID: 101, BusinessID: 1, BillID: 1, OrderNumber: "7"},
		{ID: 102, BusinessID: 1, BillID: 1, OrderNumber: "8"},
		{ID: 201, BusinessID: 2, BillID: 2, OrderNumber: "9"},
	}).Error)
	order := func(id uint) *uint { return &id }
	return []BillItem{
		{ID: "dish", ItemType: "item", OrderID: order(102)},
		{ID: "d1", ItemType: "discount", OrderID: order(101)},
		{ID: "d2", ItemType: "discount", OrderID: order(201)},
		{ID: "loyalty", ItemType: "discount"},
	}
}

func TestBillDiscountOrderNumbers(t *testing.T) {
	items := setupDiscountOrders(t)

	var numbers map[uint]string
	queries := countQueries(t, func() {
		var err error
		numbers, err = BillDiscountOrderNumbers(1, items)
		require.NoError(t, err)
	})
	// An order of another business is never named.
	assert.Equal(t, map[uint]string{101: "7"}, numbers)
	assert.Equal(t, 1, queries)

	queries = countQueries(t, func() {
		numbers, err := BillDiscountOrderNumbers(1, items[:1])
		require.NoError(t, err)
		assert.Empty(t, numbers)
	})
	assert.Zero(t, queries, "a bill without order discounts costs no query")
}

func BenchmarkBillDiscountOrderNumbers(b *testing.B) {
	items := setupDiscountOrders(b)
	for name, lines := range map[string][]BillItem{"none": items[:1], "two": items} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := BillDiscountOrderNumbers(1, lines); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
