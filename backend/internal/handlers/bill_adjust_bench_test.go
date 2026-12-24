package handlers

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// BenchmarkAdjustBillItem changes one quantity on a ten-line bill. "1.0.3" is a
// bill whose snapshot has other line ids than its rows, which only its first
// edit finds.
func BenchmarkAdjustBillItem(b *testing.B) {
	for _, legacy := range []bool{false, true} {
		name := "current"
		if legacy {
			name = "1.0.3"
		}
		b.Run(name, func(b *testing.B) {
			db, business := setupOrderChangeTicketDB(b)
			items := make([]database.BillItem, 10)
			for i := range items {
				items[i] = database.BillItem{
					ID: uuid.NewString(), MenuItemID: fmt.Sprintf("dish-%d", i), Name: fmt.Sprintf("Dish %d", i),
					Price: 10, Quantity: 1, Subtotal: 10, ItemType: "menu_item",
				}
			}
			bill := &database.Bill{
				BusinessID: business.ID, BillNumber: "B-adjust", Status: database.BillStatusOpen,
				Subtotal: 10000, TotalAmount: 10000, SettlementAddr: "0x1", TippingAddr: "0x2",
			}
			require.NoError(b, database.CreateBill(bill, items))
			target := items[5].ID
			for i := range items {
				items[i].ID = fmt.Sprintf("item-dish-%d", i)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				quantity := 2 + i%2
				if legacy {
					b.StopTimer()
					if i > 0 {
						items[5].Quantity = 2 + (i-1)%2
						items[5].Subtotal = float64(10 * items[5].Quantity)
					}
					raw, err := json.Marshal(items)
					require.NoError(b, err)
					require.NoError(b, db.Model(&database.Bill{}).Where("id = ?", bill.ID).Update("items", string(raw)).Error)
					b.StartTimer()
				}
				if _, _, err := database.AdjustBillItem(bill.ID, target, "staff@example.com", &quantity, false, ""); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
