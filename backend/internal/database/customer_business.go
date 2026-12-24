package database

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// GuestCustomerBusiness is the customer-facing view of a customer/business link.
// It leaves out what staff write about the guest (notes, tags): those fields are
// for the operator CRM only and must never reach the guest API.
type GuestCustomerBusiness struct {
	ID                 uint       `json:"id"`
	CustomerID         uint       `json:"customer_id"`
	BusinessID         uint       `json:"business_id"`
	LoyaltyPoints      int        `json:"loyalty_points"`
	LoyaltyTier        string     `json:"loyalty_tier"`
	TotalSpent         float64    `json:"total_spent"`
	VisitCount         int        `json:"visit_count"`
	LastVisitAt        *time.Time `json:"last_visit_at"`
	FirstVisitAt       time.Time  `json:"first_visit_at"`
	OptInMarketing     bool       `json:"opt_in_marketing"`
	OptInSMS           bool       `json:"opt_in_sms"`
	OptInEmail         bool       `json:"opt_in_email"`
	FavoriteItems      string     `json:"favorite_items"`
	DietaryPreferences string     `json:"dietary_preferences"`
	Allergies          string     `json:"allergies"`
	IsActive           bool       `json:"is_active"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// NewGuestCustomerBusiness maps a link to its customer-facing view.
func NewGuestCustomerBusiness(link *CustomerBusiness) GuestCustomerBusiness {
	return GuestCustomerBusiness{
		ID:                 link.ID,
		CustomerID:         link.CustomerID,
		BusinessID:         link.BusinessID,
		LoyaltyPoints:      link.LoyaltyPoints,
		LoyaltyTier:        link.LoyaltyTier,
		TotalSpent:         link.TotalSpent,
		VisitCount:         link.VisitCount,
		LastVisitAt:        link.LastVisitAt,
		FirstVisitAt:       link.FirstVisitAt,
		OptInMarketing:     link.OptInMarketing,
		OptInSMS:           link.OptInSMS,
		OptInEmail:         link.OptInEmail,
		FavoriteItems:      link.FavoriteItems,
		DietaryPreferences: link.DietaryPreferences,
		Allergies:          link.Allergies,
		IsActive:           link.IsActive,
		CreatedAt:          link.CreatedAt,
		UpdatedAt:          link.UpdatedAt,
	}
}

// NewGuestCustomerBusinesses maps a list; it is never nil, so it encodes as [].
func NewGuestCustomerBusinesses(links []CustomerBusiness) []GuestCustomerBusiness {
	views := make([]GuestCustomerBusiness, 0, len(links))
	for i := range links {
		views = append(views, NewGuestCustomerBusiness(&links[i]))
	}
	return views
}

// EnsureActiveCustomerBusinessConnection creates or reactivates a customer/business link.
// Loyalty history and stored consent are preserved when an inactive connection is
// reactivated. optInMarketing must reflect an explicit choice by the guest. A new
// link starts without email consent: only the guest's own preferences turn it on.
func EnsureActiveCustomerBusinessConnection(db *gorm.DB, customerID, businessID uint, optInMarketing bool) (*CustomerBusiness, error) {
	var existing CustomerBusiness
	err := db.Where("customer_id = ? AND business_id = ?", customerID, businessID).First(&existing).Error
	if err == nil {
		if existing.IsActive {
			return &existing, nil
		}

		// Consent the guest set or withdrew earlier survives reactivation; only
		// an explicit opt-in may turn marketing back on.
		updates := map[string]interface{}{"is_active": true}
		if optInMarketing {
			updates["opt_in_marketing"] = true
		}
		if existing.FirstVisitAt.IsZero() {
			updates["first_visit_at"] = time.Now()
		}

		if err := db.Model(&CustomerBusiness{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return nil, err
		}
		if err := db.First(&existing, existing.ID).Error; err != nil {
			return nil, err
		}
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	now := time.Now()
	connection := &CustomerBusiness{
		CustomerID:     customerID,
		BusinessID:     businessID,
		LoyaltyPoints:  0,
		TotalSpent:     0,
		VisitCount:     0,
		FirstVisitAt:   now,
		OptInMarketing: optInMarketing,
		IsActive:       true,
	}
	if err := db.Create(connection).Error; err != nil {
		return nil, err
	}

	return connection, nil
}
