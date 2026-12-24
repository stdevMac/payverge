package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCompleteOnboarding_IsIdempotent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOnboardingHandlerTestDB(t)

	business := &database.Business{
		BusinessId:   "onboarding-complete-track",
		Name:         "Onboarding Complete Track",
		OwnerAddress: "0xowner",
		IsActive:     true,
	}
	require.NoError(t, database.GetDB().Create(business).Error)

	makeRequest := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: business.BusinessId}}
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Set("address", "0xowner")
		CompleteOnboarding(c)
		return w
	}

	w1 := makeRequest()
	require.Equal(t, http.StatusOK, w1.Code)

	w2 := makeRequest()
	require.Equal(t, http.StatusOK, w2.Code)

	var refreshed database.Business
	require.NoError(t, database.GetDB().First(&refreshed, business.ID).Error)
	require.NotNil(t, refreshed.OnboardingCompletedAt)
}

func TestComputeSetupStatusAllEmpty(t *testing.T) {
	result := computeSetupStatus(setupStatusInput{
		businessName:      "",
		addressCity:       "",
		defaultCurrency:   "",
		tableCount:        0,
		menuCategories:    0,
		menuItems:         0,
		staffCount:        0,
		activePluginCount: 0,
	})

	require.False(t, result.Steps.BusinessProfile.Done)
	require.False(t, result.Steps.Tables.Done)
	require.False(t, result.Steps.Menu.Done)
	require.False(t, result.Steps.Staff.Done)
	require.False(t, result.Steps.Payment.Done)
	require.Equal(t, 0, result.CompletedCount)
	require.Equal(t, 5, result.TotalCount)
	require.False(t, result.RequiredDone)
	require.False(t, result.AllDone)
}

func TestComputeSetupStatusRequiredDone(t *testing.T) {
	result := computeSetupStatus(setupStatusInput{
		businessName:      "My Restaurant",
		addressCity:       "Dubai",
		defaultCurrency:   "AED",
		tableCount:        3,
		menuCategories:    2,
		menuItems:         5,
		staffCount:        0,
		activePluginCount: 0,
	})

	require.True(t, result.Steps.BusinessProfile.Done)
	require.True(t, result.Steps.Tables.Done)
	require.True(t, result.Steps.Menu.Done)
	require.False(t, result.Steps.Staff.Done)
	require.False(t, result.Steps.Payment.Done)
	require.Equal(t, 3, result.CompletedCount)
	require.Equal(t, 5, result.TotalCount)
	require.True(t, result.RequiredDone)
	require.False(t, result.AllDone)
}

// Layout is advisory only — published spaces never change go-live totals.
func TestComputeSetupStatusLayoutIsOptional(t *testing.T) {
	withoutLayout := computeSetupStatus(setupStatusInput{
		businessName:        "My Restaurant",
		defaultCurrency:     "AED",
		tableCount:          3,
		menuCategories:      2,
		menuItems:           5,
		publishedSpaceCount: 0,
	})
	withLayout := computeSetupStatus(setupStatusInput{
		businessName:        "My Restaurant",
		defaultCurrency:     "AED",
		tableCount:          3,
		menuCategories:      2,
		menuItems:           5,
		publishedSpaceCount: 2,
	})

	require.False(t, withoutLayout.Steps.Layout.Done)
	require.True(t, withLayout.Steps.Layout.Done)
	require.Equal(t, int64(2), withLayout.Steps.Layout.Count)
	// Totals / required / all_done identical regardless of layout.
	require.Equal(t, withoutLayout.CompletedCount, withLayout.CompletedCount)
	require.Equal(t, withoutLayout.TotalCount, withLayout.TotalCount)
	require.Equal(t, withoutLayout.RequiredDone, withLayout.RequiredDone)
	require.Equal(t, withoutLayout.AllDone, withLayout.AllDone)
	require.Equal(t, 5, withLayout.TotalCount)
}

func TestComputeSetupStatusAllDone(t *testing.T) {
	result := computeSetupStatus(setupStatusInput{
		businessName:      "My Restaurant",
		addressCity:       "Dubai",
		defaultCurrency:   "AED",
		tableCount:        6,
		menuCategories:    3,
		menuItems:         12,
		staffCount:        2,
		activePluginCount: 1,
	})

	require.True(t, result.Steps.BusinessProfile.Done)
	require.True(t, result.Steps.Tables.Done)
	require.True(t, result.Steps.Menu.Done)
	require.True(t, result.Steps.Staff.Done)
	require.True(t, result.Steps.Payment.Done)
	require.Equal(t, 5, result.CompletedCount)
	require.True(t, result.RequiredDone)
	require.True(t, result.AllDone)
}

