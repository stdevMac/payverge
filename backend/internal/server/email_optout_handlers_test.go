package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/structs"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupOptoutTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, gdb.AutoMigrate(&database.User{}, &database.Business{}, &emails.EmailDeliveryEvent{}))
	database.SetTestDB(gdb)
	return gdb
}

// P2-10: a valid one-click POST flips email_enabled off for EVERY
// case-colliding account, without auth, idempotently.
func TestUnsubscribeMarketingEmail_OneClickOptsOutAllCaseCollidingUsers(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)

	for _, email := range []string{"owner@example.com", "OWNER@example.com"} {
		u := database.User{Email: email}
		require.NoError(t, db.Create(&u).Error)
		require.NoError(t, db.Model(&database.User{}).Where("id = ?", u.ID).
			Updates(map[string]any{"email_enabled": true, "reports_enabled": true}).Error)
	}

	token, ok := emails.SignUnsubscribeToken("owner@example.com")
	require.True(t, ok)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/v1/email/unsubscribe", UnsubscribeMarketingEmail)

	req := httptest.NewRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/email/unsubscribe?token=%s", token), nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var stillEnabled int64
	require.NoError(t, db.Model(&database.User{}).
		Where("LOWER(email) = ? AND (email_enabled = ? OR reports_enabled = ?)", "owner@example.com", true, true).
		Count(&stillEnabled).Error)
	require.Zero(t, stillEnabled, "every case-colliding account must be opted out")

	// Idempotent replay (mailbox providers may re-POST).
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost,
		fmt.Sprintf("/api/v1/email/unsubscribe?token=%s", token), nil))
	require.Equal(t, http.StatusOK, rec2.Code)
}

func TestUnsubscribeMarketingEmail_RejectsBadToken(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	setupOptoutTestDB(t)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/v1/email/unsubscribe", UnsubscribeMarketingEmail)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/email/unsubscribe?token=garbage", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

// GET is the FE page's status probe: valid token → masked email, no mutation.
func TestGetUnsubscribeStatus_MasksEmailWithoutMutating(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)

	u := database.User{Email: "owner@example.com"}
	require.NoError(t, db.Create(&u).Error)
	require.NoError(t, db.Model(&database.User{}).Where("id = ?", u.ID).Update("email_enabled", true).Error)

	token, ok := emails.SignUnsubscribeToken("owner@example.com")
	require.True(t, ok)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/email/unsubscribe", GetUnsubscribeStatus)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		fmt.Sprintf("/api/v1/email/unsubscribe?token=%s", token), nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "o***@example.com")

	var stillEnabled int64
	require.NoError(t, db.Model(&database.User{}).Where("email_enabled = ?", true).Count(&stillEnabled).Error)
	require.Equal(t, int64(1), stillEnabled, "GET must not mutate")
}

