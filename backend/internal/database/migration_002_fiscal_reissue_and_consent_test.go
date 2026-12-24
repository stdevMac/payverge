//go:build integration_postgres

package database

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Migration 000002 is applied to a 1.1.0 database that already holds guests and
// fiscal documents: none of them changes, numbers from another point of
// sale, issuer or environment fit, real duplicates are still refused, and going
// back never deletes a fiscal record.
func TestMigration002_FiscalReissueAndGuestConsent(t *testing.T) {
	pg := startGenesisPostgres(t)
	m, err := migrate.New("file://"+migrationsDir(t), pg.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Migrate(1))
	require.NoError(t, VerifySchemaAtVersion(pg.DB, 1))

	exec := func(sql string, args ...any) error {
		return pg.DB.Session(&gorm.Session{}).Exec(sql, args...).Error
	}
	receipt := func(number, providerID any) error {
		return exec(`INSERT INTO fiscal_receipts (business_id, settings_id, bill_id, country, provider, action, receipt_type, receipt_number, provider_receipt_id, status)
			VALUES (1, 1, 1, 'AR', 'arca', 'issue_receipt', 'factura_b', ?, ?, 'authorized')`, number, providerID)
	}
	job := func(bill int, key string) error {
		return exec(`INSERT INTO fiscal_jobs (business_id, settings_id, bill_id, action, idempotency_key) VALUES (1, 1, ?, 'issue_receipt', ?)`, bill, key)
	}
	require.NoError(t, exec(`INSERT INTO customers (id, email) VALUES (1, 'old@example.test'), (2, 'new@example.test')`))
	require.NoError(t, exec(`INSERT INTO customer_preferences (customer_id) VALUES (1)`))
	require.NoError(t, receipt("1", "6-1-1"))
	require.NoError(t, receipt("2", nil))
	require.NoError(t, receipt(nil, nil))
	require.Error(t, receipt("1", "6-2-1"), "1.1.0 refuses number 1 from a second point of sale")
	require.NoError(t, job(1, "a"))

	seedMigration002Rows(t, exec)

	require.NoError(t, m.Migrate(2))
	requireMigration002Rows(t, pg.DB, exec)

	type prefs struct {
		ReceivePromotions, ReceiveNewsletters, ReceiveBirthdayOffers bool
		Undated                                                      bool
	}
	readPrefs := func(customer int) (p prefs) {
		require.NoError(t, pg.DB.Raw(`SELECT receive_promotions, receive_newsletters, receive_birthday_offers,
			promotions_opted_in_at IS NULL AND newsletters_opted_in_at IS NULL AS undated
			FROM customer_preferences WHERE customer_id = ?`, customer).Scan(&p).Error)
		return p
	}
	require.NoError(t, exec(`INSERT INTO customer_preferences (customer_id) VALUES (2)`))
	require.Equal(t, prefs{true, true, true, true}, readPrefs(1), "stored choices are kept, without a consent date")
	require.Equal(t, prefs{Undated: true}, readPrefs(2), "a new guest starts without consent")

	in := func(environment, issuer, number, providerID string) error {
		return exec(`INSERT INTO fiscal_receipts (business_id, settings_id, bill_id, country, provider, action, receipt_type, receipt_number, provider_receipt_id, status, environment, issuer_tax_id)
			VALUES (1, 1, 1, 'AR', 'arca', 'issue_receipt', 'factura_b', ?, ?, 'authorized', ?, ?)`, number, providerID, environment, issuer)
	}
	require.NoError(t, in("production", "20", "1", "6-1-1"), "a production number an undated row also has")
	require.NoError(t, in("production", "20", "1", "6-2-1"), "second point of sale")
	require.NoError(t, in("sandbox", "20", "1", "6-1-1"), "other environment")
	require.NoError(t, in("production", "30", "1", "6-1-1"), "other issuer")
	require.ErrorContains(t, in("production", "20", "1", "6-1-1"), "idx_fiscal_receipts_unique_document")
	require.ErrorContains(t, receipt("1", "6-1-1"), "idx_fiscal_receipts_unique_document")
	require.ErrorContains(t, receipt("2", nil), "idx_fiscal_receipts_unique_document")

	reissue := func(bill, credited int, key string) error {
		return exec(`INSERT INTO fiscal_jobs (business_id, settings_id, bill_id, action, idempotency_key, reissue_of_receipt_id) VALUES (1, 1, ?, 'issue_receipt', ?, ?)`, bill, key, credited)
	}
	require.ErrorContains(t, job(1, "b"), "idx_fiscal_jobs_bill_issue_unique")
	require.NoError(t, reissue(1, 7, "c"))
	require.ErrorContains(t, reissue(1, 7, "d"), "idx_fiscal_jobs_bill_issue_unique")

	count := func(table string) (n int64) {
		require.NoError(t, pg.DB.Raw(fmt.Sprintf("SELECT count(*) FROM %s", table)).Scan(&n).Error)
		return n
	}
	receipts, jobs := count("fiscal_receipts"), count("fiscal_jobs")
	require.ErrorContains(t, m.Migrate(1), "cannot roll back 000002")
	require.Equal(t, receipts, count("fiscal_receipts"))
	require.Equal(t, jobs, count("fiscal_jobs"))
	// The failed connection still holds the migration lock, like a process that
	// has not exited yet.
	_, _ = m.Close()
	m, err = migrate.New("file://"+migrationsDir(t), pg.DSN)
	require.NoError(t, err)
	require.NoError(t, m.Force(2))
	_, err = VerifySchemaFingerprint(pg.DB, 2)
	require.NoError(t, err, "a refused rollback leaves the schema as it was")

	require.NoError(t, exec(`DELETE FROM fiscal_jobs WHERE reissue_of_receipt_id IS NOT NULL`))
	require.NoError(t, exec(`DELETE FROM fiscal_receipts WHERE environment IS NOT NULL`))
	require.NoError(t, m.Migrate(1))
	require.NoError(t, VerifySchemaAtVersion(pg.DB, 1))
	requireMigration002DataKept(t, pg.DB)
	require.NoError(t, exec(`INSERT INTO cash_register_movements (business_id, session_id, movement_type, amount_cents, reason, occurred_at) VALUES (1, 1, 'cash_in', 100, 'float', now())`), "1.1.0 works after the rollback")

	// Upgrading again after a rollback works and finds nothing more to change.
	require.NoError(t, m.Migrate(2))
	_, err = VerifySchemaFingerprint(pg.DB, 2)
	require.NoError(t, err)
	requireMigration002DataKept(t, pg.DB)
}

