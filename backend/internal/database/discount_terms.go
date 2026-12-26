package database

// TermsOfOffer is what offer gives now, to keep on the discount line it prices.
func TermsOfOffer(offer Offer) *DiscountTerms {
	terms := &DiscountTerms{
		DiscountType:  offer.DiscountType,
		DiscountValue: offer.DiscountValue,
		ApplicableTo:  offer.ApplicableTo,
	}
	if offer.TargetID != nil {
		terms.TargetID = *offer.TargetID
	}
	return terms
}

// offer is the offer as it was when the line was priced.
func (terms DiscountTerms) offer() *Offer {
	return &Offer{
		DiscountType:  terms.DiscountType,
		DiscountValue: terms.DiscountValue,
		ApplicableTo:  terms.ApplicableTo,
		TargetID:      &terms.TargetID,
	}
}

// KeepStoredDiscountTerms puts the terms of the stored lines on lines that come
// from a request, and drops any the request made up.
func KeepStoredDiscountTerms(items, stored []BillItem) {
	termsByID := make(map[string]*DiscountTerms, len(stored))
	for i := range stored {
		if stored[i].DiscountTerms != nil {
			termsByID[stored[i].ID] = stored[i].DiscountTerms
		}
	}
	for i := range items {
		items[i].DiscountTerms = nil
		if items[i].ItemType == billItemTypeDiscount {
			items[i].DiscountTerms = termsByID[items[i].ID]
		}
	}
}
