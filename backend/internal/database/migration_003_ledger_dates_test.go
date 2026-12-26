//go:build integration_postgres

package database

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// release131Fingerprint is fingerprint_sha256 of releases 1.2.0 to 1.3.1. They
// refuse to start on any other schema.
const release131Fingerprint = "9aa1641a3590295e0bb2eb98a22048b8bec0bf6896dffce2e9cde0c915260974"

type migration003DB struct {
	t  *testing.T
	pg *testperf.Pg
}

func (d migration003DB) try(sql string, args ...any) error {
	return d.pg.DB.Session(&gorm.Session{}).Exec(sql, args...).Error
}

func (d migration003DB) exec(sql string, args ...any) {
	d.t.Helper()
	require.NoError(d.t, d.try(sql, args...))
}

// text returns the first column of every row, joined in query order.
func (d migration003DB) text(sql string, args ...any) []string {
	d.t.Helper()
	var out []string
	require.NoError(d.t, d.pg.DB.Raw(sql, args...).Scan(&out).Error)
	return out
}

// newMigrate opens its own handle: after a failed migration the old connection
// still holds the migration lock, like a process that has not exited yet.
func (d migration003DB) newMigrate() *migrate.Migrate {
	d.t.Helper()
	m, err := migrate.New("file://"+migrationsDir(d.t), d.pg.DSN)
	require.NoError(d.t, err)
	d.t.Cleanup(func() { _, _ = m.Close() })
	return m
}

// history is everything a report of the past reads: no value may change when a
// venue upgrades, goes back, or upgrades again.
func (d migration003DB) history() []string {
	d.t.Helper()
	out := d.text(`SELECT concat_ws('|', 'bill', id, business_id, bill_number, subtotal, tax_amount, service_fee_amount, total_amount, paid_amount, tip_amount, loyalty_points_redeemed, status, created_at, updated_at, settled_at) FROM bills ORDER BY id`)
	out = append(out, d.text(`SELECT concat_ws('|', 'payment', id, bill_id, amount, tip_amount, status, confirmed_at, reversed_at, provider_refunded_cents, updated_at) FROM payments ORDER BY id`)...)
	out = append(out, d.text(`SELECT concat_ws('|', 'event', id, source_table, bill_id, business_id, method, status, amount_cents, tip_cents, payer_ref, external_ref, created_at) FROM payment_events ORDER BY source_table, id`)...)
	out = append(out, d.text(`SELECT concat_ws('|', 'order', id, order_number, status, created_at, updated_at, cancelled_at) FROM orders ORDER BY id`)...)
	out = append(out, d.text(`SELECT concat_ws('|', 'guest', id, loyalty_points, total_spent, visit_count, loyalty_tier) FROM customer_businesses ORDER BY id`)...)
	return out
}

// labourOfRelease131 is GetApprovedWorkedMinutes as release 1.3.1 asks it: that
// schema has no time_entries.pay_rate_cents, which today's version reads.
func (d migration003DB) labourOfRelease131() []StaffWorkedMinutes {
	d.t.Helper()
	var rows []StaffWorkedMinutes
	require.NoError(d.t, d.pg.DB.Raw(`
		SELECT te.staff_id AS staff_id,
			SUM(FLOOR(EXTRACT(EPOCH FROM (te.clock_out_at - te.clock_in_at)) / 60)) - SUM(te.break_minutes) AS minutes,
			COALESCE(NULLIF(worked.pay_rate_cents, 0), NULLIF(sp.pay_rate_cents, 0), CASE WHEN COALESCE(s.employment_type, '') <> 'salaried' THEN s.hourly_rate_cents END, 0) AS rate_cents
		FROM time_entries AS te
		LEFT JOIN staff_positions sp ON sp.business_id = te.business_id AND sp.staff_id = te.staff_id AND sp.is_primary = true
		LEFT JOIN shifts sh ON sh.id = te.shift_id AND sh.business_id = te.business_id
		LEFT JOIN staff_positions worked ON worked.business_id = te.business_id AND worked.staff_id = te.staff_id AND worked.position_id = sh.position_id
		LEFT JOIN staff s ON s.id = te.staff_id AND s.business_id = te.business_id
		WHERE te.business_id = 1 AND te.status = 'approved' AND te.clock_out_at IS NOT NULL AND te.clock_in_at >= '2026-01-01Z' AND te.clock_in_at < '2027-01-01Z'
		GROUP BY te.staff_id, rate_cents`).Scan(&rows).Error)
	return rows
}

