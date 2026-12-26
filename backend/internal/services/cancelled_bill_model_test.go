package services_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/accounting"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// This file checks cancelled orders, refunds and disputes on a bill in every
// order they can happen. It walks all states a bill can reach, applies every
// possible event to each of them, and compares the saved bill, its lines, its
// alert and the accounting figures with billModel, which shares no code with
// the application. Every sequence of events is a path through those states.

// modelOrder is an order whose dishes cost dishes cents before tax and fee.
type modelOrder struct {
	dishes int64
	lines  int
	bundle bool
}

type modelPayment struct {
	kind     string // provider, app, cash or crypto
	amount   int64
	left     int64
	refunded int64 // cumulative, as the provider reports it
	disputed int64
	over     bool // refunded or reversed in full
}

// billModel is what the bill must look like. 10% tax and a 5% service fee on
// prices that are multiples of 20 cents keep every amount whole.
type billModel struct {
	orders    []modelOrder
	extra     int64 // delivery fee and tip, only in the total
	cancelled []bool
	onBill    []bool
	payments  []modelPayment
	paid      int64
	status    database.BillStatus
	settled   bool // the bill was paid at some point
	newBill   bool // its table or counter has another active bill
}

func (m billModel) total(count func(order int) bool) int64 {
	var total int64
	for i, order := range m.orders {
		if count(i) {
			total += order.dishes * 115 / 100
		}
	}
	if total > 0 {
		total += m.extra
	}
	return total
}

func (m billModel) onBillTotal() int64 { return m.total(func(i int) bool { return m.onBill[i] }) }
func (m billModel) owed() int64        { return m.total(func(i int) bool { return !m.cancelled[i] }) }

// refundDue is the amount the one alert must name; 0 means no alert.
func (m billModel) refundDue() int64 {
	for _, cancelled := range m.cancelled {
		if cancelled {
			return max(m.paid-m.owed(), 0)
		}
	}
	return 0
}

func (m billModel) isSettled() bool { return m.status == "paid" || m.status == "closed" }

// settle is the rule.
func (m *billModel) settle() {
	if owed := m.owed(); m.paid <= owed || m.paid < m.onBillTotal() {
		for i := range m.orders {
			m.onBill[i] = m.onBill[i] && !m.cancelled[i]
		}
	}
	total := m.onBillTotal()
	switch {
	case m.isSettled(): // for good
	case m.paid >= total && (m.paid > 0 || m.settled):
		m.status, m.settled = "paid", true
	case m.paid > 0:
		m.status = "partial"
	default:
		m.status = "open"
	}
}

func (m billModel) clone() billModel {
	m.cancelled = append([]bool(nil), m.cancelled...)
	m.onBill = append([]bool(nil), m.onBill...)
	m.payments = append([]modelPayment(nil), m.payments...)
	return m
}

type billScenario struct {
	name     string
	orders   []modelOrder
	delivery string // how a guest delivery ends: cancelled or failed
	counter  bool
	kinds    []string // one payment each, sharing the total by order
	unpaid   int      // how many of the payments were not made yet
	status   database.BillStatus
	reopened bool // settled once, then reopened by a refund in 1.0.3
}

