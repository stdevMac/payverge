package llm

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// FIND-027 regression: docker-compose / .env.example once defaulted chat+director
// to google/gemini-2.0-flash-001 (OpenRouter 404) while LoadModelConfig already
// defaulted to a newer model. Keep the three sources of truth aligned.
func TestOpenRouterModelDefaults_ComposeAndEnvExampleMatchLoadModelConfig(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))

	// Authoritative Go defaults (empty env).
	for _, key := range []string{
		"OPENROUTER_MODEL_CHAT",
		"OPENROUTER_MODEL_MENU",
		"OPENROUTER_MODEL_DIRECTOR",
		"OPENROUTER_MODEL_IMAGE",
		"OPENROUTER_MODEL_GUARDRAIL",
	} {
		t.Setenv(key, "")
	}
	cfg := LoadModelConfig()

	want := map[string]string{
		"OPENROUTER_MODEL_CHAT":      cfg.Chat,
		"OPENROUTER_MODEL_MENU":      cfg.Menu,
		"OPENROUTER_MODEL_DIRECTOR":  cfg.Director,
		"OPENROUTER_MODEL_IMAGE":     cfg.Image,
		"OPENROUTER_MODEL_GUARDRAIL": cfg.Guardrail,
	}

	// docker-compose default form: OPENROUTER_MODEL_CHAT=${OPENROUTER_MODEL_CHAT:-google/...}
	composeDefault := regexp.MustCompile(
		`OPENROUTER_MODEL_(CHAT|MENU|DIRECTOR|IMAGE|GUARDRAIL)=\$\{OPENROUTER_MODEL_(?:CHAT|MENU|DIRECTOR|IMAGE|GUARDRAIL):-([^}]+)\}`,
	)
	// .env.example form: OPENROUTER_MODEL_CHAT=google/...
	envExampleLine := regexp.MustCompile(
		`(?m)^OPENROUTER_MODEL_(CHAT|MENU|DIRECTOR|IMAGE|GUARDRAIL)=(\S+)\s*$`,
	)

	raw, err := os.ReadFile(filepath.Join(repoRoot, "docker-compose.yml"))
	require.NoError(t, err)
	foundCompose := map[string]string{}
	for _, m := range composeDefault.FindAllStringSubmatch(string(raw), -1) {
		foundCompose["OPENROUTER_MODEL_"+m[1]] = m[2]
	}
	require.Equal(t, want, foundCompose, "docker-compose.yml")

	// The deploy files outlive a rollback: an older backend that got a newer
	// model name from them had no price for it and refused to start. They pass
	// an empty value on, and each backend uses its own default.
	for _, rel := range deployFilesWithModels(t, repoRoot) {
		raw, err := os.ReadFile(filepath.Join(repoRoot, rel))
		require.NoError(t, err)
		require.Emptyf(t, composeDefault.FindAllString(string(raw), -1), "%s must not name a default model", rel)
		for key := range want {
			require.Containsf(t, string(raw), key+"=${"+key+":-}", "%s must pass %s on", rel, key)
		}
	}

	envPath := filepath.Join(repoRoot, ".env.example")
	envRaw, err := os.ReadFile(envPath)
	require.NoError(t, err, envPath)
	foundEnv := map[string]string{}
	for _, m := range envExampleLine.FindAllStringSubmatch(string(envRaw), -1) {
		foundEnv["OPENROUTER_MODEL_"+m[1]] = m[2]
	}
	for key, wantModel := range want {
		got, ok := foundEnv[key]
		require.Truef(t, ok, ".env.example missing %s", key)
		require.Equalf(t, wantModel, got, ".env.example %s", key)
	}

	// deploy/.env.example shows the defaults commented out; they must be the
	// same, since uncommenting a line is how an owner starts to change it.
	deployExample := regexp.MustCompile(`(?m)^# ?OPENROUTER_MODEL_(CHAT|MENU|DIRECTOR|IMAGE|GUARDRAIL)=(\S+)\s*$`)
	deployRaw, err := os.ReadFile(filepath.Join(repoRoot, "deploy", ".env.example"))
	require.NoError(t, err)
	foundDeploy := map[string]string{}
	for _, m := range deployExample.FindAllStringSubmatch(string(deployRaw), -1) {
		foundDeploy["OPENROUTER_MODEL_"+m[1]] = m[2]
	}
	require.Equal(t, want, foundDeploy, "deploy/.env.example")
}

// deployFilesWithModels returns the deployment compose files that pass the
// OpenRouter models on, so a new one is held to the same rule automatically.
func deployFilesWithModels(t *testing.T, repoRoot string) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"deploy/*.yml", "deploy/*/*.yml", "deploy/*.yaml", "deploy/*/*.yaml"} {
		matches, err := filepath.Glob(filepath.Join(repoRoot, pattern))
		require.NoError(t, err)
		for _, match := range matches {
			raw, err := os.ReadFile(match)
			require.NoError(t, err, match)
			if !strings.Contains(string(raw), "OPENROUTER_MODEL_") {
				continue
			}
			rel, err := filepath.Rel(repoRoot, match)
			require.NoError(t, err)
			files = append(files, rel)
		}
	}
	require.Contains(t, files, filepath.Join("deploy", "docker-compose.yml"))
	return files
}