func (d migration003DB) labour() []StaffWorkedMinutes {
	d.t.Helper()
	rows, err := NewDBWithConn(d.pg.DB).GetApprovedWorkedMinutes(1, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(d.t, err)
	return rows
}

// Migration 000003 is applied to a 1.3.1 database in use, taken back and applied
// again. Figures of the past stay the same throughout, and going back lands on
// the exact schema 1.3.1 starts on.
func TestMigration003_UpgradeInUseDatabase(t *testing.T) {
	pg := startGenesisPostgres(t)
	d := migration003DB{t, pg}
	m := d.newMigrate()
	require.NoError(t, m.Migrate(2))
	requireRelease131Schema(t, pg.DB)

	seedMigration003Rows(d)
	history, labour := d.history(), d.labourOfRelease131()
	require.NotEmpty(t, labour)

	require.NoError(t, m.Migrate(3))
	require.Equal(t, history, d.history())
	require.ElementsMatch(t, labour, d.labour())
	requireMigration003Rows(d)
	requireMigration003Constraints(d)

	// Rows the way 1.3.1 writes them: it knows none of the new columns.
	d.exec(`INSERT INTO bills (business_id, bill_number, settlement_addr, tipping_addr, status) VALUES (1, 'old-a', '0x1', '0x1', 'paid'), (1, 'old-b', '0x1', '0x1', 'paid')`)
	d.exec(`INSERT INTO bill_items (bill_id, name, price, quantity, subtotal) VALUES (1, 'Milanesa', 10, 1, 10)`)
	d.exec(`INSERT INTO orders (bill_id, business_id, order_number, created_by) VALUES (1, 1, '7', 'guest'), (1, 1, '7', 'staff')`)
	d.exec(`INSERT INTO payments (bill_id, payer_addr, amount, tx_hash) VALUES (1, 'guest', 100, 'old-binary')`)
	d.exec(`INSERT INTO customer_visits (customer_business_id, amount_spent, points_earned) VALUES (1, 5, 5)`)
	d.exec(`INSERT INTO customer_businesses (customer_id, business_id) VALUES (3, 1)`)
	d.exec(`INSERT INTO time_entries (business_id, staff_id, clock_in_at) VALUES (1, 1, now())`)
	d.exec(`INSERT INTO inventory_movements (business_id, inventory_item_id, movement_type, quantity_delta, quantity_before, quantity_after) VALUES (1, 1, 'purchase', 1, 0, 1)`)
	d.exec(`INSERT INTO fiscal_jobs (business_id, settings_id, bill_id, action, idempotency_key) VALUES (1, 1, 6, 'issue_receipt', 'old-binary')`)
	d.exec(`INSERT INTO businesses (business_id, owner_address, name, settlement_addr, tipping_addr, created_at, updated_at) VALUES ('old-binary', '0x1', 'Old', '0x1', '0x1', now(), now())`)
	d.exec(`INSERT INTO crypto_payment_quotes (bill_id, business_id, chain_id, settlement_address, exact_microunits, payment_method, base_microunits, offset_microunits, issued_at, expires_at)
		VALUES (1, 1, 8453, '0x1111111111111111111111111111111111111111', 1000001, 'crypto', 1000000, 1, now(), now() + interval '30 minutes')`)
	require.Equal(t, []string{"-"}, d.text(`SELECT COALESCE(bill_cents::text, '-') FROM crypto_payment_quotes`), "the bill part of an older quote is not known")
	require.Equal(t, []string{"-"}, d.text(`SELECT COALESCE(payer_guest_session, '-') FROM crypto_payment_quotes`), "nor is its guest")
	require.Equal(t, []string{"true"}, d.text(`SELECT daily_briefing_enabled::text FROM businesses WHERE business_id = 'old-binary'`))
	require.Equal(t, []string{"0"}, d.text(`SELECT count(*)::text FROM orders WHERE created_by IN ('guest', 'staff') AND order_number = '7' AND announced_at IS NOT NULL`), "a new order is not announced yet")

	requireRelease131Refuses(t, pg)

	// Back to what 1.3.1 starts on, and up again.
	history = d.history()
	require.NoError(t, m.Migrate(2))
	requireRelease131Schema(t, pg.DB)
	require.Equal(t, history, d.history())
	require.ElementsMatch(t, labour, d.labourOfRelease131())
	require.Equal(t, []string{"0"}, d.text(`SELECT count(*)::text FROM inventory_movements WHERE movement_type = 'opening'`))

	require.NoError(t, m.Migrate(3))
	require.Equal(t, history, d.history())
	require.Equal(t, []string{"1", "2", "3", "4", "5", "6", "7"}, d.text(`SELECT display_number::text FROM bills WHERE business_id = 1 ORDER BY display_number`))
	require.Equal(t, []string{"7"}, d.text(`SELECT last_value::text FROM business_sequences WHERE business_id = 1 AND name = 'bill'`))

	latest, err := LatestMigrationVersion(migrationsDir(t))
	require.NoError(t, err)
	if err := m.Migrate(uint(latest)); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	require.NoError(t, VerifySchemaAtVersion(pg.DB, latest))
	_, err = VerifySchemaFingerprint(pg.DB, latest)
	require.NoError(t, err, "an upgraded database must match a fresh one")
}

// A bill invoiced in testing and then for real does not fit the old index. The
// rollback stops and changes nothing.
func TestMigration003_RollbackKeepsFiscalRecords(t *testing.T) {
	pg := startGenesisPostgres(t)
	d := migration003DB{t, pg}
	m := d.newMigrate()
	if err := m.Migrate(3); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	d.exec(`INSERT INTO fiscal_jobs (business_id, settings_id, bill_id, action, idempotency_key, environment) VALUES
		(1, 1, 1, 'issue_receipt', 'test', 'sandbox'), (1, 1, 1, 'issue_receipt', 'real', 'production')`)
	before, err := SchemaFingerprintSHA(pg.DB)
	require.NoError(t, err)

	require.ErrorContains(t, m.Migrate(2), "cannot roll back 000003")
	_, _ = m.Close()
	after, err := SchemaFingerprintSHA(pg.DB)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, []string{"2"}, d.text(`SELECT count(*)::text FROM fiscal_jobs`))
}

