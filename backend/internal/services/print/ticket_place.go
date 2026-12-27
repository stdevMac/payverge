package print

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// ticketPlace is where the food of a bill goes: a table, a counter or a
// delivery. All are empty when none is known. A table or counter bill can have
// a delivery as well.
type ticketPlace struct {
	table    string
	counter  string
	delivery database.DeliveryOrder // ID 0 when the bill is not a delivery
	// deliveries are all of the bill's, for the charges: a merged check can have
	// several. The ticket names only the one in delivery.
	deliveries []database.DeliveryOrder
}

// loadTicketPlace resolves the place of a bill loaded with its Table and totals.
// A plain table bill costs no query, a counter bill two narrow ones, any other
// one. Best-effort: a ticket without its place is better than no ticket.
func loadTicketPlace(ctx context.Context, db *gorm.DB, bill database.Bill) ticketPlace {
	var place ticketPlace
	// More than the bill's lines in the total is the sign of a delivery fee.
	hasCharges := bill.TotalAmount > database.NetBillTotalCents(
		bill.Subtotal+bill.TaxAmount+bill.ServiceFeeAmount, bill.LoyaltyDiscountCents)
	if bill.Table.ID != 0 {
		place.table = bill.Table.Name
		if !hasCharges {
			return place
		}
	} else if bill.CounterID != nil {
		place.counter, _ = database.CounterName(db.WithContext(ctx), bill.BusinessID, bill.CounterID)
	}
	deliveries := loadBillDeliveries(ctx, db, bill)
	if len(deliveries) == 0 {
		return place
	}
	delivery := deliveries[0]
	for _, d := range deliveries {
		if !d.CalledOff() {
			delivery = d
			break
		}
	}
	if delivery.CalledOff() && !hasCharges && place.table+place.counter != "" {
		return place
	}
	place.delivery, place.deliveries = delivery, deliveries
	return place
}

// loadBillDeliveries returns the bill's deliveries, latest first.
func loadBillDeliveries(ctx context.Context, db *gorm.DB, bill database.Bill) []database.DeliveryOrder {
	var deliveries []database.DeliveryOrder
	_ = db.WithContext(ctx).Model(&database.DeliveryOrder{}).
		Select("id", "status", "delivery_number", "customer_name", "customer_phone",
			"delivery_street", "delivery_apartment", "delivery_city", "delivery_state",
			"delivery_postal_code", "delivery_formatted_address",
			"delivery_instructions", "contactless_delivery", "leave_at_door",
			"delivery_fee", "driver_tip").
		Where("bill_id = ? AND business_id = ?", bill.ID, bill.BusinessID).
		Order("id DESC").
		Find(&deliveries).Error
	return deliveries
}

// charges returns the delivery fee and driver tip in the bill's total, in cents.
func (p ticketPlace) charges(bill *database.Bill) (fee, tip int64) {
	return database.SplitDeliveryCharges(bill, p.deliveries)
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

// deliveryAddressLine is the address on one line. The formatted address only
// stands in for one without its parts: it can end in a country code, and it keeps
// the old apartment when staff correct that.
func deliveryAddressLine(a database.DeliveryAddress) string {
	parts := []string{a.Street, a.Apartment, strings.TrimSpace(a.PostalCode + " " + a.City), a.State}
	if formatted := strings.TrimSpace(a.FormattedAddress); strings.TrimSpace(a.Street) == "" && formatted != "" {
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
