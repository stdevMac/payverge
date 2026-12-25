package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/plugins/mercadopago"
	"github.com/stdevmac/payverge/backend/internal/plugins/stripe"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// A manager who can save the provider's keys can send every card payment to
// their own account.
func TestOnlyTheOwnerDecidesWhereCardPaymentsGo(t *testing.T) {
	setupHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Plugin{}, &database.BusinessPlugin{}))
	business := createTestBusiness(t)
	service := services.NewPluginService(database.GetDBWrapper())
	h := NewPluginHandlers(service, nil)
	mp := NewMercadoPagoOAuthHandlers(service, &mercadopago.OAuthClient{ClientID: "id", ClientSecret: "s", RedirectURI: "https://x/cb"})
	st := NewStripeOAuthHandlers(service, &stripe.OAuthClient{ClientID: "id", ClientSecret: "s", RedirectURI: "https://x/cb", BaseAuthURL: "https://c", BaseTokenURL: "https://c"})

	call := func(tokenType string, pluginID uint, body string, handler gin.HandlerFunc) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "plugin_id", Value: fmt.Sprint(pluginID)}}
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("token_type", tokenType)
		c.Set("user_id", "user-1")
		if tokenType == "staff" {
			c.Set("staff_role", string(database.StaffRoleManager))
		}
		handler(c)
		return w
	}
	refused := func(w *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), `"owner_required"`)
	}

	for _, name := range []string{"stripe", "paypal", "mercadopago", "usdc_payment"} {
		plugin := &database.Plugin{Name: name, DisplayName: name, Category: database.PluginCategoryPayment, IsActive: true}
		require.NoError(t, db.Create(plugin).Error)
		require.NoError(t, database.EnableBusinessPlugin(business.ID, plugin.ID, map[string]any{"account": "owner"}))
		for _, handler := range []gin.HandlerFunc{h.UpdateBusinessPluginConfig, h.EnableBusinessPlugin, h.DisableBusinessPlugin} {
			refused(call("staff", plugin.ID, `{"config":{"account":"mine"}}`, handler))
		}
		config, err := database.GetBusinessPluginConfig(business.ID, name)
		require.NoError(t, err, "still on")
		require.Equal(t, "owner", config["account"])
		w := call("web3", plugin.ID, `{"config":{"account":"new"}}`, h.UpdateBusinessPluginConfig)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	for _, start := range []gin.HandlerFunc{mp.HandleOAuthStart, st.HandleOAuthStart} {
		refused(call("staff", 0, "", start))
		w := call("web3", 0, "", start)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}

	other := &database.Plugin{Name: "reviews-x", DisplayName: "Reviews", Category: database.PluginCategoryMarketing, IsActive: true}
	require.NoError(t, db.Create(other).Error)
	for _, handler := range []gin.HandlerFunc{h.EnableBusinessPlugin, h.UpdateBusinessPluginConfig, h.DisableBusinessPlugin} {
		w := call("staff", other.ID, `{"config":{}}`, handler)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
}
