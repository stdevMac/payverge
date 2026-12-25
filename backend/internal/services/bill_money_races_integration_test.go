//go:build integration_postgres

package services

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/loyalty"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// moneyRaceVenue is one restaurant on the production schema, for tests that
// line two writers up on the same bill row.
type moneyRaceVenue struct {
	db       *gorm.DB
	business database.Business
	seq      int
}

func newMoneyRaceVenue(t testing.TB) *moneyRaceVenue {
	t.Helper()
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	pg.DB.Logger = logger.Discard
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })

	v := &moneyRaceVenue{db: pg.DB, business: database.Business{
		BusinessId: "money-races", Name: "Money Races", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3",
		KitchenEnabled: true, OrdersEnabled: true, IsActive: true, DefaultCurrency: "USD", Timezone: "UTC",
	}}
	require.NoError(t, v.db.Create(&v.business).Error)
	raw, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{
		{ID: "burger", Name: "Burger", Price: 9.99, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, v.db.Create(&database.Menu{BusinessID: v.business.ID, Categories: string(raw), IsActive: true}).Error)
	require.NoError(t, v.db.Create(&database.InventorySettings{BusinessID: v.business.ID}).Error)
	require.NoError(t, v.db.Create(&database.LoyaltyProgram{
		BusinessID: v.business.ID, Enabled: true, PointsPerDollar: 1, RedemptionPointsPerDollar: 100,
	}).Error)
	return v
}

func (v *moneyRaceVenue) next() int { v.seq++; return v.seq }

// openBill seats a fresh table with a 40.00 bill.
func (v *moneyRaceVenue) openBill(t testing.TB) (*database.Table, *database.Bill) {
	t.Helper()
	n := v.next()
	table := &database.Table{BusinessID: v.business.ID, TableCode: fmt.Sprintf("RACE%d", n), Name: fmt.Sprint(n), Capacity: 4, IsActive: true}
	require.NoError(t, v.db.Create(table).Error)
	bill := &database.Bill{
		BusinessID: v.business.ID, TableID: table.ID, BillNumber: fmt.Sprintf("RACE-%d", n), Status: database.BillStatusOpen,
		Subtotal: 4000, TotalAmount: 4000, SettlementAddr: "0x2", TippingAddr: "0x3",
	}
	require.NoError(t, database.CreateBillTx(v.db, bill, []database.BillItem{{
		ID: fmt.Sprintf("race-line-%d", n), MenuItemID: "roast", Name: "Roast", Price: 40, Quantity: 1, Subtotal: 40, ItemType: OrderItemTypeMenuItem,
	}}))
	return table, bill
}

// pendingOrder adds a staff order of 7.00 that still waits for approval.
func (v *moneyRaceVenue) pendingOrder(t testing.TB, billID uint) *database.Order {
	t.Helper()
	n := v.next()
	order := &database.Order{
		BillID: billID, BusinessID: v.business.ID, OrderNumber: fmt.Sprintf("RACE-O-%d", n),
		Status: database.OrderStatusPending, CreatedBy: "staff",
	}
	require.NoError(t, database.CreateOrderTx(v.db, order, []database.OrderItem{{
		ID: fmt.Sprintf("race-order-line-%d", n), ItemType: OrderItemTypeMenuItem, MenuItemID: "dish", MenuItemName: "Dish",
		Price: 7, Quantity: 1, Subtotal: 7,
	}}))
	return order
}

// member is a loyalty customer with 1000 points.
func (v *moneyRaceVenue) member(t testing.TB) uint {
	t.Helper()
	customer := &database.Customer{Email: fmt.Sprintf("race%d@example.com", v.next()), Name: "Guest", IsActive: true}
	require.NoError(t, v.db.Create(customer).Error)
	require.NoError(t, v.db.Create(&database.CustomerBusiness{
		CustomerID: customer.ID, BusinessID: v.business.ID, LoyaltyPoints: 1000, IsActive: true, LoyaltyTier: "Bronze",
	}).Error)
	return customer.ID
}

func (v *moneyRaceVenue) points(t testing.TB, customerID uint) int {
	t.Helper()
	var link database.CustomerBusiness
	require.NoError(t, v.db.Where("customer_id = ? AND business_id = ?", customerID, v.business.ID).First(&link).Error)
	return link.LoyaltyPoints
}

func (v *moneyRaceVenue) bill(t testing.TB, id uint) database.Bill {
	t.Helper()
	var bill database.Bill
	require.NoError(t, v.db.First(&bill, id).Error)
	return bill
}

