package llm

// NOTE: config_test.go hosts pure unit tests for LoadModelConfig and fallbacks.
// Compose / .env.example parity for OPENROUTER_MODEL_* defaults lives in
// openrouter_model_defaults_parity_test.go so FIND-027 cannot regress via
// stale docker-compose defaults while Go defaults stay current.

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadModelConfigDefaults(t *testing.T) {
	t.Setenv("OPENROUTER_MODEL_CHAT", "")
	t.Setenv("OPENROUTER_MODEL_DIRECTOR", "")
	t.Setenv("OPENROUTER_CHAT_FALLBACKS", "")
	cfg := LoadModelConfig()
	if cfg.Chat != "google/gemini-3.5-flash-lite" {
		t.Fatalf("default chat model = %q, want google/gemini-3.5-flash-lite", cfg.Chat)
	}
	if cfg.Director != "google/gemini-3.5-flash-lite" {
		t.Fatalf("default director model = %q, want google/gemini-3.5-flash-lite", cfg.Director)
	}
	if cfg.Image != "google/gemini-2.5-flash-image" {
		t.Fatalf("default image model = %q", cfg.Image)
	}
	if cfg.ChatFallbacks != nil {
		t.Fatalf("expected nil fallbacks, got %v", cfg.ChatFallbacks)
	}
}

func TestLoadModelConfigOverrides(t *testing.T) {
	t.Setenv("OPENROUTER_MODEL_CHAT", "anthropic/claude-haiku-4.5")
	t.Setenv("OPENROUTER_CHAT_FALLBACKS", "google/gemini-2.0-flash-001, openai/gpt-4o-mini ")
	cfg := LoadModelConfig()
	if cfg.Chat != "anthropic/claude-haiku-4.5" {
		t.Fatalf("override chat model = %q", cfg.Chat)
	}
	want := []string{"google/gemini-2.0-flash-001", "openai/gpt-4o-mini"}
	if !reflect.DeepEqual(cfg.ChatFallbacks, want) {
		t.Fatalf("fallbacks = %v, want %v", cfg.ChatFallbacks, want)
	}
}

func TestLoadModelConfigGuardrailDefault(t *testing.T) {
	t.Setenv("OPENROUTER_MODEL_GUARDRAIL", "")
	t.Setenv("OPENROUTER_GUARDRAIL_FALLBACKS", "")
	cfg := LoadModelConfig()
	if cfg.Guardrail != "google/gemini-3.1-flash-lite" {
		t.Fatalf("default guardrail model = %q", cfg.Guardrail)
	}
	if cfg.GuardrailFallbacks != nil {
		t.Fatalf("expected nil guardrail fallbacks, got %v", cfg.GuardrailFallbacks)
	}
}

func TestLoadModelConfigGuardrailOverride(t *testing.T) {
	t.Setenv("OPENROUTER_MODEL_GUARDRAIL", "google/gemini-2.0-flash-lite-001")
	t.Setenv("OPENROUTER_GUARDRAIL_FALLBACKS", "openai/gpt-4o-mini")
	cfg := LoadModelConfig()
	if cfg.Guardrail != "google/gemini-2.0-flash-lite-001" {
		t.Fatalf("override guardrail model = %q", cfg.Guardrail)
	}
	want := []string{"openai/gpt-4o-mini"}
	if !reflect.DeepEqual(cfg.GuardrailFallbacks, want) {
		t.Fatalf("guardrail fallbacks = %v, want %v", cfg.GuardrailFallbacks, want)
	}
}

func TestFeatureTimeouts(t *testing.T) {
	want := map[string]time.Duration{
		"waiter":          20 * time.Second,
		"waiter_whatsapp": 20 * time.Second,
		"director":        35 * time.Second,
		"wizard":          3 * time.Minute,
		"extraction":      5 * time.Minute,
		"image":           60 * time.Second,
		"guardrail":       2 * time.Second,
		"ops_assistant":   30 * time.Second,
		"marketing":       30 * time.Second,
	}
	for feature, exp := range want {
		if got := FeatureTimeout(feature); got != exp {
			t.Fatalf("FeatureTimeout(%q) = %v, want %v", feature, got, exp)
		}
	}
	if got := FeatureTimeout("unknown"); got != DefaultFeatureTimeout {
		t.Fatalf("FeatureTimeout(unknown) = %v, want %v", got, DefaultFeatureTimeout)
	}
}

func TestDefaultModelsArePricedAndNotRetired(t *testing.T) {
	for _, key := range []string{"CHAT", "MENU", "IMAGE", "DIRECTOR", "GUARDRAIL"} {
		t.Setenv("OPENROUTER_MODEL_"+key, "")
	}
	cfg := LoadModelConfig()
	if err := ValidateConfiguredModelsPriced(cfg); err != nil {
		t.Fatalf("a default model without a price stops production startup: %v", err)
	}
	if w := RetiredModelWarnings(cfg); len(w) != 0 {
		t.Fatalf("defaults must not be retired models: %v", w)
	}
	for old, replacement := range retiredModels {
		if !ModelPriced(old) || !ModelPriced(replacement) {
			t.Errorf("%s and its replacement %s must both be priced", old, replacement)
		}
		if _, gone := retiredModels[replacement]; gone {
			t.Errorf("%s is replaced by %s, which is retired too", old, replacement)
		}
	}
}

func TestRetiredModelWarningsNameTheSettingAndKeepIt(t *testing.T) {
	t.Setenv("OPENROUTER_MODEL_CHAT", "google/gemini-2.5-flash")
	t.Setenv("OPENROUTER_MODEL_DIRECTOR", "anthropic/claude-haiku-4.5")
	cfg := LoadModelConfig()
	if cfg.Chat != "google/gemini-2.5-flash" {
		t.Fatalf("the owner's model was changed to %q", cfg.Chat)
	}
	w := RetiredModelWarnings(cfg)
	if len(w) != 1 || !strings.Contains(w[0], "OPENROUTER_MODEL_CHAT=google/gemini-2.5-flash ") ||
		!strings.Contains(w[0], "OPENROUTER_MODEL_CHAT="+DefaultTextModel) {
		t.Fatalf("warnings = %v", w)
	}
}

func TestRetiredModelWarningsCoverFallbackLists(t *testing.T) {
	for _, key := range []string{"CHAT", "MENU", "IMAGE", "DIRECTOR", "GUARDRAIL"} {
		t.Setenv("OPENROUTER_MODEL_"+key, "")
		setting := "OPENROUTER_" + key + "_FALLBACKS"
		t.Setenv(setting, "openai/gpt-5-mini, google/gemini-2.5-flash")
		w := RetiredModelWarnings(LoadModelConfig())
		if len(w) != 1 || !strings.Contains(w[0], setting+" lists google/gemini-2.5-flash,") ||
			strings.Contains(w[0], setting+"=") {
			t.Fatalf("%s: warnings = %v", setting, w)
		}
		t.Setenv(setting, "")
	}
}