func billScenarios() []billScenario {
	one, two := []modelOrder{{dishes: 2000, lines: 1}}, []modelOrder{{dishes: 2000, lines: 2}, {dishes: 1000, lines: 1}}
	three := []modelOrder{{dishes: 2000, lines: 1}, {dishes: 1000, lines: 1}, {dishes: 400, lines: 1}}
	bundle := []modelOrder{{dishes: 1600, lines: 3, bundle: true}, {dishes: 1000, lines: 1}}
	delivery := []modelOrder{{dishes: 3000, lines: 2}}
	return []billScenario{
		{name: "one order/provider", orders: one, kinds: []string{"provider"}, status: "paid"},
		{name: "one order/cash and crypto", orders: one, kinds: []string{"cash", "crypto"}, status: "closed"},
		{name: "one order/app and provider", orders: one, kinds: []string{"app", "provider"}, status: "paid"},
		{name: "two orders/provider", orders: two, kinds: []string{"provider"}, status: "paid"},
		{name: "two orders/provider, closed", orders: two, kinds: []string{"provider"}, status: "closed"},
		{name: "two orders/provider and app", orders: two, kinds: []string{"provider", "app"}, status: "paid"},
		{name: "two orders/app and cash", orders: two, kinds: []string{"app", "cash"}, status: "paid"},
		{name: "two orders/cash and crypto", orders: two, kinds: []string{"cash", "crypto"}, status: "paid"},
		{name: "two orders/crypto and provider", orders: two, kinds: []string{"crypto", "provider"}, status: "paid"},
		{name: "two orders/crypto and cash, closed", orders: two, kinds: []string{"crypto", "cash"}, status: "closed"},
		{name: "two orders/partly paid", orders: two, kinds: []string{"provider", "cash", "app"}, unpaid: 1, status: "partial"},
		{name: "two orders/reopened by 1.0.3", orders: two, kinds: []string{"provider", "cash"}, unpaid: 1, status: "partial", reopened: true},
		{name: "three orders/provider, cash and crypto", orders: three, kinds: []string{"provider", "cash", "crypto"}, status: "paid"},
		{name: "three orders/app, crypto and cash", orders: three, kinds: []string{"app", "crypto", "cash"}, status: "paid"},
		{name: "bundle/provider and cash", orders: bundle, counter: true, kinds: []string{"provider", "cash"}, status: "paid"},
		{name: "bundle/crypto and app", orders: bundle, counter: true, kinds: []string{"crypto", "app"}, status: "paid"},
		{name: "delivery cancelled/provider", orders: delivery, delivery: "cancelled", kinds: []string{"provider"}, status: "paid"},
		{name: "delivery cancelled/app and cash", orders: delivery, delivery: "cancelled", kinds: []string{"app", "cash"}, status: "paid"},
		{name: "delivery failed/crypto and provider", orders: delivery, delivery: "failed", kinds: []string{"crypto", "provider"}, status: "paid"},
	}
}

// billWalk holds one scenario in the database.
type billWalk struct {
	t          *testing.T
	db         *gorm.DB
	business   database.Business
	deliveries *services.DeliveryService
	columns    map[string]string

	scenario   billScenario
	billID     uint
	tableID    uint
	counterID  *uint
	orderIDs   []uint
	deliveryID uint
	paymentIDs []uint
	paidSteps  int // how often the hook of a bill becoming paid ran
}

// billWalkTables are saved and restored for every state.
var billWalkTables = []string{"bills", "bill_items", "orders", "payments", "alternative_payments", "delivery_orders",
	"operational_alerts", "payment_refunds", "business_revenue_aggregates", "counters"}

func (w *billWalk) exec(sql string) {
	w.t.Helper()
	require.NoError(w.t, w.db.Exec(sql).Error, sql)
}

func newBillWalk(t *testing.T, db *gorm.DB) *billWalk {
	t.Helper()
	db.Logger = logger.Discard
	previous, output := database.GetDB(), log.Writer()
	database.SetTestDB(db)
	log.SetOutput(io.Discard)
	t.Cleanup(func() { database.SetTestDB(previous); log.SetOutput(output) })
	w := &billWalk{t: t, db: db, columns: map[string]string{}, deliveries: services.NewDeliveryService(db, nil),
		business: database.Business{BusinessId: "bill-walk", Name: "Walk", OwnerAddress: "0x1", SettlementAddr: "0x2", TippingAddr: "0x3",
			TaxRate: 10, ServiceFeeRate: 5, IsActive: true, DefaultCurrency: "USD", Timezone: "UTC"}}
	database.SetBillPaidInTxHook(func(*gorm.DB, *database.Bill, *uint, *uint) error { w.paidSteps++; return nil })
	t.Cleanup(func() { database.SetBillPaidInTxHook(nil) })
	require.NoError(t, db.Create(&w.business).Error)
	require.NoError(t, db.Create(&database.InventorySettings{BusinessID: w.business.ID}).Error)
	for _, table := range billWalkTables {
		rows, err := db.Table(table).Where("1 = 0").Rows()
		require.NoError(t, err)
		columns, err := rows.Columns()
		require.NoError(t, err)
		require.NoError(t, rows.Close())
		w.columns[table] = `"` + strings.Join(columns, `", "`) + `"`
		w.exec("CREATE TABLE walk_" + table + " AS SELECT 0 AS walk_state, " + w.columns[table] + " FROM " + table + " WHERE 1 = 0")
		w.exec("CREATE INDEX walk_index_" + table + " ON walk_" + table + " (walk_state)")
	}
	return w
}

