package handlers

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/services"

	"github.com/gin-gonic/gin"
)

type recurringTemplateRequest struct {
	EntryType   string  `json:"entry_type" binding:"required"`
	Category    string  `json:"category" binding:"required"`
	Amount      float64 `json:"amount" binding:"required,gt=0,lte=100000000000"` // dollars on wire; capped so cents fit int64 with room
	Currency    string  `json:"currency"`
	Description string  `json:"description" binding:"required"`
	Notes       string  `json:"notes"`
	Reference   string  `json:"reference"`
	Cadence     string  `json:"cadence" binding:"required"` // monthly|weekly
	// Pointer: weekly templates anchored on Sunday send 0, which "required"
	// would treat as missing on a plain int.
	AnchorDay *int   `json:"anchor_day" binding:"required"`
	NextRunOn string `json:"next_run_on" binding:"required"` // YYYY-MM-DD
	Active    *bool  `json:"active"`
}

func templateToJSON(t database.RecurringEntryTemplate) gin.H {
	return gin.H{
		"id":                t.ID,
		"business_id":       t.BusinessID,
		"entry_type":        t.EntryType,
		"category":          t.Category,
		"amount":            float64(t.AmountCents) / 100.0,
		"amount_cents":      t.AmountCents,
		"currency":          t.Currency,
		"description":       t.Description,
		"notes":             t.Notes,
		"reference":         t.Reference,
		"cadence":           t.Cadence,
		"anchor_day":        t.AnchorDay,
		"next_run_on":       t.NextRunOn.Format("2006-01-02"),
		"active":            t.Active,
		"needs_attention":   t.NeedsAttention,
		"last_generated_at": t.LastGeneratedAt,
		"created_at":        t.CreatedAt,
		"updated_at":        t.UpdatedAt,
	}
}

// ListRecurringTemplates GET /accounting/recurring-templates
func (h *AccountingHandler) ListRecurringTemplates(c *gin.Context) {
	businessID, _, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	var rows []database.RecurringEntryTemplate
	if err := h.db.GetGorm().Where("business_id = ?", businessID).
		Order("active DESC, next_run_on ASC, id ASC").
		Find(&rows).Error; err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to list recurring templates")
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, templateToJSON(r))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// CreateRecurringTemplate POST /accounting/recurring-templates
func (h *AccountingHandler) CreateRecurringTemplate(c *gin.Context) {
	businessID, business, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	var req recurringTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	tmpl, err := buildTemplateFromRequest(businessID, business, req)
	if err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, err.Error())
		return
	}
	if uid, ok := c.Get("user_id"); ok {
		if id, ok := uid.(uint); ok {
			tmpl.CreatedByUserID = &id
		}
	}
	if err := h.db.GetGorm().Create(tmpl).Error; err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to create template")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": templateToJSON(*tmpl)})
}

// UpdateRecurringTemplate PATCH /accounting/recurring-templates/:templateId
func (h *AccountingHandler) UpdateRecurringTemplate(c *gin.Context) {
	businessID, business, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseUint(c.Param("templateId"), 10, 64)
	if err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "invalid template id")
		return
	}
	var existing database.RecurringEntryTemplate
	if err := h.db.GetGorm().Where("id = ? AND business_id = ?", tid, businessID).First(&existing).Error; err != nil {
		server.RespondWithError(c, http.StatusNotFound, server.ErrCodeNotFound, "template not found")
		return
	}
	var req recurringTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	built, err := buildTemplateFromRequest(businessID, business, req)
	if err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, err.Error())
		return
	}
	before := existing
	existing.EntryType = built.EntryType
	existing.Category = built.Category
	existing.AmountCents = built.AmountCents
	existing.Currency = built.Currency
	existing.Description = built.Description
	existing.Notes = built.Notes
	existing.Reference = built.Reference
	existing.Cadence = built.Cadence
	existing.AnchorDay = built.AnchorDay
	// Pausing and resuming keep the stored date: the panel sends the one it
	// loaded, which may have been posted since.
	if req.Active == nil || *req.Active == existing.Active {
		existing.NextRunOn = built.NextRunOn
	}
	if req.Active != nil {
		// Resuming a paused template starts from today: without this the
		// scheduler would back-post every period missed while it was paused.
		// Only the paused-to-active transition moves the date, so catch-up after
		// server downtime still posts what was due.
		if *req.Active && !existing.Active {
			local := time.Now().In(resolveBusinessLocation(business))
			next := services.NextRecurringRunOnOrAfter(existing.NextRunOn, local, existing.Cadence, existing.AnchorDay)
			if !next.Equal(existing.NextRunOn) {
				existing.NextRunOn = next
				existing.NeedsAttention = false
			}
		}
		existing.Active = *req.Active
	}
	if err := database.SaveChangedColumns(h.db.GetGorm(), &before, &existing); err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to update template")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": templateToJSON(existing)})
}

