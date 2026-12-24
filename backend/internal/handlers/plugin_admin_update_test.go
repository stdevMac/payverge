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
)

func setupAdminPluginTest(t *testing.T) *database.Plugin {
	t.Helper()
	setupHandlerTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.Plugin{}, &database.PluginTranslation{}))
	plugin := &database.Plugin{
		Name: "adminplugin", DisplayName: "Admin Plugin", Category: database.PluginCategoryPayment,
		Message: "Take payments", IsActive: true, ComingSoon: true, Version: "1.2.0",
	}
	require.NoError(t, database.GetDB().Create(plugin).Error)
	return plugin
}

func callPluginAdmin(t *testing.T, handler gin.HandlerFunc, pluginID uint, body string) *database.Plugin {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(pluginID)}}
	c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	handler(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	plugin, err := database.GetPluginByID(pluginID)
	require.NoError(t, err)
	return plugin
}

func pluginMessageIn(t *testing.T, pluginID uint, language string) string {
	t.Helper()
	var rows []database.PluginTranslation
	require.NoError(t, database.GetDB().Where("plugin_id = ? AND language_code = ? AND field_name = 'message'", pluginID, language).Find(&rows).Error)
	if len(rows) == 0 {
		return ""
	}
	return rows[0].Content
}

func TestUpdatePluginWritesExactlyWhatWasSent(t *testing.T) {
	plugin := setupAdminPluginTest(t)
	h := NewPluginHandlers(nil, nil)

	got := callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"coming_soon":false}`)
	require.False(t, got.ComingSoon)
	require.True(t, got.IsActive)
	require.False(t, got.AdminActiveOverride)
	require.Equal(t, "Take payments", got.Message)

	got = callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"is_active":false,"display_name":"","id":99,"name":"other","version":null}`)
	require.False(t, got.IsActive)
	require.True(t, got.AdminActiveOverride)
	require.Equal(t, "Admin Plugin", got.DisplayName)
	require.Equal(t, "adminplugin", got.Name)
	require.Equal(t, "1.2.0", got.Version)

	callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"message":"New text"}`)
	got = callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"message":""}`)
	require.Empty(t, got.Message)
	require.Empty(t, pluginMessageIn(t, plugin.ID, "en"))
	require.Empty(t, pluginMessageIn(t, plugin.ID, "es"))
}

func TestDeactivatePluginAfterToggle(t *testing.T) {
	plugin := setupAdminPluginTest(t)
	h := NewPluginHandlers(nil, nil)
	require.False(t, callPluginAdmin(t, h.TogglePluginActive, plugin.ID, "").IsActive)
	require.True(t, callPluginAdmin(t, h.TogglePluginActive, plugin.ID, "").IsActive)
	got := callPluginAdmin(t, h.DeactivatePlugin, plugin.ID, "")
	require.False(t, got.IsActive)

	// The startup sync respects the choice.
	got.IsActive = true
	synced, err := database.UpdatePluginForSync(plugin.ID, *got)
	require.NoError(t, err)
	require.False(t, synced.IsActive)
}

func TestUpdatePluginKeepsSpanishMessage(t *testing.T) {
	plugin := setupAdminPluginTest(t)
	h := NewPluginHandlers(nil, nil)
	require.NoError(t, database.CreateOrUpdatePluginTranslation(plugin.ID, "es", "message", "Cobra pagos"))

	callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"message":"Take payments","version":"1.3.0"}`)
	require.Equal(t, "Cobra pagos", pluginMessageIn(t, plugin.ID, "es"))
	callPluginAdmin(t, h.UpdatePlugin, plugin.ID, `{"message":"Take more payments"}`)
	require.Equal(t, "Take more payments", pluginMessageIn(t, plugin.ID, "en"))
	require.Equal(t, "Cobra pagos", pluginMessageIn(t, plugin.ID, "es"))
}

func TestUpdatePluginFillsMissingSpanishMessage(t *testing.T) {
	plugin := setupAdminPluginTest(t)
	callPluginAdmin(t, NewPluginHandlers(nil, nil).UpdatePlugin, plugin.ID, `{"message":"New text"}`)
	require.Equal(t, "New text", pluginMessageIn(t, plugin.ID, "es"))
}
