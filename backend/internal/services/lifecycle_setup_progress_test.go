package services

import (
	"fmt"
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

// A venue that is set up and has been paid is trading already: "place a test
// order" would be wrong, and nothing else in the email is left to say.
func TestGettingStartedEmailSkipsAVenueThatHasBeenPaid(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	provider := installCaptureEmailServer(t)
	for id := uint(1); id <= 3; id++ {
		seedNudgeBusiness(t, db, id, 1.5)
		require.NoError(t, db.Model(&database.Business{}).Where("id = ?", id).Update("default_currency", "USD").Error)
	}
	seedOneDish(t, db, 1)
	seedOneTable(t, db, 1)
	seedBill := func(businessID uint, status database.BillStatus) {
		require.NoError(t, db.Create(&database.Bill{
			BusinessID: businessID, BillNumber: fmt.Sprintf("B-%d", businessID), Status: status,
		}).Error)
	}
	seedBill(1, database.BillStatusPaid)
	seedBill(2, database.BillStatusPaid) // paid, but the menu is gone again
	seedOneDish(t, db, 3)
	require.NoError(t, db.Create(&database.Table{BusinessID: 3, TableCode: "T3", Name: "Table 1", IsActive: true}).Error)
	seedBill(3, database.BillStatusOpen)

	NewLifecycleScheduler(database.GetDBWrapper()).checkGettingStartedEmails()

	require.Len(t, provider.sent, 2)
	require.Contains(t, provider.sent[0].HTMLBody, "Add your menu")
	require.NotContains(t, provider.sent[0].HTMLBody, "test order")
	require.Contains(t, provider.sent[1].HTMLBody, "Place a test order")
	var paid database.Business
	require.NoError(t, db.First(&paid, 1).Error)
	require.NotNil(t, paid.GettingStartedEmailSentAt, "handled, so it is not looked at again")
}

func TestGettingStartedEmailMentionsCardsOnlyWhenTheServerOffersThem(t *testing.T) {
	for name, tt := range map[string]struct {
		plugin database.Plugin
		cards  bool
	}{
		"offered":      {database.Plugin{Name: "stripe", IsActive: true}, true},
		"switched off": {database.Plugin{Name: "stripe", IsActive: false}, false},
		"coming soon":  {database.Plugin{Name: "paypal", IsActive: true, ComingSoon: true}, false},
		"crypto only":  {database.Plugin{Name: PluginNameUSDCPayment, IsActive: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			migrateSetupStatusTables(t, db)
			provider := installCaptureEmailServer(t)
			tt.plugin.DisplayName = tt.plugin.Name
			tt.plugin.Category = database.PluginCategoryPayment
			require.NoError(t, db.Create(&tt.plugin).Error)
			require.NoError(t, db.Model(&tt.plugin).Update("is_active", name != "switched off").Error)
			seedNudgeBusiness(t, db, 1, 1.5)
			require.NoError(t, db.Model(&database.Business{}).Where("id = ?", 1).Update("default_currency", "USD").Error)
			seedOneDish(t, db, 1)
			seedOneTable(t, db, 1)

			NewLifecycleScheduler(database.GetDBWrapper()).checkGettingStartedEmails()

			require.Len(t, provider.sent, 1)
			if tt.cards {
				require.Contains(t, provider.sent[0].HTMLBody, "Add cards")
			} else {
				require.NotContains(t, provider.sent[0].HTMLBody, "cards")
			}
		})
	}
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
