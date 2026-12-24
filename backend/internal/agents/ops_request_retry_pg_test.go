package agents

import (
	"context"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testperf"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PostgreSQL refuses invalid UTF-8 and enforces the real constraints; SQLite
// does neither. A long accented question must open a thread, fail and be retried.
func TestOpsAsk_LongAccentedQuestionAndRetry_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short (repo container-test convention)")
	}
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	require.NoError(t, database.BootstrapGenesisSchema(pg.DB))
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(nil) })

	business := createOpsV2Business(t, "retry-postgres")
	provider := &switchableProvider{fail: true}
	provider.answer = `{"answer":"I can explain the dashboard.","steps":[],"actions":[],"follow_ups":[]}`
	ai, err := services.NewAIService(provider, llm.ModelConfig{Director: "test-model"})
	require.NoError(t, err)
	svc := NewOpsAssistantService(ai, NewRegistry(), database.GetDBWrapper(), nil)
	req := OpsAskRequest{
		BusinessID:      business.ID,
		Message:         strings.Repeat("a", 79) + "ñandú: explain an ambiguous back-office concern.",
		Locale:          "en",
		ClientRequestID: "33333333-3333-4333-8333-333333333333",
	}

	_, err = svc.Ask(ctx, req)
	require.ErrorContains(t, err, "provider unavailable", "the thread insert must not be what fails")

	provider.fail = false
	result, err := svc.Ask(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("a", 79)+"ñ", result.Thread.Title)
}
