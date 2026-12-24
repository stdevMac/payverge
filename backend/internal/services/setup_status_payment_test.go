package services

import (
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/require"
)

// Only payment-category plugins let guests pay: an email report, Telegram or
// Trustpilot must not complete the payment step.
func TestComputeSetupStatusCountsOnlyPaymentPlugins(t *testing.T) {
	db := setupTestDB(t)
	migrateSetupStatusTables(t, db)
	business := &database.Business{
		BusinessId:   "payment-plugins-only",
		Name:         "Report Cafe",
		OwnerAddress: "0xOwner",
		IsActive:     true,
	}
	require.NoError(t, db.Create(business).Error)

	enable := func(name, category string) {
		plugin := &database.Plugin{Name: name, DisplayName: name, Category: category, IsActive: true}
		require.NoError(t, db.Create(plugin).Error)
		require.NoError(t, db.Create(&database.BusinessPlugin{
			BusinessID: business.ID, PluginID: plugin.ID, IsEnabled: true,
		}).Error)
	}

	enable("daily_email_report", database.PluginCategoryAnalytics)
	enable("telegram", database.PluginCategoryIntegration)
	enable("trustpilot", database.PluginCategoryMarketing)
	status, err := ComputeSetupStatus(business.ID)
	require.NoError(t, err)
	require.False(t, status.PaymentDone)

	enable("stripe", database.PluginCategoryPayment)
	status, err = ComputeSetupStatus(business.ID)
	require.NoError(t, err)
	require.True(t, status.PaymentDone)
}