func (w *billWalk) save(state int) {
	var sql strings.Builder
	for _, table := range billWalkTables {
		fmt.Fprintf(&sql, "INSERT INTO walk_%s SELECT %d, %s FROM %s;", table, state, w.columns[table], table)
	}
	w.exec(sql.String())
}

func (w *billWalk) restore(state int) {
	var sql strings.Builder
	for _, table := range billWalkTables {
		fmt.Fprintf(&sql, "DELETE FROM %s; INSERT INTO %s (%s) SELECT %s FROM walk_%s WHERE walk_state = %d;",
			table, table, w.columns[table], w.columns[table], table, state)
	}
	w.exec(sql.String())
}

// seed stores the scenario's bill with approved orders and its payments.
func (w *billWalk) seed(scenario billScenario) billModel {
	t, stamp := w.t, time.Now().UTC().Truncate(time.Second)
	for _, table := range append([]string{"bill_history_events"}, billWalkTables...) {
		w.exec("DELETE FROM " + table)
	}
	for _, table := range billWalkTables {
		w.exec("DELETE FROM walk_" + table)
	}
	w.scenario, w.tableID, w.counterID, w.orderIDs, w.paymentIDs = scenario, 0, nil, nil, nil
	switch {
	case scenario.counter:
		counter := database.Counter{BusinessID: w.business.ID, CounterNumber: 1, Name: "C1", IsActive: true}
		require.NoError(t, w.db.Create(&counter).Error)
		w.counterID = &counter.ID
	case scenario.delivery == "":
		var tables int64
		require.NoError(t, w.db.Model(&database.Table{}).Count(&tables).Error)
		table := database.Table{BusinessID: w.business.ID, TableCode: fmt.Sprintf("walk-%d", tables), Name: fmt.Sprintf("W%d", tables), IsActive: true}
		require.NoError(t, w.db.Create(&table).Error)
		w.tableID = table.ID
	}

	model := billModel{orders: scenario.orders, status: scenario.status, settled: scenario.status != "partial" || scenario.reopened}
	bill := database.Bill{BusinessID: w.business.ID, TableID: w.tableID, CounterID: w.counterID, BillNumber: "WALK-1", Status: scenario.status,
		SettlementAddr: "0x2", TippingAddr: "0x3", Items: "[]", CreatedAt: stamp}
	if model.settled {
		bill.SettledAt = &stamp
	}
	if model.isSettled() {
		bill.ClosedAt = &stamp
	}
	require.NoError(t, w.db.Create(&bill).Error)
	w.billID = bill.ID

	var lines []database.BillItem
	for n, order := range scenario.orders {
		row := database.Order{BillID: bill.ID, BusinessID: w.business.ID, OrderNumber: fmt.Sprintf("O-%d", n), Status: database.OrderStatusApproved,
			CreatedBy: "guest", Items: "[]", CreatedAt: stamp, UpdatedAt: stamp}
		if scenario.delivery != "" {
			row.CreatedBy = "guest_delivery"
		}
		if scenario.delivery == "failed" {
			row.Status = database.OrderStatusOrderDelivered
		}
		require.NoError(t, w.db.Create(&row).Error)
		w.orderIDs = append(w.orderIDs, row.ID)
		var items []database.OrderItem
		for i := 0; i < order.lines; i++ {
			price := float64(order.dishes) / 100 / float64(order.lines)
			line := database.BillItem{ID: fmt.Sprintf("%08d-0000-4000-8000-%012d", n, i), BillID: bill.ID, MenuItemID: "dish", Name: "Dish",
				Price: price, Quantity: 1, Subtotal: price, ItemType: "menu_item", CreatedAt: stamp}
			if order.bundle {
				// The components show a price that is not charged.
				line.ItemType, line.Price, line.Subtotal, line.BundleOccurrenceID = "bundle_item", 9, 0, "bundle-1"
				if i == 0 {
					line.ItemType, line.Price, line.Subtotal = "bundle", float64(order.dishes)/100, float64(order.dishes)/100
				}
			}
			if scenario.delivery == "" {
				line.OrderID = &w.orderIDs[n]
			} else {
				// Guest delivery checkout did not link them up to 1.3.1. The order has
				// the same ids.
				items = append(items, database.OrderItem{ID: line.ID, MenuItemID: "dish", MenuItemName: "Dish", Quantity: 1,
					Price: line.Price, Subtotal: line.Subtotal, ItemType: line.ItemType})
			}
			lines = append(lines, line)
		}
		if len(items) > 0 {
			raw, err := json.Marshal(items)
			require.NoError(t, err)
			require.NoError(t, w.db.Model(&row).Update("items", string(raw)).Error)
		}
		model.cancelled, model.onBill = append(model.cancelled, false), append(model.onBill, true)
	}
	require.NoError(t, w.db.Create(&lines).Error)
	if scenario.delivery != "" {
		model.extra = 800
		delivery := database.DeliveryOrder{BusinessID: w.business.ID, BillID: bill.ID, OrderID: &w.orderIDs[0], DeliveryNumber: "D-1",
			DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusPreparing, CustomerName: "Guest", CustomerPhone: "1",
			DeliveryFee: 500, QuoteMetadata: database.JSONRawMessage("{}")}
		require.NoError(t, w.db.Create(&delivery).Error)
		w.deliveryID = delivery.ID
	}

	// Payments match the orders; the last takes what is left. Several payments
	// for a single order split it unevenly.
	total := model.onBillTotal()
	left := total
	for n, kind := range scenario.kinds {
		amount := left
		if n < len(scenario.kinds)-1 {
			amount = min(500, left)
			if len(scenario.orders) > 1 && scenario.unpaid == 0 {
				amount = scenario.orders[n].dishes * 115 / 100
			}
		}
		left -= amount
		if n >= len(scenario.kinds)-scenario.unpaid {
			break
		}
		model.paid += amount
		model.payments = append(model.payments, modelPayment{kind: kind, amount: amount, left: amount})
		if kind == "cash" {
			payment := database.AlternativePayment{BillID: bill.ID, ParticipantAddr: "guest", ParticipantName: "Guest", Amount: amount,
				BillAmountCents: amount, PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusConfirmed}
			require.NoError(t, w.db.Create(&payment).Error)
			w.paymentIDs = append(w.paymentIDs, payment.ID)
			continue
		}
		payment := database.Payment{BillID: bill.ID, PayerAddr: "guest", Amount: amount, TxHash: w.txHash(n), Status: database.PaymentStatusConfirmed,
			PaymentMethod: map[string]string{"crypto": "crypto"}[kind], ConfirmedAt: &stamp}
		if payment.PaymentMethod == "" {
			payment.PaymentMethod = "stripe"
		}
		require.NoError(t, w.db.Create(&payment).Error)
		w.paymentIDs = append(w.paymentIDs, payment.ID)
		if kind == "crypto" {
			hash := fmt.Sprintf("0x%064x", n+1)
			require.NoError(t, w.db.Create(&database.PaymentRefund{BusinessID: w.business.ID, BillID: bill.ID, PaymentID: payment.ID, ChainID: 8453,
				Token: "USDC", AmountBaseUnits: amount * 10000, VerifiedRecipient: "0x1111111111111111111111111111111111111111", Reason: "cancelled",
				RequestedBy: "owner", Status: database.PaymentRefundStatusSubmitted, IdempotencyKey: hash, SubmittedTxHash: &hash, RequestedAt: stamp}).Error)
		}
	}
	require.NoError(t, w.db.Create(&database.BusinessRevenueAggregate{BusinessID: w.business.ID, NetRevenueCents: model.paid, GrossRevenueCents: model.paid,
		PositiveEventCount: 1, RecognizedBillCount: 1}).Error)
	raw, err := json.Marshal(lines)
	require.NoError(t, err)
	var dishes int64
	for _, order := range scenario.orders {
		dishes += order.dishes
	}
	require.NoError(t, w.db.Model(&database.Bill{}).Where("id = ?", bill.ID).UpdateColumns(map[string]any{"items": string(raw), "subtotal": dishes,
		"tax_amount": dishes / 10, "service_fee_amount": dishes / 20, "total_amount": total, "paid_amount": model.paid}).Error)
	return model
}

