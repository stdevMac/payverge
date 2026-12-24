package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
	telegramclient "github.com/stdevmac/payverge/backend/internal/telegram"
)

const leakTestToken = "123456:SECRET-BOT-TOKEN"

func orderDelivery(businessID uint) database.PluginNotificationDelivery {
	return database.PluginNotificationDelivery{
		BusinessID: businessID,
		EventType:  services.PluginEventOrderCreated,
		EventID:    "order:42",
		Payload:    map[string]interface{}{"order_number": "O-42", "total_cents": 2500, "currency": "USD"},
	}
}

// The bot token is part of every Telegram URL, and http.Client puts the URL in
// its error text: an unreachable Telegram must not show it to the venue.
func TestTelegramSendFailure_NeverStoresOrShowsBotToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true,"result":{"id":1,"is_bot":true,"username":"b"}}`)
	}))
	bot, err := tgbotapi.NewBotAPIWithClient(leakTestToken, srv.URL+"/bot%s/%s", telegramclient.BoundedTelegramClient())
	require.NoError(t, err)
	srv.Close() // from here on every send fails to connect

	_, err = bot.MakeRequest("setWebhook", nil)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "SECRET-BOT-TOKEN", "errors are redacted at the source")

	plugin, business, _ := setupTelegramPluginSenderTest(t, true)
	plugin.botSender = bot
	result := plugin.SendPluginNotification(context.Background(), orderDelivery(business.ID))
	require.Error(t, result.Err)
	require.NotContains(t, result.ErrorMessage, "SECRET-BOT-TOKEN")
	require.NotContains(t, result.Err.Error(), "SECRET-BOT-TOKEN")

	config, err := database.GetBusinessPluginConfig(business.ID, "telegram")
	require.NoError(t, err)
	require.NotEmpty(t, config["last_error"])
	require.NotContains(t, config["last_error"], "SECRET-BOT-TOKEN")
}

// A sender without the redacting client is covered by the second guard.
func TestClassifyTelegramSendError_RedactsPlainClientError(t *testing.T) {
	client := &http.Client{}
	_, err := client.Get("http://127.0.0.1:1/bot" + leakTestToken + "/sendMessage")
	require.ErrorContains(t, err, "SECRET-BOT-TOKEN")
	result := classifyTelegramSendError(err)
	require.NotContains(t, result.ErrorMessage, "SECRET-BOT-TOKEN")
	require.NotContains(t, result.Err.Error(), "SECRET-BOT-TOKEN")
}

func TestGetConnectionStatus_HidesTokenStoredByOlderVersions(t *testing.T) {
	plugin, business, _ := setupTelegramPluginSenderTest(t, true)
	require.NoError(t, database.GetDB().AutoMigrate(&database.TelegramConnectionToken{}))
	require.NoError(t, database.MergeBusinessPluginConfigFields(business.ID, "telegram", database.MergeBusinessPluginConfigField{
		Key: "last_error", Value: `Post "https://api.telegram.org/bot` + leakTestToken + `/sendMessage": context deadline exceeded`,
	}))
	status, err := plugin.GetConnectionStatus(business.ID)
	require.NoError(t, err)
	body, err := json.Marshal(status)
	require.NoError(t, err)
	require.NotContains(t, string(body), "SECRET-BOT-TOKEN")
	require.True(t, strings.Contains(string(body), "context deadline exceeded"))
}
