package agents

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"
	"github.com/stdevmac/payverge/backend/internal/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type switchableProvider struct {
	assistantCapturingProvider
	fail bool
}

func (p *switchableProvider) Generate(ctx context.Context, req llm.GenerateRequest) (*llm.Response, error) {
	if p.fail {
		return nil, errors.New("provider unavailable")
	}
	return p.assistantCapturingProvider.Generate(ctx, req)
}

func TestOpsAsk_FailedRequestCanBeRetriedWithSameID(t *testing.T) {
	setupOpsServiceTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
	business := createOpsV2Business(t, "retry-same-id")
	provider := &switchableProvider{fail: true}
	provider.answer = `{"answer":"I can explain the dashboard.","steps":[],"actions":[],"follow_ups":[]}`
	ai, err := services.NewAIService(provider, llm.ModelConfig{Director: "test-model"})
	require.NoError(t, err)
	svc := NewOpsAssistantService(ai, NewRegistry(), database.GetDBWrapper(), nil)
	req := OpsAskRequest{
		BusinessID: business.ID, Viewer: database.OpsAssistantViewer{Owner: true},
		Message:         "Explain an ambiguous back-office concern.",
		Locale:          "en",
		ClientRequestID: "11111111-1111-4111-8111-111111111111",
	}

	_, err = svc.Ask(context.Background(), req)
	require.Error(t, err)

	provider.fail = false
	result, err := svc.Ask(context.Background(), req)
	require.NoError(t, err, "a retry of a failed request must run, not conflict")
	assert.Contains(t, result.Response.Answer, "dashboard")

	var threads, questions int64
	require.NoError(t, database.GetDB().Model(&database.OpsAssistantThread{}).Count(&threads).Error)
	require.NoError(t, database.GetDB().Model(&database.OpsAssistantMessage{}).
		Where("role = ?", database.OpsAssistantRoleUser).Count(&questions).Error)
	assert.EqualValues(t, 1, threads, "the retry continues the same thread")
	assert.EqualValues(t, 1, questions, "the retry does not store the question twice")
}

func TestOpsAsk_ScopeRecoveryCompletesTheRequest(t *testing.T) {
	setupOpsServiceTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
	business := createOpsV2Business(t, "scope-complete")
	svc := NewOpsAssistantService(nil, NewRegistry(), database.GetDBWrapper(), nil).
		WithClassifier(blockingOffTopicClassifier{})

	_, err := svc.Ask(context.Background(), OpsAskRequest{
		BusinessID: business.ID, Viewer: database.OpsAssistantViewer{Owner: true},
		Message:         "Who won the 1998 world cup?",
		Locale:          "en",
		ClientRequestID: "22222222-2222-4222-8222-222222222222",
	})
	require.NoError(t, err)

	var row database.OpsAssistantRequest
	require.NoError(t, database.GetDB().First(&row).Error)
	assert.Equal(t, "completed", row.Status)
}

func TestTruncateTitle_CutsOnRuneBoundary(t *testing.T) {
	msg := strings.Repeat("a", 79) + "ñandú y más texto"
	got := truncateTitle(msg, "Cafe")
	assert.True(t, utf8.ValidString(got))
	assert.Equal(t, strings.Repeat("a", 79)+"ñ", got)
	assert.Equal(t, "¿Cómo cierro la caja?", truncateTitle(" ¿Cómo cierro la caja? ", "Cafe"))
	assert.Equal(t, "Cafe help", truncateTitle("  ", "Cafe"))
}

// supportThenFailProvider asks for a support escalation, then fails every turn.
type supportThenFailProvider struct{ calls int }

func (p *supportThenFailProvider) Generate(context.Context, llm.GenerateRequest) (*llm.Response, error) {
	p.calls++
	if p.calls == 1 {
		return &llm.Response{ToolCalls: []llm.ToolCall{{
			ID: "c1", Name: supportEscalationToolName, Args: map[string]any{"issue": "printer down"},
		}}}, nil
	}
	return nil, context.DeadlineExceeded
}

