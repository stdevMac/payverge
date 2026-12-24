package handlers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerifyWebhookSignatureWithSecretsAcceptsPrevious(t *testing.T) {
	plugin := &signatureSelectivePaymentPlugin{acceptedSecret: "previous"}
	require.NoError(t, verifyWebhookSignatureWithSecrets(plugin, []byte(`{"id":"evt"}`), "sig", []string{"current", "previous"}))
}

func TestVerifyWebhookSignatureWithSecretsRejectsEmptyAndInvalid(t *testing.T) {
	plugin := &signatureSelectivePaymentPlugin{acceptedSecret: "expected"}
	require.Error(t, verifyWebhookSignatureWithSecrets(plugin, []byte(`{}`), "sig", nil))
	require.Error(t, verifyWebhookSignatureWithSecrets(plugin, []byte(`{}`), "sig", []string{"wrong"}))
}

type signatureSelectivePaymentPlugin struct {
	testPaymentPlugin
	acceptedSecret string
}

func (p *signatureSelectivePaymentPlugin) VerifyWebhookSignature(_ []byte, _ string, secret string) bool {
	return secret == p.acceptedSecret
}

// The documented rotation keeps the old secret in NAME_PREVIOUS.
func TestResolvePluginWebhookSignatures_InstancePreviousSecrets(t *testing.T) {
	for _, tc := range []struct{ plugin, header, name string }{
		{"stripe", "Stripe-Signature", "STRIPE_WEBHOOK_SECRET"},
		{"stripe", "Stripe-Signature", "STRIPE_PLUGIN_WEBHOOK_SECRET"},
		{"stripe", "Stripe-Signature", "STRIPE_CONNECT_WEBHOOK_SECRET"},
		{"mercadopago", "x-signature", "MERCADOPAGO_WEBHOOK_SECRET"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.name, "new")
			t.Setenv(tc.name+"_PREVIOUS", "old")
			_, secrets, err := resolvePluginWebhookSignatures(tc.plugin, 0, map[string]string{tc.header: "sig"})
			require.NoError(t, err)
			require.Equal(t, []string{"new", "old"}, secrets)
		})
	}
}
