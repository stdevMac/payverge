package services

import (
	"context"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/director_tools"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Amounts are stored in the venue's default currency, so every Director text
// must name that currency: a "$" on a euro venue is a wrong statement (#870).
func TestDirectorTexts_NameTheVenueCurrency(t *testing.T) {
	db := newActionTestDB(t)
	biz := seedActionTestBiz(t, db, "Euro")
	require.NoError(t, db.GetGorm().Model(&database.Business{}).Where("id = ?", biz.ID).
		Updates(map[string]any{"default_currency": "EUR", "display_currency": "USD"}).Error)
	require.NoError(t, db.GetGorm().Create(&database.Menu{BusinessID: biz.ID, IsActive: true, Version: 1,
		Categories: `[{"id":"c","name":"Mains","items":[{"id":"l","name":"Lasagna","price":14,"cogs":9.8,"is_available":true}]}]`}).Error)

	svc := &DirectorConsoleService{db: db}
	snap := svc.collectMenuPerformance(context.Background(), biz.ID, "en", 0)
	for _, locale := range []string{"en", "es"} {
		texts := []string{snap.operatorProse(locale)}
		for _, question := range []string{
			"Which dish has the thinnest margin?",
			"What are my slow movers?",
			"What sells best?",
			"Show me the new margin before anything goes live",
		} {
			texts = append(texts, directorProseBlob(svc.buildMenuPerformanceResponse(biz.ID, locale, question, snap)))
		}
		payload := &directorContext{}
		payload.Business.Currency = "EUR"
		payload.Metrics.WeeklyRevenue = 3120
		texts = append(texts, directorProseBlob(svc.buildFallbackResponse(biz.ID, locale, payload)))
		for _, text := range texts {
			assert.NotContains(t, text, "$", locale)
			assert.Contains(t, text, "EUR ", locale)
		}
	}

	env := director_tools.ToolEnv{BusinessID: biz.ID, ThreadID: 1, DB: db, Currency: "EUR"}
	for _, run := range []struct {
		tool director_tools.Tool
		args map[string]any
	}{
		{&director_tools.PreviewMarginChangeTool{}, map[string]any{"item_name": "Lasagna"}},
		{&director_tools.ProposePriceChangeTool{}, map[string]any{"item_name": "Lasagna", "value": 10.0}},
	} {
		res, err := run.tool.Run(context.Background(), run.args, env)
		require.NoError(t, err, run.tool.Name())
		assert.NotContains(t, res.Summary, "$", run.tool.Name())
		assert.Contains(t, res.Summary, "EUR ", run.tool.Name())
	}
}

// The check that decides whether the model already gave the new margin must
// recognise the amount in any currency, or a good answer gets replaced.
func TestDirectorHasNewMarginDollars_AnyCurrency(t *testing.T) {
	for _, mark := range []string{"$", "€", "EUR ", "C$", "ARS ", "€ "} {
		resp := DirectorStructuredResponse{
			Summary: strings.ReplaceAll("Lasagna: current margin #4.20, new margin #5.70, food cost 63%.", "#", mark),
		}
		assert.True(t, directorHasNewMarginDollars(resp, "show me the new margin"), mark)
	}
	resp := DirectorStructuredResponse{Summary: "Current margin 30, new margin 40, food cost 63%."}
	assert.False(t, directorHasNewMarginDollars(resp, "show me the new margin"))
}
