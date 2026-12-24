package services

import (
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedOneTable(t *testing.T, db *gorm.DB, businessID uint) {
	t.Helper()
	require.NoError(t, db.Create(&database.Table{BusinessID: businessID, TableCode: "T1", Name: "Table 1", IsActive: true}).Error)
}

func seedOneDish(t *testing.T, db *gorm.DB, businessID uint) {
	t.Helper()
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: businessID, IsActive: true,
		Categories: `[{"id":"c","name":"Mains","items":[{"id":"i","name":"Pizza","price":10}]}]`,
	}).Error)
}

// HUB-9: an owner who did nothing after sign-up has two steps left, not one.
func TestSetupNudgeEmailSaysHowManyStepsAreLeft(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	provider := installCaptureEmailServer(t)
	for id := uint(1); id <= 2; id++ {
		seedNudgeBusiness(t, db, id, 4)
		require.NoError(t, db.Model(&database.Business{}).Where("id = ?", id).Update("default_currency", "USD").Error)
	}
	seedOneDish(t, db, 2)

	(&LifecycleScheduler{}).checkSetupNudgeEmails()

	require.Len(t, provider.sent, 2)
	require.Contains(t, provider.sent[0].Subject, "2 quick steps left")
	require.Contains(t, provider.sent[0].HTMLBody, "/dashboard?tab=menu")
	require.Contains(t, provider.sent[1].Subject, "One step left")
	require.Contains(t, provider.sent[1].HTMLBody, "/dashboard?tab=tables")
}

// HUB-10: the day-1 email follows what the owner has already done.
func TestGettingStartedEmailFollowsProgress(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	provider := installCaptureEmailServer(t)
	for id := uint(1); id <= 2; id++ {
		seedNudgeBusiness(t, db, id, 1.5)
		require.NoError(t, db.Model(&database.Business{}).Where("id = ?", id).Update("default_currency", "USD").Error)
	}
	seedOneDish(t, db, 1)
	seedOneTable(t, db, 1)

	NewLifecycleScheduler(database.GetDBWrapper()).checkGettingStartedEmails()

	require.Len(t, provider.sent, 2)
	require.Contains(t, provider.sent[0].HTMLBody, "Place a test order")
	require.NotContains(t, provider.sent[0].HTMLBody, "Add your menu")
	require.Contains(t, provider.sent[1].HTMLBody, "Add your menu")
	require.Contains(t, provider.sent[1].HTMLBody, "Set up your tables")
	require.NotContains(t, provider.sent[1].HTMLBody, "Place a test order")
}

// HUB-20: a wallet-only owner has no user id, so the language comes from the
// owner address. Both queries must load it.
func TestSetupEmailsUseTheWalletOwnersLanguage(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	require.NoError(t, db.AutoMigrate(&database.User{}))
	provider := installCaptureEmailServer(t)
	const wallet = "0xabc0000000000000000000000000000000000001"
	require.NoError(t, db.Create(&database.User{Address: wallet, LanguageSelected: "es"}).Error)
	seedNudgeBusiness(t, db, 1, 1.5)
	seedNudgeBusiness(t, db, 2, 5)
	require.NoError(t, db.Model(&database.Business{}).Where("id IN ?", []uint{1, 2}).Update("owner_address", wallet).Error)

	ls := NewLifecycleScheduler(database.GetDBWrapper())
	ls.checkGettingStartedEmails()
	ls.checkSetupNudgeEmails()

	require.Len(t, provider.sent, 2)
	for _, sent := range provider.sent {
		require.True(t, strings.Contains(sent.HTMLBody, "Hola Owner"), sent.Subject)
	}
}