func (w *billWalk) txHash(payment int) string { return fmt.Sprintf("plugin_walk_%d", payment) }

type billEvent struct {
	name  string
	apply func() error
	// model reports false when the event cannot happen in this state.
	model func(m *billModel) bool
}

func (w *billWalk) events(start billModel) []billEvent {
	var events []billEvent
	for i := range start.orders {
		events = append(events, billEvent{
			name: fmt.Sprintf("cancel %c", 'A'+i),
			apply: func() error {
				if w.scenario.delivery != "" {
					return w.deliveries.UpdateDeliveryStatus(w.deliveryID, database.DeliveryStatus(w.scenario.delivery), nil, "staff")
				}
				return database.UpdateOrderStatus(w.orderIDs[i], database.OrderStatusOrderCancelled, "staff", "out of stock")
			},
			model: func(m *billModel) bool {
				if m.cancelled[i] {
					return false
				}
				m.cancelled[i] = true
				m.settle()
				return true
			},
		})
	}
	if w.scenario.delivery == "" {
		events = append(events, billEvent{
			name: "new bill",
			apply: func() error {
				return database.CreateBill(&database.Bill{BusinessID: w.business.ID, TableID: w.tableID, CounterID: w.counterID, BillNumber: "WALK-2",
					Status: database.BillStatusOpen, SettlementAddr: "0x2", TippingAddr: "0x3"}, nil)
			},
			model: func(m *billModel) bool {
				if m.newBill || m.status == "open" || m.status == "partial" {
					return false
				}
				m.newBill = true
				return true
			},
		})
	}
	for i, payment := range start.payments {
		// take moves money out of the payment and off the bill.
		take := func(m *billModel, cents int64) {
			p := &m.payments[i]
			cents = min(cents, p.left)
			p.left -= cents
			m.paid -= cents
			p.over = p.left == 0
			m.settle()
		}
		full := billEvent{
			name:  fmt.Sprintf("refund %s %d", payment.kind, payment.amount),
			model: func(m *billModel) bool { ok := !m.payments[i].over; take(m, payment.amount); return ok },
		}
		switch payment.kind {
		case "app":
			full.apply = func() error {
				_, _, err := database.RefundBillPayment(w.billID, w.paymentIDs[i], "owner", "refund")
				return err
			}
		case "cash":
			full.apply = func() error {
				_, _, err := database.RefundBillAlternativePayment(w.billID, w.paymentIDs[i], "owner", "refund")
				return err
			}
		case "crypto":
			full.apply = func() error {
				var refund database.PaymentRefund
				if err := w.db.Where("payment_id = ?", w.paymentIDs[i]).First(&refund).Error; err != nil {
					return err
				}
				_, _, _, err := database.ConfirmCryptoRefundAndApplyLedgerWithHook(refund.ID, *refund.SubmittedTxHash, 3, "worker", nil)
				return err
			}
		case "provider":
			full.apply = func() error { return database.ReversePluginPayment(w.txHash(i)) }
			// What the last order costs, and less than any order costs.
			parts := []int64{start.orders[len(start.orders)-1].dishes * 115 / 100}
			if len(start.orders) < 3 { // three orders have enough states already
				parts = append(parts, 200)
			}
			for _, part := range parts {
				if part >= payment.amount {
					continue
				}
				events = append(events, billEvent{
					name: fmt.Sprintf("provider refunded %d", part),
					apply: func() error {
						_, err := database.ApplyPluginRefundCumulative(w.txHash(i), part)
						return err
					},
					model: func(m *billModel) bool {
						p := &m.payments[i]
						if p.over || part <= p.refunded {
							return false
						}
						delta := part - p.refunded
						p.refunded = part
						take(m, delta)
						return true
					},
				})
			}
			events = append(events, billEvent{
				name: "dispute",
				apply: func() error {
					_, err := database.SetPluginDisputedCents(w.txHash(i), payment.amount)
					return err
				},
				model: func(m *billModel) bool {
					p := &m.payments[i]
					if p.over {
						return false
					}
					p.disputed = p.left
					take(m, p.left)
					return true
				},
			}, billEvent{
				name: "dispute won",
				apply: func() error {
					_, err := database.SetPluginDisputedCents(w.txHash(i), 0)
					return err
				},
				model: func(m *billModel) bool {
					p := &m.payments[i]
					if p.disputed == 0 {
						return false
					}
					p.left, m.paid, p.over = p.left+p.disputed, m.paid+p.disputed, false
					p.disputed = 0
					m.settle()
					return true
				},
			})
		}
		events = append(events, full)
	}
	return events
}

