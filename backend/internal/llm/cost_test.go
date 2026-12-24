package llm

import (
	"math"
	"testing"
)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestEstimateCostKnownModel(t *testing.T) {
	got := EstimateCostUSD("google/gemini-2.5-flash", 1_000_000, 0, 200_000)
	if !approx(got, 0.80) {
		t.Fatalf("cost = %v, want 0.80", got)
	}
}

func TestEstimateCostCacheDiscount(t *testing.T) {
	got := EstimateCostUSD("google/gemini-2.5-flash", 1_000_000, 800_000, 0)
	if !approx(got, 0.12) {
		t.Fatalf("cost = %v, want 0.12", got)
	}
}

func TestEstimateCostUnknownModelIsZero(t *testing.T) {
	if got := EstimateCostUSD("totally/unknown-model", 1000, 0, 1000); got != 0 {
		t.Fatalf("unknown model cost = %v, want 0", got)
	}
}

func TestEstimateCostEnvOverride(t *testing.T) {
	// Registered before Setenv, so it reloads after the variable is restored.
	t.Cleanup(loadPriceOverrides)
	t.Setenv("OPENROUTER_PRICES", "totally/unknown-model=1.00/2.00")
	loadPriceOverrides()
	got := EstimateCostUSD("totally/unknown-model", 1_000_000, 0, 1_000_000)
	if !approx(got, 3.00) {
		t.Fatalf("override cost = %v, want 3.00", got)
	}
}

// One generated photo is about 1290 output tokens, billed near $0.039.
func TestImageOutputUsesImageRate(t *testing.T) {
	const model = "google/gemini-2.5-flash-image"
	if got := EstimateCostUSD(model, 0, 0, 1290); math.Abs(got-0.0387) > 1e-6 {
		t.Fatalf("image cost = %v, want 0.0387", got)
	}
	// The hold before each call must leave room for bulk generation under a
	// $5 daily cap (a dozen photos in flight).
	held := EstimateCostUSD(model, 0, 0, reservedOutputTokens(GenerateRequest{Model: model, Modalities: []string{"image", "text"}}))
	if held < 0.0387 || held > 0.10 {
		t.Fatalf("held per image = %v, want between the real cost and $0.10", held)
	}
	if got := reservedOutputTokens(GenerateRequest{}); got != DefaultConservativeMaxOutputTokens {
		t.Fatalf("text default = %d", got)
	}
}
