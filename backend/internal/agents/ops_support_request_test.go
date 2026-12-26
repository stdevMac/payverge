package agents

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/agents/ops_guides"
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
// a claim that a request was sent must not, in any wording, when nothing was sent.
func TestOpsAsk_SupportTurnWithoutRequest(t *testing.T) {
	const cardEN, cardES = "I can send a support request", "Puedo enviar una solicitud de soporte"
	const unsentEN = "No request has been sent yet."
	for i, tc := range []struct{ locale, answer, want, notWant string }{
		{"en", "What is wrong? Write the problem and the word support in one message.", "What is wrong? " + unsentEN, cardEN},
		{"es", "Claro. ¿Qué está pasando?", "¿Qué está pasando? Todavía no se ha enviado ninguna solicitud.", cardES},
		{"es-AR", "¿Qué pasa con la impresora?", "¿Qué pasa con la impresora? Todavía no se envió ninguna solicitud.", cardES},
		{"en", "I have sent your request to the support team.", cardEN, "I have sent"},
		{"en", "Your request has been sent to support.", cardEN, "has been sent"},
		{"en", "Support has received your request and will contact you.", cardEN, "has received"},
		{"es", "Solicitud enviada al equipo de soporte.", cardES, "Solicitud enviada"},
		{"es", "Tu solicitud quedó registrada.", cardES, "quedó registrada"},
		{"es-AR", "Listo, el equipo de soporte te va a contactar.", cardES, "te va a contactar"},
		{"es", "Solicitud enviada al equipo de soporte. ¿Necesitas algo más?", "¿Necesitas algo más? Todavía no se ha enviado", "Solicitud enviada"},
		{"es", "Solicitud enviada, ¿necesitas algo más?", "¿necesitas algo más? Todavía no se ha enviado", "Solicitud enviada"},
		{"en", "Your request has been sent, anything else?", cardEN, "has been sent"},
	} {
		t.Run(fmt.Sprintf("%d %s", i, tc.locale), func(t *testing.T) {
			svc, tool, business := supportService(t, &supportScriptProvider{answer: `{"answer":"` + tc.answer + `","steps":["Request filed with support"],"actions":[],"follow_ups":[]}`})
			message := "contact support"
			if tc.locale != "en" {
				message = "quiero contactar soporte"
			}
			result, err := svc.Ask(context.Background(), OpsAskRequest{
				BusinessID: business.ID, Message: message, Locale: tc.locale, Env: ToolEnv{CanWrite: true},
				Access: OpsAccessSnapshot{EffectivePermissions: map[string]bool{"overview:read": true}},
			})
			require.NoError(t, err)
			assert.Zero(t, tool.runs)
			assert.Contains(t, result.Response.Answer, tc.want)
			assert.NotContains(t, result.Response.Answer, tc.notWant)
			assert.NotContains(t, result.Response.Steps, "Request filed with support")
			assert.Equal(t, result.Response.Answer, result.AssistantMessage.Content)
		})
	}
}

func TestOpsAsk_SupportCardStaysWithoutModel(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		canWrite      bool
	}{
		{"no write access", "I want support", false},
		{"the card's own question", "How do I contact support?", true},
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

// With the model provider down the catalog still answers, and says that no
// request was sent.
func TestOpsAsk_SupportCardWhenProviderFails(t *testing.T) {
	for _, tc := range []struct{ name, locale, message, want, notice string }{
		{"support only", "en", "contact support", "I can send a support request", "nothing was sent"},
		{"spanish", "es", "quiero contactar soporte", "Puedo enviar una solicitud de soporte", "no se ha enviado nada"},
		{"with another question", "en", "close bill and contact support", "Use Bills to review open checks", "nothing was sent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, tool, business := supportService(t, &switchableProvider{fail: true})
			require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
			result, err := svc.Ask(context.Background(), OpsAskRequest{
				BusinessID: business.ID, Message: tc.message, Locale: tc.locale, Env: ToolEnv{CanWrite: true},
				Access:          OpsAccessSnapshot{EffectivePermissions: map[string]bool{"overview:read": true, "bills:read": true}},
				ClientRequestID: "66666666-6666-4666-8666-666666666666",
			})
			require.NoError(t, err)
			assert.Equal(t, "deterministic-guide", result.Usage.Model)
			assert.Contains(t, result.Response.Answer, tc.want)
			assert.Contains(t, result.Response.Answer, tc.notice)
			assert.Contains(t, result.ResponseV2.Answer.Content, tc.notice)
			assert.Zero(t, tool.runs)

			var questions int64
			require.NoError(t, database.GetDB().Model(&database.OpsAssistantMessage{}).
				Where("role = ?", database.OpsAssistantRoleUser).Count(&questions).Error)
			assert.EqualValues(t, 1, questions)
			var claim database.OpsAssistantRequest
			require.NoError(t, database.GetDB().First(&claim).Error)
			assert.Equal(t, "completed", claim.Status)
		})
	}

	t.Run("cancelled by the caller", func(t *testing.T) {
		svc, _, business := supportService(t, &switchableProvider{fail: true})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := svc.Ask(ctx, OpsAskRequest{
			BusinessID: business.ID, Message: "contact support", Locale: "en", Env: ToolEnv{CanWrite: true},
		})
		require.Error(t, err, "a retry must still run the request")
	})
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

// The request goes to the admins of this server, not to a company.
func TestSupportTextsNameTheServersOwnPeople(t *testing.T) {
	for locale, want := range map[string]string{
		"en":    "The people who run this server will review it.",
		"es":    "La revisarán quienes administran este servidor.",
		"es-AR": "La van a revisar quienes administran este servidor.",
	} {
		assert.Contains(t, supportRequestSentAnswer(locale), want)
		guide, ok := ops_guides.NewDefaultCatalog().Get(locale, "support-contact")
		require.True(t, ok)
		assert.NotContains(t, guide.Answer, "Payverge")
	}
}
