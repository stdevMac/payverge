//go:build integration_postgres

package handlers_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/accounting"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// requireNothingOutstanding checks the two accounting figures that list what
// guests still owe, for the whole venue.
func (v *legacyOrderVenue) requireNothingOutstanding() {
	v.t.Helper()
	var unpaid int64
	require.NoError(v.t, accounting.RemainingDueOnTable(v.db.Model(&database.Bill{}), v.bizID, "").Count(&unpaid).Error)
	assert.Zero(v.t, unpaid, "unpaid bills")
	summary, err := accounting.NewService(database.GetDBWrapper()).GetSummary(v.bizID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(v.t, err)
	assert.Zero(v.t, summary.CollectionGap, "collection gap")
}

// payment records a confirmed online payment that the bill already counts.
func (v *legacyOrderVenue) payment(billID uint, cents int64, method, txHash string) *database.Payment {
	v.t.Helper()
	now := time.Now()
	payment := &database.Payment{BillID: billID, PayerAddr: "guest", Amount: cents, TxHash: txHash,
		Status: database.PaymentStatusConfirmed, PaymentMethod: method, ConfirmedAt: &now}
	require.NoError(v.t, v.db.Create(payment).Error)
	return payment
}

func (v *legacyOrderVenue) confirmCryptoRefund(payment *database.Payment) error {
	v.t.Helper()
	v.seq++
	txHash := fmt.Sprintf("0x%064x", v.seq)
	refund := database.PaymentRefund{BusinessID: v.bizID, BillID: payment.BillID, PaymentID: payment.ID, ChainID: 8453, Token: "USDC",
		AmountBaseUnits: payment.Amount * 10000, VerifiedRecipient: "0x1111111111111111111111111111111111111111", Reason: "cancelled",
		RequestedBy: "owner", Status: database.PaymentRefundStatusSubmitted, IdempotencyKey: txHash, SubmittedTxHash: &txHash, RequestedAt: time.Now()}
	require.NoError(v.t, v.db.Create(&refund).Error)
	_, _, _, err := database.ConfirmCryptoRefundAndApplyLedgerWithHook(refund.ID, txHash, 3, "worker", nil)
	return err
}

// Refunding what was cancelled leaves nothing owed, whichever way it is made.
func TestRefundAfterCancel_Postgres(t *testing.T) {
	v := newLegacyOrderVenue(t)

	// A bill of 21.00 at its own table, paid with 12.00 and 9.00, whose order
	// for the 9.00 wine is then cancelled.
	type paidBill struct{ billID, tableID, burgerOrder uint }
	paid := func(t *testing.T) paidBill {
		v.t = t
		v.seq++
		table := database.Table{BusinessID: v.bizID, TableCode: fmt.Sprintf("refund-%d", v.seq), Name: fmt.Sprintf("R%d", v.seq), IsActive: true}
		require.NoError(t, v.db.Create(&table).Error)
		bill := &database.Bill{BusinessID: v.bizID, TableID: table.ID, Status: database.BillStatusOpen, SettlementAddr: "0x2", TippingAddr: "0x3"}
		require.NoError(t, database.CreateBill(bill, nil))
		food, drink := v.pendingOrder(bill.ID, "guest", 0, burger(1)), v.pendingOrder(bill.ID, "guest", 0, wine(1))
		v.approve(food.ID)
		v.approve(drink.ID)
		require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]any{"paid_amount": 2100, "status": database.BillStatusPaid}).Error)
		require.NoError(t, database.UpdateOrderStatus(drink.ID, database.OrderStatusOrderCancelled, legacyOrderStaff, "out of stock"))
		v.requireBill(bill.ID, 2100, 2)
		return paidBill{bill.ID, table.ID, food.ID}
	}
	for name, refund := range map[string]func(t *testing.T, billID uint) error{
		"provider": func(t *testing.T, billID uint) error {
			v.payment(billID, 2100, "stripe", fmt.Sprintf("plugin_pi_%d", billID))
			_, err := database.ApplyPluginRefundCumulative(fmt.Sprintf("plugin_pi_%d", billID), 900)
			return err
		},
		"crypto": func(t *testing.T, billID uint) error {
			return v.confirmCryptoRefund(v.payment(billID, 900, "crypto", fmt.Sprintf("0xpaid%d", billID)))
		},
		"in the dashboard": func(t *testing.T, billID uint) error {
			payment := v.payment(billID, 900, "stripe", fmt.Sprintf("plugin_pi_%d", billID))
			_, _, err := database.RefundBillPayment(billID, payment.ID, "owner", "cancelled")
			return err
		},
		"cash": func(t *testing.T, billID uint) error {
			payment := database.AlternativePayment{BillID: billID, ParticipantAddr: "guest", ParticipantName: "Guest", Amount: 900, BillAmountCents: 900,
				PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusConfirmed}
			require.NoError(t, v.db.Create(&payment).Error)
			_, _, err := database.RefundBillAlternativePayment(billID, payment.ID, "owner", "cancelled")
			return err
		},
	} {
		for _, status := range []database.BillStatus{database.BillStatusPaid, database.BillStatusClosed} {
			t.Run(name+"/"+string(status), func(t *testing.T) {
				bill := paid(t)
				require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", bill.billID).Update("status", status).Error)
				require.NoError(t, refund(t, bill.billID))
				v.requireBill(bill.billID, 1200, 1)
				saved, _ := billAndLines(t, bill.billID)
				assert.Equal(t, status, saved.Status)
				assert.Equal(t, int64(1200), saved.PaidAmount)
				v.requireNothingOutstanding()
				var open int64
				require.NoError(t, v.db.Model(&database.OperationalAlert{}).
					Where("resource_type = ? AND resource_id = ? AND status <> ?", "bill", bill.billID, database.OperationalAlertStatusResolved).
					Count(&open).Error)
				assert.Zero(t, open, "refund alert")
			})
		}
	}

	t.Run("crypto refund while the table has a new bill", func(t *testing.T) {
		bill := paid(t)
		require.NoError(t, database.CreateBill(&database.Bill{BusinessID: v.bizID, TableID: bill.tableID, Status: database.BillStatusOpen,
			SettlementAddr: "0x2", TippingAddr: "0x3"}, nil))
		require.NoError(t, v.confirmCryptoRefund(v.payment(bill.billID, 2100, "crypto", "0xpaidfull")))
		saved, _ := billAndLines(t, bill.billID)
		assert.Equal(t, database.BillStatusPaid, saved.Status)
		assert.Zero(t, saved.PaidAmount)
		assert.Equal(t, int64(1200), saved.TotalAmount, "the burger was served and is owed again")
	})
}

