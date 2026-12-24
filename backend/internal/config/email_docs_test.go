package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Resend recipe in docs/self-hosting/email.md, pasted into .env with real
// values, must start in production.
func TestDocumentedResendRecipePassesPreflight(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoRootEnvExample(t)), "docs", "self-hosting", "email.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(raw), "\n### Resend\n")
	if !ok {
		t.Fatal("email.md has no Resend section")
	}
	_, section, _ = strings.Cut(section, "```env\n")
	block, _, _ := strings.Cut(section, "```")
	env := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		if name, value, found := strings.Cut(line, "="); found {
			env[name] = value
		}
	}

	in := validProductionInputs()
	if env["RESEND_API_KEY"] == "" {
		in.EmailAPIKey = ""
	}
	if env["RESEND_WEBHOOK_SECRET"] == "" {
		in.EmailWebhookSecret = ""
	}
	in.FromEmail = env["FROM_EMAIL"]
	in.FromEmailUpdates = env["FROM_EMAIL_UPDATES"]
	in.EmailAllowedFromDomains = env["EMAIL_ALLOWED_FROM_DOMAINS"]
	in.EmailSPFDomain = env["EMAIL_SPF_DOMAIN"]
	in.EmailDKIMDomain = env["EMAIL_DKIM_DOMAIN"]
	in.EmailReturnPathDomain = env["EMAIL_RETURN_PATH_DOMAIN"]
	in.EmailDMARCPolicy = env["EMAIL_DMARC_POLICY"]
	report := ValidateProduction(in)
	for _, issue := range report.Issues() {
		t.Errorf("the documented recipe is refused: %+v", issue)
	}
}
