package services

import (
	"strings"
	"testing"
)

func TestBuildGenerationPrompt_IncludesOutputLanguage_ES(t *testing.T) {
	prompt := buildGenerationPrompt("es", "ARS", "CONVERSATION HISTORY...", map[string]string{
		"business_type": "Restaurante",
		"cuisine":       "Mexicana",
	})
	if !strings.Contains(prompt, "Español") {
		t.Fatalf("expected output-language requirement naming Español, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "All item names and descriptions MUST be written in Español") {
		t.Fatalf("expected requirements-block language line, got:\n%s", prompt)
	}
	lines := strings.Split(strings.TrimRight(prompt, "\n"), "\n")
	if !strings.Contains(lines[len(lines)-1], "Español") {
		t.Fatalf("expected final line to repeat output language, got last line: %q", lines[len(lines)-1])
	}
}

func TestBuildGenerationPrompt_DefaultsEnglish(t *testing.T) {
	prompt := buildGenerationPrompt("", "USD", "history", map[string]string{})
	if !strings.Contains(prompt, "English") {
		t.Fatalf("expected English default, got:\n%s", prompt)
	}
}

func TestBuildGenerationPrompt_AsksForPricesInTheVenueCurrency(t *testing.T) {
	for currency, decimals := range map[string]string{"ARS": "at most 2 decimal", "JPY": "at most 0 decimal"} {
		prompt := buildGenerationPrompt("en", currency, "history", map[string]string{})
		for _, want := range []string{"is an amount in " + currency, decimals, `"currency": "` + currency + `"`} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s prompt lacks %q", currency, want)
			}
		}
		for _, dollar := range []string{"$", "12.99", "4.00", "%!"} {
			if strings.Contains(prompt, dollar) {
				t.Errorf("%s prompt still contains %q", currency, dollar)
			}
		}
	}
}

// Dollar bands make the chat suggest dollar prices to every venue.
func TestWizardChatPrompts_HaveNoDollarAmounts(t *testing.T) {
	for _, language := range []string{"en", "es", "es-AR"} {
		if prompt := GetWizardPrompt(language); strings.Contains(prompt, "$") {
			t.Errorf("%s wizard prompt contains a dollar amount", language)
		}
	}
}
