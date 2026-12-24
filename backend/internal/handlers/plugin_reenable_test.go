package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func callPluginConfig(t *testing.T, method string, businessID, pluginID uint, config map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{"config": config})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(businessID)}, {Key: "plugin_id", Value: fmt.Sprint(pluginID)}}
	c.Request = httptest.NewRequest(method, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	ph := NewPluginHandlers(services.NewPluginService(database.GetDBWrapper()), nil)
	switch method {
	case http.MethodGet:
		ph.GetBusinessPluginConfig(c)
	case http.MethodPost:
		ph.EnableBusinessPlugin(c)
	default:
		ph.UpdateBusinessPluginConfig(c)
	}
	return w
}

func setupTurnedOffStripe(t *testing.T) (uint, uint) {
	t.Helper()
	businessID := prepareProviderContractDatabase(t, "stripe", map[string]interface{}{})
	var plugin database.Plugin
	require.NoError(t, database.GetDB().Where("name = ?", "stripe").First(&plugin).Error)
	require.NoError(t, database.EnableBusinessPlugin(businessID, plugin.ID, map[string]interface{}{
		"secret_key": "sk_live_stored_123456", "publishable_key": "pk_live_stored_123456",
		"webhook_secret": "whsec_stored_123456", "webhook_secret_previous": "whsec_older_123456",
	}))
	require.NoError(t, database.DisableBusinessPlugin(businessID, plugin.ID))
	return businessID, plugin.ID
}

// Turning a provider off and on again keeps every stored secret, the webhook
// signing secret included.
func TestReenablePlugin_KeepsStoredSecrets(t *testing.T) {
	businessID, pluginID := setupTurnedOffStripe(t)

	w := callPluginConfig(t, http.MethodGet, businessID, pluginID, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "sk_live_stored")
	require.NotContains(t, w.Body.String(), "whsec_stored")
	require.Contains(t, w.Body.String(), "pk_live_stored_123456")

	// The operator types the API keys again and leaves the rest alone.
	w = callPluginConfig(t, http.MethodPost, businessID, pluginID, map[string]interface{}{
		"secret_key": "sk_live_stored_123456", "publishable_key": "pk_live_stored_123456", "webhook_secret": "",
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	config, err := database.GetBusinessPluginConfig(businessID, "stripe")
	require.NoError(t, err)
	require.Equal(t, "whsec_stored_123456", config["webhook_secret"])
	require.Equal(t, "whsec_older_123456", config["webhook_secret_previous"])
}

// Keys of another account must not inherit the old signing secret, which would
// reject every webhook while the form says all is well.
func TestReenablePlugin_OtherAccountDropsOldWebhookSecret(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			businessID, pluginID := setupTurnedOffStripe(t)
			w := callPluginConfig(t, method, businessID, pluginID, map[string]interface{}{
				"secret_key": "sk_live_other_123456", "publishable_key": "pk_live_other_123456", "webhook_secret": maskedSecretValue,
			})
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			config, _, _, err := database.GetBusinessPluginConfigState(businessID, "stripe")
			require.NoError(t, err)
			require.Equal(t, "sk_live_other_123456", config["secret_key"])
			require.Empty(t, config["webhook_secret"])
			require.Empty(t, config["webhook_secret_previous"])
		})
	}
}

// Rolling only the secret key is the same account.
func TestUpdatePlugin_RolledSecretKeepsWebhookSecret(t *testing.T) {
	businessID, pluginID := setupTurnedOffStripe(t)
	w := callPluginConfig(t, http.MethodPost, businessID, pluginID, map[string]interface{}{
		"secret_key": "sk_live_rolled_123456", "publishable_key": "pk_live_stored_123456", "webhook_secret": maskedSecretValue,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	config, err := database.GetBusinessPluginConfig(businessID, "stripe")
	require.NoError(t, err)
	require.Equal(t, "whsec_stored_123456", config["webhook_secret"])
}

func TestPayPalSandboxHiddenFromGuestsInProduction(t *testing.T) {
	config := map[string]interface{}{"client_id": "client-id-12345678901234567890", "client_secret": "client-secret-1234567890", "environment": "sandbox"}
	require.True(t, evalPaymentPluginConfigEnabled("paypal", config))
	t.Setenv("ENV", "production")
	require.False(t, evalPaymentPluginConfigEnabled("paypal", config))
	config["environment"] = "live"
	require.True(t, evalPaymentPluginConfigEnabled("paypal", config))
}
