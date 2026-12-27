package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/money"

	"gorm.io/gorm"
)

// billItemOfferID resolves the offer a discount line was derived from, via
// source_offer_id or the legacy "offer:<id>" menu_item_id marker.
func billItemOfferID(item *BillItem) (uint, bool) {
	if item.ItemType != "discount" {
		return 0, false
	}
	if item.SourceOfferID != nil && *item.SourceOfferID != 0 {
		return *item.SourceOfferID, true
	}
	if rest, ok := strings.CutPrefix(strings.TrimSpace(item.MenuItemID), "offer:"); ok {
		if id, err := strconv.ParseUint(rest, 10, 64); err == nil && id != 0 {
			return uint(id), true
		}
	}
	return 0, false
}

func billLineIsDiscountBasis(item *BillItem) bool {
	return item.ItemType == "menu_item" || item.ItemType == "bundle"
}

// billLineCategoryLookup maps a bill line back to its menu category for
// category-targeted offers. Mirrors buildMenuLookups in the promotion pricing
// service: the key is the category ID when present, else the category name.
type billLineCategoryLookup func(menuItemID, name string) (categoryKey, categoryName string)

func buildBillCategoryLookupTx(tx *gorm.DB, businessID uint) (billLineCategoryLookup, error) {
	type categoryRef struct {
		key  string
		name string
	}
	byID := map[string]categoryRef{}
	byName := map[string]categoryRef{}

	var menu Menu
	if err := tx.Where("business_id = ? AND is_active = ?", businessID, true).First(&menu).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// No menu: category-targeted offers simply match nothing.
			return func(string, string) (string, string) { return "", "" }, nil
		}
		return nil, fmt.Errorf("failed to load menu for discount recompute: %w", err)
	}
	var categories []MenuCategory
	if strings.TrimSpace(menu.Categories) != "" {
		if err := json.Unmarshal([]byte(menu.Categories), &categories); err != nil {
			return nil, fmt.Errorf("failed to parse menu for discount recompute: %w", err)
		}
	}
	for _, category := range categories {
		name := strings.TrimSpace(category.Name)
		key := strings.TrimSpace(category.ID)
		if key == "" {
			key = name
		}
		ref := categoryRef{key: key, name: name}
		for _, item := range category.Items {
			if id := strings.TrimSpace(item.ID); id != "" {
				byID[id] = ref
			}
			if n := strings.ToLower(strings.TrimSpace(item.Name)); n != "" {
				byName[n] = ref
			}
		}
	}
	return func(menuItemID, name string) (string, string) {
		if ref, ok := byID[strings.TrimSpace(menuItemID)]; ok {
			return ref.key, ref.name
		}
		if ref, ok := byName[strings.ToLower(strings.TrimSpace(name))]; ok {
			return ref.key, ref.name
		}
		return "", ""
	}, nil
}

// offerMatchesBillLine mirrors the targeting rules in ApplyPromotionsToOrder so
// a recomputed discount uses the same eligibility as the original application.
func offerMatchesBillLine(offer *Offer, item *BillItem, categoryOf billLineCategoryLookup) bool {
	targetID := ""
	if offer.TargetID != nil {
		targetID = strings.TrimSpace(*offer.TargetID)
	}
	switch offer.ApplicableTo {
	case "all", "":
		return true
	case "item":
		catalogID := strings.TrimSpace(item.MenuItemID)
		return item.ItemType == "menu_item" && catalogID != "" && catalogID == targetID
	case "bundle":
		return item.ItemType == "bundle" &&
			item.BundleID != nil &&
			strconv.FormatUint(uint64(*item.BundleID), 10) == targetID
	case "category":
		if item.ItemType != "menu_item" {
			return false
		}
		key, name := categoryOf(item.MenuItemID, item.Name)
		return strings.EqualFold(strings.TrimSpace(key), targetID) ||
			(name != "" && strings.EqualFold(strings.TrimSpace(name), targetID))
	}
	return false
}

// offerScopeIsCheckWide reports whether the offer targets the whole check
// rather than specific plates. "" is the legacy scope the offer form persisted
// by default, so it is treated exactly like "all" (mirrors the eligibility
// switch above and ApplyPromotionsToOrder).
func offerScopeIsCheckWide(applicableTo string) bool {
	return applicableTo == "all" || applicableTo == ""
}

