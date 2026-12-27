//go:build integration_postgres

package database

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// These tests run what a busy venue does at the same moment. Postgres ends one
// side of a lock cycle with "deadlock detected", so none of them may fail. The
// order all of them keep is written down in docs/architecture/money-flow.md.

func moneyLockVenue(t *testing.T) uint {
	t.Helper()
	pg := startGenesisPostgres(t)
	prev := db
	SetTestDB(pg.DB)
	t.Cleanup(func() { SetTestDB(prev) })
	return seedGenesisBusiness(t, pg.DB, "money-locks")
}

// together starts every step at once and returns their errors.
func together(steps ...func() error) []error {
	start := make(chan struct{})
	results := make([]chan error, len(steps))
	for i, step := range steps {
		results[i] = make(chan error, 1)
		go func() {
			<-start
			results[i] <- step()
		}()
	}
	close(start)
	errs := make([]error, len(steps))
	for i := range steps {
		errs[i] = <-results[i]
	}
	return errs
}

func lockTestBill(t *testing.T, businessID uint, total int64) *Bill {
	t.Helper()
	bill := &Bill{BusinessID: businessID, Status: BillStatusOpen, Subtotal: total, TotalAmount: total}
	require.NoError(t, CreateBill(bill, []BillItem{}))
	return bill
}

func payLockTestBill(t *testing.T, bill *Bill, hash string, amount int64) {
	t.Helper()
	_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "p", Amount: amount,
		TxHash: hash, Status: PaymentStatusConfirmed, PaymentMethod: "stripe"}, nil)
	require.NoError(t, err)
}

func cashFor(bill *Bill, amount int64) func() error {
	return func() error {
		_, _, err := CreateConfirmedAlternativePayment(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "cash",
			Amount: amount, PaymentMethod: PaymentMethodCash}, nil)
		return err
	}
}

// A refund, a dispute and a dispute won on one bill beside payments on others.
func TestProviderReversalBesidePayments_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	for round := range 40 {
		refunded, disputed, won, partly := lockTestBill(t, businessID, 1000), lockTestBill(t, businessID, 1000), lockTestBill(t, businessID, 1000), lockTestBill(t, businessID, 1000)
		cash, card := lockTestBill(t, businessID, 1000), lockTestBill(t, businessID, 1000)
		hash := func(name string) string { return fmt.Sprintf("plugin_%s_%d", name, round) }
		payLockTestBill(t, refunded, hash("refunded"), 1000)
		payLockTestBill(t, disputed, hash("disputed"), 1000)
		payLockTestBill(t, won, hash("won"), 1000)
		payLockTestBill(t, partly, hash("partly"), 1000)
		_, err := SetPluginDisputedCents(hash("won"), 1000)
		require.NoError(t, err)

		for _, err := range together(
			cashFor(cash, 1000),
			func() error { _, err := ApplyPluginRefundCumulative(hash("refunded"), 400); return err },
			func() error {
				_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: card.ID, PayerAddr: "p", Amount: 1000,
					TxHash: hash("card"), Status: PaymentStatusConfirmed, PaymentMethod: "stripe"}, nil)
				return err
			},
			func() error { _, err := SetPluginDisputedCents(hash("disputed"), 1000); return err },
			func() error { return PartialReversePluginPayment(hash("partly"), 300) },
			func() error { _, err := SetPluginDisputedCents(hash("won"), 0); return err },
		) {
			require.NoError(t, err, "round %d", round)
		}
	}
	var aggregate BusinessRevenueAggregate
	require.NoError(t, db.Where("business_id = ?", businessID).First(&aggregate).Error)
	var paid int64
	require.NoError(t, db.Model(&Bill{}).Where("business_id = ?", businessID).Select("SUM(paid_amount)").Scan(&paid).Error)
	require.EqualValues(t, 40*(1000+600+1000+0+700+1000), paid)
	require.Equal(t, paid, aggregate.NetRevenueCents)
}

