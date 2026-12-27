package server

import (
	"errors"
	"slices"
	"strings"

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

// menuOption finds an option of a line on the menu, by its ID or else by its
// name: a paid option must not become free by leaving out its ID.
func menuOption(dish database.MenuItem, option database.MenuItemOption) *database.MenuItemOption {
	sameID := func(offered database.MenuItemOption) bool { return offered.ID != "" && offered.ID == option.ID }
	sameName := func(offered database.MenuItemOption) bool {
		return strings.EqualFold(strings.TrimSpace(offered.Name), strings.TrimSpace(option.Name))
	}
	i := slices.IndexFunc(dish.Options, sameID)
	if i < 0 {
		i = slices.IndexFunc(dish.Options, sameName)
	}
	if i < 0 {
		return nil
	}
	return &dish.Options[i]
}

// nameLine gives a line and its options the names the menu has for them. A line
// for a dish the menu does not have keeps its name; it needs a manager anyway.
func (dishes menuPrices) nameLine(line *database.BillItem) {
	dish, known := dishes[line.MenuItemID]
	if !known {
		return
	}
	line.Name = dish.Name
	line.Options = slices.Clone(line.Options)
	for i := range line.Options {
		if offered := menuOption(dish, line.Options[i]); offered != nil {
			line.Options[i].Name = offered.Name
		}
	}
}

// nameLines applies nameLine to the lines that are new or sell another dish or
// other options. A line that stays keeps the names it was sold under.
func (dishes menuPrices) nameLines(current, next []database.BillItem) []database.BillItem {
	before := make(map[string]database.BillItem, len(current))
	for _, line := range current {
		before[line.ID] = line
	}
	named := slices.Clone(next)
	for i := range named {
		line := &named[i]
		old, kept := before[line.ID]
		if kept && line.MenuItemID == "" {
			line.MenuItemID = old.MenuItemID
		}
		sameDish := kept && line.MenuItemID == old.MenuItemID
		if !sameDish || (line.Options != nil && !sameOptions(line.Options, old.Options)) {
			dishes.nameLine(line)
		}
		if sameDish {
			line.Name = old.Name
		}
	}
	return named
}

func sameOptions(a, b []database.MenuItemOption) bool {
	return slices.EqualFunc(a, b, func(a, b database.MenuItemOption) bool { return a.ID == b.ID && a.Name == b.Name })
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
		if offered := menuOption(dish, option); offered != nil {
			option = *offered
		}
		fair.Options = append(fair.Options, option)
	}
	fair.Options = services.WithoutRepeatedDiscounts(fair.Options)
	database.NormalizeBillItemLineMoney(&fair)
	return money.CentsFromMajor(line.Subtotal) < money.CentsFromMajor(fair.Subtotal)
}

// lowersAny applies lowers to the lines that are new, sell another dish or other
// options, or cost less per dish than the same line does now. A line that keeps
// its price stays, also when the menu changed since.
func (dishes menuPrices) lowersAny(current, next []database.BillItem) bool {
	before := make(map[string]database.BillItem, len(current))
	for _, line := range current {
		before[line.ID] = line
	}
	for _, line := range next {
		old, kept := before[line.ID]
		if kept && old.MenuItemID == line.MenuItemID && sameOptions(old.Options, line.Options) &&
			money.CentsFromMajor(line.Subtotal)*int64(old.Quantity) >= money.CentsFromMajor(old.Subtotal)*int64(line.Quantity) {
			continue
		}
		if dishes.lowers(line) {
			return true
		}
	}
	return false
}
