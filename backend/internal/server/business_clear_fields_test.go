package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
)

// The clear flag removes a wallet. Payable bills follow so guests stop being
// offered the removed wallet; settled bills keep the one they were paid to.
func TestUpdateBusiness_ClearFlagRemovesWalletOnBusinessAndPayableBills(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	migrateWalletRotationTables(t, gdb)
	const owner = "0xOwnerClearWallet"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-clear-wallet")
	newBill := func(number string, status database.BillStatus) *database.Bill {
		bill := &database.Bill{BusinessID: business.ID, BillNumber: number, Items: "[]", TotalAmount: 1000, Status: status,
			SettlementAddr: business.SettlementAddr, TippingAddr: business.TippingAddr}
		require.NoError(t, gdb.Create(bill).Error)
		return bill
	}
	open := newBill("clear-open", database.BillStatusOpen)
	paid := newBill("clear-paid", database.BillStatusPaid)

	w := putBusinessUpdate(t, business, owner, map[string]any{"clear_settlement_address": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var row database.Business
	require.NoError(t, gdb.First(&row, business.ID).Error)
	assert.Empty(t, row.SettlementAddr)
	assert.Equal(t, business.TippingAddr, row.TippingAddr, "an absent wallet stays untouched")

	var openRow, paidRow database.Bill
	require.NoError(t, gdb.First(&openRow, open.ID).Error)
	assert.Empty(t, openRow.SettlementAddr)
	assert.Equal(t, business.TippingAddr, openRow.TippingAddr)
	require.NoError(t, gdb.First(&paidRow, paid.ID).Error)
	assert.Equal(t, business.SettlementAddr, paidRow.SettlementAddr)

	w = putBusinessUpdate(t, business, owner, map[string]any{"clear_tipping_address": true})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	row = database.Business{}
	require.NoError(t, gdb.First(&row, business.ID).Error)
	assert.Empty(t, row.TippingAddr)
}

func TestUpdateBusiness_DailyBriefingSwitchIsTheOwners(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	const owner = "0xOwnerBriefing"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-briefing")
	enabled := func() bool {
		var row database.Business
		require.NoError(t, gdb.First(&row, business.ID).Error)
		return row.DailyBriefingEnabled
	}
	require.True(t, enabled())
	w := putBusinessUpdate(t, business, owner, map[string]any{"daily_briefing_enabled": false})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), `"daily_briefing_enabled":false`)
	assert.False(t, enabled())
	w = putBusinessUpdate(t, business, owner, map[string]any{"phone": "+541155550100"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, enabled(), "another save keeps it")

	off := false
	req := &UpdateBusinessRequest{DailyBriefingEnabled: &off}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("token_type", "staff")
	assert.Equal(t, []string{"daily_briefing_enabled"}, stripOwnerOnlyFieldsForStaff(req, c))
	assert.Nil(t, req.DailyBriefingEnabled)
}

func TestUpdateBusiness_RefusesAnEmptyName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	const owner = "0xOwnerEmptyName"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-empty-name")
	w := putBusinessUpdate(t, business, owner, map[string]any{"name": "  "})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

func TestUpdateBusiness_ClearLogoFlagClearsItAndAbsentLogoKeepsIt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	const owner = "0xOwnerClearLogo"
	const logo = "/media/public/existing-logo.png"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-clear-logo")
	require.NoError(t, gdb.Model(&database.Business{}).Where("id = ?", business.ID).Update("logo", logo).Error)

	stored := func() string {
		var row database.Business
		require.NoError(t, gdb.First(&row, business.ID).Error)
		return row.Logo
	}
	require.Equal(t, http.StatusOK, putBusinessUpdate(t, business, owner, map[string]string{"name": "Renamed"}).Code)
	assert.Equal(t, logo, stored())
	require.Equal(t, http.StatusOK, putBusinessUpdate(t, business, owner, map[string]any{"logo": "", "clear_logo": true}).Code)
	assert.Empty(t, stored())
}

// A dashboard tab from before the wallets and logo were set (1.0.3 re-sends
// every field it loaded) must not remove them when it saves something else.
func TestUpdateBusiness_BlankWalletAndLogoFromStaleTabKeepStoredValues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	const owner = "0xOwnerStaleTab"
	const logo = "/media/public/existing-logo.png"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-stale-tab")
	require.NotEmpty(t, business.SettlementAddr)
	require.NotEmpty(t, business.TippingAddr)
	require.NoError(t, gdb.Model(&database.Business{}).Where("id = ?", business.ID).Update("logo", logo).Error)

	for _, blank := range []string{"", " "} {
		w := putBusinessUpdate(t, business, owner, map[string]any{
			"tax_rate": 21, "settlement_address": blank, "tipping_address": blank, "logo": blank,
		})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var row database.Business
		require.NoError(t, gdb.First(&row, business.ID).Error)
		assert.InDelta(t, 21, row.TaxRate, 0.001)
		assert.Equal(t, business.SettlementAddr, row.SettlementAddr)
		assert.Equal(t, business.TippingAddr, row.TippingAddr)
		assert.Equal(t, logo, row.Logo)
	}
}

func TestUpdateBusiness_RefusesSettingAndClearingTheSameField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	const owner = "0xOwnerSetAndClear"
	business := createBusinessHandlerTestBusiness(t, owner, "biz-set-and-clear")
	w := putBusinessUpdate(t, business, owner, map[string]any{
		"settlement_address": "0x3333333333333333333333333333333333333333", "clear_settlement_address": true,
	})
	require.Equal(t, http.StatusBadRequest, w.Code)
	var row database.Business
	require.NoError(t, gdb.First(&row, business.ID).Error)
	assert.Equal(t, business.SettlementAddr, row.SettlementAddr)
}

// Clearing a wallet stays owner-only and is disclosed like setting one.
func TestStripOwnerOnlyFieldsForStaff_CoversClearFlags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("token_type", "staff")
	req := &UpdateBusinessRequest{ClearSettlementAddress: true, ClearTippingAddress: true}
	require.True(t, req.foldClearFlags())
	assert.ElementsMatch(t, []string{"settlement_address", "tipping_address"}, stripOwnerOnlyFieldsForStaff(req, c))
	assert.Nil(t, req.SettlementAddr)
	assert.Nil(t, req.TippingAddr)
	assert.False(t, req.ClearSettlementAddress)
	assert.False(t, req.ClearTippingAddress)
}

func TestUpdateBusiness_DemoModeRefusesClearingWalletOrLogo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupStaffHandlerTestDB(t)
	config.SetDemoModeForTesting(t, true)
	business := createBusinessHandlerTestBusiness(t, "0xOwnerDemoClear", "biz-demo-clear")
	require.NoError(t, gdb.Model(business).Update("logo", "/media/public/existing-logo.png").Error)

	for _, field := range []string{"clear_logo", "clear_settlement_address", "clear_tipping_address"} {
		w := putBusinessForDemoTest(t, business, map[string]interface{}{field: true})
		assert.Equal(t, http.StatusForbidden, w.Code, field)
	}
}