const (
	migration002Token  = "123456789:AAExample-Token_x9"
	migration002Config = `{"chat_id":42,"last_error":"Post \"https://api.telegram.org/bot%s/sendMessage\": EOF \u0026 Get \"https://api.telegram.org/bot%s/getMe\"","failure_count":2}`
)

// migration002Reports is reports_enabled after the upgrade, by account.
var migration002Reports = map[string]*bool{
	"untouched@example.test":       migration002Bool(false),
	"null@example.test":            nil,
	"admin@example.test":           migration002Bool(true),
	"chose-reports@example.test":   migration002Bool(true),
	"admin-unsub@example.test":     migration002Bool(false),
	"untouched-unsub@example.test": migration002Bool(false),
}

func migration002Bool(v bool) *bool { return &v }

// seedMigration002Rows writes rows the way 1.1.0 leaves them.
func seedMigration002Rows(t *testing.T, exec func(string, ...any) error) {
	t.Helper()
	// email_enabled, news, updates, transactional, security, reports, statistics
	user := func(email string, prefs string) {
		require.NoError(t, exec(`INSERT INTO users (email, role, email_enabled, news_enabled, updates_enabled, transactional_enabled, security_enabled, reports_enabled, statistics_enabled)
			VALUES (?, 'user', `+prefs+`)`, email))
	}
	user("untouched@example.test", "false, false, false, false, false, false, false")
	user("null@example.test", "NULL, NULL, NULL, NULL, NULL, NULL, NULL")
	user("admin@example.test", "true, false, true, true, true, true, true")
	// Every other preference is off, as the account page of 1.1.0 saves it.
	user("chose-reports@example.test", "false, false, false, false, false, true, false")
	user("admin-unsub@example.test", "false, false, true, true, true, true, true")
	user("untouched-unsub@example.test", "false, false, false, false, false, false, false")

	require.NoError(t, exec(`INSERT INTO businesses (id, business_id, owner_address, name, settlement_addr, tipping_addr, created_at, updated_at) VALUES (1, 'm2', '0x1', 'M2', '0x1', '0x1', now(), now())`))
	require.NoError(t, exec(`INSERT INTO plugins (id, name, display_name, category) VALUES (901, 'telegram', 'Telegram', 'notifications'), (902, 'stripe', 'Stripe', 'payment')`))
	leaked := fmt.Sprintf(migration002Config, migration002Token, migration002Token)
	require.NoError(t, exec(`INSERT INTO business_plugins (business_id, plugin_id, config) VALUES (1, 901, ?), (1, 902, '{"note":"/bottle"}')`, leaked))
	require.NoError(t, exec(`INSERT INTO plugin_notification_deliveries (business_id, plugin_name, event_type, event_id, status, next_attempt_at, last_error_message) VALUES
		(1, 'telegram', 'order.created', 'leaked', 'failed', now(), ?),
		(1, 'telegram', 'order.created', 'clean', 'failed', now(), 'Forbidden: bot was blocked by the user'),
		(1, 'telegram', 'order.created', 'none', 'pending', now(), NULL)`,
		`Post "https://api.telegram.org/bot`+migration002Token+`/sendMessage": EOF`))
	// 1.1.0 stored the same text again for every attempt.
	require.NoError(t, exec(`INSERT INTO plugin_notification_delivery_attempts (delivery_id, attempt_number, status, error_message, attempted_at)
		SELECT id, 1, status, last_error_message, now() FROM plugin_notification_deliveries`))
	require.NoError(t, exec(`INSERT INTO cash_register_sessions (id, business_id, status, opened_at) VALUES (1, 1, 'open', now()), (2, 1, 'closed', now())`))
	require.NoError(t, exec(`INSERT INTO cash_register_movements (business_id, session_id, movement_type, amount_cents, reason, occurred_at) VALUES
		(1, 1, 'cash_in', 500, 'same', now()), (1, 1, 'cash_in', 500, 'same', now())`))
	require.NoError(t, exec(`INSERT INTO ops_assistant_threads (business_id, title) VALUES (1, 'old')`))
}