func requireRelease131Schema(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, VerifySchemaAtVersion(db, 2))
	sha, err := SchemaFingerprintSHA(db)
	require.NoError(t, err)
	require.Equal(t, release131Fingerprint, sha, "down must land exactly on the schema 1.3.1 starts on")
}

// requireRelease131Refuses runs the migration step of startup with the files
// 1.3.1 ships. It stops there, so a downgrade needs the backup or the down
// migration, as docs/self-hosting/upgrades.md says.
func requireRelease131Refuses(t *testing.T, pg *testperf.Pg) {
	t.Helper()
	dir := t.TempDir()
	files, err := filepath.Glob(filepath.Join(migrationsDir(t), "00000[12]_*.sql"))
	require.NoError(t, err)
	require.Len(t, files, 4)
	for _, file := range files {
		body, err := os.ReadFile(file)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.Base(file)), body, 0o600))
	}
	host, port, user, pass, name, sslmode, err := parsePostgresDSN(pg.DSN)
	require.NoError(t, err)
	require.ErrorContains(t, RunMigrations(host, port, user, pass, name, sslmode, dir), "no migration found for version 3")
	require.Error(t, VerifySchemaAtVersion(pg.DB, 2))
}

func seedMigration003Rows(d migration003DB) {
	d.t.Helper()
	d.exec(`INSERT INTO businesses (id, business_id, owner_address, name, settlement_addr, tipping_addr, tax_rate, service_fee_rate, created_at, updated_at) VALUES
		(1, 'm3-1', '0x1', 'One', '0x1', '0x1', 21, 10, now(), now()), (2, 'm3-2', '0x1', 'Two', '0x1', '0x1', NULL, NULL, now(), now())`)

	// The ids are not in the order of creation, and one bill has no date.
	d.exec(`INSERT INTO bills (id, business_id, bill_number, settlement_addr, tipping_addr, status, subtotal, tax_amount, service_fee_amount, total_amount, paid_amount, created_at, updated_at) VALUES
		(1, 1, 'b1', '0x1', '0x1', 'open',    1000, 210, 100, 1310, 0,    '2026-03-03', '2026-03-03'),
		(2, 1, 'b2', '0x1', '0x1', 'partial', 1000, 210, 100, 1310, 500,  '2026-03-01', '2026-03-01'),
		(3, 2, 'b3', '0x1', '0x1', 'open',    1000, 0,   0,   1000, 0,    '2026-03-02', '2026-03-02'),
		(4, 1, 'b4', '0x1', '0x1', 'paid',    1000, 210, 100, 1310, 1310, '2026-03-02', '2026-03-02'),
		(5, 1, 'b5', '0x1', '0x1', 'paid',    1000, 210, 100, 1310, 310,  '2026-03-02', '2026-03-02'),
		(6, 1, 'b6', '0x1', '0x1', 'closed',  0,    0,   0,   0,    0,    NULL,         NULL)`)
	d.exec(`INSERT INTO payments (id, bill_id, payer_addr, amount, tip_amount, tx_hash, status, confirmed_at, created_at, updated_at, provider_refunded_cents) VALUES
		(1, 4, 'guest', 1310, 100, 'p1', 'confirmed', '2026-03-02', '2026-03-02', '2026-03-02', 0),
		(2, 5, 'guest', 310,  0,   'p2', 'confirmed', '2026-03-02', '2026-03-02', '2026-03-05', 1000)`)
	d.exec(`INSERT INTO alternative_payments (id, bill_id, participant_addr, amount, bill_amount_cents, payment_method, status, created_at) VALUES (1, 2, 'counter', 500, 500, 'cash', 'confirmed', '2026-03-01')`)

	d.exec(`INSERT INTO customers (id, email) VALUES (1, 'a@example.test'), (2, 'b@example.test'), (3, 'c@example.test')`)
	d.exec(`INSERT INTO customer_businesses (id, customer_id, business_id, loyalty_points, total_spent, visit_count) VALUES (1, 1, 1, 13, 13.1, 1), (2, 2, 1, 13, 13.1, 1)`)
	d.exec(`INSERT INTO customer_visits (id, customer_business_id, bill_id, amount_spent, points_earned) VALUES (1, 1, 4, 13.1, 13), (2, 2, 5, 13.1, 13), (3, 2, NULL, 7, 7)`)

	d.exec(`INSERT INTO staff (id, business_id, email, name, role, invited_by, employment_type, hourly_rate_cents) VALUES
		(1, 1, 's1@example.test', 'Positions', 'server', '0x1', 'hourly', 900),
		(2, 1, 's2@example.test', 'Hourly', 'server', '0x1', 'hourly', 1100),
		(3, 1, 's3@example.test', 'Salaried', 'manager', '0x1', 'salaried', 5000),
		(4, 1, 's4@example.test', 'No rate', 'server', '0x1', 'hourly', 0)`)
	d.exec(`INSERT INTO positions (id, business_id, name) VALUES (1, 1, 'Floor'), (2, 1, 'Bar')`)
	d.exec(`INSERT INTO staff_positions (business_id, staff_id, position_id, pay_rate_cents, is_primary) VALUES (1, 1, 1, 1000, true), (1, 1, 2, 1500, false)`)
	d.exec(`INSERT INTO shifts (id, business_id, schedule_id, position_id, staff_id, starts_at, ends_at, created_by_staff_id) VALUES (1, 1, 1, 2, 1, '2026-03-01 10:00Z', '2026-03-01 12:00Z', 1)`)
	d.exec(`INSERT INTO time_entries (id, business_id, staff_id, shift_id, clock_in_at, clock_out_at, status) VALUES
		(1, 1, 1, 1,    '2026-03-01 10:00Z', '2026-03-01 12:00Z', 'approved'),
		(2, 1, 1, NULL, '2026-03-02 10:00Z', '2026-03-02 12:00Z', 'approved'),
		(3, 1, 2, NULL, '2026-03-02 10:00Z', '2026-03-02 12:00Z', 'approved'),
		(4, 1, 3, NULL, '2026-03-02 10:00Z', '2026-03-02 12:00Z', 'approved'),
		(5, 1, 4, NULL, '2026-03-02 10:00Z', '2026-03-02 12:00Z', 'approved'),
		(6, 1, 1, NULL, '2026-03-03 10:00Z', '2026-03-03 12:00Z', 'pending_review')`)

	d.exec(`INSERT INTO inventory_items (id, business_id, name) VALUES (1, 1, 'Flour')`)
	d.exec(`INSERT INTO inventory_movements (id, business_id, inventory_item_id, movement_type, quantity_delta, quantity_before, quantity_after, reason) VALUES
		(1, 1, 1, 'correction', 10, 0, 10, 'Initial stock level'),
		(2, 1, 1, 'correction', -1, 10, 9, 'Count'),
		(3, 1, 1, 'waste', -1, 9, 8, 'Initial stock level')`)

	// Order 1 was cancelled by a void, 2 by staff with a reason for the guest, 3
	// lost one dish to a void with the same words before staff declined it.
	d.exec(`INSERT INTO orders (id, bill_id, business_id, order_number, status, created_by, cancel_reason, created_at) VALUES
		(1, 1, 1, '11', 'cancelled', 'guest', 'wrong table, rude guest', '2026-03-03'),
		(2, 1, 1, '12', 'cancelled', 'guest', 'kitchen closed', '2026-03-03'),
		(3, 1, 1, '13', 'cancelled', 'guest', 'sold out', '2026-03-03'),
		(4, 1, 1, '14', 'delivered', 'guest', NULL, '2026-03-03')`)
	d.exec(`INSERT INTO bill_history_events (bill_id, business_id, event_type, reason, details) VALUES
		(1, 1, 'bill_item.voided', 'wrong table, rude guest', '{"order_id": 1, "order_cancelled": true}'),
		(1, 1, 'bill_item.voided', 'sold out', '{"order_id": 3, "order_cancelled": false}'),
		(1, 1, 'bill_item.voided', 'kitchen closed', NULL),
		(1, 1, 'bill_item.voided', 'kitchen closed', ''),
		(1, 1, 'bill_item.voided', 'kitchen closed', 'not json')`)

	receipt := func(id, bill int, status string, environment any) {
		d.exec(`INSERT INTO fiscal_receipts (id, business_id, settings_id, bill_id, country, provider, action, receipt_type, status, environment) VALUES (?, 1, 1, ?, 'AR', 'arca', 'issue_receipt', 'factura_b', ?, ?)`, id, bill, status, environment)
	}
	receipt(1, 1, "authorized", "sandbox")
	receipt(2, 2, "authorized", "production")
	receipt(3, 4, "authorized", nil)
	d.exec(`INSERT INTO fiscal_jobs (id, business_id, settings_id, bill_id, action, idempotency_key, status, produced_receipt_id, attempted_environment) VALUES
		(1, 1, 1, 1, 'issue_receipt', 'k1', 'authorized', 1, 'sandbox'),
		(2, 1, 1, 2, 'issue_receipt', 'k2', 'authorized', 2, 'production'),
		(3, 1, 1, 4, 'issue_receipt', 'k3', 'authorized', 3, NULL),
		(4, 1, 1, 5, 'issue_receipt', 'k4', 'failed_retryable', NULL, 'sandbox')`)

	// Rows above have fixed ids; later inserts use the sequences.
	for _, table := range []string{"businesses", "bills", "payments", "customer_businesses", "customer_visits", "time_entries", "inventory_movements", "orders", "fiscal_receipts", "fiscal_jobs"} {
		d.exec(`SELECT setval(pg_get_serial_sequence('` + table + `', 'id'), 100)`)
	}
}

