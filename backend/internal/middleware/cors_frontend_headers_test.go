package middleware

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const splitOriginFrontend = "https://app.example.com"

// Header names in the frontend are quoted, dashed, capitalised literals used as
// an object key ("X-Name": v), an index (headers["X-Name"]) or a *_HEADER const.
var frontendHeaderLiteral = regexp.MustCompile(
	"[\"'`]([A-Z][A-Za-z]*(?:-[A-Za-z]+)+)[\"'`]\\s*(?::|\\])|_HEADER\\s*=\\s*[\"'`]([^\"'`]+)[\"'`]")

// Headers that appear in browser code but are not request headers to the API.
var notAPIRequestHeaders = map[string]string{
	"Retry-After":   "read from responses, see corsExposeHeaders",
	"Cache-Control": "response header of a share-card image route",
	"User-Agent":    "server-side image fetch",
}

// frontendHeaderNames scans the frontend code that runs in a browser.
func frontendHeaderNames(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "frontend", "src")
	require.DirExists(t, root)
	found := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			// Route files and the proxy run on the Next.js server.
			if entry.Name() == "__tests__" || rel == "app" || rel == "lib/proxy" {
				return filepath.SkipDir
			}
			return nil
		}
		isSource := strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")
		if !isSource || strings.Contains(rel, ".test.") || rel == "middleware.ts" {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range frontendHeaderLiteral.FindAllStringSubmatch(string(source), -1) {
			name := match[1] + match[2]
			found[http.CanonicalHeaderKey(name)] = rel
		}
		return nil
	}))
	return found
}

func preflight(t *testing.T, method, path string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(CORS([]string{splitOriginFrontend}))
	req := httptest.NewRequest(http.MethodOptions, path, nil)
	req.Header.Set("Origin", splitOriginFrontend)
	req.Header.Set("Access-Control-Request-Method", method)
	req.Header.Set("Access-Control-Request-Headers", strings.ToLower(strings.Join(headers, ",")))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func headerList(value string) map[string]bool {
	names := map[string]bool{}
	for _, name := range strings.Split(value, ",") {
		names[http.CanonicalHeaderKey(strings.TrimSpace(name))] = true
	}
	return names
}

// assertPreflightAllows applies the browser's rule: every requested header must
// be listed by name ("*" does not count for credentialed requests).
func assertPreflightAllows(t *testing.T, method, path string, headers ...string) {
	t.Helper()
	w := preflight(t, method, path, headers...)
	require.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, splitOriginFrontend, w.Header().Get("Access-Control-Allow-Origin"))
	assert.Equal(t, "true", w.Header().Get("Access-Control-Allow-Credentials"))
	assert.Contains(t, w.Header().Get("Access-Control-Allow-Methods"), method)
	allowed := headerList(w.Header().Get("Access-Control-Allow-Headers"))
	for _, header := range headers {
		assert.True(t, allowed[http.CanonicalHeaderKey(header)], "%s %s: preflight refuses %s", method, path, header)
	}
}

func TestCORSAllowsEveryHeaderTheFrontendSends(t *testing.T) {
	sent := frontendHeaderNames(t)
	// A scan that stops matching must fail, not pass with nothing to check.
	for _, known := range []string{"Idempotency-Key", "X-Manager-Pin", "X-Ai-Waiter-Session", "X-Request-Id", "Content-Type"} {
		require.Contains(t, sent, known, "header scan no longer finds a header the frontend sends")
	}
	for header, file := range sent {
		if _, skip := notAPIRequestHeaders[header]; skip {
			continue
		}
		t.Run(header, func(t *testing.T) {
			t.Logf("sent by frontend/src/%s", file)
			assertPreflightAllows(t, http.MethodPost, "/api/v1/anything", header)
		})
	}
}

func TestCORSPreflightForGuestStaffAndOwnerCalls(t *testing.T) {
	for _, call := range []struct {
		name, method, path string
		headers            []string
	}{
		{"guest cashier request", http.MethodPost, "/api/v1/guest/bill/token/request-alternative-payment", []string{"Content-Type", "Idempotency-Key", "X-Request-Id"}},
		{"guest order", http.MethodPost, "/api/v1/guest/table/T1/order", []string{"Content-Type", "X-Request-Id"}},
		{"guest AI waiter", http.MethodPost, "/api/v1/ai-waiter/7/session", []string{"Content-Type", "X-AI-Waiter-Session"}},
		{"staff recorded payment", http.MethodPost, "/api/v1/inside/bills/7/alternative-payment", []string{"Authorization", "Content-Type", "Idempotency-Key", "X-Request-Id"}},
		{"staff item adjustment with PIN", http.MethodPatch, "/api/v1/inside/bills/7/items/1", []string{"Authorization", "Content-Type", "X-Manager-Pin"}},
		{"owner void", http.MethodPost, "/api/v1/inside/bills/7/void", []string{"Authorization", "Content-Type", "Idempotency-Key", "X-Manager-Pin"}},
		{"owner settings", http.MethodPut, "/api/v1/inside/businesses/7", []string{"Authorization", "Content-Type"}},
		{"owner delete", http.MethodDelete, "/api/v1/inside/businesses/7/tables/1", []string{"Authorization"}},
	} {
		t.Run(call.name, func(t *testing.T) {
			assertPreflightAllows(t, call.method, call.path, call.headers...)
		})
	}
}

func TestCORSExposesRetryAfterOnlyToAllowedOrigins(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(CORS([]string{splitOriginFrontend}))
	router.GET("/limited", func(c *gin.Context) {
		c.Header("Retry-After", "30")
		c.Status(http.StatusTooManyRequests)
	})
	get := func(origin string) http.Header {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Header()
	}
	assert.True(t, headerList(get(splitOriginFrontend).Get("Access-Control-Expose-Headers"))["Retry-After"])
	assert.Empty(t, get("https://evil.example").Get("Access-Control-Expose-Headers"))

	w := preflight(t, http.MethodPost, "/limited", "X-Not-Ours")
	assert.False(t, headerList(w.Header().Get("Access-Control-Allow-Headers"))["X-Not-Ours"])
}