// The payment step means "guests can actually pay digitally": crypto plugins
// only count once a settlement (payout) address exists; fiat plugins (Stripe
// etc.) count on their own.
func TestComputeSetupStatusPaymentRequiresPayoutRoute(t *testing.T) {
	tests := []struct {
		name                 string
		activePluginCount    int64
		cryptoPluginCount    int64
		hasSettlementAddress bool
		wantDone             bool
	}{
		{"no plugins at all", 0, 0, false, false},
		{"crypto plugins but no payout wallet", 2, 2, false, false},
		{"crypto plugins with payout wallet", 2, 2, true, true},
		{"fiat plugin only, no wallet needed", 1, 0, false, true},
		{"fiat + crypto, no wallet — fiat carries it", 3, 2, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := computeSetupStatus(setupStatusInput{
				activePluginCount:    tt.activePluginCount,
				cryptoPluginCount:    tt.cryptoPluginCount,
				hasSettlementAddress: tt.hasSettlementAddress,
			})
			require.Equal(t, tt.wantDone, result.Steps.Payment.Done)
			require.Equal(t, tt.hasSettlementAddress, result.Steps.Payment.HasSettlementAddress)
		})
	}
}

// Only payment-category plugins count toward the payment step.
func TestGetSetupStatusCountsOnlyPaymentPlugins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOnboardingHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Table{}, &database.Menu{}, &database.Plugin{},
		&database.BusinessPlugin{}, &database.Bill{}, &database.RestaurantSpace{},
	))
	business := &database.Business{
		BusinessId:   "setup-status-payment-plugins",
		Name:         "Report Cafe",
		OwnerAddress: "0xowner",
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
	paymentStepNow := func() paymentStep {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: business.BusinessId}}
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Set("address", "0xowner")
		GetSetupStatus(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var got setupStatusResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		return got.Steps.Payment
	}

	enable("daily_email_report", database.PluginCategoryAnalytics)
	enable("telegram", database.PluginCategoryIntegration)
	got := paymentStepNow()
	assert.False(t, got.Done)
	assert.Zero(t, got.Count)

	enable("stripe", database.PluginCategoryPayment)
	got = paymentStepNow()
	assert.True(t, got.Done)
	assert.EqualValues(t, 1, got.Count)
}

// P3: the Tables-tab "no orders yet" banner needs a cheap activation signal on
// the setup-status payload. Pure mapping test — the handler fills the input
// via database.BusinessHasPaidBill.
func TestComputeSetupStatusCarriesHasFirstPaidBill(t *testing.T) {
	withBill := computeSetupStatus(setupStatusInput{
		businessName: "B", defaultCurrency: "USD",
		tableCount: 1, menuCategories: 1, menuItems: 1,
		hasFirstPaidBill: true,
	})
	assert.True(t, withBill.HasFirstPaidBill)

	withoutBill := computeSetupStatus(setupStatusInput{
		businessName: "B", defaultCurrency: "USD",
		hasFirstPaidBill: false,
	})
	assert.False(t, withoutBill.HasFirstPaidBill)
}

// P3 2026-07-16: city is informational only — profile step needs name + currency.
func TestComputeSetupStatusBusinessProfileRequiresNameAndCurrency(t *testing.T) {
	tests := []struct {
		name            string
		businessName    string
		addressCity     string
		defaultCurrency string
		wantDone        bool
	}{
		{"all empty", "", "", "", false},
		{"only name", "Test", "", "", false},
		{"only address", "", "Dubai", "", false},
		{"only currency", "", "", "AED", false},
		{"name+address", "Test", "Dubai", "", false},
		{"name+currency", "Test", "", "AED", true},
		{"address+currency", "", "Dubai", "AED", false},
		{"all three", "Test", "Dubai", "AED", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := computeSetupStatus(setupStatusInput{
				businessName:    tt.businessName,
				addressCity:     tt.addressCity,
				defaultCurrency: tt.defaultCurrency,
			})
			require.Equal(t, tt.wantDone, result.Steps.BusinessProfile.Done)
		})
	}
}

