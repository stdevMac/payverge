//go:build integration_postgres

package services

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A guest opens the USDC wallet at the moment the delivery on the bill is called
// off. A transfer whose wallet was opened has to settle, on a bill that still
// charges what it pays: the wallet stays closed, or the delivery stays.
func TestDeliveryCalledOffWhileAWalletOpens_Postgres(t *testing.T) {
	v := newLockVenue(t)
	db := database.GetDB()
	service := NewDeliveryService(db, nil)
	const food, sent, fee = 5_800, 19_100, 500

	ways := []struct {
		name    string
		callOff func(delivery *database.DeliveryOrder) error
	}{
		{"cancel", func(d *database.DeliveryOrder) error { return service.CancelDeliveryOrder(d.ID, "closed", "staff:1") }},
		{"reject", func(d *database.DeliveryOrder) error {
			return service.RejectDeliveryByOrder(d.BusinessID, *d.OrderID, "staff:1", "closed")
		}},
		{"failed on the way", func(d *database.DeliveryOrder) error {
			return service.UpdateDeliveryStatus(d.ID, database.DeliveryStatusFailed, nil, "driver:1")
		}},
		{"payment window over", func(*database.DeliveryOrder) error { return service.ExpireUnpaidDeliveries() }},
	}
	for w, way := range ways {
		for _, atTable := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/table=%t", way.name, atTable), func(t *testing.T) {
				var calledOff, opened int
				for round := range 100 {
					key := fmt.Sprintf("%d-%t-%d", w, atTable, round)
					bill := &database.Bill{BusinessID: v.business.ID, Status: database.BillStatusOpen}
					if atTable {
						bill.TableID = v.table(t).ID
					}
					require.NoError(t, database.CreateBill(bill, []database.BillItem{}))
					addOrder := func(cents int64, by string) *database.Order {
						price := float64(cents) / 100
						order := &database.Order{BillID: bill.ID, BusinessID: v.business.ID, Status: database.OrderStatusPending, CreatedBy: by}
						require.NoError(t, database.CreateOrderTx(db, order, []database.OrderItem{{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: price, Subtotal: price}}))
						require.NoError(t, db.Create(&database.BillItem{ID: uuid.NewString(), BillID: bill.ID, OrderID: &order.ID,
							MenuItemID: "soup", Name: "Soup", Quantity: 1, Price: price, Subtotal: price}).Error)
						bill.Subtotal += cents
						return order
					}
					order := addOrder(sent, "guest_delivery")
					if atTable {
						addOrder(food, "guest")
					}
					bill.TotalAmount = bill.Subtotal + fee
					require.NoError(t, db.Model(bill).Updates(map[string]any{"subtotal": bill.Subtotal, "total_amount": bill.TotalAmount}).Error)
					over := time.Now().UTC().Add(-time.Minute)
					delivery := &database.DeliveryOrder{BusinessID: v.business.ID, BillID: bill.ID, OrderID: &order.ID, DeliveryNumber: "D-" + key,
						DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusConfirmed, Priority: database.PriorityNormal, DeliveryFee: fee,
						PaymentExpiresAt: &over, CustomerName: "G", CustomerPhone: "1", QuoteMetadata: []byte("{}"), CreatedAt: time.Now()}
					require.NoError(t, db.Create(delivery).Error)

					pays := bill.Subtotal // the food of both orders, not the fee

					// The sweep waits for any quote, so there the guest asks for it now.
					ask := func() (*database.CryptoPaymentQuote, error) {
						now, guest := time.Now(), "guest-"+key
						return database.IssueCryptoPaymentQuote(database.IssueCryptoPaymentQuoteInput{BillID: bill.ID, BusinessID: bill.BusinessID,
							SettlementAddress: "0x1111111111111111111111111111111111111111", ChainID: 8453, PaymentMethod: "usdc_payment",
							BaseMicrounits: pays * 10_000, IssuedAt: now, ExpiresAt: now.Add(30 * time.Minute),
							AmountCents: pays, PayerGuestSession: &guest})
					}
					var quote *database.CryptoPaymentQuote
					var err error
					sweep := way.name == "payment window over"
					if !sweep {
						quote, err = ask()
						require.NoError(t, err)
					}
					delay := time.Duration(rand.IntN(8_000)-4_000) * time.Microsecond
					errs := atOnce(
						func() error {
							time.Sleep(-delay) // whoever is not delayed starts at once
							return way.callOff(delivery)
						},
						func() error {
							time.Sleep(delay)
							if sweep {
								if quote, err = ask(); err != nil {
									return err
								}
							}
							return database.SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now())
						},
					)
					require.NoError(t, db.First(delivery, delivery.ID).Error)
					require.NoError(t, db.First(order, order.ID).Error)
					require.NoError(t, db.First(bill, bill.ID).Error)
					gone := delivery.Status == database.DeliveryStatusCancelled || delivery.Status == database.DeliveryStatusFailed
					if errs[0] != nil {
						require.ErrorIs(t, errs[0], database.ErrOnlineCheckoutInProgress)
						require.False(t, gone)
					}
					if errs[1] != nil {
						require.True(t, errors.Is(errs[1], database.ErrBillNotPayable) || errors.Is(errs[1], database.ErrPaymentExceedsRemaining), "round %d: %v", round, errs[1])
					}
					require.Equal(t, gone, order.Status == database.OrderStatusOrderCancelled, "round %d: half called off", round)
					require.NotEqual(t, gone, errs[1] == nil, "round %d: exactly one of the two happens", round)
					if !gone {
						opened++
						minedAt := time.Now()
						_, _, err := database.ApplyConfirmedPayment(database.ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "0xguest", Amount: pays,
							TxHash: fmt.Sprintf("0x%064x", quote.ID), Status: database.PaymentStatusConfirmed, PaymentMethod: "crypto",
							CryptoQuoteID: quote.ID, CryptoQuoteExactMicrounits: quote.ExactMicrounits, CryptoTransferMinedAt: &minedAt}, nil)
						require.NoError(t, err, "round %d", round)
						continue
					}
					calledOff++
					if atTable {
						require.EqualValues(t, food, bill.TotalAmount)
						require.Equal(t, database.BillStatusOpen, bill.Status)
					} else {
						require.Equal(t, database.BillStatusAbandoned, bill.Status)
					}
				}
				t.Logf("called off %d, opened %d", calledOff, opened)
			})
		}
	}
}
