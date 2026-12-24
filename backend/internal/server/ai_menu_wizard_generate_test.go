package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type wizardGenerateProvider struct {
	last llm.GenerateRequest
	resp llm.Response
}

func (p *wizardGenerateProvider) Generate(_ context.Context, req llm.GenerateRequest) (*llm.Response, error) {
	p.last = req
	resp := p.resp
	return &resp, nil
}

func generateWizardMenu(t *testing.T, provider *wizardGenerateProvider) (*httptest.ResponseRecorder, uint) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupAIMenuImportTestDB(t)
	business := createBusinessHandlerTestBusiness(t, "0xOwnerGen", "wizard-generate")
	require.NoError(t, database.GetDB().Model(&database.Business{}).Where("id = ?", business.ID).
		Updates(map[string]any{"default_currency": "ARS", "display_currency": "USD"}).Error)
	session := &database.MenuWizardSession{BusinessID: business.ID, Status: database.WizardStatusCompleted}
	require.NoError(t, database.CreateWizardSession(session))
	SetMenuAIService(mustMenuAIService(t, provider))
	t.Cleanup(func() { SetMenuAIService(nil) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("address", "0xOwnerGen")
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "sessionId", Value: fmt.Sprint(session.ID)}}
	c.Request = httptest.NewRequest(http.MethodPost, "/wizard/generate", nil)
	GenerateMenuFromWizard(c)
	return w, session.ID
}

func TestGenerateMenuFromWizard_UsesVenueCurrency(t *testing.T) {
	provider := &wizardGenerateProvider{resp: llm.Response{
		Text: `{"currency":"$","categories":[{"name":"Platos","items":[{"name":"Milanesa","price":14500}]}]}`,
	}}
	w, sessionID := generateWizardMenu(t, provider)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	var body struct {
		Menu struct {
			Currency string `json:"currency"`
		} `json:"menu"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "ARS", body.Menu.Currency)
	stored, err := database.GetWizardSessionByID(sessionID)
	require.NoError(t, err)
	assert.Contains(t, stored.GeneratedMenu, `"currency":"ARS"`)
	assert.Contains(t, provider.last.Messages[0].Text, "is an amount in ARS")
	assert.GreaterOrEqual(t, provider.last.MaxTokens, 16384, "a 40-dish menu needs more than 4096 tokens")
}

func TestGenerateMenuFromWizard_CutMenuAsksForFewerDishes(t *testing.T) {
	provider := &wizardGenerateProvider{resp: llm.Response{
		Text: `{"currency":"ARS","categories":[{"name":"Platos","items":[{"name":"Mila`, FinishReason: "length",
	}}
	w, sessionID := generateWizardMenu(t, provider)
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"ai_menu_too_large"`)
	stored, err := database.GetWizardSessionByID(sessionID)
	require.NoError(t, err)
	assert.Empty(t, stored.GeneratedMenu, "nothing half-made is kept for import")
}