// check compares the database with the model and returns everything later
// events can depend on.
func (w *billWalk) check(m billModel) (state string, problems []string) {
	expect := func(what string, want, got any) {
		if fmt.Sprint(want) != fmt.Sprint(got) {
			problems = append(problems, fmt.Sprintf("%s: want %v, got %v", what, want, got))
		}
	}
	var bill database.Bill
	require.NoError(w.t, w.db.First(&bill, w.billID).Error)
	total := m.onBillTotal()
	expect("status", m.status, bill.Status)
	expect("total", total, bill.TotalAmount)
	expect("paid", m.paid, bill.PaidAmount)
	extra := m.extra
	if total == 0 {
		extra = 0
	}
	expect("subtotal, tax and fee", total-extra, bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount)

	wantLines := 0
	for i, order := range m.orders {
		if m.onBill[i] {
			wantLines += order.lines
		}
	}
	var snapshot []database.BillItem
	require.NoError(w.t, json.Unmarshal([]byte(bill.Items), &snapshot))
	var rows []string
	require.NoError(w.t, w.db.Model(&database.BillItem{}).Where("bill_id = ?", bill.ID).Order("id").Pluck("id", &rows).Error)
	expect("lines", wantLines, len(rows))
	ids := make([]string, len(snapshot))
	for i := range snapshot {
		ids[i] = snapshot[i].ID
	}
	expect("lines in the snapshot", rows, ids)

	var alerts []database.OperationalAlert
	require.NoError(w.t, w.db.Where("status <> ?", database.OperationalAlertStatusResolved).Find(&alerts).Error)
	due, wantAlerts := m.refundDue(), 0
	if due > 0 {
		wantAlerts = 1
	}
	expect("alerts", wantAlerts, len(alerts))
	for _, alert := range alerts {
		if !strings.Contains(alert.Body, fmt.Sprintf("Refund the guest %d¢.", due)) {
			problems = append(problems, fmt.Sprintf("alert: want %d, got %q", due, alert.Body))
		}
		state += alert.Title + alert.Body + string(alert.ResourceType)
	}

	var due2 struct{ Bills, Gap int64 }
	require.NoError(w.t, accounting.RemainingDueOnTable(w.db.Model(&database.Bill{}), w.business.ID, "").
		Select("COUNT(*) AS bills, COALESCE(SUM(total_amount - paid_amount), 0) AS gap").Scan(&due2).Error)
	gap := max(total-m.paid, 0)
	if m.isSettled() {
		gap = 0 // a refund is not a debt
	}
	expect("collection gap", gap, due2.Gap)
	expect("listed as unpaid", gap > 0, due2.Bills > 0)
	expect("remaining", gap, bill.RemainingCents())
	expect("has a closing time", m.isSettled(), bill.ClosedAt != nil)
	return fmt.Sprintf("%s|%s|%d|%v|%v|%+v", state, bill.Status, bill.TotalAmount, bill.SettledAt != nil, rows, m), problems
}