// 1.1.0 only turned email_enabled off when someone unsubscribed.
func TestGetUnsubscribeStatus_ShowsAnUnsubscribeFromAnOlderVersion(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)
	u := database.User{Email: "owner@example.com"}
	require.NoError(t, db.Create(&u).Error)
	require.NoError(t, db.Model(&u).Updates(map[string]any{"email_enabled": false, "updates_enabled": true}).Error)
	token, ok := emails.SignUnsubscribeToken("owner@example.com")
	require.True(t, ok)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/u?token="+token, nil)
	GetUnsubscribeStatus(c)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"unsubscribed":true`)
}

func postOptoutChoice(t *testing.T, handler gin.HandlerFunc, email string) {
	t.Helper()
	token, ok := emails.SignUnsubscribeToken(email)
	require.True(t, ok)
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/email/unsubscribe?token="+token, nil)
	handler(c)
	require.Equal(t, http.StatusOK, rec.Code)
}

// Accounts from before preferences had defaults have everything off, which the
// daily briefing reads as "never chosen". Unsubscribing must leave that state.
func TestUnsubscribeMarketingEmail_CountsAsAChoiceOnAnUntouchedAccount(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)
	require.NoError(t, db.Create(&database.User{ID: 1, Email: "owner@example.com"}).Error)

	postOptoutChoice(t, UnsubscribeMarketingEmail, "owner@example.com")

	var user database.User
	require.NoError(t, db.First(&user, 1).Error)
	require.False(t, user.NotificationPreferences.ReportsEnabled)
	require.False(t, user.NotificationPreferences.NeverChosen())
}

// Venue mail goes to the venue's contact address but follows its owner's
// preferences, so unsubscribing that address must reach the owner's account.
func TestUnsubscribeMarketingEmail_ReachesTheOwnerOfTheVenueAddress(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)
	on := structs.NewDefaultNotificationPreferences()
	for _, u := range []database.User{
		{ID: 1, Email: "maria@example.com", Address: "0x1", NotificationPreferences: on},
		{ID: 2, Email: "wallet@example.com", Address: "0xabc", NotificationPreferences: on},
		{ID: 3, Email: "other@example.com", Address: "0x3", NotificationPreferences: on},
		{ID: 4, Email: "former@example.com", Address: "0x4", NotificationPreferences: on},
	} {
		require.NoError(t, db.Create(&u).Error)
	}
	maria, other := uint(1), uint(3)
	for _, b := range []database.Business{
		// The account id decides the owner; the wallet only counts without one.
		{BusinessId: "a", Email: "Info@bistro.example", UserID: &maria, OwnerAddress: "0x4"},
		{BusinessId: "b", Email: "info@bistro.example", OwnerAddress: "0xABC"},
		{BusinessId: "c", Email: "info@cafe.example", UserID: &other},
	} {
		require.NoError(t, db.Create(&b).Error)
	}

	postOptoutChoice(t, UnsubscribeMarketingEmail, "info@bistro.example")

	var stillOn []uint
	require.NoError(t, db.Model(&database.User{}).
		Where("email_enabled = ? AND reports_enabled = ?", true, true).Order("id").Pluck("id", &stillOn).Error)
	require.Equal(t, []uint{3, 4}, stillOn)
	var off int64
	require.NoError(t, db.Model(&database.User{}).
		Where("email_enabled = ? AND reports_enabled = ?", false, false).Count(&off).Error)
	require.Equal(t, int64(2), off)

	// Subscribing again reaches the same accounts.
	postOptoutChoice(t, ResubscribeMarketingEmail, "info@bistro.example")
	require.NoError(t, db.Model(&database.User{}).
		Where("email_enabled = ? AND updates_enabled = ? AND reports_enabled = ?", true, true, true).Order("id").Pluck("id", &stillOn).Error)
	require.Equal(t, []uint{1, 2, 3, 4}, stillOn)
}

// The unsubscribe page is the only screen with a way back, for an account as
// well as for an address without one.
func TestResubscribeMarketingEmail_UndoesTheUnsubscribe(t *testing.T) {
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	db := setupOptoutTestDB(t)
	// The sign-up form stores every preference as false.
	u := database.User{Email: "Owner@example.com"}
	require.NoError(t, db.Create(&u).Error)
	require.NoError(t, db.Model(&database.User{}).Where("id = ?", u.ID).
		Updates(map[string]any{"email_enabled": false, "updates_enabled": false}).Error)
	token, ok := emails.SignUnsubscribeToken("owner@example.com")
	require.True(t, ok)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/u", GetUnsubscribeStatus)
	router.POST("/u", UnsubscribeMarketingEmail)
	router.DELETE("/u", ResubscribeMarketingEmail)
	call := func(method, token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(method, "/u?token="+token, nil))
		return rec
	}
	skipped := func() int {
		n, err := services.DropMarketingOptOuts(t.Context(), map[string]string{"owner@example.com": "Owner"})
		require.NoError(t, err)
		return n
	}

	require.Contains(t, call(http.MethodGet, token).Body.String(), `"unsubscribed":false`)
	require.Equal(t, http.StatusOK, call(http.MethodPost, token).Code)
	require.Contains(t, call(http.MethodGet, token).Body.String(), `"unsubscribed":true`)
	require.Equal(t, 1, skipped())

	require.Equal(t, http.StatusBadRequest, call(http.MethodDelete, "garbage").Code)
	require.Equal(t, 1, skipped())
	require.Equal(t, http.StatusOK, call(http.MethodDelete, token).Code)
	require.Contains(t, call(http.MethodGet, token).Body.String(), `"unsubscribed":false`)
	require.Zero(t, skipped())
	require.NoError(t, db.First(&u, u.ID).Error)
	require.True(t, u.NotificationPreferences.ReportsEnabled, "the daily briefing comes back too")
}
