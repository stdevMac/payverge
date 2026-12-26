package database

import (
	"fmt"
	"math"
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// BillHistoryEventPointsReturned: a refund in full gave a guest back the
	// points used on the bill. BillHistoryEventPointsRetaken: the money came
	// back, so the points are used again. Details hold "points".
	BillHistoryEventPointsReturned = "loyalty.points_returned"
	BillHistoryEventPointsRetaken  = "loyalty.points_retaken"
)

// SyncBillLoyaltyTx brings the loyalty of a bill's guests in line with what is
// left paid on it, after a refund, a dispute, a dispute that was won or a new
// payment:
//
//   - The visit loses the share of its spending and points that went back, and a
//     bill refunded in full is no visit. The customer's totals and tier follow.
//     Points the guest already spent are not taken.
//   - Points used on a settled bill come back once nothing is left paid on it.
//
// Both undo themselves when the money returns, and repeating a call changes
// nothing. paidBefore is what was paid before this change. The caller holds the
// bill's row lock. customer_businesses is locked before customer_visits.
func SyncBillLoyaltyTx(tx *gorm.DB, bill *Bill, paidBefore, paid int64, status BillStatus) error {
	paid = max(paid, 0)
	giveBack := paid <= billPaymentAmountTolerance && paidBefore > billPaymentAmountTolerance &&
		billStatusIsSettled(status) && int64(bill.LoyaltyPointsRedeemed) > bill.LoyaltyPointsReturned
	takeAgain := paid > billPaymentAmountTolerance && bill.LoyaltyPointsReturned > 0
	usedPoints := bill.LoyaltyRedeemedByCustomerID != nil && (giveBack || takeAgain)

	var visitLinks []uint
	if bill.CRMCustomerID != nil {
		if err := tx.Model(&CustomerVisit{}).Where("bill_id = ?", bill.ID).
			Order("id").Limit(1).Pluck("customer_business_id", &visitLinks).Error; err != nil {
			return fmt.Errorf("failed to find the visit of bill %d: %w", bill.ID, err)
		}
	}
	if len(visitLinks) == 0 && !usedPoints {
		return nil
	}

	where := tx.Where("id IN ?", visitLinks)
	if usedPoints {
		where = where.Or("customer_id = ? AND business_id = ?", *bill.LoyaltyRedeemedByCustomerID, bill.BusinessID)
	}
	var customers []CustomerBusiness
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "customer_id", "business_id", "loyalty_points", "total_spent", "visit_count").
		Where(where).Order("id").Find(&customers).Error; err != nil {
		return fmt.Errorf("failed to lock the guests of bill %d: %w", bill.ID, err)
	}
	for i := range customers {
		customer := &customers[i]
		if usedPoints && customer.CustomerID == *bill.LoyaltyRedeemedByCustomerID && customer.BusinessID == bill.BusinessID {
			if err := syncUsedPointsTx(tx, bill, customer, giveBack); err != nil {
				return err
			}
		}
		if len(visitLinks) > 0 && customer.ID == visitLinks[0] {
			if err := syncVisitTx(tx, bill, customer, paid); err != nil {
				return err
			}
		}
	}
	return nil
}

// syncUsedPointsTx returns the points used on the bill, or takes back what it
// returned earlier as far as the guest still has them.
func syncUsedPointsTx(tx *gorm.DB, bill *Bill, customer *CustomerBusiness, giveBack bool) error {
	event, sign := BillHistoryEventPointsReturned, int64(1)
	points := int64(bill.LoyaltyPointsRedeemed) - bill.LoyaltyPointsReturned
	if !giveBack {
		event, sign = BillHistoryEventPointsRetaken, -1
		points = min(bill.LoyaltyPointsReturned, int64(max(customer.LoyaltyPoints, 0)))
	}
	if points == 0 {
		return nil
	}
	bill.LoyaltyPointsReturned += sign * points
	customer.LoyaltyPoints += int(sign * points)
	if err := tx.Model(&Bill{}).Where("id = ?", bill.ID).
		UpdateColumn("loyalty_points_returned", bill.LoyaltyPointsReturned).Error; err != nil {
		return fmt.Errorf("failed to note the returned points of bill %d: %w", bill.ID, err)
	}
	if err := tx.Model(&CustomerBusiness{}).Where("id = ?", customer.ID).
		Update("loyalty_points", customer.LoyaltyPoints).Error; err != nil {
		return fmt.Errorf("failed to return used points: %w", err)
	}
	if err := tx.Create(&BillHistoryEvent{
		BillID: bill.ID, BusinessID: bill.BusinessID, EventType: event, Actor: "system",
		Details: map[string]interface{}{"points": points},
	}).Error; err != nil {
		return fmt.Errorf("failed to record returned points: %w", err)
	}
	return nil
}

