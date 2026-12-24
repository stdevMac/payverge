package stripe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func stubStripeAccountAPI(t *testing.T, status int) *http.Request {
	t.Helper()
	seen := &http.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = *r.Clone(context.Background())
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	original := StripeAPIBaseURL
	StripeAPIBaseURL = server.URL
	t.Cleanup(func() { StripeAPIBaseURL = original })
	return seen
}

// The OAuth grant removes the restaurant's own secret_key, so the test has to
// authenticate the way payments do.
func TestTestConnection_OAuthUsesPlatformKeyOnConnectedAccount(t *testing.T) {
	t.Setenv("STRIPE_SECRET_KEY", "sk_test_platform")
	seen := stubStripeAccountAPI(t, http.StatusOK)

	require.NoError(t, TestConnection(context.Background(), map[string]interface{}{
		"connection_mode": "oauth",
		"oauth_status":    "connected",
		"stripe_user_id":  "acct_venue",
	}))

	key, _, _ := seen.BasicAuth()
	require.Equal(t, "sk_test_platform", key)
	require.Equal(t, "acct_venue", seen.Header.Get("Stripe-Account"))
	require.Equal(t, "/v1/account", seen.URL.Path)
}

func TestTestConnection_OAuthNeedsPlatformKeyAndLiveGrant(t *testing.T) {
	seen := stubStripeAccountAPI(t, http.StatusOK)
	config := map[string]interface{}{"connection_mode": "oauth", "oauth_status": "connected", "stripe_user_id": "acct_venue"}

	t.Setenv("STRIPE_SECRET_KEY", "")
	require.ErrorContains(t, TestConnection(context.Background(), config), "STRIPE_SECRET_KEY")

	t.Setenv("STRIPE_SECRET_KEY", "sk_test_platform")
	config["oauth_status"] = "reauth_required"
	require.ErrorContains(t, TestConnection(context.Background(), config), "reauth")
	require.Nil(t, seen.URL, "nothing may be sent to Stripe")
}

func TestTestConnection_RejectedKeyIsAnAuthFailure(t *testing.T) {
	t.Setenv("STRIPE_SECRET_KEY", "sk_test_platform")
	stubStripeAccountAPI(t, http.StatusUnauthorized)

	require.ErrorIs(t, TestConnection(context.Background(), map[string]interface{}{
		"connection_mode": "oauth",
		"stripe_user_id":  "acct_venue",
	}), ErrStripeAuthFailed)
}