func TestComputeSetupStatusMenuRequiresBothCategoriesAndItems(t *testing.T) {
	tests := []struct {
		name       string
		categories int
		items      int
		wantDone   bool
	}{
		{"zero/zero", 0, 0, false},
		{"categories but no items", 2, 0, false},
		{"items but no categories", 0, 3, false},
		{"both present", 1, 1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := computeSetupStatus(setupStatusInput{
				menuCategories: tt.categories,
				menuItems:      tt.items,
			})
			require.Equal(t, tt.wantDone, result.Steps.Menu.Done)
		})
	}
}

func setupOnboardingHandlerTestDB(t *testing.T) {
	t.Helper()
	gormDB, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gormDB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	database.SetTestDB(gormDB)
	require.NoError(t, gormDB.AutoMigrate(&database.Business{}, &database.Staff{}))
	InitializeRBAC(database.GetDBWrapper())
}

func getSetupStatusForTest(t *testing.T, businessID string) (setupStatusResponse, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: businessID}}
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Set("address", "0xowner")
	GetSetupStatus(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got setupStatusResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	raw := map[string]any{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &raw))
	return got, raw
}

func TestGetSetupStatusFirstServiceFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOnboardingHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Table{}, &database.Menu{}, &database.Plugin{}, &database.BusinessPlugin{},
		&database.Bill{}, &database.RestaurantSpace{}, &database.StaffInvitation{}, &database.Order{},
	))
	business := &database.Business{
		BusinessId: "first-service", Name: "First Service", OwnerAddress: "0xowner",
		DefaultCurrency: "USD", IsActive: true,
	}
	require.NoError(t, db.Create(business).Error)

	got, raw := getSetupStatusForTest(t, business.BusinessId)
	require.Equal(t, false, raw["has_first_order"], "a known 'no' must be sent, not omitted")
	require.EqualValues(t, 0, raw["pending_invites"])
	require.Equal(t, 1, got.RequiredCompleted)
	require.Equal(t, 3, got.RequiredTotal)
	require.False(t, got.Steps.Staff.Done)

	require.NoError(t, db.Create(&database.Order{BusinessID: business.ID, BillID: 1, OrderNumber: "1"}).Error)
	require.NoError(t, db.Create(&database.StaffInvitation{
		BusinessID: business.ID, Email: "ana@example.com", Name: "Ana", Role: "server", Token: "t",
		Status: database.InvitationStatusPending, InvitedBy: "0xowner", ExpiresAt: time.Now().Add(time.Hour),
	}).Error)
	got, _ = getSetupStatusForTest(t, business.BusinessId)
	require.True(t, *got.HasFirstOrder)
	require.False(t, got.HasFirstPaidBill, "an order is not a payment")
	require.EqualValues(t, 1, *got.PendingInvites)
	require.True(t, got.Steps.Staff.Done)
	require.Zero(t, got.Steps.Staff.Count)
}

func TestGetSetupStatusOmitsUnknownFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOnboardingHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Table{}, &database.Menu{}, &database.Plugin{}, &database.BusinessPlugin{},
		&database.Bill{}, &database.RestaurantSpace{},
	))
	require.NoError(t, db.Migrator().DropTable(&database.Order{}, &database.StaffInvitation{}))
	business := &database.Business{
		BusinessId: "unknown-fields", Name: "Unknown", OwnerAddress: "0xowner", IsActive: true,
	}
	require.NoError(t, db.Create(business).Error)

	_, raw := getSetupStatusForTest(t, business.BusinessId)
	require.NotContains(t, raw, "has_first_order")
	require.NotContains(t, raw, "pending_invites")
}

// A failed paid-bill lookup reports "true". With a first order beside it, the
// setup card would announce a first payment that never happened.
func TestGetSetupStatusFailedPaidLookupOmitsFirstOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOnboardingHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Table{}, &database.Menu{}, &database.Plugin{}, &database.BusinessPlugin{},
		&database.RestaurantSpace{}, &database.StaffInvitation{}, &database.Order{},
	))
	require.NoError(t, db.Migrator().DropTable(&database.Bill{}))
	business := &database.Business{
		BusinessId: "paid-unknown", Name: "Paid Unknown", OwnerAddress: "0xowner", IsActive: true,
	}
	require.NoError(t, db.Create(business).Error)
	require.NoError(t, db.Create(&database.Order{BusinessID: business.ID, BillID: 1, OrderNumber: "1"}).Error)

	got, raw := getSetupStatusForTest(t, business.BusinessId)
	require.True(t, got.HasFirstPaidBill)
	require.NotContains(t, raw, "has_first_order")
}