// The owner saves another wallet while guests pay: the open bills follow it.
func TestWalletChangeBesidePayments_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	for round := range 40 {
		bills := []*Bill{lockTestBill(t, businessID, 2000), lockTestBill(t, businessID, 2000), lockTestBill(t, businessID, 2000)}
		var before Business
		require.NoError(t, db.First(&before, businessID).Error)
		after := before
		after.SettlementAddr = fmt.Sprintf("0x%040d", round+1)
		for _, err := range together(
			cashFor(bills[2], 1000), cashFor(bills[1], 1000), cashFor(bills[0], 1000),
			func() error { return UpdateBusinessChanges(&before, &after) },
		) {
			require.NoError(t, err, "round %d", round)
		}
		var stale int64
		require.NoError(t, db.Model(&Bill{}).Where("business_id = ? AND status IN ? AND settlement_addr <> ?",
			businessID, activeBillStatusStrings(), after.SettlementAddr).Count(&stale).Error)
		require.Zero(t, stale)
	}
}

// Two people join the same two tables, each dragging the other way, and two
// move a check the other way round.
func TestOppositeTableMoves_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	expected := func(err error) bool {
		return err == nil || errors.Is(err, ErrFloorNoActiveBill) || errors.Is(err, ErrFloorTargetOccupied)
	}
	for round := range 25 {
		tables := make([]Table, 4)
		for i := range tables {
			tables[i] = Table{BusinessID: businessID, Name: fmt.Sprintf("T%d-%d", round, i), TableCode: fmt.Sprintf("TC%d%d", round, i), IsActive: true}
			require.NoError(t, db.Create(&tables[i]).Error)
			bill := &Bill{BusinessID: businessID, TableID: tables[i].ID, Status: BillStatusOpen, Subtotal: 1000, TotalAmount: 1000}
			require.NoError(t, CreateBill(bill, []BillItem{{Name: "Soup", MenuItemID: "soup", Price: 10, Quantity: 1, Subtotal: 10}}))
		}
		merge := func(from, to int) func() error {
			return func() error {
				_, _, err := MergeTableChecks(MergeTablesInput{BusinessID: businessID, SourceTableID: tables[from].ID, TargetTableID: tables[to].ID, Actor: "staff"})
				return err
			}
		}
		transfer := func(from, to int) func() error {
			return func() error {
				_, err := TransferActiveBill(TransferBillInput{BusinessID: businessID, SourceTableID: tables[from].ID, TargetTableID: tables[to].ID, Actor: "staff"})
				return err
			}
		}
		for i, err := range together(merge(0, 1), merge(1, 0), transfer(2, 3), transfer(3, 2)) {
			require.True(t, expected(err), "round %d step %d: %v", round, i, err)
		}
		var subtotal int64
		require.NoError(t, db.Model(&Bill{}).Where("table_id IN ? AND status = ?", []uint{tables[0].ID, tables[1].ID}, BillStatusOpen).
			Select("COALESCE(SUM(subtotal), 0)").Scan(&subtotal).Error)
		require.EqualValues(t, 2000, subtotal)
		var open int64
		require.NoError(t, db.Model(&Bill{}).Where("table_id IN ? AND status = ?", []uint{tables[0].ID, tables[1].ID}, BillStatusOpen).Count(&open).Error)
		require.EqualValues(t, 1, open)
	}
}

// Staff turn down the request to pay a share in cash while its guest pays the
// share by card.
func TestShareRequestRejectedWhileCardSettlesShare_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	for round := range 60 {
		bill := lockTestBill(t, businessID, 1000)
		payLockTestBill(t, bill, fmt.Sprintf("plugin_share_%d", round), 1000)
		var payment Payment
		require.NoError(t, db.Where("bill_id = ?", bill.ID).First(&payment).Error)
		hold := time.Now().Add(time.Hour)
		share := BillSplitShare{BillID: bill.ID, GuestSessionID: "g", Mode: BillSplitModeCustom,
			AmountCents: 1000, Status: BillSplitShareStatusHeld, HoldExpiresAt: &hold}
		require.NoError(t, db.Create(&share).Error)
		var requests []AlternativePayment
		for _, method := range []AlternativePaymentMethod{PaymentMethodCash, "card"} {
			request := AlternativePayment{BillID: bill.ID, Amount: 1000, PaymentMethod: method, Status: AltPaymentStatusPending,
				ParticipantAddr: BillSplitAlternativePaymentParticipantAddr(share.ID)}
			require.NoError(t, db.Create(&request).Error)
			requests = append(requests, request)
		}
		for i, err := range together(
			func() error {
				_, err := MarkBillSplitShareSettledByPayment(MarkBillSplitShareSettledByPaymentInput{BillID: bill.ID, ShareID: share.ID, PaymentID: payment.ID})
				return err
			},
			func() error {
				_, err := RejectPendingAlternativePayment(bill.ID, requests[0].ID, "staff", "no", time.Now())
				return err
			},
			func() error {
				_, err := CancelPendingAlternativePayment(bill.ID, requests[1].ID, "guest", "no", time.Now())
				return err
			},
		) {
			if !errors.Is(err, ErrAlternativePaymentRequestExpired) {
				require.NoError(t, err, "round %d step %d", round, i)
			}
		}
	}
}

