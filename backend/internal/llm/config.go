// Package llm config: per-call-site model IDs, fallback lists, and per-feature
// request timeouts, loaded from the environment. Defaults are
// Gemini models, addressed by their OpenRouter IDs.
//
// Model environment variables (all optional; defaults in parentheses):
//
// OPENROUTER_MODEL_CHAT       AI waiter + WhatsApp        (google/gemini-3.5-flash-lite)
// OPENROUTER_MODEL_MENU       extraction, wizard, menu-gen (google/gemini-3.5-flash-lite)
// OPENROUTER_MODEL_IMAGE      image generation            (google/gemini-2.5-flash-image)
// OPENROUTER_MODEL_DIRECTOR   director console loop        (google/gemini-3.5-flash-lite)
//
//	OPENROUTER_MODEL_GUARDRAIL  input classifier (Lane E)    (google/gemini-3.1-flash-lite)
//
// Fallback lists (comma-separated OpenRouter IDs, tried after the primary):
//
//	OPENROUTER_CHAT_FALLBACKS, OPENROUTER_MENU_FALLBACKS, OPENROUTER_IMAGE_FALLBACKS,
//	OPENROUTER_DIRECTOR_FALLBACKS, OPENROUTER_GUARDRAIL_FALLBACKS
//
// Per-feature timeouts: callers wrap their context with FeatureTimeout(feature)
// before calling Provider.Generate so latency budgets are consistent across the
// codebase. Feature keys match GenerateRequest.Feature / CallInfo.Feature.
package llm

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Default models, checked against OpenRouter's public model, endpoint and
// zero-retention (ZDR) lists on 2026-12-24. Every production feature is routed
// with provider.zdr=true (privacy.go), so a default must be on the ZDR list:
// https://openrouter.ai/api/v1/endpoints/zdr. It must also be in defaultPrices
// (cost.go), or production refuses to start.
//
// Announced end dates: DefaultImageModel 2027-03-15 (OpenRouter),
// DefaultGuardrailModel 2027-05-07 (Google).
const (
	DefaultTextModel      = "google/gemini-3.5-flash-lite"
	DefaultImageModel     = "google/gemini-2.5-flash-image"
	DefaultGuardrailModel = "google/gemini-3.1-flash-lite"
)

// retiredModels are former defaults that OpenRouter no longer serves, or not
// with zero retention, mapped to what replaced them.
var retiredModels = map[string]string{
	"google/gemini-2.0-flash-001":  DefaultTextModel,
	"google/gemini-2.5-flash":      DefaultTextModel,
	"google/gemini-2.5-flash-lite": DefaultGuardrailModel,
}

// RetiredModelWarnings names each configured model, primary or fallback, that
// OpenRouter can no longer route for us. The setting is the owner's, so it is reported and
// never changed.
func RetiredModelWarnings(cfg ModelConfig) []string {
	var out []string
	for _, m := range []struct{ key, model string }{
		{"OPENROUTER_MODEL_CHAT", cfg.Chat},
		{"OPENROUTER_MODEL_MENU", cfg.Menu},
		{"OPENROUTER_MODEL_IMAGE", cfg.Image},
		{"OPENROUTER_MODEL_DIRECTOR", cfg.Director},
		{"OPENROUTER_MODEL_GUARDRAIL", cfg.Guardrail},
	} {
		if replacement, ok := retiredModels[m.model]; ok {
			out = append(out, fmt.Sprintf("%s=%s is no longer available on OpenRouter with zero data retention, so its AI calls fail; remove the line from .env to use the default, or set %s=%s", m.key, m.model, m.key, replacement))
		}
	}
	for _, list := range []struct {
		key    string
		models []string
	}{
		{"OPENROUTER_CHAT_FALLBACKS", cfg.ChatFallbacks},
		{"OPENROUTER_MENU_FALLBACKS", cfg.MenuFallbacks},
		{"OPENROUTER_IMAGE_FALLBACKS", cfg.ImageFallbacks},
		{"OPENROUTER_DIRECTOR_FALLBACKS", cfg.DirectorFallbacks},
		{"OPENROUTER_GUARDRAIL_FALLBACKS", cfg.GuardrailFallbacks},
	} {
		for _, model := range list.models {
			if replacement, ok := retiredModels[model]; ok {
				out = append(out, fmt.Sprintf("%s lists %s, which is no longer available on OpenRouter with zero data retention, so it cannot step in when the main model fails; remove it from the list, or put %s in its place", list.key, model, replacement))
			}
		}
	}
	return out
}