func requireMigration003Rows(d migration003DB) {
	d.t.Helper()
	t := d.t
	require.Equal(t, []string{
		"1 6 1 - -", // no date: first
		"1 2 2 21 10",
		"1 4 3 - -",
		"1 5 4 - -",
		"1 1 5 21 10",
		"2 3 1 0 0",
	}, d.text(`SELECT concat_ws(' ', business_id, id, display_number, COALESCE(tax_rate::text, '-'), COALESCE(service_fee_rate::text, '-')) FROM bills ORDER BY business_id, display_number`),
		"numbers follow creation order; only bills that can still change take the venue's rates")
	require.Equal(t, []string{"1 bill 5", "2 bill 1"}, d.text(`SELECT concat_ws(' ', business_id, name, last_value) FROM business_sequences ORDER BY business_id, name`))

	require.Equal(t, []string{"1 0 0 0", "2 0 0 1000", "3 0 0 0"},
		d.text(`SELECT concat_ws(' ', id, reversed_amount_cents, reversed_points, refund_baseline_cents) FROM customer_visits ORDER BY id`))
	require.Equal(t, []string{"0"}, d.text(`SELECT sum(loyalty_points_returned)::text FROM bills`))

	require.Equal(t, []string{"1 1500", "2 1000", "3 1100", "4 -", "5 -", "6 -"},
		d.text(`SELECT concat_ws(' ', id, COALESCE(pay_rate_cents::text, '-')) FROM time_entries ORDER BY id`))

	require.Equal(t, []string{"opening", "correction", "waste"}, d.text(`SELECT movement_type FROM inventory_movements ORDER BY id`))
	require.Equal(t, []string{"1 ", "2 kitchen closed", "3 sold out", "4 -"}, d.text(`SELECT id || ' ' || COALESCE(cancel_reason, '-') FROM orders ORDER BY id`))
	require.Equal(t, []string{"0"}, d.text(`SELECT count(*)::text FROM orders WHERE announced_at IS NULL`), "existing orders count as announced")

	require.Equal(t, []string{"1 sandbox", "2 production", "3 -", "4 -"}, d.text(`SELECT concat_ws(' ', id, COALESCE(environment, '-')) FROM fiscal_jobs ORDER BY id`),
		"a job that can still run is not marked as testing")

	require.Equal(t, []string{"0"}, d.text(`SELECT count(*)::text FROM payment_adjustments`), "older refunds have no date to record")
	var events []PaymentEvent
	require.NoError(t, PaymentEventsQuery(d.pg.DB).Where("provider_refunded_cents > 0").Find(&events).Error)
	require.Len(t, events, 1)
	require.Equal(t, uint(2), events[0].ID)
	require.Equal(t, int64(1000), events[0].ProviderRefundedCents)
}