func requireMigration002Rows(t *testing.T, db *gorm.DB, exec func(string, ...any) error) {
	t.Helper()
	requireMigration002DataKept(t, db)

	var keyed, authored int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM cash_register_movements WHERE idempotency_key IS NOT NULL`).Scan(&keyed).Error)
	require.NoError(t, db.Raw(`SELECT count(*) FROM ops_assistant_threads WHERE created_by_user_id IS NOT NULL OR created_by_staff_id IS NOT NULL`).Scan(&authored).Error)
	require.Zero(t, keyed)
	require.Zero(t, authored)

	movement := func(session int, key any) error {
		return exec(`INSERT INTO cash_register_movements (business_id, session_id, movement_type, amount_cents, reason, occurred_at, idempotency_key) VALUES (1, ?, 'cash_in', 100, 'float', now(), ?)`, session, key)
	}
	require.NoError(t, movement(1, nil))
	require.NoError(t, movement(1, nil))
	require.NoError(t, movement(1, "k"))
	require.ErrorContains(t, movement(1, "k"), "idx_cash_register_movements_idempotency")
	require.NoError(t, movement(2, "k"), "a key belongs to one session")
}

// requireMigration002DataKept checks what the data statements leave behind,
// after the upgrade and after going back.
func requireMigration002DataKept(t *testing.T, db *gorm.DB) {
	t.Helper()
	var users []struct {
		Email          string
		ReportsEnabled *bool
	}
	require.NoError(t, db.Raw(`SELECT email, reports_enabled FROM users`).Scan(&users).Error)
	reports := map[string]*bool{}
	for _, u := range users {
		reports[u.Email] = u.ReportsEnabled
	}
	require.Equal(t, migration002Reports, reports)

	var configs []string
	require.NoError(t, db.Raw(`SELECT config FROM business_plugins ORDER BY plugin_id`).Scan(&configs).Error)
	require.Equal(t, []string{fmt.Sprintf(migration002Config, "[redacted]", "[redacted]"), `{"note":"/bottle"}`}, configs)
	require.True(t, json.Valid([]byte(configs[0])))

	for _, query := range []string{
		`SELECT COALESCE(last_error_message, 'NULL') FROM plugin_notification_deliveries ORDER BY event_id`,
		`SELECT COALESCE(a.error_message, 'NULL') FROM plugin_notification_delivery_attempts a JOIN plugin_notification_deliveries d ON d.id = a.delivery_id ORDER BY d.event_id`,
	} {
		var errorsStored []string
		require.NoError(t, db.Raw(query).Scan(&errorsStored).Error)
		require.Equal(t, []string{
			"Forbidden: bot was blocked by the user",
			`Post "https://api.telegram.org/bot[redacted]/sendMessage": EOF`,
			"NULL",
		}, errorsStored)
	}
}
