package workflowcontract

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestBrowserReleaseConfigsAdvertiseEverySupportedEngine(t *testing.T) {
	for _, config := range []string{"playwright.config.ts"} {
		source := readRepoFile(t, "frontend", config)
		for _, project := range []string{"chromium", "firefox", "webkit", "iphone-webkit"} {
			if !strings.Contains(source, `name: "`+project+`"`) {
				t.Errorf("%s: missing %s project", config, project)
			}
		}
		if !strings.Contains(source, "no-skipped-tests-reporter") {
			t.Errorf("%s: CI must fail when an advertised project skips a test", config)
		}
	}
}

// TestBrowserReleaseWorkflowsInstallEveryEngine: every `playwright test` of the
// public E2E workflow names its projects, and its job installs their browsers,
// so a new config project cannot start running without one.
func TestBrowserReleaseWorkflowsInstallEveryEngine(t *testing.T) {
	engines := map[string]string{
		"chromium": "chromium", "android-chrome": "chromium",
		"webkit": "webkit", "iphone-webkit": "webkit", "firefox": "firefox",
	}
	playwrightTest := regexp.MustCompile(`npx playwright test(?:[^\n]*\\\n)*[^\n]*`)
	project := regexp.MustCompile(`--project=(\S+)`)
	install := regexp.MustCompile(`npx playwright install --with-deps ([a-z ]+)\n`)

	wf := loadPublicWorkflow(t, "e2e.yml")
	specs := map[string]string{} // project -> the runs that name it
	for _, job := range []string{"journeys", "browsers"} {
		script := runScript(requirePublicJob(t, "e2e.yml", wf, job)) + "\n"
		installed := install.FindStringSubmatch(script)
		if installed == nil {
			t.Fatalf("e2e.yml %s must install its browsers with their system dependencies", job)
		}
		runs := playwrightTest.FindAllString(script, -1)
		if len(runs) == 0 {
			t.Fatalf("e2e.yml %s runs no playwright test", job)
		}
		for _, run := range runs {
			names := project.FindAllStringSubmatch(run, -1)
			if len(names) == 0 {
				t.Errorf("e2e.yml %s: %q must name its --project", job, run)
			}
			for _, name := range names {
				engine := engines[name[1]]
				if engine == "" || !slices.Contains(strings.Fields(installed[1]), engine) {
					t.Errorf("e2e.yml %s: %q runs project %s, whose browser is not installed", job, run, name[1])
				}
				specs[name[1]] += run + "\n"
			}
		}
	}

	// The Add buttons once ignored taps on phones while every desktop run passed.
	for _, name := range []string{"android-chrome", "iphone-webkit"} {
		if !strings.Contains(specs[name], "guest-phone-tap") {
			t.Errorf("e2e.yml must run guest-phone-tap on %s", name)
		}
	}
	// Safari and Firefox are supported browsers: whole visits run in them.
	for _, name := range []string{"chromium", "webkit", "iphone-webkit", "firefox"} {
		requireContainsAll(t, "e2e.yml specs on "+name, specs[name],
			"table-service-journey", "dashboard-menu-walk", "delivery-guest-happy-path", "guest-language")
	}
}

// TestE2EBrowsersRunBehindTheProductionEdge: WebKit refuses Secure cookies from
// http://localhost, so over plain http nobody could sign in there.
func TestE2EBrowsersRunBehindTheProductionEdge(t *testing.T) {
	wf := loadPublicWorkflow(t, "e2e.yml")
	browsers := requirePublicJob(t, "e2e.yml", wf, "browsers")
	if journeys := requirePublicJob(t, "e2e.yml", wf, "journeys"); browsers.If != journeys.If {
		t.Errorf("e2e.yml browsers.if = %q, want the label gate of journeys", browsers.If)
	}
	requireContainsAll(t, "e2e.yml browsers", runScript(browsers),
		"cp .github/e2e/ci.env.fixture .env",
		"PUBLIC_URL=https://localhost#",
		"APP_BASE_URL=https://localhost#",
		"ALLOWED_ORIGINS=https://localhost#",
		"bash scripts/ci/rotate-ci-secrets.sh .env",
		"node scripts/ci/stub-base-rpc.mjs",
		"bash scripts/ci/wait-for-stack.sh",
		`deploy/Caddyfile:/etc/caddy/Caddyfile:ro`,
		`deploy/payverge.caddy:/etc/caddy/payverge.caddy:ro`,
		"docker rm -f e2e-edge",
	)
	source := readRepoFile(t, ".github", "workflows", "e2e.yml")
	requireContainsAll(t, "e2e.yml", source,
		"PLAYWRIGHT_BASE_URL: https://localhost\n",
		"needs: [journeys, browsers, jest-open-handles]",
	)
	// The step reads the pinned image out of the deploy compose file.
	image := regexp.MustCompile(`(?m)^ *image: (caddy:[^ ]*)$`).FindAllString(readRepoFile(t, "deploy", "docker-compose.yml"), -1)
	if len(image) != 1 || !strings.Contains(image[0], "@sha256:") {
		t.Errorf("deploy/docker-compose.yml caddy images = %q, want one pinned image", image)
	}
}

func TestC10RunsInEveryReleaseBrowser(t *testing.T) {
	config := readRepoFile(t, "frontend", "playwright.config.ts")
	if !strings.Contains(config, `testMatch: "**/*.spec.ts"`) || !strings.Contains(config, `name: "mobile-chrome"`) {
		t.Fatal("every release browser project, including mobile-chrome, must execute the C10 browser contract")
	}
}

func TestC10DeclaresItsProductionJourneyTimeout(t *testing.T) {
	spec := readRepoFile(t, "frontend", "tests", "release", "c10-cross-stack-user-contracts.spec.ts")
	if !strings.Contains(spec, "test.describe.configure({ timeout: 300_000 })") {
		t.Fatal("C10 must declare its five-minute journey timeout in source; a local CLI override does not protect the release workflow")
	}
}

func TestCriticalReleaseSmokeCoversRTLAndPaymentProviderReturn(t *testing.T) {
	config := readRepoFile(t, "frontend", "playwright.config.ts")
	for _, project := range []string{"chromium", "firefox", "webkit", "iphone-webkit"} {
		projectMarker := `name: "` + project + `"`
		if !strings.Contains(config, projectMarker) {
			t.Fatalf("release config must execute critical journeys in %s", project)
		}
	}

	spec := readRepoFile(t, "frontend", "tests", "release", "critical-release-smoke.spec.ts")
	for _, required := range []string{
		`provider-handoff`,
		`/payment-plugins`,
		`/plugin-payment`,
		`sessionStorage.getItem("payverge_payment")`,
		`payment=cancelled`,
		`?lang=ar`,
		`toHaveAttribute("lang", "ar")`,
		`toHaveAttribute("dir", "rtl")`,
	} {
		if !strings.Contains(spec, required) {
			t.Errorf("critical release smoke missing browser contract %q", required)
		}
	}
}
