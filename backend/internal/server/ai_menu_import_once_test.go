package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/middleware"
)

// Importing adds to the menu. When the answer is lost and the owner presses
// Import again, the same key must not add every dish a second time.
func TestImportExtractedMenu_RepeatingAKeyImportsOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupAIMenuImportTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.MenuImportReceipt{}))
	business := createBusinessHandlerTestBusiness(t, "0xOwnerOnce", "import-once")

	post := func(body, key string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("address", "0xOwnerOnce")
		c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}
		c.Request = httptest.NewRequest(http.MethodPost, "/import", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if key != "" {
			c.Request.Header.Set(middleware.IdempotencyHeaderName, key)
		}
		ImportExtractedMenu(c)
		var response map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		return w.Code, response
	}
	// Importing "Mains" again adds its dishes to the same category.
	dishCount := func() int {
		_, categories, err := database.GetMenuByBusinessID(business.ID)
		if err != nil {
			return 0
		}
		require.Len(t, categories, 1)
		return len(categories[0].Items)
	}

	// "gold_dust" is dropped, so this asks for a confirmation first. That answer
	// must not use up the key.
	const dishes = `"categories":[{"name":"Mains","items":[{"name":"Soup","price":9,"allergens":["gold_dust"]}]}]`
	status, response := post(`{`+dishes+`}`, "review-1")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, true, response["requires_confirmation"])
	require.Zero(t, dishCount())

	confirmed := `{"confirm_sanitization":true,` + dishes + `}`
	status, first := post(confirmed, "review-1")
	require.Equal(t, http.StatusOK, status, first)
	require.Equal(t, 1, dishCount())

	status, again := post(confirmed, "review-1")
	require.Equal(t, http.StatusOK, status, again)
	require.Equal(t, first, again)
	require.Equal(t, 1, dishCount())

	status, response = post(strings.Replace(confirmed, "Soup", "Stew", 1), "review-1")
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, ErrCodeMenuAlreadyImported, response["code"])
	require.Equal(t, 1, dishCount())

	status, _ = post(confirmed, strings.Repeat("k", database.MaxMenuImportKeyLen+1))
	require.Equal(t, http.StatusBadRequest, status)

	status, _ = post(confirmed, "")
	require.Equal(t, http.StatusOK, status, "a client without a key still imports")
	require.Equal(t, 2, dishCount())
}
