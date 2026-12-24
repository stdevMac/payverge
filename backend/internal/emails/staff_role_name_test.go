package emails

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStaffRoleDisplayName(t *testing.T) {
	for _, tc := range []struct{ role, language, want string }{
		{"kitchen", "es-AR", "Cocina"},
		{"server", "es-AR", "Mozo"},
		{"server", "es", "Camarero"},
		{"manager", "en", "Manager"},
		{"sommelier", "es", "sommelier"},
	} {
		require.Equal(t, tc.want, StaffRoleDisplayName(tc.role, tc.language))
	}
}

type bodyCaptureProvider struct{ body string }

func (p *bodyCaptureProvider) Send(_ context.Context, m EmailMessage) error {
	p.body = m.HTMLBody
	return nil
}

func TestRoleUpdateEmailShowsTheRoleName(t *testing.T) {
	prev := EmailServerInstance
	t.Cleanup(func() { EmailServerInstance = prev })
	provider := &bodyCaptureProvider{}
	server, err := NewEmailServer(provider, "noreply@example.com", "updates@example.com", realTemplatesRoot(t))
	require.NoError(t, err)

	for language, want := range map[string]string{"en": "Kitchen", "es": "Cocina", "es-AR": "Cocina"} {
		require.NoError(t, server.SendRoleUpdateEmail([]string{"ana@bistro.example"}, "Bistro", "Ana", "kitchen", language))
		require.Contains(t, provider.body, "<strong>"+want+"</strong>", language)
		require.NotContains(t, provider.body, "<strong>kitchen</strong>", language)
	}
}

func TestSetupNudgeOffersPhotoImportOnlyWithAI(t *testing.T) {
	prevAI, prev := aiProviderConfiguredForEmail, EmailServerInstance
	t.Cleanup(func() { aiProviderConfiguredForEmail, EmailServerInstance = prevAI, prev })
	provider := &bodyCaptureProvider{}
	server, err := NewEmailServer(provider, "noreply@example.com", "updates@example.com", realTemplatesRoot(t))
	require.NoError(t, err)

	for language, m := range map[string]struct{ photo, manual string }{
		"en":    {"let AI build it", "first items in a"},
		"es":    {"la IA lo", "primeros artículos"},
		"es-AR": {"la IA lo", "primeros productos"},
	} {
		for _, ai := range []bool{true, false} {
			aiProviderConfiguredForEmail = func() bool { return ai }
			require.NoError(t, server.SendSetupNudgeEmail([]string{"owner@bistro.example"}, "Alex", "menu", "https://app.example/dashboard", false, language))
			require.Equal(t, ai, strings.Contains(provider.body, m.photo), "%s ai=%v", language, ai)
			require.Contains(t, provider.body, m.manual, "%s ai=%v", language, ai)
			require.NotContains(t, provider.body, "5×", language)
		}
	}
}
