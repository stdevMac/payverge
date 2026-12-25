package crm

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// A venue's own phone number for a guest lives on the link between the two, so
// no other venue sees it and it never becomes part of the guest's account.

// showContactPhone puts the venue's number on the wire. Call it only for a
// response to that venue's staff.
func showContactPhone(link *database.CustomerBusiness) {
	link.VenueContactPhone = ""
	if link.ContactPhone != nil {
		link.VenueContactPhone = *link.ContactPhone
	}
}

// setContactPhone saves the number of an existing link; blank removes it.
func setContactPhone(db *gorm.DB, customerBusinessID uint, phone string) error {
	var value *string
	if phone = strings.TrimSpace(phone); phone != "" {
		value = &phone
	}
	return db.Model(&database.CustomerBusiness{}).
		Where("id = ?", customerBusinessID).
		Update("contact_phone", value).Error
}

// UpdateCustomerContactPhoneRequest is the number the venue has for a guest.
type UpdateCustomerContactPhoneRequest struct {
	ContactPhone *string `json:"contact_phone" binding:"required,max=50"`
}

// UpdateCustomerContactPhone saves or removes the venue's number for a guest.
func (h *Handler) UpdateCustomerContactPhone(c *gin.Context) {
	business, ok := businessFromRouteID(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("customerBusinessId"), 10, 32)
	if err != nil {
		server.RespondWithError(c, http.StatusBadRequest, server.ErrCodeInvalidInput, "Invalid customer business ID")
		return
	}
	var req UpdateCustomerContactPhoneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		server.RespondBindError(c, err)
		return
	}
	if _, err := h.service.GetCustomerBusinessDetailsForBusiness(business.ID, uint(id)); err != nil {
		if strings.Contains(err.Error(), "does not belong to this business") {
			server.RespondWithError(c, http.StatusForbidden, server.ErrCodeForbidden, "Access denied")
			return
		}
		server.RespondWithError(c, http.StatusNotFound, server.ErrCodeNotFound, "Customer not found")
		return
	}
	if err := setContactPhone(h.service.db, uint(id), *req.ContactPhone); err != nil {
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Could not update customer phone")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Phone updated successfully"})
}