// The chain confirms a USDC refund while someone refunds the same payment by
// hand. One of them wins, once.
func TestCryptoRefundConfirmedBesideRefundByHand_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	for round := range 60 {
		bill := lockTestBill(t, businessID, 1000)
		payLockTestBill(t, bill, fmt.Sprintf("0xusdc%d", round), 1000)
		var payment Payment
		require.NoError(t, db.Where("bill_id = ?", bill.ID).First(&payment).Error)
		sent := fmt.Sprintf("0xrefund%d", round)
		refund := PaymentRefund{BusinessID: businessID, BillID: bill.ID, PaymentID: payment.ID, ChainID: 8453, Token: "USDC", AmountBaseUnits: 1,
			VerifiedRecipient: "0xdead00000000000000000000000000000000beef", Status: PaymentRefundStatusSubmitted, SubmittedTxHash: &sent,
			IdempotencyKey: sent, RequestedBy: "staff", Reason: "wrong bill"}
		require.NoError(t, db.Create(&refund).Error)
		for i, err := range together(
			func() error {
				_, _, _, err := ConfirmCryptoRefundAndApplyLedgerWithHook(refund.ID, sent, 12, "worker", nil)
				return err
			},
			func() error { _, _, err := RefundBillPayment(bill.ID, payment.ID, "staff", "by hand"); return err },
		) {
			if !errors.Is(err, ErrPaymentNotRefundable) {
				require.NoError(t, err, "round %d step %d", round, i)
			}
		}
		var left Bill
		require.NoError(t, db.First(&left, bill.ID).Error)
		require.Zero(t, left.PaidAmount)
	}
}

// An ingredient is taken off the list while the kitchen approves dishes that
// use it and whose recipes still carry old dish ids.
func TestIngredientRemovedWhileOrderApproved_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	require.NoError(t, db.Create(&Menu{BusinessID: businessID, IsActive: true,
		Categories: `[{"id":"m","name":"M","items":[{"id":"soup","name":"Soup","price":5,"is_available":true},{"id":"stew","name":"Stew","price":5,"is_available":true}]}]`}).Error)
	require.NoError(t, db.Create(&InventorySettings{BusinessID: businessID, InventoryEnabled: true, AutoDeductOnOrderApproval: true,
		AvailabilitySyncMode: InventoryAvailabilityModeWarn}).Error)
	for round := range 40 {
		var items []InventoryItem
		for i := range 3 {
			item := InventoryItem{BusinessID: businessID, Name: fmt.Sprintf("I%d-%d", round, i), Unit: "g", CurrentQuantity: 100, IsActive: true}
			require.NoError(t, db.Create(&item).Error)
			items = append(items, item)
		}
		require.NoError(t, db.Where("business_id = ?", businessID).Delete(&InventoryRecipe{}).Error)
		for i, item := range items {
			for _, dish := range []string{"Stew", "Soup"} {
				require.NoError(t, db.Create(&InventoryRecipe{BusinessID: businessID, InventoryItemID: item.ID,
					MenuItemID: fmt.Sprintf("old-%s-%d-%d", dish, round, i), MenuItemName: dish, QuantityRequired: 1}).Error)
			}
		}
		bill := lockTestBill(t, businessID, 1000)
		order := &Order{BillID: bill.ID, BusinessID: businessID, Status: OrderStatusPending, CreatedBy: "guest"}
		require.NoError(t, CreateOrderTx(db, order, []OrderItem{
			{MenuItemID: "soup", MenuItemName: "Soup", Quantity: 1, Price: 5, Subtotal: 5},
			{MenuItemID: "stew", MenuItemName: "Stew", Quantity: 1, Price: 5, Subtotal: 5},
		}))
		off := items[1]
		off.IsActive = false
		for i, err := range together(
			func() error { return UpdateOrderStatus(order.ID, OrderStatusApproved, "chef", "") },
			func() error { return DeactivateInventoryItem(businessID, items[0].ID) },
			func() error { return UpdateInventoryItem(&off, items[1], "owner") },
		) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
	}
}