// ModelConfig holds the per-call-site model IDs and optional fallback lists,
// loaded from environment variables. Defaults are Gemini models,
// addressed by their OpenRouter IDs.
type ModelConfig struct {
	Chat      string // AI waiter + WhatsApp
	Menu      string // extraction, wizard, menu-gen
	Image     string // image generation
	Director  string // director console loop
	Guardrail string // input classifier (Lane E)

	ChatFallbacks      []string
	MenuFallbacks      []string
	ImageFallbacks     []string
	DirectorFallbacks  []string
	GuardrailFallbacks []string
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envList(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// LoadModelConfig reads model IDs and fallbacks from the environment.
func LoadModelConfig() ModelConfig {
	return ModelConfig{
		Chat:      envOr("OPENROUTER_MODEL_CHAT", DefaultTextModel),
		Menu:      envOr("OPENROUTER_MODEL_MENU", DefaultTextModel),
		Image:     envOr("OPENROUTER_MODEL_IMAGE", DefaultImageModel),
		Director:  envOr("OPENROUTER_MODEL_DIRECTOR", DefaultTextModel),
		Guardrail: envOr("OPENROUTER_MODEL_GUARDRAIL", DefaultGuardrailModel),

		ChatFallbacks:      envList("OPENROUTER_CHAT_FALLBACKS"),
		MenuFallbacks:      envList("OPENROUTER_MENU_FALLBACKS"),
		ImageFallbacks:     envList("OPENROUTER_IMAGE_FALLBACKS"),
		DirectorFallbacks:  envList("OPENROUTER_DIRECTOR_FALLBACKS"),
		GuardrailFallbacks: envList("OPENROUTER_GUARDRAIL_FALLBACKS"),
	}
}

// DefaultFeatureTimeout bounds any feature not explicitly listed in featureTimeouts.
const DefaultFeatureTimeout = 60 * time.Second

// featureTimeouts is the per-feature context ceiling caller lanes apply via
// context.WithTimeout(ctx, FeatureTimeout(feature)). Keys match
// GenerateRequest.Feature. Guardrail (2s) is the outer ceiling; Lane E's
// classifier also applies its own internal 2s ctx timeout (Contract C2).
var featureTimeouts = map[string]time.Duration{
	"waiter":          20 * time.Second,
	"waiter_whatsapp": 20 * time.Second,
	"director":        35 * time.Second,
	"wizard":          3 * time.Minute, // a whole menu is up to 16k output tokens
	"extraction":      5 * time.Minute, // a dense multi-page menu; same as the job limit
	"image":           60 * time.Second,
	"guardrail":       2 * time.Second,
	"ops_assistant":   30 * time.Second,
	"marketing":       30 * time.Second,
}

// FeatureTimeout returns the request timeout for a feature, or
// DefaultFeatureTimeout for unknown features.
func FeatureTimeout(feature string) time.Duration {
	if d, ok := featureTimeouts[feature]; ok {
		return d
	}
	return DefaultFeatureTimeout
}

// ProviderDeadline bounds one provider request whose caller set no deadline of
// its own. It never goes below DefaultFeatureTimeout, so slow self-hosted
// models keep the time they had.
func ProviderDeadline(feature string) time.Duration {
	return max(FeatureTimeout(feature), DefaultFeatureTimeout)
}