func requireMigration003Constraints(d migration003DB) {
	d.t.Helper()
	t := d.t
	require.ErrorContains(t, d.try(`UPDATE bills SET display_number = 1 WHERE id = 4`), "idx_bills_business_display_number")

	job := func(bill int, key string, environment any) error {
		return d.try(`INSERT INTO fiscal_jobs (business_id, settings_id, bill_id, action, idempotency_key, environment) VALUES (1, 1, ?, 'issue_receipt', ?, ?)`, bill, key, environment)
	}
	require.NoError(t, job(1, "real", "production"), "a testing invoice leaves room for a real one")
	require.ErrorContains(t, job(1, "real-2", "production"), "idx_fiscal_jobs_bill_issue_unique")
	require.ErrorContains(t, job(1, "test-2", "sandbox"), "idx_fiscal_jobs_bill_issue_unique")
	require.ErrorContains(t, job(2, "again", "production"), "idx_fiscal_jobs_bill_issue_unique")
	require.ErrorContains(t, job(4, "unknown", "production"), "idx_fiscal_jobs_bill_issue_unique", "an unknown environment may have been production")
	require.ErrorContains(t, job(5, "pending", "production"), "idx_fiscal_jobs_bill_issue_unique")
	require.ErrorContains(t, job(2, "old-binary-2", nil), "idx_fiscal_jobs_bill_issue_unique")
	require.ErrorContains(t, d.try(`UPDATE fiscal_jobs SET environment = 'production' WHERE id = 1`), "idx_fiscal_jobs_bill_issue_unique")
	d.exec(`DELETE FROM fiscal_jobs WHERE idempotency_key = 'real'`) // or the rollback refuses

	now := time.Now().UTC()
	adjust := func(kind PaymentAdjustmentKind, amount, tip int64) error {
		return d.pg.DB.Create(&PaymentAdjustment{BusinessID: 1, BillID: 4, PaymentID: 1, Kind: kind, AmountCents: amount, TipCents: tip, OccurredAt: now}).Error
	}
	require.NoError(t, adjust(PaymentAdjustmentRefund, -100, 0))
	require.NoError(t, adjust(PaymentAdjustmentDispute, -100, -10))
	require.NoError(t, adjust(PaymentAdjustmentDisputeWon, 100, 10))
	require.ErrorContains(t, adjust(PaymentAdjustmentRefund, 100, 0), "payment_adjustments_sign_check")
	require.ErrorContains(t, adjust(PaymentAdjustmentDisputeWon, -100, 0), "payment_adjustments_sign_check")
	require.ErrorContains(t, adjust(PaymentAdjustmentRefund, 0, 0), "payment_adjustments_sign_check")
	require.ErrorContains(t, adjust("other", -1, 0), "payment_adjustments_kind_check")

	// The models read and write the new columns.
	price, target := int64(1500), "12"
	require.NoError(t, d.pg.DB.Create(&BillItem{BillID: 4, Name: "Offer", ItemType: "discount", Price: -5, Quantity: 1, Subtotal: -5,
		DiscountTerms: &DiscountTerms{DiscountType: "fixed", DiscountValue: 5, ApplicableTo: "item", TargetID: target}}).Error)
	require.NoError(t, d.pg.DB.Create(&BillItem{BillID: 4, Name: "Dish", Price: 5, Quantity: 1, Subtotal: 5}).Error)
	require.Equal(t, []string{"-", `{"target_id": "12", "applicable_to": "item", "discount_type": "fixed", "discount_value": 5}`},
		d.text(`SELECT COALESCE(discount_terms::text, '-') FROM bill_items WHERE bill_id = 4 ORDER BY name`))
	var line BillItem
	require.NoError(t, d.pg.DB.Where("bill_id = 4 AND name = 'Offer'").First(&line).Error)
	require.Equal(t, target, line.DiscountTerms.TargetID)

	var entry TimeEntry
	require.NoError(t, d.pg.DB.First(&entry, 1).Error)
	require.Equal(t, &price, entry.PayRateCents)
	var bill Bill
	require.NoError(t, d.pg.DB.First(&bill, 1).Error)
	require.Equal(t, int64(5), *bill.DisplayNumber)
	require.Equal(t, 21.0, *bill.TaxRate)
	require.NoError(t, d.pg.DB.Create(&BusinessSequence{BusinessID: 1, Name: BusinessSequenceOrder, LastValue: 1}).Error)
}
