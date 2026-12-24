//go:build integration_postgres

package database

import (
	"fmt"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Migration 000002 is applied to a 1.1.0 database that already holds guests and
// fiscal documents: nothing it finds changes, numbers from another point of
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

	require.NoError(t, m.Migrate(2))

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
}