type countingSupportTool struct {
	runs      int
	emailSent bool
}

func (*countingSupportTool) Name() string             { return supportEscalationToolName }
func (*countingSupportTool) HumanLabel(string) string { return "Escalating support" }
func (*countingSupportTool) Description() string      { return "test" }
func (*countingSupportTool) Schema() *llm.JSONSchema {
	return &llm.JSONSchema{Type: llm.TypeObject}
}
func (tool *countingSupportTool) Run(context.Context, map[string]any, ToolEnv) (ToolResult, error) {
	tool.runs++
	return ToolResult{Summary: "sent", Data: map[string]any{"ok": true, "email_sent": tool.emailSent}}, nil
}

type toolEscalationCounter struct{ raised int }

func (c *toolEscalationCounter) Escalate(ev EscalationEvent) {
	if ev.Reason == "tool" {
		c.raised++
	}
}

// The model call after the support email times out. The request must complete,
// so pressing Retry replays the answer instead of contacting support twice.
func TestOpsAsk_SupportRequestIsNotSentAgainOnRetry(t *testing.T) {
	for _, tc := range []struct {
		name, locale, want    string
		emailSent, escalation bool
	}{
		{"emailed", "en", "support request was sent", true, false},
		{"recorded without email", "es", "ya se ha enviado", false, true},
		{"emailed and recorded", "es-AR", "ya se envió", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupOpsServiceTestDB(t)
			require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
			business := createOpsV2Business(t, "support-once")
			provider := &supportThenFailProvider{}
			ai, err := services.NewAIService(provider, llm.ModelConfig{Director: "test-model"})
			require.NoError(t, err)
			tool := &countingSupportTool{emailSent: tc.emailSent}
			registry := NewRegistry()
			registry.Register(tool)
			svc := NewOpsAssistantService(ai, registry, database.GetDBWrapper(), nil)
			escalations := &toolEscalationCounter{}
			if tc.escalation {
				svc.WithEscalator(escalations)
			}
			req := OpsAskRequest{
				BusinessID: business.ID, Viewer: database.OpsAssistantViewer{Owner: true},
				Message:         "Explain an ambiguous back-office concern.",
				Locale:          tc.locale,
				ClientRequestID: "44444444-4444-4444-8444-444444444444",
			}

			first, err := svc.Ask(context.Background(), req)
			require.NoError(t, err)
			assert.Contains(t, first.Response.Answer, tc.want)

			again, err := svc.Ask(context.Background(), req)
			require.NoError(t, err)
			assert.Equal(t, first.AssistantMessage.ID, again.AssistantMessage.ID, "the retry replays the stored answer")
			assert.Equal(t, 1, tool.runs)
			if tc.escalation {
				assert.Equal(t, 1, escalations.raised)
			}
		})
	}
}

// Nothing reached support, so the request must stay retryable.
func TestOpsAsk_UndeliveredSupportRequestStaysRetryable(t *testing.T) {
	setupOpsServiceTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
	business := createOpsV2Business(t, "support-undelivered")
	ai, err := services.NewAIService(&supportThenFailProvider{}, llm.ModelConfig{Director: "test-model"})
	require.NoError(t, err)
	registry := NewRegistry()
	registry.Register(&countingSupportTool{})
	svc := NewOpsAssistantService(ai, registry, database.GetDBWrapper(), nil)

	_, err = svc.Ask(context.Background(), OpsAskRequest{
		BusinessID: business.ID, Viewer: database.OpsAssistantViewer{Owner: true},
		Message:         "Explain an ambiguous back-office concern.",
		Locale:          "en",
		ClientRequestID: "55555555-5555-4555-8555-555555555555",
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	var row database.OpsAssistantRequest
	require.NoError(t, database.GetDB().First(&row).Error)
	assert.Equal(t, "failed", row.Status)
}
