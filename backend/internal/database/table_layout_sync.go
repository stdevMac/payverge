package database

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// maxLayoutSeats is the highest seat count a floor plan accepts on publish.
const maxLayoutSeats = 99

// SetSeats changes the seat count together with the limits a published floor
// plan stored on the row: reservations use the lowest of them. It reports
// whether anything had to change, so resending the same number keeps a lower
// visible seat count that was set on the plan.
func (t *Table) SetSeats(seats int) bool {
	if seats <= 0 || (seats == t.Capacity && (t.MaxCapacity == nil || *t.MaxCapacity == seats)) {
		return false
	}
	t.Capacity = seats
	if t.MaxCapacity != nil {
		t.MaxCapacity = &seats
	}
	if t.VisibleSeatCount != nil {
		t.VisibleSeatCount = &seats
	}
	if t.MinCapacity != nil && *t.MinCapacity > seats {
		t.MinCapacity = &seats
	}
	return true
}

// UpdateTableAndLayout saves the table and copies a changed name or seat count
// into its floor plan, or the next publish would put the old value back. The
// draft revision moves, so an editor that is open gets the usual conflict
// instead of overwriting the change. The same goes for a reactivated table:
// an editor opened before does not show it and would save the plan without it.
func UpdateTableAndLayout(table *Table, nameChanged, seatsChanged, reactivated bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if table.SpaceID != nil && (nameChanged || seatsChanged || reactivated) {
			if err := patchTableInLayoutsTx(tx, table, nameChanged, seatsChanged); err != nil {
				return err
			}
		}
		if err := tx.Omit(clause.Associations).Save(table).Error; err != nil {
			return fmt.Errorf("failed to update table: %w", err)
		}
		return nil
	})
}

func patchTableInLayoutsTx(tx *gorm.DB, table *Table, nameChanged, seatsChanged bool) error {
	var spaces []RestaurantSpace
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "draft_revision", "draft_layout_json", "published_layout_json").
		Where("id = ? AND business_id = ?", *table.SpaceID, table.BusinessID).
		Find(&spaces).Error; err != nil {
		return fmt.Errorf("load space of table: %w", err)
	}
	if len(spaces) == 0 {
		return nil
	}
	space := spaces[0]
	updates := map[string]interface{}{}
	if draft, ok := patchTableInLayout(space.DraftLayoutJSON, table, nameChanged, seatsChanged); ok {
		updates["draft_layout_json"] = draft
		updates["draft_revision"] = space.DraftRevision + 1
	}
	if published, ok := patchTableInLayout(space.PublishedLayoutJSON, table, nameChanged, seatsChanged); ok {
		updates["published_layout_json"] = published
	}
	if len(updates) == 0 {
		return nil
	}
	updates["updated_at"] = time.Now().UTC()
	if err := tx.Model(&RestaurantSpace{}).Where("id = ?", space.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("update table in floor plan: %w", err)
	}
	return nil
}

// patchTableInLayout rewrites one table of a layout document and leaves every
// other field as stored. ok is false when the table is not in the document.
func patchTableInLayout(raw JSONRawMessage, table *Table, nameChanged, seatsChanged bool) (JSONRawMessage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var doc map[string]interface{}
	if err := decoder.Decode(&doc); err != nil {
		return nil, false
	}
	tables, _ := doc["tables"].([]interface{})
	found := false
	for _, item := range tables {
		entry, ok := item.(map[string]interface{})
		if !ok || fmt.Sprint(entry["table_id"]) != fmt.Sprint(table.ID) {
			continue
		}
		found = true
		if nameChanged {
			entry["name"] = table.Name
		}
		if seatsChanged {
			seats := min(table.Capacity, maxLayoutSeats)
			entry["max_capacity"] = seats
			entry["visible_seat_count"] = seats
			if number, ok := entry["min_capacity"].(json.Number); ok {
				if lowest, err := number.Int64(); err == nil && lowest > int64(seats) {
					entry["min_capacity"] = seats
				}
			}
		}
	}
	if !found {
		return nil, false
	}
	patched, err := json.Marshal(doc)
	if err != nil {
		return nil, false
	}
	return patched, true
}

// ListInactiveTableIDs returns the ids of deactivated and deleted tables.
func ListInactiveTableIDs(businessID uint) (map[uint]bool, error) {
	var ids []uint
	if err := db.Model(&Table{}).Where("business_id = ? AND is_active = ?", businessID, false).
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list inactive tables: %w", err)
	}
	out := make(map[uint]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// LastSpaceLayoutEventAt returns when this action last happened to the floor
// plan, or the zero time when that was never recorded.
func LastSpaceLayoutEventAt(businessID, spaceID uint, action string) (time.Time, error) {
	var events []SpaceLayoutAuditEvent
	if err := db.Select("created_at").
		Where("business_id = ? AND space_id = ? AND action = ?", businessID, spaceID, action).
		Order("id DESC").Limit(1).Find(&events).Error; err != nil {
		return time.Time{}, fmt.Errorf("last layout event: %w", err)
	}
	if len(events) == 0 {
		return time.Time{}, nil
	}
	return events[0].CreatedAt, nil
}

// GetTablesByIDs returns the tables of a business with these ids, deleted
// ones included.
func GetTablesByIDs(businessID uint, ids []uint) ([]Table, error) {
	var tables []Table
	if len(ids) == 0 {
		return tables, nil
	}
	if err := db.Where("business_id = ? AND id IN ?", businessID, ids).Find(&tables).Error; err != nil {
		return nil, fmt.Errorf("get tables by ids: %w", err)
	}
	return tables, nil
}
