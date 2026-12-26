package database

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrShiftOverlap: taking the shift would double-book the person. Like the
// warning of the shift editor it can be overridden, by asking again with
// allowOverlap.
var ErrShiftOverlap = errors.New("already works an overlapping shift")

// takenShifts selects the shifts of some staff members that a shift between two
// instants could overlap.
func takenShifts(tx *gorm.DB, businessID uint, staffIDs []uint, from, to time.Time) *gorm.DB {
	return tx.Model(&Shift{}).
		Where("business_id = ? AND staff_id IN ? AND starts_at > ? AND starts_at < ? AND ends_at > ?",
			businessID, staffIDs, from.Add(-maxShiftLength-time.Second), to, from)
}

// refuseShiftOverlapTx is ErrShiftOverlap when the person already works during
// the shift. includeDrafts also counts shifts that are not published, which only
// managers know about.
func refuseShiftOverlapTx(tx *gorm.DB, shift *Shift, staffID uint, includeDrafts bool) error {
	query := takenShifts(tx, shift.BusinessID, []uint{staffID}, shift.StartsAt, shift.EndsAt).Where("id <> ?", shift.ID)
	if !includeDrafts {
		query = query.Where("status <> ?", ShiftStatusPrivateDraft)
	}
	var overlapping int64
	if err := query.Limit(1).Count(&overlapping).Error; err != nil {
		return err
	}
	if overlapping > 0 {
		return ErrShiftOverlap
	}
	return nil
}

// checkTakerTx checks the shift an approval gives to somebody. It locks the staff
// row first, so two approvals for one person see each other. Deactivating staff
// takes the same row before their shifts.
func checkTakerTx(tx *gorm.DB, shift *Shift, staffID uint, allowOverlap bool) error {
	var locked []uint
	if err := tx.Model(&Staff{}).Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Where("id = ? AND business_id = ?", staffID, shift.BusinessID).Pluck("id", &locked).Error; err != nil {
		return err
	}
	if allowOverlap {
		return nil
	}
	return refuseShiftOverlapTx(tx, shift, staffID, true)
}

// coverageOffer is a listed shift and who would take it.
type coverageOffer struct {
	shiftID, takerID uint
	startsAt, endsAt time.Time
	includeDrafts    bool
	doubleBooks      *bool
}

// markDoubleBookings tells, for every listed shift, whether its taker already
// works then. One read for the whole list.
func markDoubleBookings(tx *gorm.DB, businessID uint, offers []coverageOffer) error {
	if len(offers) == 0 {
		return nil
	}
	from, to := offers[0].startsAt, offers[0].endsAt
	seen := map[uint]bool{}
	takers := make([]uint, 0, 1)
	for _, offer := range offers {
		if offer.startsAt.Before(from) {
			from = offer.startsAt
		}
		if offer.endsAt.After(to) {
			to = offer.endsAt
		}
		if !seen[offer.takerID] {
			seen[offer.takerID] = true
			takers = append(takers, offer.takerID)
		}
	}
	var shifts []struct {
		ID, StaffID      uint
		StartsAt, EndsAt time.Time
		Status           string
	}
	if err := takenShifts(tx, businessID, takers, from, to).
		Select("id, staff_id, starts_at, ends_at, status").Scan(&shifts).Error; err != nil {
		return err
	}
	for _, offer := range offers {
		for _, taken := range shifts {
			if taken.StaffID == offer.takerID && taken.ID != offer.shiftID &&
				taken.StartsAt.Before(offer.endsAt) && offer.startsAt.Before(taken.EndsAt) &&
				(offer.includeDrafts || taken.Status != ShiftStatusPrivateDraft) {
				*offer.doubleBooks = true
				break
			}
		}
	}
	return nil
}