// syncVisitTx moves what refunds took back from the bill's visit to what is
// missing on the bill now. What was already missing when this was introduced
// (RefundBaselineCents) is never taken.
func syncVisitTx(tx *gorm.DB, bill *Bill, customer *CustomerBusiness, paid int64) error {
	var visit CustomerVisit
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "amount_spent", "points_earned", "reversed_amount_cents", "reversed_points", "refund_baseline_cents").
		Where("bill_id = ? AND customer_business_id = ?", bill.ID, customer.ID).Order("id").First(&visit).Error; err != nil {
		return fmt.Errorf("failed to lock the visit of bill %d: %w", bill.ID, err)
	}
	spent := int64(math.Round(visit.AmountSpent * 100))
	missing := max(spent-paid, 0)
	if missing <= billPaymentAmountTolerance {
		missing = 0
	}
	baseline := min(visit.RefundBaselineCents, missing)
	was, now := visit.ReversedAmountCents, missing-baseline
	if now == was && baseline == visit.RefundBaselineCents {
		return nil
	}

	earned, taken := int64(visit.PointsEarned), visit.ReversedPoints
	if now > was {
		due := earned*now/spent - earned*was/spent
		taken += min(due, int64(max(customer.LoyaltyPoints, 0)))
	} else if was > 0 {
		taken = taken * now / was
	}
	if err := tx.Model(&CustomerVisit{}).Where("id = ?", visit.ID).UpdateColumns(map[string]interface{}{
		"reversed_amount_cents": now,
		"reversed_points":       taken,
		"refund_baseline_cents": baseline,
	}).Error; err != nil {
		return fmt.Errorf("failed to reverse the visit of bill %d: %w", bill.ID, err)
	}
	if now == was {
		return nil
	}

	total := max(int64(math.Round(customer.TotalSpent*100))+was-now, 0)
	updates := map[string]interface{}{
		"total_spent":    float64(total) / 100,
		"loyalty_points": customer.LoyaltyPoints + int(visit.ReversedPoints-taken),
	}
	wasGone := was > 0 && was+visit.RefundBaselineCents >= spent
	isGone := now > 0 && now+baseline >= spent
	if isGone && !wasGone {
		updates["visit_count"] = max(customer.VisitCount-1, 0)
	} else if wasGone && !isGone {
		updates["visit_count"] = customer.VisitCount + 1
	}
	var tiers []LoyaltyTier
	if err := tx.Where("loyalty_program_id IN (?)", tx.Model(&LoyaltyProgram{}).Select("id").Where("business_id = ?", bill.BusinessID)).
		Find(&tiers).Error; err != nil {
		return fmt.Errorf("failed to load loyalty tiers: %w", err)
	}
	if len(tiers) > 0 {
		updates["loyalty_tier"] = LoyaltyTierForSpend(total, tiers)
	}
	if err := tx.Model(&CustomerBusiness{}).Where("id = ?", customer.ID).Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update the guest of bill %d after a refund: %w", bill.ID, err)
	}
	return nil
}

// LoyaltyTierForSpend returns the name of the highest tier a lifetime spend
// reaches, or "" below all of them.
func LoyaltyTierForSpend(lifetimeSpentCents int64, tiers []LoyaltyTier) string {
	highestFirst := append([]LoyaltyTier(nil), tiers...)
	sort.Slice(highestFirst, func(i, j int) bool {
		return highestFirst[i].MinLifetimeSpentCents > highestFirst[j].MinLifetimeSpentCents
	})
	for _, tier := range highestFirst {
		if lifetimeSpentCents >= tier.MinLifetimeSpentCents {
			return tier.Name
		}
	}
	return ""
}
