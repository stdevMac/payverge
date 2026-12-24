package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/agents"
	"github.com/stdevmac/payverge/backend/internal/assistantcontract"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/guardrails"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A conversation is open to the person who started it and to the venue's owner.
// For anyone else it answers exactly like a conversation that does not exist.
func TestOpsThreadIsOpenToItsAuthorAndTheOwnerOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOpsStubDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.OpsAssistantRequest{}))
	business := createOwnedBusiness(t, "0xThreadOwner", "Threads")
	SetOpsAssistantService(agents.NewOpsAssistantService(nil, agents.NewRegistry(), database.GetDBWrapper(), nil))
	t.Cleanup(func() { SetOpsAssistantService(nil) })

	type caller func(*gin.Context)
	owner := func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", "0xThreadOwner")
	}
	staff := func(id uint) caller {
		return func(c *gin.Context) {
			c.Set("token_type", "staff")
			c.Set("role", string(database.StaffRoleManager))
			c.Set("staff_id", id)
			c.Set("staff_business_id", business.ID)
		}
	}
	// A platform admin may open a demo venue without owning it. The id equals a
	// staff member's on purpose: the two number spaces must not mix.
	admin := func(id uint) caller {
		return func(c *gin.Context) {
			c.Set("token_type", "web3")
			c.Set("role", "admin")
			c.Set("user_id", id)
		}
	}
	require.NoError(t, database.GetDB().Model(business).Update("is_demo", true).Error)

	call := func(who caller, handler gin.HandlerFunc, method string, body any, params ...gin.Param) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		who(c)
		c.Params = append(gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}}, params...)
		c.Request = httptest.NewRequest(method, "/", strings.NewReader(string(raw)))
		c.Request.Header.Set("Content-Type", "application/json")
		handler(c)
		return w
	}
	type answer struct {
		Thread           struct{ ID uint } `json:"thread"`
		AssistantMessage struct{ ID uint } `json:"assistant_message"`
	}
	ask := func(who caller, body map[string]any) (*httptest.ResponseRecorder, answer) {
		body["message"], body["locale"] = "How do I add a menu item?", "en"
		w := call(who, AskOpsAssistant, http.MethodPost, body)
		var out answer
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}
	read := func(who caller, thread uint) *httptest.ResponseRecorder {
		return call(who, GetOpsAssistantThreadMessages, http.MethodGet, nil, gin.Param{Key: "threadId", Value: fmt.Sprint(thread)})
	}
	rate := func(who caller, message uint) int {
		return call(who, SubmitOpsAssistantFeedback, http.MethodPost, gin.H{"feedback": "up"}, gin.Param{Key: "messageId", Value: fmt.Sprint(message)}).Code
	}

	w, mine := ask(staff(7), map[string]any{"client_request_id": "req-1"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var stored database.OpsAssistantThread
	require.NoError(t, database.GetDB().First(&stored, mine.Thread.ID).Error)
	require.Nil(t, stored.CreatedByUserID)
	require.NotNil(t, stored.CreatedByStaffID)
	require.Equal(t, uint(7), *stored.CreatedByStaffID)

	missing := read(staff(8), 99999)
	require.Equal(t, http.StatusNotFound, missing.Code)
	for name, who := range map[string]caller{"author": staff(7), "owner": owner} {
		require.Equal(t, http.StatusOK, read(who, mine.Thread.ID).Code, name)
		_, continued := ask(who, map[string]any{"thread_id": mine.Thread.ID})
		require.Equal(t, mine.Thread.ID, continued.Thread.ID, name)
		require.Equal(t, http.StatusOK, rate(who, mine.AssistantMessage.ID), name)
	}
	var before int64
	count := func(n *int64) {
		require.NoError(t, database.GetDB().Model(&database.OpsAssistantMessage{}).Where("thread_id = ?", mine.Thread.ID).Count(n).Error)
	}
	count(&before)
	for name, who := range map[string]caller{"colleague": staff(8), "admin": admin(7)} {
		foreign := read(who, mine.Thread.ID)
		require.Equal(t, missing.Code, foreign.Code, name)
		require.Equal(t, missing.Body.String(), foreign.Body.String(), name)
		w, started := ask(who, map[string]any{"thread_id": mine.Thread.ID})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NotEqual(t, mine.Thread.ID, started.Thread.ID, name)
		require.Equal(t, http.StatusOK, read(who, started.Thread.ID).Code, "%s keeps the new conversation", name)
		w, _ = ask(who, map[string]any{"client_request_id": "req-1"})
		require.NotEqual(t, http.StatusOK, w.Code, "%s must not replay another person's answer", name)
		require.Equal(t, http.StatusNotFound, rate(who, mine.AssistantMessage.ID), name)
	}
	var after int64
	count(&after)
	require.Equal(t, before, after, "nothing is added to a foreign conversation")

	// Conversations from before authors were stored: owner only.
	old, err := database.CreateOpsAssistantThread(business.ID, database.OpsAssistantViewer{}, "old", "en")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, read(owner, old.ID).Code)
	require.Equal(t, http.StatusNotFound, read(staff(7), old.ID).Code)
	require.Equal(t, http.StatusNotFound, read(admin(7), old.ID).Code)
	require.Equal(t, http.StatusNotFound, read(func(c *gin.Context) {
		c.Set("token_type", "staff")
		c.Set("staff_business_id", business.ID)
	}, old.ID).Code, "a caller without an id is nobody's author")
}