// run walks every state of the scenario and returns how many events it applied.
func (w *billWalk) run(scenario billScenario) int {
	type node struct {
		model billModel
		path  string
	}
	start := w.seed(scenario)
	key, problems := w.check(start)
	require.Empty(w.t, problems, "seeded bill")
	w.save(0)
	seen, nodes, applied, failures := map[string]bool{key: true}, []node{{start, ""}}, 0, 0
	events := w.events(start)
	for i := 0; i < len(nodes); i++ {
		for _, event := range events {
			model := nodes[i].model.clone()
			if !event.model(&model) {
				continue
			}
			w.restore(i)
			applied++
			w.paidSteps = 0
			path := strings.TrimPrefix(nodes[i].path+", "+event.name, ", ")
			if err := event.apply(); err != nil {
				w.t.Errorf("%s: %v", path, err)
				failures++
				continue
			}
			key, problems := w.check(model)
			wantSteps := 0
			if model.isSettled() && !nodes[i].model.isSettled() {
				wantSteps = 1
			}
			if w.paidSteps != wantSteps {
				problems = append(problems, fmt.Sprintf("paid steps: want %d, got %d", wantSteps, w.paidSteps))
			}
			if len(problems) > 0 {
				failures++
				w.t.Errorf("%s:\n\t%s", path, strings.Join(problems, "\n\t"))
				if failures >= 5 {
					w.t.Fatal("too many differences")
				}
				continue
			}
			if !seen[key] {
				seen[key] = true
				w.save(len(nodes))
				nodes = append(nodes, node{model, path})
			}
		}
	}
	w.t.Logf("%d states, %d events", len(nodes), applied)
	return applied
}