// Staff take dishes off several bills at once while the kitchen approves an
// order. The dishes use the same ingredients, and every bill lists them in
// another order, so the stock must not go back line by line.
func TestLinesTakenOffBesideApprovals_Postgres(t *testing.T) {
	businessID := moneyLockVenue(t)
	dishes := []string{"soup", "stew", "salad"}
	require.NoError(t, db.Create(&Menu{BusinessID: businessID, IsActive: true,
		Categories: `[{"id":"m","name":"M","items":[{"id":"soup","name":"soup","price":5,"is_available":true},{"id":"stew","name":"stew","price":5,"is_available":true},{"id":"salad","name":"salad","price":5,"is_available":true}]}]`}).Error)
	require.NoError(t, db.Create(&InventorySettings{BusinessID: businessID, InventoryEnabled: true, AutoDeductOnOrderApproval: true,
		AvailabilitySyncMode: InventoryAvailabilityModeWarn}).Error)
	stock := make([]InventoryItem, len(dishes))
	for i, dish := range dishes {
		stock[i] = InventoryItem{BusinessID: businessID, Name: dish, Unit: "g", CurrentQuantity: 10000, IsActive: true}
		require.NoError(t, db.Create(&stock[i]).Error)
		require.NoError(t, db.Create(&InventoryRecipe{BusinessID: businessID, InventoryItemID: stock[i].ID,
			MenuItemID: dish, MenuItemName: dish, QuantityRequired: 1}).Error)
	}
	var venue Business
	require.NoError(t, db.First(&venue, businessID).Error)
	ordered := func(sequence ...int) (*Bill, *Order) {
		bill := lockTestBill(t, businessID, 0)
		items := make([]OrderItem, len(sequence))
		for i, n := range sequence {
			items[i] = OrderItem{MenuItemID: dishes[n], MenuItemName: dishes[n], Quantity: 2, Price: 5, Subtotal: 10}
		}
		order := &Order{BillID: bill.ID, BusinessID: businessID, Status: OrderStatusPending, CreatedBy: "staff"}
		require.NoError(t, CreateExtraOrderTx(db, order, items))
		return bill, order
	}
	const rounds = 30
	for round := range rounds {
		var steps []func() error
		for _, sequence := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}} {
			bill, order := ordered(sequence...)
			require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "chef", ""))
			loaded, lines, err := GetBillByID(bill.ID)
			require.NoError(t, err)
			require.Len(t, lines, 3)
			left := lines[:0:0]
			for i, line := range lines[1:] { // one line gone, one lowered, one kept
				line.Quantity = i + 1
				left = append(left, line)
			}
			steps = append(steps, func() error {
				_, _, _, err := ReplaceBillLines(loaded, BillLinesReplacement{Business: &venue, Actor: "staff", Limit: ReductionUnlimited, Lines: left})
				return err
			})
		}
		for range 2 {
			_, order := ordered(1, 0, 2)
			steps = append(steps, func() error { return UpdateOrderStatus(order.ID, OrderStatusApproved, "chef", "") })
		}
		for i, err := range together(steps...) {
			require.NoError(t, err, "round %d step %d", round, i)
		}
	}
	// Each round leaves 3 bills with 1 + 2 units and 2 orders with 6.
	var left float64
	require.NoError(t, db.Model(&InventoryItem{}).Where("business_id = ?", businessID).Select("SUM(current_quantity)").Scan(&left).Error)
	require.InDelta(t, 30000-rounds*(3*3+2*6), left, 0.001)
}
