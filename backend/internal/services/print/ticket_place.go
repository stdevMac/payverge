package print

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// ticketPlace is where the food of a bill goes: a table, a counter or a
// delivery. All are empty when none is known.
type ticketPlace struct {
	table    string
	counter  string
	delivery database.DeliveryOrder // ID 0 when the bill is not a delivery
}

// loadTicketPlace resolves the place of a bill loaded with its Table. A bill at
// a table costs no query, any other one narrow query. Best-effort: a ticket
// without its place is better than no ticket.
func loadTicketPlace(ctx context.Context, db *gorm.DB, bill database.Bill) ticketPlace {
	if bill.Table.ID != 0 {
		return ticketPlace{table: bill.Table.Name}
	}
	if bill.CounterID != nil {
		name, _ := database.CounterName(db.WithContext(ctx), bill.BusinessID, bill.CounterID)
		return ticketPlace{counter: name}
	}
	var place ticketPlace
	_ = db.WithContext(ctx).Model(&database.DeliveryOrder{}).
		Select("id", "delivery_number", "customer_name", "customer_phone",
			"delivery_street", "delivery_apartment", "delivery_city", "delivery_state",
			"delivery_postal_code", "delivery_formatted_address",
			"delivery_instructions", "contactless_delivery", "leave_at_door",
			"delivery_fee", "driver_tip").
		Where("bill_id = ? AND business_id = ?", bill.ID, bill.BusinessID).
		Order("id DESC").Limit(1).
		Find(&place.delivery).Error
	return place
}

// charges returns the delivery fee and driver tip in the bill's total, in cents.
func (p ticketPlace) charges(bill *database.Bill) (fee, tip int64) {
	return database.SplitDeliveryCharges(bill, p.delivery.DeliveryFee, p.delivery.DriverTip)
}

func (p ticketPlace) deliveryInfo() *formatters.DeliveryInfo {
	d := p.delivery
	if d.ID == 0 {
		return nil
	}
	return &formatters.DeliveryInfo{
		Number:       d.DeliveryNumber,
		CustomerName: d.CustomerName,
		Phone:        d.CustomerPhone,
		Address:      deliveryAddressLine(d.DeliveryAddress),
		Instructions: strings.TrimSpace(d.DeliveryInstructions),
		Contactless:  d.ContactlessDelivery,
		LeaveAtDoor:  d.LeaveAtDoor,
	}
}

// deliveryAddressLine is the address on one line, with the apartment, which the
// formatted address often leaves out.
func deliveryAddressLine(a database.DeliveryAddress) string {
	parts := []string{a.Street, a.Apartment, strings.TrimSpace(a.PostalCode + " " + a.City), a.State}
	if formatted := strings.TrimSpace(a.FormattedAddress); formatted != "" {
		parts = []string{formatted}
		if !strings.Contains(formatted, strings.TrimSpace(a.Apartment)) {
			parts = append(parts, a.Apartment)
		}
	}
	line := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			line = append(line, part)
		}
	}
	return strings.Join(line, ", ")
}