// offerRawDiscountCents mirrors the discount math in ApplyPromotionsToOrder.
// qualifyingQty is the sum of Quantity on matching billable lines; percentage
// offers ignore it because eligibleCents already scales with quantity, and
// check-wide fixed offers ignore it because "$X off the check" is one discount
// per check no matter how many plates qualify. Percentages round for the
// billing currency.
func offerRawDiscountCents(offer *Offer, eligibleCents int64, qualifyingQty int, currency string) int64 {
	switch offer.DiscountType {
	case "percentage":
		basisPoints := int64(math.Round(offer.DiscountValue * 100))
		if basisPoints < 0 {
			return 0
		}
		if basisPoints > 10000 {
			basisPoints = 10000
		}
		return money.BasisPointsCents(eligibleCents, basisPoints, currency)
	case "fixed":
		if qualifyingQty <= 0 {
			return 0
		}
		if offerScopeIsCheckWide(offer.ApplicableTo) {
			return money.CentsFromMajor(offer.DiscountValue)
		}
		return money.CentsFromMajor(offer.DiscountValue) * int64(qualifyingQty)
	}
	return 0
}

// billDiscountCohort is the set of lines an offer was priced against: those of
// one order or, for lines without an order, of the bill they were on before a
// merge (DiscountGroup).
type billDiscountCohort struct {
	orderID uint
	group   string
}

func billDiscountCohortOf(item *BillItem) billDiscountCohort {
	if item.OrderID != nil && *item.OrderID != 0 {
		return billDiscountCohort{orderID: *item.OrderID}
	}
	return billDiscountCohort{group: item.DiscountGroup}
}

// discountBasis is what a cohort has to discount, in cents and quantity.
type discountBasis struct {
	cents int64
	qty   int
}

func discountBasisOf(items []BillItem, cohort billDiscountCohort, matches func(*BillItem) bool) discountBasis {
	var basis discountBasis
	for i := range items {
		line := &items[i]
		if !billLineIsDiscountBasis(line) || billDiscountCohortOf(line) != cohort {
			continue
		}
		cents := money.CentsFromMajor(line.Subtotal)
		if cents <= 0 || !matches(line) {
			continue
		}
		basis.cents += cents
		if line.Quantity > 0 {
			basis.qty += line.Quantity
		}
	}
	return basis
}

// scaledOfferDiscountCents carries the discount a guest was given over to the
// changed lines when the offer no longer explains it. The offer's current type
// says nothing about the terms it had, so the discount keeps its share of the
// eligible subtotal: a smaller order never gets a larger share off. A discount
// larger than what the offer now covers was given on other dishes and follows
// the whole cohort. limit is what the discount may not exceed.
func scaledOfferDiscountCents(given int64, before, after, allBefore, allAfter discountBasis, currency string) (cents, limit int64) {
	if given > before.cents {
		before, after = allBefore, allAfter
	}
	if before.cents <= 0 {
		return given, after.cents
	}
	return scaleCents(given, after.cents, before.cents, currency), after.cents
}

// scaleCents rounds once, to the smallest amount the currency can be charged in.
func scaleCents(cents, numerator, denominator int64, currency string) int64 {
	unit := int64(1)
	if money.ChargesWholeUnits(currency) {
		unit = 100
	}
	return int64(math.Round(float64(cents)*float64(numerator)/float64(denominator*unit))) * unit
}

