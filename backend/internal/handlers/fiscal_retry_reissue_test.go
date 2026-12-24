package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/fiscal"
)

type retryReissueMock struct {
	listIssuableMock
	reissueOf uint
	override  *fiscal.ReceiverOverride
	jobID     uint
}

func (m *retryReissueMock) ReissueReceipt(_ context.Context, _, _, creditedReceiptID uint, _ string, override *fiscal.ReceiverOverride) error {
	m.reissueOf, m.override = creditedReceiptID, override
	return m.err
}

func (m *retryReissueMock) RetryFailedJob(_ context.Context, _, jobID uint, _ string) error {
	m.jobID = jobID
	return m.err
}

func (m *retryReissueMock) ResolveFailedJob(_ context.Context, _, jobID uint, _ string) error {
	m.jobID = jobID
	return m.err
}

func postFiscal(mock *retryReissueMock, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	h := &FiscalHandlers{svc: mock}
	r := gin.New()
	r.POST("/businesses/:id/fiscal/receipts/issue", h.IssueReceipt)
	r.POST("/businesses/:id/fiscal/jobs/:jobId/retry", h.RetryFailedJob)
	r.POST("/businesses/:id/fiscal/jobs/:jobId/resolve", h.ResolveFailedJob)
	req := httptest.NewRequest(http.MethodPost, "/businesses/7/fiscal/"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestFiscalHandlersIssueReceiptCustomerNameAndReissue(t *testing.T) {
	mock := &retryReissueMock{}
	require.Equal(t, http.StatusAccepted, postFiscal(mock, "receipts/issue", `{"bill_id":3}`).Code)
	require.Nil(t, mock.override, "the bill's own customer is kept")
	require.Zero(t, mock.reissueOf)

	require.Equal(t, http.StatusAccepted, postFiscal(mock, "receipts/issue",
		`{"bill_id":3,"customer_name":"","reissue_of_receipt_id":9}`).Code)
	require.Equal(t, uint(9), mock.reissueOf)
	require.NotNil(t, mock.override.CustomerName)
	require.Empty(t, *mock.override.CustomerName)

	for code, err := range map[string]error{
		"fiscal_receiver_name_required": fiscal.ErrReceiverNameRequired,
		"fiscal_reissue_not_allowed":    fiscal.ErrReissueNotAllowed,
	} {
		mock.err = err
		require.Contains(t, postFiscal(mock, "receipts/issue", `{"bill_id":3}`).Body.String(), code)
	}
}

func TestFiscalHandlersRetryFailedJob(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, http.StatusAccepted},
		{gorm.ErrRecordNotFound, http.StatusNotFound},
		{fiscal.ErrReceiptNotRetryable, http.StatusConflict},
		{fiscal.ErrBillNotPaid, http.StatusBadRequest},
		{fiscal.ErrCreditNoteExceedsReceipt, http.StatusConflict},
		{errors.New("dial tcp 10.0.0.1"), http.StatusInternalServerError},
	} {
		mock := &retryReissueMock{listIssuableMock: listIssuableMock{err: tc.err}}
		for _, action := range []string{"retry", "resolve"} {
			mock.jobID = 0
			w := postFiscal(mock, "jobs/31/"+action, `{}`)
			require.Equal(t, tc.want, w.Code, "%s: %v", action, tc.err)
			require.NotContains(t, w.Body.String(), "10.0.0.1")
			require.Equal(t, uint(31), mock.jobID)
			if tc.err == fiscal.ErrBillNotPaid {
				require.Contains(t, w.Body.String(), "fiscal_bill_not_paid")
			}
		}
	}
	require.Equal(t, http.StatusBadRequest, postFiscal(&retryReissueMock{}, "jobs/x/retry", `{}`).Code)
}
