package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func menuPriceVenue(t *testing.T) (*database.Business, *database.Bill, *database.Staff) {
	t.Helper()
	business := newReductionVenue(t)
	raw, err := json.Marshal([]database.MenuCategory{{ID: "c", Name: "Mains", Items: []database.MenuItem{
		{ID: "steak", Name: "Steak", Price: 10, IsAvailable: true, Options: []database.MenuItemOption{
			{ID: "xl", Name: "XL", PriceChange: 4}, {ID: "small", Name: "Small", PriceChange: -3},
		}},
		{ID: "old", Name: "Old price", Price: 12.255, IsAvailable: true},
		{Name: "No id", Price: 5, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Create(&database.Menu{BusinessID: business.ID, Categories: string(raw), IsActive: true, Version: 1}).Error)
	return business, createBillSSEOpenBill(t, business.ID, 0), reductionStaff(t, business, database.StaffRoleServer)
}

func TestAWaiterCannotAddADishBelowItsMenuPrice(t *testing.T) {
	business, bill, waiter := menuPriceVenue(t)
	manager := reductionStaff(t, business, database.StaffRoleManager)
	require.NoError(t, database.SetStaffPin(manager.ID, "4821"))
	xl := func(change float64) []map[string]any {
		return []map[string]any{{"id": "xl", "name": "XL", "price_change": change}}
	}
	small := []map[string]any{{"id": "small", "name": "Small", "price_change": -3}}
	path := fmt.Sprintf("/bills/%d/items", bill.ID)

	for _, tc := range []struct {
		name  string
		line  map[string]any
		lower bool
	}{
		{"menu price", map[string]any{"menu_item_id": "steak", "price": 10}, false},
		{"above it", map[string]any{"menu_item_id": "steak", "price": 11}, false},
		{"almost nothing", map[string]any{"menu_item_id": "steak", "price": 0.01}, true},
		{"one cent less", map[string]any{"menu_item_id": "steak", "price": 9.99}, true},
		{"paid option", map[string]any{"menu_item_id": "steak", "price": 10, "options": xl(4)}, false},
		{"option made free", map[string]any{"menu_item_id": "steak", "price": 10, "options": xl(0)}, true},
		{"option that takes the price off", map[string]any{"menu_item_id": "steak", "price": 10, "options": xl(-9.99)}, true},
		{"option nobody offers", map[string]any{"menu_item_id": "steak", "price": 10,
			"options": []map[string]any{{"id": "zzz", "name": "Nothing", "price_change": -5}}}, true},
		{"the menu's own cheaper size", map[string]any{"menu_item_id": "steak", "price": 10, "options": small}, false},
		{"stored finer price", map[string]any{"menu_item_id": "old", "price": 12.255}, false},
		{"a dish without an id goes by its name", map[string]any{"menu_item_id": "No id", "price": 5}, false},
		{"a dish of another venue", map[string]any{"menu_item_id": "elsewhere", "price": 0.01}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.line["name"], tc.line["quantity"] = "Dish", 2
			w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPost, path, tc.line)
			if !tc.lower {
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				return
			}
			requireAsksForAManager(t, w.Code, w.Body.Bytes())
			w = performBusinessJSONRequest(t, reductionRouter(manager), http.MethodPost, path, tc.line)
			require.Equal(t, http.StatusForbidden, w.Code)
			require.Contains(t, w.Body.String(), `"pin_required"`)
			w = sendWithPin(t, reductionRouter(manager), http.MethodPost, path, tc.line, "4821")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var filed database.CompVoidAudit
			require.NoError(t, database.GetDB().Order("id DESC").First(&filed).Error)
			require.Equal(t, "comp", filed.Action)
			require.Equal(t, "bill_item", filed.TargetType)
			require.Equal(t, business.ID, filed.BusinessID)
			w = performBusinessJSONRequest(t, reductionRouter(nil), http.MethodPost, path, tc.line)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		})
	}
}

// The other route that writes bill lines must not be the way around it.
func TestAWaiterCannotSaveLinesBelowTheMenuPrice(t *testing.T) {
	business, _, waiter := menuPriceVenue(t)
	line := func(id, dish string, price float64, quantity int) map[string]any {
		return map[string]any{"id": id, "menu_item_id": dish, "name": "Dish", "price": price, "quantity": quantity, "subtotal": price * float64(quantity)}
	}
	const kept, added = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for name, tc := range map[string]struct {
		lines []map[string]any
		lower bool
	}{
		"nothing changed":               {[]map[string]any{line(kept, "steak", 8, 1)}, false},
		"more of the same at its price": {[]map[string]any{line(kept, "steak", 8, 2)}, false},
		"more for the same money":       {[]map[string]any{line(kept, "steak", 1.6, 5)}, true},
		"another dish at this price":    {[]map[string]any{line(kept, "old", 8, 1)}, true},
		"new line at the menu price":    {[]map[string]any{line(kept, "steak", 8, 1), line(added, "steak", 10, 1)}, false},
		"new line for a cent":           {[]map[string]any{line(kept, "steak", 8, 1), line(added, "steak", 0.01, 1)}, true},
		"new line nobody sells":         {[]map[string]any{line(kept, "steak", 8, 1), line(added, "", 0.01, 1)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			bill := createBillSSEOpenBill(t, business.ID, 800)
			// Sold at 8 before the price went up.
			raw, err := json.Marshal([]database.BillItem{{ID: kept, MenuItemID: "steak", Name: "Dish", Price: 8, Quantity: 1, Subtotal: 8}})
			require.NoError(t, err)
			require.NoError(t, database.GetDB().Model(bill).Update("items", string(raw)).Error)
			w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{"items": tc.lines})
			if tc.lower {
				requireAsksForAManager(t, w.Code, w.Body.Bytes())
			} else {
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			}
			require.NoError(t, database.GetDB().Exec("DELETE FROM bill_items").Error)
		})
	}
}

// BenchmarkMenuPriceCheck is the step that a dish added by staff gained: it
// reads the menu once. The owner skips it.
func BenchmarkMenuPriceCheck(b *testing.B) {
	db := setupStaffHandlerTestDBForTB(b)
	require.NoError(b, db.AutoMigrate(&database.Menu{}))
	menu := make([]database.MenuCategory, 10)
	for i := range menu {
		menu[i] = database.MenuCategory{ID: fmt.Sprintf("c%d", i), Name: "Mains"}
		for j := range 20 {
			menu[i].Items = append(menu[i].Items, database.MenuItem{
				ID: fmt.Sprintf("dish-%d-%d", i, j), Name: "Dish", Description: "Grilled, with a side of the day", Price: 10, IsAvailable: true,
				Options: []database.MenuItemOption{{ID: "xl", Name: "XL", PriceChange: 4}},
			})
		}
	}
	raw, err := json.Marshal(menu)
	require.NoError(b, err)
	require.NoError(b, db.Create(&database.Menu{BusinessID: 1, Categories: string(raw), IsActive: true, Version: 1}).Error)
	line := database.BillItem{MenuItemID: "dish-9-19", Price: 10, Quantity: 2, Subtotal: 20}
	b.ReportAllocs()
	for b.Loop() {
		dishes, err := loadMenuPrices(1)
		if err != nil || dishes.lowers(line) {
			b.Fatal("the menu price must pass", err)
		}
	}
}

// A cheap dish under the name of an expensive one would pass the price check and
// the guests would read "Steak 2.00" on the bill.
func TestAWaiterCannotSellADishUnderAnotherName(t *testing.T) {
	business, _, waiter := menuPriceVenue(t)
	const kept, added = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	xl := func(id, name string, change float64) []database.MenuItemOption {
		return []database.MenuItemOption{{ID: id, Name: name, PriceChange: change}}
	}
	open := func(t *testing.T) *database.Bill {
		bill := createBillSSEOpenBill(t, business.ID, 1000)
		raw, err := json.Marshal([]database.BillItem{{ID: kept, MenuItemID: "steak", Name: "Steak of last week", Price: 10, Quantity: 1, Subtotal: 10}})
		require.NoError(t, err)
		require.NoError(t, database.GetDB().Model(bill).Update("items", string(raw)).Error)
		t.Cleanup(func() { require.NoError(t, database.GetDB().Exec("DELETE FROM bill_items").Error) })
		return bill
	}
	lines := func(t *testing.T, body []byte) map[string]database.BillItem {
		var answer struct {
			Items []database.BillItem `json:"items"`
		}
		require.NoError(t, json.Unmarshal(body, &answer))
		byDish := map[string]database.BillItem{}
		for _, line := range answer.Items {
			byDish[line.MenuItemID] = line
		}
		return byDish
	}
	old := database.BillItem{MenuItemID: "old", Name: "Steak", Price: 12.26, Quantity: 1, Options: []database.MenuItemOption{}}

	t.Run("a new line, one by one", func(t *testing.T) {
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPost, fmt.Sprintf("/bills/%d/items", open(t).ID), old)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "Old price", lines(t, w.Body.Bytes())["old"].Name)
	})
	t.Run("the whole list", func(t *testing.T) {
		bill := open(t)
		next := old
		next.ID = added
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{"items": []database.BillItem{
			{ID: kept, MenuItemID: "steak", Name: "Lobster", Price: 10, Quantity: 1}, next,
		}})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		stored := lines(t, w.Body.Bytes())
		require.Equal(t, "Old price", stored["old"].Name)
		require.Equal(t, "Steak of last week", stored["steak"].Name, "a line that stays keeps the name it was sold under")
	})
	t.Run("another dish on the line", func(t *testing.T) {
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPut, fmt.Sprintf("/bills/%d", open(t).ID), map[string]any{"items": []database.BillItem{
			{ID: kept, MenuItemID: "old", Name: "Steak", Price: 12.26, Quantity: 1},
		}})
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, "Old price", lines(t, w.Body.Bytes())["old"].Name)
	})
	t.Run("an option goes by the menu too", func(t *testing.T) {
		line := database.BillItem{MenuItemID: "steak", Name: "Steak", Price: 10, Quantity: 1, Options: xl("small", "XL", -3)}
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPost, fmt.Sprintf("/bills/%d/items", open(t).ID), line)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), `"Small"`)
		require.NotContains(t, w.Body.String(), `"XL"`)
	})
	t.Run("a paid option under an unknown id", func(t *testing.T) {
		line := database.BillItem{MenuItemID: "steak", Name: "Steak", Price: 10, Quantity: 1, Options: xl("zzz", " xl ", 0)}
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPost, fmt.Sprintf("/bills/%d/items", open(t).ID), line)
		requireAsksForAManager(t, w.Code, w.Body.Bytes())
	})
	t.Run("a paid option on a line that stays", func(t *testing.T) {
		w := performBusinessJSONRequest(t, reductionRouter(waiter), http.MethodPut, fmt.Sprintf("/bills/%d", open(t).ID), map[string]any{"items": []database.BillItem{
			{ID: kept, MenuItemID: "steak", Name: "Steak", Price: 10, Quantity: 1, Options: xl("xl", "XL", 0)},
		}})
		requireAsksForAManager(t, w.Code, w.Body.Bytes())
	})
}
