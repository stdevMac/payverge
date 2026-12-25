package cryptorefund

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/blockchain"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
)

// Orders of 12.00 and 9.00 are paid by card and crypto, and the 9.00 one is
// cancelled. A card refund takes it off the bill before the invoice is issued,
// so the invoice is smaller than what was paid. The crypto refund must still
// reach the books, crediting only what the invoice has above the money left.
func TestWorker_CreditsOnlyWhatAnInvoiceAfterACancelledOrderCharged(t *testing.T) {
	const tip = 250
	for _, tc := range []struct {
		name                       string
		card, cardRefunded, crypto int64
		invoiced, credited         int64
	}{
		{name: "crypto payment larger than the invoice", card: 600, cardRefunded: 600, crypto: 1500, invoiced: 1200, credited: 1200},
		{name: "card still holds part of the invoice", card: 1000, cardRefunded: 500, crypto: 1100, invoiced: 1200, credited: 700},
		{name: "invoice covered by what is left", card: 1200, crypto: 900, invoiced: 1200, credited: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupWorkerDB(t)
			db := database.GetDB()
			require.NoError(t, db.AutoMigrate(&database.Order{}, &database.Counter{}, &database.PrintJob{}, &database.DeliveryOrder{},
				&database.InventorySettings{}, &database.InventoryItem{}, &database.InventoryRecipe{}, &database.InventoryMovement{},
				&database.OperationalAlert{}, &database.OperationalAlertEvent{}, &database.AlternativePayment{}))
			require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS bill_items (id TEXT PRIMARY KEY, bill_id INTEGER NOT NULL,
				menu_item_id TEXT DEFAULT '', name TEXT NOT NULL, price REAL NOT NULL, quantity INTEGER NOT NULL, options TEXT,
				item_type TEXT DEFAULT 'menu_item', bundle_id INTEGER, parent_bundle_id INTEGER, source_offer_id INTEGER,
				discount_terms TEXT,
				order_id INTEGER, subtotal REAL NOT NULL, created_at DATETIME)`).Error)

			biz := &database.Business{Name: "R", SettlementAddr: "0x1111111111111111111111111111111111111111"}
			require.NoError(t, db.Create(biz).Error)
			require.NoError(t, db.Model(biz).Updates(map[string]any{"tax_rate": 0, "service_fee_rate": 0}).Error)
			require.NoError(t, db.Create(&database.InventorySettings{BusinessID: biz.ID}).Error)
			bill := &database.Bill{BusinessID: biz.ID, TableID: 5, BillNumber: "R1", Subtotal: 2100, TotalAmount: 2100, PaidAmount: 2100,
				TipAmount: tip, Status: database.BillStatusPaid, SettlementAddr: biz.SettlementAddr, Items: "[]"}
			require.NoError(t, db.Create(bill).Error)
			var lines []database.BillItem
			var orders []*database.Order
			for i, price := range []float64{12, 9} {
				order := &database.Order{BillID: bill.ID, BusinessID: biz.ID, OrderNumber: fmt.Sprint("O", i),
					Status: database.OrderStatusApproved, CreatedBy: "guest", Items: "[]"}
				require.NoError(t, db.Create(order).Error)
				orders = append(orders, order)
				lines = append(lines, database.BillItem{ID: fmt.Sprintf("0000000%d-0000-4000-8000-000000000000", i), BillID: bill.ID,
					MenuItemID: "d", Name: "Dish", Price: price, Subtotal: price, Quantity: 1, ItemType: "menu_item", OrderID: &order.ID})
			}
			require.NoError(t, db.Create(&lines).Error)
			raw, err := json.Marshal(lines)
			require.NoError(t, err)
			require.NoError(t, db.Model(bill).UpdateColumn("items", string(raw)).Error)
			require.NoError(t, db.Create(&database.Payment{BillID: bill.ID, PayerAddr: "g", Amount: tc.card, TipAmount: tip, TxHash: "plugin_pi_1",
				Status: database.PaymentStatusConfirmed, PaymentMethod: "stripe"}).Error)
			pay := &database.Payment{BillID: bill.ID, PayerAddr: "crypto_guest", Amount: tc.crypto, TxHash: "0xpay",
				Status: database.PaymentStatusConfirmed, PaymentMethod: "crypto", SettlementAddr: &bill.SettlementAddr}
			require.NoError(t, db.Create(pay).Error)

			require.NoError(t, database.UpdateOrderStatus(orders[1].ID, database.OrderStatusOrderCancelled, "staff", "out"))
			if tc.cardRefunded > 0 {
				_, err = database.ApplyPluginRefundCumulative("plugin_pi_1", tc.cardRefunded)
				require.NoError(t, err)
			}
			invoiced := *bill
			invoiced.TotalAmount = tc.invoiced
			if tc.cardRefunded > 0 {
				require.NoError(t, db.First(&invoiced, bill.ID).Error)
				require.Equal(t, tc.invoiced, invoiced.TotalAmount)
			}
			seedAuthorizedFiscalReceipt(t, db, biz, &invoiced, pay)

			units := tc.crypto * 10_000
			require.NoError(t, db.Create(&database.PaymentRefundDestination{PaymentID: pay.ID, ChainID: 84532, Token: "USDC", AmountBaseUnits: units,
				RefundAddress: "0xdead00000000000000000000000000000000beef", EvidenceType: database.RefundEvidenceTransferLog}).Error)
			row, err := database.RequestCryptoRefund(database.CreateCryptoRefundInput{BusinessID: biz.ID, BillID: bill.ID, PaymentID: pay.ID,
				AmountBaseUnits: units, Reason: "cancelled", RequestedBy: "owner", IdempotencyKey: "k"})
			require.NoError(t, err)
			_, err = database.ApproveCryptoRefund(row.ID, biz.ID, "owner")
			require.NoError(t, err)
			const hash = "0x7cd0e92cff676adde8beb4588e03ac0a86bf15ba84c99d0406457db72e82c901"
			row, err = database.SubmitCryptoRefundTxHash(row.ID, biz.ID, hash)
			require.NoError(t, err)
			worker := NewWorker(db, &mockOutbound{ev: blockchain.USDCTransferEvidence{From: biz.SettlementAddr, To: row.VerifiedRecipient,
				AmountBaseUnits: units, Confirmations: 3, TxHash: hash, ChainID: 84532, Token: "USDC"}}, nil, Config{WorkerID: "r"})
			require.NoError(t, worker.ProcessOneForTest(context.Background(), *row))

			refund, err := database.GetCryptoRefund(row.ID, biz.ID)
			require.NoError(t, err)
			require.Equal(t, database.PaymentRefundStatusConfirmed, refund.Status)
			require.NoError(t, db.First(pay, pay.ID).Error)
			require.Equal(t, database.PaymentStatusRefunded, pay.Status)
			var left database.Bill
			require.NoError(t, db.First(&left, bill.ID).Error)
			require.Equal(t, tc.card-tc.cardRefunded, left.PaidAmount)
			var credited, skipped int64
			require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", fiscal.ActionCreditNote).
				Select("COALESCE(SUM(credit_amount_cents), 0)").Scan(&credited).Error)
			require.Equal(t, tc.credited, credited)
			require.NoError(t, db.Model(&database.FiscalAuditEvent{}).Where("event_type = ?", "refund_credit_note_not_enqueued").Count(&skipped).Error)
			require.Equal(t, tc.credited == 0, skipped == 1)
		})
	}
}
