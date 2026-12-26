package server

import (
	"errors"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/money"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// menuPrices holds the dishes of one venue, by the ID a bill line refers to. A
// dish without an ID goes by its name, as in the bill editor.
type menuPrices map[string]database.MenuItem

func loadMenuPrices(businessID uint) (menuPrices, error) {
	_, categories, err := database.GetMenuByBusinessID(businessID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	dishes := menuPrices{}
	for _, category := range categories {
		for _, dish := range category.Items {
			key := dish.ID
			if key == "" {
				key = dish.Name
			}
			dishes[key] = dish
		}
	}
	return dishes, nil
}

// lowers reports whether a line costs less than the menu says, options
// included. A dish the menu does not have cannot be checked, so it counts. The
// line's subtotal must be normalized.
func (dishes menuPrices) lowers(line database.BillItem) bool {
	dish, known := dishes[line.MenuItemID]
	if !known {
		return true
	}
	fair := database.BillItem{Price: dish.Price, Quantity: line.Quantity}
	for _, option := range line.Options {
		// The menu's price for an option it has; any other may only add.
		option.PriceChange = max(option.PriceChange, 0)
		for _, offered := range dish.Options {
			if (offered.ID != "" && offered.ID == option.ID) || (offered.ID == "" && offered.Name == option.Name) {
				option = offered
				break
			}
		}
		fair.Options = append(fair.Options, option)
	}
	fair.Options = services.WithoutRepeatedDiscounts(fair.Options)
	database.NormalizeBillItemLineMoney(&fair)
	return money.CentsFromMajor(line.Subtotal) < money.CentsFromMajor(fair.Subtotal)
}

// lowersAny applies lowers to the lines that are new, sell another dish or cost
// less per dish than the same line does now. A line that keeps its price stays,
// also when the menu changed since.
func (dishes menuPrices) lowersAny(current, next []database.BillItem) bool {
	before := make(map[string]database.BillItem, len(current))
	for _, line := range current {
		before[line.ID] = line
	}
	for _, line := range next {
		old, kept := before[line.ID]
		if kept && old.MenuItemID == line.MenuItemID &&
			money.CentsFromMajor(line.Subtotal)*int64(old.Quantity) >= money.CentsFromMajor(old.Subtotal)*int64(line.Quantity) {
			continue
		}
		if dishes.lowers(line) {
			return true
		}
	}
	return false
}
