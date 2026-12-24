package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// envExampleAllowlist is the only os.Getenv / os.LookupEnv literals excused
// from the repo-root .env.example. Each one is test, perf, or CI tooling,
// not a knob of a running server.
var envExampleAllowlist = map[string]struct{}{
	// Postgres DSN for backend/perf/seed (and the showcase-seed compose
	// profile, which builds the URL itself). The server uses DB_*.
	"DATABASE_URL": {},
	// Integration tests and the perf harness. cmd/app never reads these.
	"TEST_DATABASE_URL":     {},
	"TESTPERF_DATABASE_URL": {},
	// backend/cmd/email-synthetic deliverability probe, not the server.
	// The server takes --templates-dir instead of EMAIL_TEMPLATES_DIR.
	"EMAIL_SYNTHETIC_MODE":      {},
	"EMAIL_SYNTHETIC_RECIPIENT": {},
	"EMAIL_TEMPLATES_DIR":       {},
}

// directEnvReadRE matches a string literal passed directly to os.Getenv or
// os.LookupEnv. Indirect reads (os.Getenv(key), intEnv("X", n)) are out of
// scope: the call site does not pass the literal to os.Getenv.
var directEnvReadRE = regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\(\s*"([A-Z][A-Z0-9_]*)"\s*\)`)

func TestEnvExampleCoversDirectOSGetenv(t *testing.T) {
	envPath := repoRootEnvExample(t)
	envText, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	found := scanDirectEnvReads(t, filepath.Join(filepath.Dir(envPath), "backend"))

	var missing []string
	for key, srcs := range found {
		if _, ok := envExampleAllowlist[key]; ok {
			continue
		}
		if !envExampleMentions(string(envText), key) {
			missing = append(missing, fmt.Sprintf("%s (read in %s)", key, strings.Join(srcs, ", ")))
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf(".env.example is missing operator env keys:\n%s", strings.Join(missing, "\n"))
	}

	var stale []string
	for key := range envExampleAllowlist {
		if _, ok := found[key]; !ok {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Fatalf("env example allowlist has keys no non-test backend file reads: %s", strings.Join(stale, ", "))
	}
}

// envExampleNotInCompose lists the settings in .env.example that the root
// docker-compose.yml deliberately does not read. The template must say so next
// to each of them.
var envExampleNotInCompose = map[string]string{
	"PORT":                               "the container always listens on 8080",
	"DATA_DIR":                           "the container uses /app/data",
	"EMAIL_HEALTHCHECK_TO":               "read by backend/cmd/email-smoke",
	"PAYPAL_SANDBOX_CLIENT_ID":           "sandbox tests",
	"PAYPAL_SANDBOX_CLIENT_SECRET":       "sandbox tests",
	"PAYPAL_SANDBOX_WEBHOOK_ID":          "sandbox tests",
	"MERCADOPAGO_SANDBOX_ACCESS_TOKEN":   "sandbox tests",
	"MERCADOPAGO_SANDBOX_PUBLIC_KEY":     "sandbox tests",
	"MERCADOPAGO_SANDBOX_CURRENCY":       "sandbox tests",
	"MERCADOPAGO_SANDBOX_WEBHOOK_SECRET": "sandbox tests",
	"PAYVERGE_PUBLIC_WEBHOOK_BASE_URL":   "sandbox tests",
	"BACKUP_DIR":                         "backup scripts",
	"RETENTION_DAYS":                     "backup scripts",
	"REQUIRE_OFFSITE_BACKUP":             "backup scripts",
	"S3_BACKUP_BUCKET":                   "backup scripts",
	"S3_BACKUP_PREFIX":                   "backup scripts",
	"S3_BACKUP_ENDPOINT":                 "backup scripts",
	"BACKUP_AWS_ACCESS_KEY_ID":           "backup scripts",
	"BACKUP_AWS_SECRET_ACCESS_KEY":       "backup scripts",
	"BACKUP_AWS_REGION":                  "backup scripts",
}

// envExampleSettingRE matches a setting line, commented out or not.
var envExampleSettingRE = regexp.MustCompile(`(?m)^(?:# ?)?([A-Z][A-Z0-9_]*)=`)

// TestEnvExampleSettingsReachCompose: compose passes on only the variables it
// names, so a setting in the template that docker-compose.yml never reads would
// be ignored without a word.
func TestEnvExampleSettingsReachCompose(t *testing.T) {
	envPath := repoRootEnvExample(t)
	envText, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	compose, err := os.ReadFile(filepath.Join(filepath.Dir(envPath), "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{"SENTRY_AUTH_TOKEN": true} // a build secret, not an interpolation
	for _, m := range regexp.MustCompile(`\$\{([A-Z][A-Z0-9_]*)`).FindAllSubmatch(compose, -1) {
		read[string(m[1])] = true
	}
	seen := map[string]bool{}
	for _, m := range envExampleSettingRE.FindAllSubmatch(envText, -1) {
		key := string(m[1])
		seen[key] = true
		_, excepted := envExampleNotInCompose[key]
		switch {
		case !read[key] && !excepted:
			t.Errorf(".env.example sets %s, but docker-compose.yml never reads it", key)
		case read[key] && excepted:
			t.Errorf("%s is read by docker-compose.yml; drop it from envExampleNotInCompose", key)
		}
	}
	for key := range envExampleNotInCompose {
		if !seen[key] {
			t.Errorf("%s is no longer in .env.example; drop it from envExampleNotInCompose", key)
		}
	}
}

// repoRootEnvExample walks up from the test working directory until it finds
// the monorepo-root .env.example. backend/.env.example is a stub that points
// at that file, so a directory counts only when it also contains backend/go.mod.
func repoRootEnvExample(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		candidate := filepath.Join(dir, ".env.example")
		if _, err := os.Stat(candidate); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "backend", "go.mod")); err == nil {
				return candidate
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repo-root .env.example not found")
		}
		dir = parent
	}
}

func scanDirectEnvReads(t *testing.T, backend string) map[string][]string {
	t.Helper()
	found := map[string][]string{}
	err := filepath.WalkDir(backend, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "vendor", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(backend, path)
		if err != nil {
			return err
		}
		for _, m := range directEnvReadRE.FindAllSubmatch(body, -1) {
			key := string(m[1])
			found[key] = append(found[key], rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("scan found no os.Getenv/os.LookupEnv literals under backend/")
	}
	for key, srcs := range found {
		sort.Strings(srcs)
		found[key] = uniqueStrings(srcs)
	}
	return found
}

func envExampleMentions(text, key string) bool {
	return regexp.MustCompile(`(?:^|[^A-Za-z0-9_])` + regexp.QuoteMeta(key) + `(?:[^A-Za-z0-9_]|$)`).MatchString(text)
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return in
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}
