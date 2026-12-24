package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	demosvc "github.com/stdevmac/payverge/backend/internal/demo"
	"github.com/stdevmac/payverge/backend/internal/server"
)

type AdminDemoService interface {
	SummaryForAdmin(ctx context.Context, adminUserID uint, ensure bool) (*demosvc.Summary, error)
	ResetForAdmin(ctx context.Context, adminUserID uint) (*database.DemoInstance, error)
	AppendDueDaysForAdmin(ctx context.Context, adminUserID uint) error
	VerifyForAdmin(ctx context.Context, adminUserID uint) (demosvc.VerificationResult, error)
}

type AdminDemoHandler struct {
	service AdminDemoService
}

// adminDemoWriteTimeout bounds one demo write. Creating the restaurants takes
// tens of seconds.
const adminDemoWriteTimeout = 5 * time.Minute

// adminDemoWriteContext detaches a demo write from the request: an admin who
// leaves the page must not cancel it halfway. A second visit meanwhile waits on
// the instance row instead of starting a parallel run.
func adminDemoWriteContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(c.Request.Context()), adminDemoWriteTimeout)
}

func NewAdminDemoHandler(service AdminDemoService) *AdminDemoHandler {
	return &AdminDemoHandler{service: service}
}

// Get only reads. Demo restaurants are public and listed on the instance home,
// so opening the page must not create them; Ensure does, on request.
func (h *AdminDemoHandler) Get(c *gin.Context) {
	h.respondSummary(c, false)
}

func (h *AdminDemoHandler) Ensure(c *gin.Context) {
	h.respondSummary(c, true)
}

func (h *AdminDemoHandler) Reset(c *gin.Context) {
	adminID, ok := adminDemoUserID(c)
	if !ok {
		return
	}
	ctx, cancel := adminDemoWriteContext(c)
	defer cancel()
	if _, err := h.service.ResetForAdmin(ctx, adminID); err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to reset demo")
		return
	}
	h.respondSummaryForAdmin(c, adminID, false)
}

func (h *AdminDemoHandler) AppendDay(c *gin.Context) {
	adminID, ok := adminDemoUserID(c)
	if !ok {
		return
	}
	ctx, cancel := adminDemoWriteContext(c)
	defer cancel()
	if err := h.service.AppendDueDaysForAdmin(ctx, adminID); err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to append demo day")
		return
	}
	h.respondSummaryForAdmin(c, adminID, false)
}

func (h *AdminDemoHandler) Verify(c *gin.Context) {
	adminID, ok := adminDemoUserID(c)
	if !ok {
		return
	}
	result, err := h.service.VerifyForAdmin(c.Request.Context(), adminID)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to verify demo")
		return
	}
	c.JSON(http.StatusOK, gin.H{"verification": result})
}

func (h *AdminDemoHandler) respondSummary(c *gin.Context, ensure bool) {
	adminID, ok := adminDemoUserID(c)
	if !ok {
		return
	}
	h.respondSummaryForAdmin(c, adminID, ensure)
}

func (h *AdminDemoHandler) respondSummaryForAdmin(c *gin.Context, adminID uint, ensure bool) {
	ctx, cancel := adminDemoWriteContext(c)
	defer cancel()
	summary, err := h.service.SummaryForAdmin(ctx, adminID, ensure)
	if err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to load demo")
		return
	}
	c.JSON(http.StatusOK, summary)
}

func adminDemoUserID(c *gin.Context) (uint, bool) {
	adminID, err := getAdminUserID(c)
	if err != nil {
		server.RespondWithError(c, http.StatusUnauthorized, server.ErrCodeNotAuthenticated, "Admin identity not available")
		return 0, false
	}
	return adminID, true
}