// DeleteRecurringTemplate DELETE /accounting/recurring-templates/:templateId
func (h *AccountingHandler) DeleteRecurringTemplate(c *gin.Context) {
	businessID, _, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseUint(c.Param("templateId"), 10, 64)
	if err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "invalid template id")
		return
	}
	res := h.db.GetGorm().Where("id = ? AND business_id = ?", tid, businessID).Delete(&database.RecurringEntryTemplate{})
	if res.Error != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to delete template")
		return
	}
	if res.RowsAffected == 0 {
		server.RespondWithError(c, http.StatusNotFound, server.ErrCodeNotFound, "template not found")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func buildTemplateFromRequest(businessID uint, business *database.Business, req recurringTemplateRequest) (*database.RecurringEntryTemplate, error) {
	et := database.AccountingEntryType(strings.ToLower(strings.TrimSpace(req.EntryType)))
	if et != database.AccountingEntryTypeIncome && et != database.AccountingEntryTypeExpense {
		return nil, errStr("entry_type must be income or expense")
	}
	cadence := strings.ToLower(strings.TrimSpace(req.Cadence))
	if cadence != "monthly" && cadence != "weekly" {
		return nil, errStr("cadence must be monthly or weekly")
	}
	if req.AnchorDay == nil {
		return nil, errStr("anchor_day is required")
	}
	anchorDay := *req.AnchorDay
	if cadence == "monthly" && (anchorDay < 1 || anchorDay > 28) {
		return nil, errStr("anchor_day for monthly must be 1-28")
	}
	if cadence == "weekly" && (anchorDay < 0 || anchorDay > 6) {
		return nil, errStr("anchor_day for weekly must be 0-6 (weekday)")
	}
	day, err := time.Parse("2006-01-02", strings.TrimSpace(req.NextRunOn))
	if err != nil {
		return nil, errStr("next_run_on must be YYYY-MM-DD")
	}
	cur := strings.ToUpper(strings.TrimSpace(req.Currency))
	if cur == "" && business != nil {
		cur = strings.ToUpper(database.BusinessBillingCurrency(business))
	}
	if cur == "" {
		cur = "USD"
	}
	category := strings.ToLower(strings.TrimSpace(req.Category))
	reference := strings.TrimSpace(req.Reference)
	// Column sizes of recurring_entry_templates; PostgreSQL rejects longer text.
	for _, field := range []struct {
		name, value string
		max         int
	}{{"category", category, 64}, {"currency", cur, 8}, {"reference", reference, 160}} {
		if utf8.RuneCountInString(field.value) > field.max {
			return nil, errStr(fmt.Sprintf("%s must be at most %d characters", field.name, field.max))
		}
	}
	cents := int64(math.Round(req.Amount * 100))
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	return &database.RecurringEntryTemplate{
		BusinessID:  businessID,
		EntryType:   et,
		Category:    category,
		AmountCents: cents,
		Currency:    cur,
		Description: strings.TrimSpace(req.Description),
		Notes:       strings.TrimSpace(req.Notes),
		Reference:   reference,
		Cadence:     cadence,
		AnchorDay:   anchorDay,
		NextRunOn:   day,
		Active:      active,
	}, nil
}

type strError string

func (e strError) Error() string { return string(e) }
func errStr(s string) error      { return strError(s) }