// "next" continues a guide stored in the thread; it must not reveal how far a
// colleague's guide got.
func TestOpsAskDoesNotContinueAForeignGuide(t *testing.T) {
	setupOpsStubDB(t)
	business := createOwnedBusiness(t, "0xGuideOwner", "Guides")
	author, colleague := uint(1), uint(2)
	thread, err := database.CreateOpsAssistantThread(business.ID, database.OpsAssistantViewer{StaffID: &author}, "guide", "en")
	require.NoError(t, err)
	stored := assistantcontract.NewResponse("guide-step", "Step one")
	stored.Workflow = &assistantcontract.Workflow{ID: "menu-add-item", StepIndex: 0, StepTotal: 3}
	raw, err := json.Marshal(stored)
	require.NoError(t, err)
	require.NoError(t, database.SaveOpsAssistantMessage(&database.OpsAssistantMessage{
		ThreadID: thread.ID, BusinessID: business.ID, Role: database.OpsAssistantRoleAssistant,
		Content: "Step one", StructuredResponse: string(raw),
	}))
	svc := agents.NewOpsAssistantService(nil, agents.NewRegistry(), database.GetDBWrapper(), nil).
		WithClassifier(offTopicClassifier{})
	ask := func(staffID uint) *agents.OpsAskResult {
		result, err := svc.Ask(context.Background(), agents.OpsAskRequest{
			BusinessID: business.ID, ThreadID: &thread.ID, Message: "next", Locale: "en",
			Viewer: database.OpsAssistantViewer{StaffID: &staffID},
		})
		require.NoError(t, err)
		return result
	}
	foreign := ask(colleague)
	require.Nil(t, foreign.Response.Workflow)
	require.NotEqual(t, thread.ID, foreign.Thread.ID)
	require.NotNil(t, ask(author).Response.Workflow)
}

func TestAdminReadsOnlyOpsThreadsSentToSupport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupOpsStubDB(t)
	thread, err := database.CreateOpsAssistantThread(5, database.OpsAssistantViewer{}, "t", "en")
	require.NoError(t, err)
	require.NoError(t, database.SaveOpsAssistantMessage(&database.OpsAssistantMessage{
		ThreadID: thread.ID, BusinessID: 5, Role: database.OpsAssistantRoleUser, Content: "help me",
	}))
	read := func(business uint) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "business_id", Value: fmt.Sprint(business)}, {Key: "thread_id", Value: fmt.Sprint(thread.ID)}}
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		GetAdminOpsThreadMessages(c)
		return w
	}
	require.Equal(t, http.StatusNotFound, read(5).Code)

	business := uint(5)
	require.NoError(t, database.GetDB().Create(&database.Escalation{
		Source: database.EscalationSourceOps, BusinessID: &business, SessionRef: fmt.Sprintf("thread:%d", thread.ID), Status: "open",
	}).Error)
	w := read(5)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "help me")
	require.Equal(t, http.StatusNotFound, read(6).Code)
}

type offTopicClassifier struct{}

func (offTopicClassifier) Classify(context.Context, guardrails.ClassifyRequest) (guardrails.Verdict, error) {
	return guardrails.Verdict{Category: guardrails.CategoryOffTopic}, nil
}
