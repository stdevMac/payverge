package handlers

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestMercadoPagoSettingsSaveKeepsAccountFields(t *testing.T) {
	stored := func() map[string]any {
		return map[string]any{
			"access_token": "APP_USR-old", "refresh_token": "TG-old", "connection_mode": "oauth",
			"oauth_status": "reauth_required", "token_expires_at": "2026-01-01T00:00:00Z",
			"mp_user_id": "1", "mp_site_id": "MLA", "mp_store_id": "2", "mp_external_pos_id": "PAYVERGEPOS1",
		}
	}
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	enableTestMercadoPagoPlugin(t, business.ID)
	save := func(existing, incoming map[string]any) map[string]any {
		require.NoError(t, database.UpdateBusinessPluginConfig(business.ID, "mercadopago", existing))
		got, err := restoreStoredPluginSecrets(business.ID, "mercadopago", incoming)
		require.NoError(t, err)
		return got
	}
	account := []string{"mp_user_id", "mp_site_id", "mp_store_id", "mp_external_pos_id"}

	// The form of an older tab knows nothing of the store.
	got := save(stored(), map[string]any{"access_token": maskedSecretValue, "connection_mode": "oauth", "oauth_status": "reauth_required", "refresh_token": maskedSecretValue})
	for _, key := range append(account, "refresh_token") {
		require.Equal(t, stored()[key], got[key], key)
	}
	require.Equal(t, "oauth", got["connection_mode"])

	// Pasting another token ends the OAuth connection and forgets its account.
	got = save(stored(), map[string]any{"access_token": "APP_USR-new", "connection_mode": "oauth", "oauth_status": "reauth_required",
		"refresh_token": maskedSecretValue, "token_expires_at": "2026-01-01T00:00:00Z", "mp_user_id": "1", "mp_external_pos_id": "PAYVERGEPOS1"})
	require.Equal(t, "manual", got["connection_mode"])
	for _, key := range append(account, "refresh_token", "oauth_status", "token_expires_at") {
		require.NotContains(t, got, key)
	}

	// Typed again unchanged: the same account, but manual now.
	got = save(stored(), map[string]any{"access_token": "APP_USR-old", "connection_mode": "manual", "refresh_token": ""})
	require.NotContains(t, got, "refresh_token")
	require.Equal(t, "2", got["mp_store_id"])

	// The owner's own POS replaces ours, survives a new token, and can be cleared.
	got = save(stored(), map[string]any{"access_token": maskedSecretValue, "connection_mode": "oauth", "mp_external_pos_id": "CAJA1"})
	require.Equal(t, "CAJA1", got["mp_external_pos_id"])
	require.NotContains(t, got, "mp_store_id")
	got = save(got, map[string]any{"access_token": "APP_USR-new", "mp_external_pos_id": "CAJA1"})
	require.Equal(t, "CAJA1", got["mp_external_pos_id"])
	got = save(stored(), map[string]any{"access_token": maskedSecretValue, "connection_mode": "oauth", "mp_external_pos_id": ""})
	require.Empty(t, got["mp_external_pos_id"])
	require.NotContains(t, got, "mp_store_id")
}