// recomputeBillOfferDiscountsTx rewrites the offer-derived discount lines of
// the order whose line changed (L2-3: a derived discount must never stay frozen
// while the lines under it change). before holds the lines as they were, items
// as they are now, and changed is the edited or removed line.
//
// Offers are applied per order at pricing time, so only the discounts in the
// changed line's cohort are touched. Percentage offers re-derive from the
// cohort's eligible subtotal; plate-scoped fixed offers scale by qualifying
// quantity while check-wide ones stay at their configured value; all re-cap to
// what the cohort can still absorb, and a line whose discount falls to zero is
// dropped. Discount lines with no resolvable offer (legacy or manual) are left
// exactly as they are.
//
// A line keeps the terms its offer had when the guests ordered, so an edited or
// deleted offer changes nothing. Lines from before the terms were stored go by
// the offer as it is now. When the terms do not yield the discount the line had
// before the change, the guests keep the share they were given.
func recomputeBillOfferDiscountsTx(tx *gorm.DB, businessID uint, currency string, before, items []BillItem, changed BillItem) ([]BillItem, error) {
	own := billDiscountCohortOf(&changed)
	offerOfLine := map[string]*Offer{}
	linesOfOffer := map[uint][]string{}
	for i := range items {
		id, ok := billItemOfferID(&items[i])
		if !ok || billDiscountCohortOf(&items[i]) != own {
			continue
		}
		if terms := items[i].DiscountTerms; terms != nil {
			offerOfLine[items[i].ID] = terms.offer()
		} else {
			linesOfOffer[id] = append(linesOfOffer[id], items[i].ID)
		}
	}
	if len(offerOfLine) == 0 && len(linesOfOffer) == 0 {
		return items, nil
	}

	if len(linesOfOffer) > 0 {
		var offerRows []Offer
		if err := tx.Where("business_id = ? AND id IN ?", businessID, slices.Collect(maps.Keys(linesOfOffer))).Find(&offerRows).Error; err != nil {
			return nil, fmt.Errorf("failed to load offers for discount recompute: %w", err)
		}
		for i := range offerRows {
			for _, lineID := range linesOfOffer[offerRows[i].ID] {
				offerOfLine[lineID] = &offerRows[i]
			}
		}
	}
	needsCategories := false
	for _, offer := range offerOfLine {
		needsCategories = needsCategories || offer.ApplicableTo == "category"
	}

	categoryOf := billLineCategoryLookup(func(string, string) (string, string) { return "", "" })
	if needsCategories {
		lookup, err := buildBillCategoryLookupTx(tx, businessID)
		if err != nil {
			return nil, err
		}
		categoryOf = lookup
	}

	// Remaining discountable capacity, consumed in bill-line order so stacked
	// offers can never discount more than the cohort's items are worth.
	anyLine := func(*BillItem) bool { return true }
	allBefore, allAfter := discountBasisOf(before, own, anyLine), discountBasisOf(items, own, anyLine)
	remainingCap := allAfter.cents

	// What each line gave before the change, and what was left for it to give.
	type givenDiscount struct{ cents, room int64 }
	given := map[string]givenDiscount{}
	roomBefore := allBefore.cents
	for i := range before {
		if _, ok := billItemOfferID(&before[i]); !ok || billDiscountCohortOf(&before[i]) != own {
			continue
		}
		cents := -money.CentsFromMajor(before[i].Subtotal)
		given[before[i].ID] = givenDiscount{cents: cents, room: roomBefore}
		roomBefore -= min(max(cents, 0), roomBefore)
	}

	result := make([]BillItem, 0, len(items))
	for i := range items {
		item := items[i]
		if _, traceable := billItemOfferID(&item); !traceable || billDiscountCohortOf(&item) != own {
			result = append(result, item)
			continue
		}

		offer, known := offerOfLine[item.ID]
		if !known {
			// The offer row is gone (or belongs to another business): the frozen
			// amount cannot be re-derived. Keep the line but still consume cohort
			// capacity so later recomputed lines cannot overdraw the bill.
			if consumed := -money.CentsFromMajor(item.Subtotal); consumed > 0 {
				remainingCap -= min(consumed, remainingCap)
			}
			result = append(result, item)
			continue
		}

		matches := func(line *BillItem) bool { return offerMatchesBillLine(offer, line, categoryOf) }
		eligible := discountBasisOf(items, own, matches)
		limit := eligible.cents
		discountCents := offerRawDiscountCents(offer, eligible.cents, eligible.qty, currency)
		if was, ok := given[item.ID]; ok && was.cents > 0 {
			eligibleBefore := discountBasisOf(before, own, matches)
			derived := min(offerRawDiscountCents(offer, eligibleBefore.cents, eligibleBefore.qty, currency), eligibleBefore.cents, was.room)
			if derived != was.cents {
				discountCents, limit = scaledOfferDiscountCents(was.cents, eligibleBefore, eligible, allBefore, allAfter, currency)
			}
		}
		discountCents = min(discountCents, limit, remainingCap)
		if discountCents <= 0 {
			// Nothing left to discount in this cohort — drop the line.
			continue
		}
		remainingCap -= discountCents

		amount := money.MajorFromCents(discountCents)
		item.Price = -amount
		item.Subtotal = -amount
		item.Quantity = 1
		result = append(result, item)
	}

	return result, nil
}
