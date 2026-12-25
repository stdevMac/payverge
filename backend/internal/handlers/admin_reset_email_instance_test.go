package handlers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminResetPasswordEmailUsesInstanceIdentity(t *testing.T) {
	for _, k := range []string{"PRODUCT_NAME", "SUPPORT_EMAIL"} {
		t.Setenv(k, "")
	}
	link := "https://pos.example.com/reset-password?token=abc%2B1"

	_, htmlBody, textBody := adminResetPasswordEmail(link, "")
	require.Contains(t, htmlBody, "A Payverge administrator")
	require.Contains(t, htmlBody, "please contact your administrator.")
	require.Contains(t, textBody, link)
	require.Contains(t, textBody, "please contact your administrator.")
	for _, body := range []string{htmlBody, textBody} {
		require.NotContains(t, body, "payverge.io")
	}

	t.Setenv("PRODUCT_NAME", "Tavola <Pro>")
	t.Setenv("SUPPORT_EMAIL", "help@pos.example.com")
	_, htmlBody, textBody = adminResetPasswordEmail(link, "en")
	require.Contains(t, htmlBody, "A Tavola &lt;Pro&gt; administrator")
	require.Contains(t, htmlBody, `<a href="mailto:help@pos.example.com">help@pos.example.com</a>`)
	require.Contains(t, htmlBody, `href="https://pos.example.com/reset-password?token=abc%2B1"`)
	require.Contains(t, textBody, "A Tavola <Pro> administrator")
	require.Contains(t, textBody, "please contact help@pos.example.com.")
	require.False(t, strings.Contains(htmlBody, "<Pro>"), "product name must be HTML-escaped")
}

func TestAdminResetPasswordEmailFollowsAccountLanguage(t *testing.T) {
	t.Setenv("SUPPORT_EMAIL", "")
	t.Setenv("PRODUCT_NAME", "Tavola")
	link := "https://pos.example.com/reset-password?token=abc&lang=es"
	subject, htmlBody, textBody := adminResetPasswordEmail(link, "es")
	require.Equal(t, "Restablecer la contraseña", subject)
	for _, body := range []string{htmlBody, textBody} {
		require.Contains(t, body, "Un administrador de Tavola")
		require.Contains(t, body, "escribe a tu administrador.")
		require.NotContains(t, body, "password reset")
	}
	require.Contains(t, htmlBody, "token=abc&amp;lang=es")
	_, htmlBody, textBody = adminResetPasswordEmail(link, "es-AR")
	require.Contains(t, htmlBody, "Usá este enlace")
	require.Contains(t, textBody, "Abrí este enlace")
	subject, _, _ = adminResetPasswordEmail(link, "fr")
	require.Equal(t, "Reset Your Password", subject)
}