func (v *moneyRaceVenue) billLines(t testing.TB, orderID uint) (n int64) {
	t.Helper()
	require.NoError(t, v.db.Table("bill_items").Where("order_id = ?", orderID).Count(&n).Error)
	return n
}

func (v *moneyRaceVenue) checkout(table *database.Table, billID *uint) func() error {
	input := checkoutInput(table.TableCode, fmt.Sprintf("race-%d", v.next()))
	input.BillID = billID
	return func() error {
		_, err := NewGuestCheckoutService(v.db).Checkout(context.Background(), input)
		return err
	}
}

func (v *moneyRaceVenue) approve(orderID uint) func() error {
	return func() error { return database.UpdateOrderStatus(orderID, database.OrderStatusApproved, "staff", "") }
}

func (v *moneyRaceVenue) void(billID uint) func() error {
	return func() error { _, err := database.VoidBill(billID, "manager", "mistake"); return err }
}

func (v *moneyRaceVenue) cash(billID uint, amount int64) func() error {
	key := fmt.Sprintf("race-cash-%d", v.next())
	return func() error {
		_, _, err := database.CreateConfirmedAlternativePayment(&database.AlternativePayment{
			BillID: billID, ParticipantAddr: "counter", Amount: amount, PaymentMethod: database.PaymentMethodCash, IdempotencyKey: key,
		}, nil)
		return err
	}
}

// cashReleasing is cash after staff agreed to release the guests' holds.
func (v *moneyRaceVenue) cashReleasing(billID uint, amount int64) func() error {
	key := fmt.Sprintf("race-cash-%d", v.next())
	return func() error {
		_, _, err := database.CreateConfirmedAlternativePaymentReleasingHolds(&database.AlternativePayment{
			BillID: billID, ParticipantAddr: "counter", Amount: amount, PaymentMethod: database.PaymentMethodCash, IdempotencyKey: key,
		}, nil)
		return err
	}
}

func (v *moneyRaceVenue) redeem(customerID, billID uint) func() error {
	return func() error {
		_, _, _, err := loyalty.RedeemPoints(v.db, customerID, billID, v.business.ID, 500)
		return err
	}
}

func (v *moneyRaceVenue) undo(customerID, billID uint) func() error {
	return func() error { return loyalty.UndoRedemption(v.db, customerID, billID, v.business.ID) }
}