func walkCancelledBills(t *testing.T, db *gorm.DB) {
	w := newBillWalk(t, db)
	for _, scenario := range billScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			outer := w.t
			w.t = t
			defer func() { w.t = outer }()
			require.NotZero(t, w.run(scenario))
		})
	}
}

func TestCancelledOrdersAndRefundsInAnyOrder(t *testing.T) {
	db := testdb.OpenSQLite(t, &gorm.Config{Logger: logger.Discard, SkipDefaultTransaction: true})
	require.NoError(t, db.AutoMigrate(&database.Business{}, &database.Table{}, &database.Counter{}, &database.Menu{}, &database.Offer{},
		&database.Bill{}, &database.Order{}, &database.Payment{}, &database.PaymentAdjustment{}, &database.AlternativePayment{}, &database.PaymentRefund{},
		&database.BillSplitShare{}, &database.BillHistoryEvent{}, &database.BusinessRevenueAggregate{}, &database.BusinessMilestoneEvent{},
		&database.CustomerBusiness{}, &database.PrintJob{}, &database.CashRegisterSession{}, &database.CashRegisterMovement{},
		&database.DeliverySettings{}, &database.DeliveryOrder{}, &database.DeliveryStatusHistory{}, &database.DeliveryDriver{},
		&database.InventorySettings{}, &database.InventoryItem{}, &database.InventoryRecipe{}, &database.InventoryMovement{},
		&database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	require.NoError(t, db.Exec(`
		CREATE TABLE IF NOT EXISTS bill_items (id TEXT PRIMARY KEY, bill_id INTEGER NOT NULL, menu_item_id TEXT DEFAULT '', name TEXT NOT NULL,
			price REAL NOT NULL, quantity INTEGER NOT NULL, options TEXT, item_type TEXT DEFAULT 'menu_item', bundle_id INTEGER,
			parent_bundle_id INTEGER, source_offer_id INTEGER, discount_terms TEXT, order_id INTEGER, subtotal REAL NOT NULL, created_at DATETIME);
		CREATE UNIQUE INDEX walk_active_table ON bills (table_id) WHERE table_id IS NOT NULL AND table_id <> 0 AND status IN ('open', 'partial');
		CREATE UNIQUE INDEX walk_active_counter ON bills (counter_id) WHERE counter_id IS NOT NULL AND status IN ('open', 'partial');
		CREATE UNIQUE INDEX walk_active_alert ON operational_alerts (business_id, alert_type, resource_type, resource_id) WHERE status IN ('open', 'claimed');
	`).Error)
	walkCancelledBills(t, db)
}
