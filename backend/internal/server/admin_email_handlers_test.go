package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
)

func TestSendOperationalUpdate_ReturnsServiceUnavailableWhenEmailServerDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	body, err := json.Marshal(map[string]any{
		"recipients":   []string{"ops@example.com"},
		"update_title": "Maintenance",
		"update_intro": "Heads up",
		"update_body":  "We will be down briefly",
	})
	require.NoError(t, err)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	SendOperationalUpdate(c)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "Email service not available")
}

func TestSendPlatformUpdate_ReturnsServiceUnavailableWhenEmailServerDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	originalEmailServer := emails.EmailServerInstance
	emails.EmailServerInstance = nil
	defer func() { emails.EmailServerInstance = originalEmailServer }()

	body, err := json.Marshal(map[string]any{
		"recipients":   []string{"ops@example.com"},
		"update_title": "New Feature",
		"update_intro": "Released",
		"update_body":  "Feature details",
	})
	require.NoError(t, err)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	SendPlatformUpdate(c)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "Email service not available")
}

// The unsubscribe link of a platform update must stop the next one, and the page
// must learn that the default "log" provider delivers nothing.
func TestSendPlatformUpdate_HonoursUnsubscribeAndReportsEmailOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("UNSUBSCRIBE_TOKEN_SECRET", "optout-test-secret")
	t.Setenv("EMAIL_PROVIDER", config.EmailProviderLog)
	db := setupOptoutTestDB(t)
	require.NoError(t, db.AutoMigrate(&database.Business{}))
	original := emails.EmailServerInstance
	t.Cleanup(func() { emails.EmailServerInstance = original })
	_, err := emails.NewEmailServer(emails.NewLogProvider(logrus.New()), "noreply@example.org", "updates@example.org",
		filepath.Join("..", "..", "email", "templates"))
	require.NoError(t, err)

	router := gin.New()
	router.POST("/platform", SendPlatformUpdate)
	router.POST("/operational", SendOperationalUpdate)
	router.POST("/unsubscribe", UnsubscribeMarketingEmail)
	router.POST("/resubscribe", ResubscribeMarketingEmail)
	post := func(path string) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]any{
			"recipients": []string{"venue@example.com"}, "update_title": "T", "update_intro": "I", "update_body": "B",
		})
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var out map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}

	before := post("/platform")
	assert.EqualValues(t, 1, before["success_count"])
	assert.EqualValues(t, 0, before["skipped_count"])
	assert.Equal(t, false, before["email_enabled"])

	// The venue's address belongs to no account.
	token, ok := emails.SignUnsubscribeToken("venue@example.com")
	require.True(t, ok)
	post("/unsubscribe?token=" + token)

	after := post("/platform")
	assert.EqualValues(t, 0, after["success_count"])
	assert.EqualValues(t, 1, after["skipped_count"])
	operational := post("/operational")
	assert.EqualValues(t, 1, operational["success_count"], "service notices are not marketing")
	assert.Equal(t, false, operational["email_enabled"])

	post("/resubscribe?token=" + token)
	assert.EqualValues(t, 1, post("/platform")["success_count"], "subscribing again brings platform updates back")
}
