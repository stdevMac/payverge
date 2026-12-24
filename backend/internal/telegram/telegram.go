package telegram

import (
	"net/http"
	"time"

	"github.com/stdevmac/payverge/backend/internal/httpclientx"
)

// botClientTimeout is the dial-plus-response deadline for every outbound
// Telegram API call. The zero-value http.DefaultClient blocks indefinitely,
// which can wedge bot.Send / MakeRequest when api.telegram.org is slow or
// unreachable.
const botClientTimeout = 15 * time.Second

// BotClient is the HTTP client for the Telegram bot. The bot token is part of
// every request URL, and http.Client puts that URL in its error text, so Do
// redacts the URL before an error can reach a log, the database or the screen.
type BotClient struct{ *http.Client }

// Do implements tgbotapi.HTTPClient.
func (c *BotClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.Client.Do(req)
	return resp, httpclientx.RedactURLError(err)
}

// BoundedTelegramClient returns a fresh client with a hard 15-second timeout,
// so Telegram API calls fail fast rather than blocking forever. cmd/app/main.go
// passes it to tgbotapi.NewBotAPIWithClient.
func BoundedTelegramClient() *BotClient {
	return &BotClient{&http.Client{Timeout: botClientTimeout}}
}
