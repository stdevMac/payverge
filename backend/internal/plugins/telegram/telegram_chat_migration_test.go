package telegram

import (
	"context"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const (
	oldGroupID   = int64(123456789)
	supergroupID = int64(-1001234567890)
)

// migratedGroupSender answers like Telegram after a group became a supergroup.
type migratedGroupSender struct {
	onOldChat func()
	chats     []int64
}

func (s *migratedGroupSender) Send(c tgbotapi.Chattable) (tgbotapi.Message, error) {
	chatID := c.(tgbotapi.MessageConfig).ChatID
	s.chats = append(s.chats, chatID)
	if chatID != supergroupID {
		if s.onOldChat != nil {
			s.onOldChat()
		}
		return tgbotapi.Message{}, &tgbotapi.Error{
			Code:               400,
			Message:            "Bad Request: group chat was upgraded to a supergroup chat",
			ResponseParameters: tgbotapi.ResponseParameters{MigrateToChatID: supergroupID},
		}
	}
	return tgbotapi.Message{MessageID: 7}, nil
}

func TestTelegramSend_FollowsGroupToSupergroup(t *testing.T) {
	plugin, business, _ := setupTelegramPluginSenderTest(t, true)
	sender := &migratedGroupSender{}
	plugin.botSender = sender

	result := plugin.SendPluginNotification(context.Background(), orderDelivery(business.ID))
	require.NoError(t, result.Err)
	require.Equal(t, "7", result.ProviderMessageID)
	require.Equal(t, []int64{oldGroupID, supergroupID}, sender.chats)

	config, err := database.GetBusinessPluginConfig(business.ID, "telegram")
	require.NoError(t, err)
	require.Equal(t, "-1001234567890", config["chat_id"], "stored as the connect flow stores it")
	require.Equal(t, true, config["is_connected"])

	require.NoError(t, plugin.SendNotification(business.ID, "test", "hi", nil))
	require.Equal(t, supergroupID, sender.chats[2], "the next alert goes straight to the new chat")
}

func TestTelegramTestMessage_FollowsGroupToSupergroup(t *testing.T) {
	plugin, business, _ := setupTelegramPluginSenderTest(t, true)
	sender := &migratedGroupSender{}
	plugin.botSender = sender
	require.NoError(t, plugin.SendNotification(business.ID, "test", "hi", nil))
	require.Equal(t, []int64{oldGroupID, supergroupID}, sender.chats)
}

func TestTelegramSend_ReconnectDuringMigrationWins(t *testing.T) {
	plugin, business, _ := setupTelegramPluginSenderTest(t, true)
	plugin.botSender = &migratedGroupSender{onOldChat: func() {
		require.NoError(t, database.MergeBusinessPluginConfigFields(business.ID, "telegram",
			database.MergeBusinessPluginConfigField{Key: "chat_id", Value: "555"}))
	}}
	result := plugin.SendPluginNotification(context.Background(), orderDelivery(business.ID))
	require.Error(t, result.Err)
	require.False(t, result.PermanentFailure, "the normal retry reads the new chat")

	config, err := database.GetBusinessPluginConfig(business.ID, "telegram")
	require.NoError(t, err)
	require.Equal(t, "555", config["chat_id"])
}
