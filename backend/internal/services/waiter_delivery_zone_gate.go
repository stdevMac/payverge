package services

import "encoding/json"

// DeliveryFeeRange is the lowest and highest fee, in cents, that the venue's
// active zones charge.
type DeliveryFeeRange struct {
	Low  int64
	High int64
}

// InHouseDeliveryFees returns what in-house delivery costs, and whether any
// active delivery zone can match a guest address, i.e. whether in-house checkout
// is reachable at all.
//
// The second answer is the gate the public storefront applies (issue #714): the
// quote/create path cannot place an order when no active zone has usable
// boundaries. Both use zoneCoverageReady, so the waiter and the storefront
// agree. The fee comes from the zones because a matched zone's fee replaces the
// flat fee (computeDeliveryFee).
func (s *DeliveryService) InHouseDeliveryFees(businessID uint) (DeliveryFeeRange, bool) {
	var fees DeliveryFeeRange
	if s == nil || s.db == nil {
		return fees, false
	}
	var rows []struct {
		Boundaries  string
		DeliveryFee int64
	}
	if err := s.db.Table("delivery_zones").
		Select("boundaries", "delivery_fee").
		Where("business_id = ? AND is_active = ?", businessID, true).
		Limit(publicDeliveryZoneLimit).
		Find(&rows).Error; err != nil {
		return fees, false
	}
	reachable := false
	for _, row := range rows {
		if !zoneCoverageReady(DeliveryZoneDTO{IsActive: true, Boundaries: json.RawMessage(row.Boundaries)}) {
			continue
		}
		if !reachable || row.DeliveryFee < fees.Low {
			fees.Low = row.DeliveryFee
		}
		if row.DeliveryFee > fees.High {
			fees.High = row.DeliveryFee
		}
		reachable = true
	}
	return fees, reachable
}