// lineUp holds one row, starts first and then second once first is waiting on a
// lock, and lets go when both wait. Each call has then done every unlocked read
// it is going to do, so a stale write happens every time instead of rarely.
func (v *moneyRaceVenue) lineUp(t *testing.T, table string, rowID uint, first, second func() error) (error, error) {
	t.Helper()
	holder := v.db.Begin()
	require.NoError(t, holder.Error)
	defer holder.Rollback()
	require.NoError(t, holder.Exec("SELECT id FROM "+table+" WHERE id = ? FOR UPDATE", rowID).Error)

	var errs [2]error
	var wg sync.WaitGroup
	for i, call := range []func() error{first, second} {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = call() }()
		require.Eventually(t, func() bool {
			var waiting int
			err := v.db.Raw(`SELECT COUNT(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error
			return err == nil && waiting > i
		}, 10*time.Second, 5*time.Millisecond, "call %d never waited for the row", i+1)
	}
	require.NoError(t, holder.Commit().Error)
	wg.Wait()
	return errs[0], errs[1]
}

// A phone that opened the menu before the first order does not know the bill id.
// Its order must not write back totals read before another write landed.
func TestGuestCheckoutWithoutBillIDKeepsConcurrentBillWrites(t *testing.T) {
	v := newMoneyRaceVenue(t)

	t.Run("payment", func(t *testing.T) {
		table, bill := v.openBill(t)
		payErr, orderErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 4000), v.checkout(table, nil))
		require.NoError(t, payErr)
		require.NoError(t, orderErr, "the order goes on a new bill")
		got := v.bill(t, bill.ID)
		require.Equal(t, database.BillStatusPaid, got.Status)
		require.EqualValues(t, 4000, got.TotalAmount)
		var fresh database.Bill
		require.NoError(t, v.db.Where("table_id = ? AND status = ?", table.ID, database.BillStatusOpen).First(&fresh).Error)
		require.EqualValues(t, 999, fresh.TotalAmount)
	})
	t.Run("order approval", func(t *testing.T) {
		table, bill := v.openBill(t)
		order := v.pendingOrder(t, bill.ID)
		approveErr, orderErr := v.lineUp(t, "bills", bill.ID, v.approve(order.ID), v.checkout(table, nil))
		require.NoError(t, approveErr)
		require.NoError(t, orderErr)
		require.EqualValues(t, 1, v.billLines(t, order.ID))
		require.EqualValues(t, 4000+700+999, v.bill(t, bill.ID).TotalAmount)
	})
	t.Run("points redemption", func(t *testing.T) {
		table, bill := v.openBill(t)
		redeemErr, orderErr := v.lineUp(t, "bills", bill.ID, v.redeem(v.member(t), bill.ID), v.checkout(table, nil))
		require.NoError(t, redeemErr)
		require.NoError(t, orderErr)
		require.EqualValues(t, 4000+999-500, v.bill(t, bill.ID).TotalAmount)
	})
	t.Run("void", func(t *testing.T) {
		table, bill := v.openBill(t)
		voidErr, orderErr := v.lineUp(t, "bills", bill.ID, v.void(bill.ID), v.checkout(table, nil))
		require.NoError(t, voidErr)
		require.NoError(t, orderErr)
		var pending int64
		require.NoError(t, v.db.Model(&database.Order{}).Where("bill_id = ? AND status = ?", bill.ID, database.OrderStatusPending).Count(&pending).Error)
		require.Zero(t, pending, "a voided bill must not get a live order")
	})
}

func TestLoyaltyRedemptionKeepsConcurrentBillWrites(t *testing.T) {
	v := newMoneyRaceVenue(t)

	t.Run("redeem after order approval", func(t *testing.T) {
		_, bill := v.openBill(t)
		order := v.pendingOrder(t, bill.ID)
		approveErr, redeemErr := v.lineUp(t, "bills", bill.ID, v.approve(order.ID), v.redeem(v.member(t), bill.ID))
		require.NoError(t, approveErr)
		require.NoError(t, redeemErr)
		require.EqualValues(t, 4000+700-500, v.bill(t, bill.ID).TotalAmount)
	})
	t.Run("redeem after guest order", func(t *testing.T) {
		table, bill := v.openBill(t)
		orderErr, redeemErr := v.lineUp(t, "bills", bill.ID, v.checkout(table, &bill.ID), v.redeem(v.member(t), bill.ID))
		require.NoError(t, orderErr)
		require.NoError(t, redeemErr)
		require.EqualValues(t, 4000+999-500, v.bill(t, bill.ID).TotalAmount)
	})
	t.Run("redeem after void", func(t *testing.T) {
		_, bill := v.openBill(t)
		member := v.member(t)
		voidErr, redeemErr := v.lineUp(t, "bills", bill.ID, v.void(bill.ID), v.redeem(member, bill.ID))
		require.NoError(t, voidErr)
		require.ErrorIs(t, redeemErr, loyalty.ErrBillNotOpen)
		require.Equal(t, 1000, v.points(t, member))
	})

	redeemed := func(t *testing.T) (*database.Bill, uint) {
		_, bill := v.openBill(t)
		member := v.member(t)
		require.NoError(t, v.redeem(member, bill.ID)())
		return bill, member
	}
	t.Run("undo after payment", func(t *testing.T) {
		bill, member := redeemed(t)
		payErr, undoErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 3500), v.undo(member, bill.ID))
		require.NoError(t, payErr)
		require.ErrorIs(t, undoErr, loyalty.ErrBillNotOpen)
		got := v.bill(t, bill.ID)
		require.Equal(t, database.BillStatusPaid, got.Status)
		require.EqualValues(t, 3500, got.TotalAmount)
		require.Equal(t, 500, v.points(t, member))
	})
	t.Run("undo after void", func(t *testing.T) {
		bill, member := redeemed(t)
		voidErr, undoErr := v.lineUp(t, "bills", bill.ID, v.void(bill.ID), v.undo(member, bill.ID))
		require.NoError(t, voidErr)
		require.ErrorIs(t, undoErr, loyalty.ErrBillNotOpen)
		require.Equal(t, 1000, v.points(t, member), "the points come back once")
	})
	t.Run("undo after order approval", func(t *testing.T) {
		bill, member := redeemed(t)
		order := v.pendingOrder(t, bill.ID)
		approveErr, undoErr := v.lineUp(t, "bills", bill.ID, v.approve(order.ID), v.undo(member, bill.ID))
		require.NoError(t, approveErr)
		require.NoError(t, undoErr)
		require.EqualValues(t, 4000+700, v.bill(t, bill.ID).TotalAmount)
		require.Equal(t, 1000, v.points(t, member))
	})
}

// Every ledger path locks the bill before the payment, request or share, so two
// of them on one bill queue up instead of deadlocking.
func TestBillLedgerPathsLockTheBillFirst(t *testing.T) {
	v := newMoneyRaceVenue(t)
	holdShare := func(t *testing.T, billID uint) *database.BillSplitShare {
		share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
			BillID: billID, GuestSessionID: "guest", Mode: database.BillSplitModeCustom, AmountCents: 2000, HoldTTL: 10 * time.Minute,
		})
		require.NoError(t, err)
		return share
	}

	settle := func(shareID uint) func() error {
		return func() error {
			_, _, _, err := database.SettleBillSplitShare(database.SettleBillSplitShareInput{
				ShareID: shareID, GuestSessionID: "guest", IdempotencyKey: fmt.Sprintf("share-settle-%d", shareID), Tender: "card",
			})
			return err
		}
	}
	askForCash := func(t *testing.T, billID, shareID uint) func() error {
		request := &database.AlternativePayment{
			BillID: billID, ParticipantAddr: database.BillSplitAlternativePaymentParticipantAddr(shareID), Amount: 2000,
			PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending,
		}
		require.NoError(t, v.db.Create(request).Error)
		return func() error {
			_, _, err := database.ConfirmPendingAlternativePayment(billID, request.ID, "staff", nil)
			return err
		}
	}

	// Staff agreed to release the guest's share: only the till's money counts.
	t.Run("till takes the whole bill, guest settles a held share", func(t *testing.T) {
		_, bill := v.openBill(t)
		share := holdShare(t, bill.ID)
		tillErr, shareErr := v.lineUp(t, "bills", bill.ID, v.cashReleasing(bill.ID, 4000), settle(share.ID))
		require.NoError(t, tillErr)
		require.ErrorIs(t, shareErr, database.ErrSplitShareAlreadyFinal)
		require.EqualValues(t, 4000, v.bill(t, bill.ID).PaidAmount)
	})
	t.Run("till takes the whole bill, staff confirm a share's cash request", func(t *testing.T) {
		_, bill := v.openBill(t)
		share := holdShare(t, bill.ID)
		tillErr, confirmErr := v.lineUp(t, "bills", bill.ID, v.cashReleasing(bill.ID, 4000), askForCash(t, bill.ID, share.ID))
		require.NoError(t, tillErr)
		require.ErrorIs(t, confirmErr, database.ErrAlternativePaymentRequestNotPending)
		require.EqualValues(t, 4000, v.bill(t, bill.ID).PaidAmount)
	})
	// Nobody agreed: the till is refused and the guest's share still counts.
	t.Run("till is refused the whole bill, guest settles a held share", func(t *testing.T) {
		_, bill := v.openBill(t)
		share := holdShare(t, bill.ID)
		tillErr, shareErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 4000), settle(share.ID))
		require.ErrorIs(t, tillErr, database.ErrSplitAmountUnavailable)
		require.NoError(t, shareErr)
		require.EqualValues(t, 2000, v.bill(t, bill.ID).PaidAmount)
	})
	t.Run("till is refused the whole bill, staff confirm a share's cash request", func(t *testing.T) {
		_, bill := v.openBill(t)
		share := holdShare(t, bill.ID)
		tillErr, confirmErr := v.lineUp(t, "bills", bill.ID, v.cash(bill.ID, 4000), askForCash(t, bill.ID, share.ID))
		require.ErrorIs(t, tillErr, database.ErrSplitAmountUnavailable)
		require.NoError(t, confirmErr)
		require.EqualValues(t, 2000, v.bill(t, bill.ID).PaidAmount)
	})
	// The guest was first: the till cannot take the whole bill on top of it.
	t.Run("guest settles a held share, till takes the whole bill", func(t *testing.T) {
		_, bill := v.openBill(t)
		share := holdShare(t, bill.ID)
		shareErr, tillErr := v.lineUp(t, "bills", bill.ID, settle(share.ID), v.cashReleasing(bill.ID, 4000))
		require.NoError(t, shareErr)
		require.Error(t, tillErr)
		require.EqualValues(t, 2000, v.bill(t, bill.ID).PaidAmount)
	})
	// Two people press "received" for the same share: it counts once.
	t.Run("two staff confirm a share's cash request", func(t *testing.T) {
		_, bill := v.openBill(t)
		confirm := askForCash(t, bill.ID, holdShare(t, bill.ID).ID)
		first, _ := v.lineUp(t, "bills", bill.ID, confirm, confirm)
		require.NoError(t, first)
		require.EqualValues(t, 2000, v.bill(t, bill.ID).PaidAmount)
	})
	t.Run("staff refund, provider refund notice", func(t *testing.T) {
		notices := map[string]func(string) error{
			"full":       database.ReversePluginPayment,
			"partial":    func(tx string) error { return database.PartialReversePluginPayment(tx, 3000) },
			"cumulative": func(tx string) error { _, err := database.ApplyPluginRefundCumulative(tx, 3000); return err },
			"dispute":    func(tx string) error { _, err := database.SetPluginDisputedCents(tx, 3000); return err },
		}
		for name, notice := range notices {
			t.Run(name, func(t *testing.T) {
				_, bill := v.openBill(t)
				txHash := "plugin_race_" + name
				_, _, err := database.ApplyConfirmedPayment(database.ConfirmedPaymentInput{
					BillID: bill.ID, PayerAddr: "plugin", Amount: 3000, TxHash: txHash,
					Status: database.PaymentStatusConfirmed, PaymentMethod: "stripe",
				}, nil)
				require.NoError(t, err)
				payment, err := database.GetPaymentByTxHash(txHash)
				require.NoError(t, err)
				refundErr, noticeErr := v.lineUp(t, "bills", bill.ID,
					func() error {
						_, _, err := database.RefundBillPayment(bill.ID, payment.ID, "manager", "complaint")
						return err
					},
					func() error { return notice(txHash) })
				require.NoError(t, refundErr)
				require.NoError(t, noticeErr)
				require.Zero(t, v.bill(t, bill.ID).PaidAmount)
			})
		}
	})
}

// The previous holder's refresh read the claim before a manager took it over.
func TestDeliveryTakeOverSurvivesPreviousHoldersRefresh(t *testing.T) {
	v := newMoneyRaceVenue(t)
	_, bill := v.openBill(t)
	delivery := &database.DeliveryOrder{
		BusinessID: v.business.ID, BillID: bill.ID, DeliveryNumber: "RACE-D", DeliveryType: database.DeliveryTypeInHouse,
		Status: database.DeliveryStatusPreparing, CustomerName: "C", CustomerPhone: "1", QuoteMetadata: database.JSONRawMessage("{}"),
	}
	require.NoError(t, v.db.Create(delivery).Error)
	var staff [2]database.Staff
	for i := range staff {
		staff[i] = database.Staff{BusinessID: v.business.ID, Name: fmt.Sprintf("S%d", i), Email: fmt.Sprintf("race-s%d@example.com", i), Role: "server", InvitedBy: "0x1", IsActive: true}
		require.NoError(t, v.db.Create(&staff[i]).Error)
	}
	service := NewDeliveryService(v.db, nil)
	claim := func(s *database.Staff, steal bool) func() error {
		return func() error {
			_, _, err := service.ClaimDeliveryOrder(v.business.ID, delivery.ID, ClaimActor{StaffID: &s.ID, Name: s.Name, Role: "server", CanSteal: steal}, steal)
			return err
		}
	}
	require.NoError(t, claim(&staff[0], false)())

	takeOverErr, refreshErr := v.lineUp(t, "delivery_orders", delivery.ID, claim(&staff[1], true), claim(&staff[0], false))

	require.NoError(t, takeOverErr)
	var held *DeliveryClaimHeldError
	require.ErrorAs(t, refreshErr, &held)
	require.Equal(t, staff[1].ID, *held.ClaimedByStaffID)
	var got database.DeliveryOrder
	require.NoError(t, v.db.First(&got, delivery.ID).Error)
	require.Equal(t, staff[1].ID, *got.ClaimedByStaffID)
}

// BenchmarkBillMoneyWrites covers the writes that take the bill lock, without
// contention, each on a fresh bill.
func BenchmarkBillMoneyWrites(b *testing.B) {
	v := newMoneyRaceVenue(b)
	run := func(name string, prepare func() func() error) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				op := prepare()
				b.StartTimer()
				if err := op(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	run("checkout_without_bill_id", func() func() error {
		table, _ := v.openBill(b)
		return v.checkout(table, nil)
	})
	run("redeem_and_undo", func() func() error {
		_, bill := v.openBill(b)
		member := v.member(b)
		redeem, undo := v.redeem(member, bill.ID), v.undo(member, bill.ID)
		return func() error {
			if err := redeem(); err != nil {
				return err
			}
			return undo()
		}
	})
	run("settle_split_share", func() func() error {
		_, bill := v.openBill(b)
		share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
			BillID: bill.ID, GuestSessionID: "guest", Mode: database.BillSplitModeCustom, AmountCents: 2000, HoldTTL: 10 * time.Minute,
		})
		require.NoError(b, err)
		return func() error {
			_, _, _, err := database.SettleBillSplitShare(database.SettleBillSplitShareInput{
				ShareID: share.ID, GuestSessionID: "guest", IdempotencyKey: fmt.Sprintf("bench-%d", share.ID), Tender: "card",
			})
			return err
		}
	})
}
