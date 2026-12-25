package database

import (
	"fmt"
	"strconv"
	"strings"
)

// NameBillHistoryActors fills ActorName with the name of the person whose email
// or staff id ("staff:12") the history recorded: a staff member of the
// business, otherwise an account. Other actors keep what was recorded.
func NameBillHistoryActors(businessID uint, history []BillHistoryEvent) error {
	names := map[string]string{}
	staffNames := map[uint]string{}
	for _, event := range history {
		if id := actorStaffID(event.Actor); id != 0 {
			staffNames[id] = ""
		} else if email := actorEmail(event.Actor); email != "" {
			names[email] = ""
		}
	}
	if len(staffNames) > 0 {
		ids := make([]uint, 0, len(staffNames))
		for id := range staffNames {
			ids = append(ids, id)
		}
		// Unscoped: the history outlives a removed staff member.
		var people []Staff
		if err := db.Unscoped().Select("id", "name").
			Where("business_id = ? AND id IN ?", businessID, ids).Find(&people).Error; err != nil {
			return fmt.Errorf("failed to load the staff names in the bill history: %w", err)
		}
		for _, p := range people {
			staffNames[p.ID] = strings.TrimSpace(p.Name)
		}
		for i := range history {
			history[i].ActorName = staffNames[actorStaffID(history[i].Actor)]
		}
	}
	if len(names) == 0 {
		return nil
	}

	type person struct{ Email, Name string }
	load := func(query string, args ...interface{}) error {
		var people []person
		if err := db.Raw(query, args...).Scan(&people).Error; err != nil {
			return fmt.Errorf("failed to load the names in the bill history: %w", err)
		}
		for _, p := range people {
			names[actorEmail(p.Email)] = strings.TrimSpace(p.Name)
		}
		return nil
	}
	unnamed := func() []string {
		var emails []string
		for email, name := range names {
			if name == "" {
				emails = append(emails, email)
			}
		}
		return emails
	}

	// The expression matches the unique index idx_staff_business_email_lower.
	if err := load("SELECT email, name FROM staff WHERE business_id = ? AND lower(trim(email)) IN ?",
		businessID, unnamed()); err != nil {
		return err
	}
	if rest := unnamed(); len(rest) > 0 {
		if err := load("SELECT email, name FROM users WHERE email IN ?", rest); err != nil {
			return err
		}
	}
	for i := range history {
		if email := actorEmail(history[i].Actor); email != "" {
			history[i].ActorName = names[email]
		}
	}
	return nil
}

func actorEmail(actor string) string {
	actor = strings.ToLower(strings.TrimSpace(actor))
	if !strings.Contains(actor, "@") {
		return ""
	}
	return actor
}

// actorStaffID reads the id from "staff:12"; 0 for every other actor.
func actorStaffID(actor string) uint {
	rest, ok := strings.CutPrefix(strings.TrimSpace(actor), "staff:")
	if !ok {
		return 0
	}
	id, err := strconv.ParseUint(rest, 10, 32)
	if err != nil {
		return 0
	}
	return uint(id)
}

// NameDeliveryHistoryActors fills in the names of the staff who changed a
// delivery, like NameBillHistoryActors does for a bill.
func NameDeliveryHistoryActors(businessID uint, history []DeliveryStatusHistory) error {
	events := make([]BillHistoryEvent, len(history))
	for i, entry := range history {
		events[i].Actor = entry.ChangedBy
	}
	if err := NameBillHistoryActors(businessID, events); err != nil {
		return err
	}
	for i := range history {
		history[i].ChangedByName = events[i].ActorName
	}
	return nil
}

// NameOrderCancelActors fills in who cancelled the cancelled orders of a list.
// Without one it costs no query.
func NameOrderCancelActors(businessID uint, orders []Order) error {
	var events []BillHistoryEvent
	var at []int
	for i := range orders {
		if orders[i].Status == OrderStatusOrderCancelled {
			events = append(events, BillHistoryEvent{Actor: orders[i].CancelledBy})
			at = append(at, i)
		}
	}
	if err := NameBillHistoryActors(businessID, events); err != nil {
		return err
	}
	for j, i := range at {
		orders[i].CancelledByName = events[j].ActorName
	}
	return nil
}
