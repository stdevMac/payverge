package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
	printsvc "github.com/stdevmac/payverge/backend/internal/services/print"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// GetPrintLanguage answers the language in which the venue's tickets print on
// their own, chosen or not.
func (h *PrinterHandlers) GetPrintLanguage(c *gin.Context) {
	businessID, ok := businessIDFromCtx(c)
	if !ok {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "Invalid business id")
		return
	}
	c.JSON(http.StatusOK, gin.H{"print_language": printsvc.BusinessPrintLanguage(h.db.WithContext(c.Request.Context()), businessID)})
}

// UpdatePrintLanguage stores the language of the venue's tickets: en, es or es-AR.
func (h *PrinterHandlers) UpdatePrintLanguage(c *gin.Context) {
	businessID, ok := businessIDFromCtx(c)
	if !ok {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "Invalid business id")
		return
	}
	var req struct {
		PrintLanguage string `json:"print_language"`
	}
	_ = c.ShouldBindJSON(&req) // An unreadable body has no language either.
	lang, ok := formatters.ParsePrintLanguage(req.PrintLanguage)
	if !ok {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "Print language must be en, es or es-AR")
		return
	}
	if err := h.db.WithContext(c.Request.Context()).Model(&database.Business{}).
		Where("id = ?", businessID).Update("print_language", lang).Error; err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Could not save the print language")
		return
	}
	c.JSON(http.StatusOK, gin.H{"print_language": lang})
}
