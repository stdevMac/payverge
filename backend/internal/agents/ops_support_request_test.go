package agents

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/assistantcontract"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// supportScriptProvider optionally files a support request, then answers.
type supportScriptProvider struct {
	callTool bool
	answer   string
	calls    int
}

func (p *supportScriptProvider) Generate(context.Context, llm.GenerateRequest) (*llm.Response, error) {
	p.calls++
	if p.callTool && p.calls == 1 {
		return &llm.Response{ToolCalls: []llm.ToolCall{{
			ID: "c1", Name: supportEscalationToolName, Args: map[string]any{"issue": "printer down"},
		}}}, nil
	}
	return &llm.Response{Text: p.answer}, nil
}

func supportService(t *testing.T, p llm.Provider) (*OpsAssistantService, *countingSupportTool, *database.Business) {
	t.Helper()
	setupOpsServiceTestDB(t)
	business := createOpsV2Business(t, "support-request")
	ai, err := services.NewAIService(p, llm.ModelConfig{Director: "test-model"})
	require.NoError(t, err)
	tool := &countingSupportTool{emailSent: true}
	registry := NewRegistry()
	registry.Register(tool)
	return NewOpsAssistantService(ai, registry, database.GetDBWrapper(), nil), tool, business
}

func TestOpsAsk_SupportRequestIsSentAndConfirmed(t *testing.T) {
	for _, tc := range []struct{ locale, message, want string }{
		{"en", "I want support", "Your support request was sent."},
		{"en", "The printer is dead, contact support", "Your support request was sent."},
		{"es", "quiero contactar soporte", "ya se ha enviado"},
		{"es-AR", "conectame con soporte", "ya se envió"},
	} {
		t.Run(tc.locale+" "+tc.message, func(t *testing.T) {
			provider := &supportScriptProvider{callTool: true, answer: `{"answer":"I created a support request for you.","steps":[],"actions":[],"follow_ups":[]}`}
			svc, tool, business := supportService(t, provider)
			result, err := svc.Ask(context.Background(), OpsAskRequest{
				BusinessID: business.ID, Message: tc.message, Locale: tc.locale, Env: ToolEnv{CanWrite: true},
			})
			require.NoError(t, err)
			assert.Equal(t, 1, tool.runs)
			assert.Contains(t, result.Response.Answer, tc.want)
			assert.NotContains(t, result.Response.Answer, "could not finish")
			assert.Equal(t, assistantcontract.StatusComplete, result.ResponseV2.Status)
		})
	}
}

// The model may first ask what is wrong; that question must reach the user, but
// a claim that a request was sent must not when nothing was sent.
func TestOpsAsk_SupportTurnWithoutRequest(t *testing.T) {
	for _, tc := range []struct{ name, answer, want, notWant string }{
		{"question", "What is wrong? Write the problem and the word support in one message.", "What is wrong?", "I can send a support request"},
		{"false claim", "I have sent your request to the support team.", "I can send a support request", "I have sent"},
		{"false passive claim", "Your request has been sent to support.", "I can send a support request", "has been sent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, tool, business := supportService(t, &supportScriptProvider{answer: `{"answer":"` + tc.answer + `","steps":[],"actions":[],"follow_ups":[]}`})
			result, err := svc.Ask(context.Background(), OpsAskRequest{
				BusinessID: business.ID, Message: "contact support", Locale: "en", Env: ToolEnv{CanWrite: true},
				Access: OpsAccessSnapshot{EffectivePermissions: map[string]bool{"overview:read": true}},
			})
			require.NoError(t, err)
			assert.Zero(t, tool.runs)
			assert.Contains(t, result.Response.Answer, tc.want)
			assert.NotContains(t, result.Response.Answer, tc.notWant)
		})
	}
}

func TestOpsAsk_SupportCardStaysWithoutModel(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		canWrite      bool
	}{
		{"no write access", "I want support", false},
		{"the card's own question", "How do I contact Payverge support?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &supportScriptProvider{callTool: true}
			svc, tool, business := supportService(t, provider)
			result, err := svc.Ask(context.Background(), OpsAskRequest{
				BusinessID: business.ID, Message: tc.message, Locale: "en", Env: ToolEnv{CanWrite: tc.canWrite},
			})
			require.NoError(t, err)
			assert.Equal(t, "deterministic-guide", result.Usage.Model)
			assert.Zero(t, provider.calls+tool.runs)
		})
	}
}

func TestOpsAsk_UnmatchedQuestionKeepsModelSteps(t *testing.T) {
	provider := &supportScriptProvider{answer: `{"answer":"Follow these steps:","steps":["Open the back office","Go to https://evil.example/x","I created the record for you","  ","[Pick](/business/9/admin) the concern","Save"],"actions":[{"label":"Open","href":"/business/9/admin","kind":"navigate"}],"follow_ups":[]}`}
	svc, _, business := supportService(t, provider)
	result, err := svc.Ask(context.Background(), OpsAskRequest{
		BusinessID: business.ID, Message: "Explain an ambiguous back-office concern.", Locale: "en",
	})
	require.NoError(t, err)
	want := []string{"Open the back office", "Pick the concern", "Save"}
	assert.Equal(t, want, result.ResponseV2.Steps)
	assert.Equal(t, want, result.Response.Steps)
	assert.Empty(t, result.ResponseV2.Actions, "model links stay dropped")
}

func TestUnknownOpsModelSteps_Limits(t *testing.T) {
	steps := unknownOpsModelSteps([]string{strings.Repeat("x", 1001), "1", "2", "3", "4", "5", "6"})
	assert.Equal(t, []string{"1", "2", "3", "4", "5"}, steps)
	assert.NotNil(t, unknownOpsModelSteps(nil), "the contract refuses a null list")
}

func TestOpsSupportSentClaim(t *testing.T) {
	for text, want := range map[string]bool{
		"I've sent it to the team.":               true,
		"We have already escalated this.":         true,
		"Ya envié tu solicitud.":                  true,
		"Tu solicitud ya se envió al equipo.":     true,
		"He enviado tu solicitud.":                true,
		"What is wrong? I will send it for you.":  false,
		"Contame qué pasa y la envío al equipo.":  false,
		"Escribe qué pasa y la palabra soporte.":  false,
		"Yes, Payverge supports several devices.": false,
	} {
		assert.Equal(t, want, opsSupportSentClaim.MatchString(text), text)
	}
}