// The lines of a guest delivery are not linked to its order, and its fee and
// tip are only in the total. A rejected one owes none of it.
func TestRefundOfRejectedDelivery_Postgres(t *testing.T) {
	v := newLegacyOrderVenue(t)
	require.NoError(t, v.db.Model(&database.Business{}).Where("id = ?", v.bizID).Update("business_page_enabled", true).Error)
	settings := &database.DeliverySettings{BusinessID: v.bizID, FlatDeliveryFee: 500, EstimatedPrepTime: 20,
		DeliveryStartTime: "00:00", DeliveryEndTime: "00:00",
		ExternalPartnerLinks: database.JSONRawMessage("[]"), DeliveryZones: database.JSONRawMessage("[]")}
	require.NoError(t, v.db.Create(settings).Error)
	require.NoError(t, v.db.Model(settings).UpdateColumns(map[string]any{
		"delivery_enabled": true, "in_house_delivery_enabled": true, "delivery_hours_same_as_business": false,
		"delivery_start_time": "00:00", "delivery_end_time": "00:00", "minimum_order_amount": 0,
	}).Error)
	require.NoError(t, v.db.Create(&database.DeliveryZone{BusinessID: v.bizID, Name: "Everywhere", Boundaries: `{"postal_codes":["99999"]}`,
		DeliveryFee: 500, EstimatedTime: 20, Priority: 1, IsActive: true}).Error)
	deliveries := services.NewDeliveryService(v.db, nil)

	for name, refund := range map[string]func(bill *database.Bill) error{
		"provider": func(bill *database.Bill) error {
			v.payment(bill.ID, bill.TotalAmount, "stripe", fmt.Sprintf("plugin_pi_%d", bill.ID))
			return database.ReversePluginPayment(fmt.Sprintf("plugin_pi_%d", bill.ID))
		},
		"crypto": func(bill *database.Bill) error {
			return v.confirmCryptoRefund(v.payment(bill.ID, bill.TotalAmount, "crypto", fmt.Sprintf("0xpaid%d", bill.ID)))
		},
		"in the dashboard": func(bill *database.Bill) error {
			payment := v.payment(bill.ID, bill.TotalAmount, "stripe", fmt.Sprintf("plugin_pi_%d", bill.ID))
			_, _, err := database.RefundBillPayment(bill.ID, payment.ID, "owner", "rejected")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			v.t = t
			placed, err := deliveries.GuestDeliveryCheckout(v.bizID, services.GuestDeliveryCheckoutRequest{
				CustomerName: "Guest", CustomerPhone: "+15550100", CustomerEmail: "guest@example.test", DriverTip: 3,
				DeliveryAddress: database.DeliveryAddress{Street: "1 Main St", City: "Town", State: "CA", PostalCode: "99999", Country: "US"},
				Items:           []services.DeliveryCheckoutItemInput{{MenuItemName: "Burger", MenuItemID: "burger", Quantity: 1, Price: 10}, {MenuItemName: "Wine", MenuItemID: "wine", Quantity: 1, Price: 9}},
			})
			require.NoError(t, err)
			require.Equal(t, int64(2700), placed.Bill.TotalAmount)
			require.NoError(t, v.db.Model(&database.Bill{}).Where("id = ?", placed.Bill.ID).
				Updates(map[string]any{"paid_amount": 2700, "status": database.BillStatusPaid}).Error)
			require.NoError(t, deliveries.RejectDeliveryByOrder(v.bizID, placed.Order.ID, legacyOrderStaff, "closed early"))

			require.NoError(t, refund(placed.Bill))
			v.requireBill(placed.Bill.ID, 0, 0)
			saved, _ := billAndLines(t, placed.Bill.ID)
			assert.Equal(t, database.BillStatusPaid, saved.Status)
			assert.Zero(t, saved.PaidAmount)
			v.requireNothingOutstanding()
		})
	}
}
