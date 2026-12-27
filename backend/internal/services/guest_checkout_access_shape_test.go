package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGuestCheckoutLoadsBusinessOnce(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)

	var mu sync.Mutex
	var sqls []string
	const cb = "guest_checkout_loads_business_once"
	require.NoError(t, service.db.Callback().Query().After("gorm:query").Register(cb, func(tx *gorm.DB) {
		mu.Lock()
		sqls = append(sqls, tx.Statement.SQL.String())
		mu.Unlock()
	}))
	t.Cleanup(func() { _ = service.db.Callback().Query().Remove(cb) })

	_, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "access-shape-1"))
	require.NoError(t, err)

	mu.Lock()
	captured := append([]string(nil), sqls...)
	mu.Unlock()

	businessQueries := 0
	var locked []string
	for _, raw := range captured {
		norm := strings.ToLower(strings.NewReplacer("`", "", `"`, "", "\n", " ").Replace(raw))
		if strings.Contains(norm, "from businesses") {
			businessQueries++
		}
		// The in-transaction lock re-reads the table by primary key.
		if strings.HasPrefix(norm, "select id,business_id,table_code,name,is_active from tables") {
			locked = append(locked, norm)
		}
	}
	require.Equal(t, 1, businessQueries, "Checkout must load businesses once, got %v", captured)
	require.Len(t, locked, 1, "expected one narrow tables lock query without a business preload, got %v", captured)
}

func BenchmarkGuestCheckout(b *testing.B) {
	request, hangUp := context.WithCancel(context.Background()) // as in production
	defer hangUp()
	service, table := setupGuestCheckoutTest(b)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := service.Checkout(request, checkoutInput(table.TableCode, fmt.Sprintf("bench-%d", i)))
		if err != nil {
			b.Fatal(err)
		}
		// Close the bill so every iteration opens a fresh one; otherwise the
		// growing bill makes per-op cost depend on b.N.
		b.StopTimer()
		if err := service.db.Model(&database.Bill{}).Where("id = ?", res.Bill.ID).
			Update("status", database.BillStatusClosed).Error; err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}

// BenchmarkGuestCheckoutOnStaffBill orders onto a ten-line bill.
func BenchmarkGuestCheckoutOnStaffBill(b *testing.B) {
	request, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	for _, withBundles := range []bool{false, true} {
		b.Run(fmt.Sprintf("bundles=%t", withBundles), func(b *testing.B) {
			service, table := setupGuestCheckoutTest(b)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				lines := make([]database.BillItem, 10)
				for n := range lines {
					lines[n] = database.BillItem{ID: uuid.NewString(), MenuItemID: "burger", Name: "Burger", Price: 9.99, Quantity: 1, Subtotal: 9.99, ItemType: OrderItemTypeMenuItem}
					if withBundles && n%2 == 0 {
						lines[n].ItemType = OrderItemTypeBundle
						lines[n].BundleOccurrenceID = lines[n].ID
					} else if withBundles {
						lines[n].ItemType, lines[n].Subtotal = OrderItemTypeBundleItem, 0
						lines[n].BundleOccurrenceID = lines[n-1].ID
					}
				}
				bill := database.Bill{BusinessID: table.BusinessID, TableID: table.ID, BillNumber: fmt.Sprintf("BENCH-%d", i), Status: database.BillStatusOpen}
				if err := database.CreateBillTx(service.db, &bill, lines); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				if _, err := service.Checkout(request, checkoutInput(table.TableCode, fmt.Sprintf("bench-%d", i))); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if err := service.db.Model(&bill).Update("status", database.BillStatusClosed).Error; err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}

// BenchmarkQuoteForTable prices a guest's cart at a table that has an open bill.
func BenchmarkQuoteForTable(b *testing.B) {
	service, table := setupGuestCheckoutTest(b)
	input := checkoutInput(table.TableCode, "bench-quote")
	if _, err := service.Checkout(context.Background(), input); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := service.QuoteForTable(context.Background(), table.TableCode, input.Items, ""); err != nil {
			b.Fatal(err)
		}
	}
}
