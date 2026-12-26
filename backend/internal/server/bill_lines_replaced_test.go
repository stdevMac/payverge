package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const (
	putSteak    = "11111111-1111-4111-8111-111111111111"
	putSoup     = "22222222-2222-4222-8222-222222222222"
	putSoda     = "33333333-3333-4333-8333-333333333333"
	putDiscount = "44444444-4444-4444-8444-444444444444"
)

// putVenue is a bill with an accepted steak of 100.00 and a waiting order of a
// soup of 20.00 and a soda of 2.00 with 5.00 off.
type putVenue struct {
	t                 *testing.T
	business          *database.Business
	waiter            *database.Staff
	bill              *database.Bill
	accepted, waiting *database.Order
}

func newPutVenue(t *testing.T) *putVenue {
	t.Helper()
	business := newReductionVenue(t)
	db := database.GetDB()
	menu, err := json.Marshal([]database.MenuCategory{{ID: "c", Name: "Mains", Items: []database.MenuItem{
		{ID: "steak", Name: "Steak", Price: 100, IsAvailable: true},
		{ID: "soup", Name: "Soup", Price: 20, IsAvailable: true, Options: []database.MenuItemOption{{ID: "small", Name: "Small", PriceChange: -3}}},
		{ID: "soda", Name: "Soda", Price: 2, IsAvailable: true},
	}}})
	require.NoError(t, err)
	require.NoError(t, db.Create(&database.Menu{BusinessID: business.ID, Categories: string(menu), IsActive: true, Version: 1}).Error)
	v := &putVenue{t: t, business: business, waiter: reductionStaff(t, business, database.StaffRoleServer)}
	v.bill = createBillSSEOpenBill(t, business.ID, 11700)
	v.accepted = createCancelTestOrder(t, business.ID, v.bill.ID, database.OrderStatusApproved)
	v.waiting = createCancelTestOrder(t, business.ID, v.bill.ID, database.OrderStatusPending)
	offerID := uint(9)
	set := func(model any, items any) {
		raw, err := json.Marshal(items)
		require.NoError(t, err)
		require.NoError(t, db.Model(model).Update("items", string(raw)).Error)
	}
	set(v.accepted, []database.OrderItem{{ID: putSteak, MenuItemID: "steak", MenuItemName: "Steak", ItemType: "menu_item", Quantity: 1, Price: 100, Subtotal: 100}})
	set(v.waiting, []database.OrderItem{
		{ID: putSoup, MenuItemID: "soup", MenuItemName: "Soup", ItemType: "menu_item", Quantity: 1, Price: 20, Subtotal: 20},
		{ID: putSoda, MenuItemID: "soda", MenuItemName: "Soda", ItemType: "menu_item", Quantity: 1, Price: 2, Subtotal: 2},
		{ID: putDiscount, MenuItemID: "offer:9", MenuItemName: "Promo", ItemType: "discount", Quantity: 1, Price: -5, Subtotal: -5},
	})
	lines := []database.BillItem{
		{ID: putSteak, MenuItemID: "steak", Name: "Steak", ItemType: "menu_item", Quantity: 1, Price: 100, Subtotal: 100, OrderID: &v.accepted.ID},
		{ID: putSoup, MenuItemID: "soup", Name: "Soup", ItemType: "menu_item", Quantity: 1, Price: 20, Subtotal: 20, OrderID: &v.waiting.ID},
		{ID: putSoda, MenuItemID: "soda", Name: "Soda", ItemType: "menu_item", Quantity: 1, Price: 2, Subtotal: 2, OrderID: &v.waiting.ID},
		{ID: putDiscount, MenuItemID: "offer:9", Name: "Promo", ItemType: "discount", Quantity: 1, Price: -5, Subtotal: -5, OrderID: &v.waiting.ID,
			SourceOfferID: &offerID, DiscountTerms: &database.DiscountTerms{DiscountType: "fixed", DiscountValue: 5, ApplicableTo: "all"}},
	}
	require.NoError(t, database.UpdateBill(v.bill, lines))
	return v
}

// lines is what GET answers, ready to be changed and sent back.
func (v *putVenue) lines() map[string]map[string]any {
	v.t.Helper()
	_, items, err := database.GetBillByID(v.bill.ID)
	require.NoError(v.t, err)
	out := map[string]map[string]any{}
	for _, item := range items {
		raw, err := json.Marshal(item)
		require.NoError(v.t, err)
		line := map[string]any{}
		require.NoError(v.t, json.Unmarshal(raw, &line))
		out[item.ID] = line
	}
	return out
}

func (v *putVenue) put(staff *database.Staff, lines ...map[string]any) *httptest.ResponseRecorder {
	v.t.Helper()
	return performBusinessJSONRequest(v.t, reductionRouter(staff), http.MethodPut, fmt.Sprintf("/bills/%d", v.bill.ID), map[string]any{"items": lines})
}

// putRead is put by a client that says which state of the bill it read.
func (v *putVenue) putRead(staff *database.Staff, version string, lines ...map[string]any) *httptest.ResponseRecorder {
	v.t.Helper()
	return performBusinessJSONRequest(v.t, reductionRouter(staff), http.MethodPut, fmt.Sprintf("/bills/%d", v.bill.ID), map[string]any{"items": lines, "updated_at": version})
}

// version is the bill's updated_at as the API sends it.
func (v *putVenue) version() string {
	v.t.Helper()
	bill, _, err := database.GetBillByID(v.bill.ID)
	require.NoError(v.t, err)
	raw, err := bill.UpdatedAt.MarshalText()
	require.NoError(v.t, err)
	return string(raw)
}

func (v *putVenue) subtotal() int64 {
	v.t.Helper()
	var bill database.Bill
	require.NoError(v.t, database.GetDB().First(&bill, v.bill.ID).Error)
	return bill.Subtotal
}

func (v *putVenue) ordered(order *database.Order) (map[string]int, database.OrderStatus) {
	v.t.Helper()
	stored, items, err := database.GetOrderByID(order.ID)
	require.NoError(v.t, err)
	out := map[string]int{}
	for _, item := range items {
		if item.ItemType != "discount" {
			out[item.MenuItemID] += item.Quantity
		}
	}
	return out, stored.Status
}

func with(line map[string]any, changes map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range line {
		out[key] = value
	}
	for key, value := range changes {
		out[key] = value
	}
	return out
}

// What the kitchen accepted cannot be paid for by lines of an order that waits.
func TestAWaiterCannotLowerAcceptedDishesThroughTheWaitingOnes(t *testing.T) {
	first := newPutVenue(t) // every new venue has the same ids
	stored, waitingID := first.lines(), first.waiting.ID
	steak, soup, soda, promo := stored[putSteak], stored[putSoup], stored[putSoda], stored[putDiscount]
	added := func(changes map[string]any) map[string]any {
		return with(map[string]any{"id": "55555555-5555-4555-8555-555555555555", "menu_item_id": "steak", "name": "Steak", "price": 100, "quantity": 1, "subtotal": 100}, changes)
	}
	small := map[string]any{"id": "small", "name": "Small", "price_change": -3}
	for name, tc := range map[string]struct {
		lines []map[string]any
		code  int
	}{
		"a promotion with a larger quantity": {[]map[string]any{steak, soup, soda, with(promo, map[string]any{"quantity": 20, "subtotal": -100})}, http.StatusForbidden},
		"a larger promotion":                 {[]map[string]any{steak, soup, soda, with(promo, map[string]any{"price": -6, "subtotal": -6})}, http.StatusForbidden},
		"a negative quantity":                {[]map[string]any{steak, with(soup, map[string]any{"quantity": -1000, "subtotal": -99}), soda, promo}, http.StatusBadRequest},
		"no quantity":                        {[]map[string]any{steak, with(soup, map[string]any{"quantity": 0, "subtotal": -99}), soda, promo}, http.StatusBadRequest},
		"a negative price":                   {[]map[string]any{steak, with(soup, map[string]any{"price": -99}), soda, promo}, http.StatusForbidden},
		"one line sent twice":                {[]map[string]any{steak, soup, soda, promo, promo}, http.StatusBadRequest},
		"a dish turned into a promotion":     {[]map[string]any{steak, with(soup, map[string]any{"item_type": "discount", "price": -50, "subtotal": -50}), soda, promo}, http.StatusForbidden},
		"a dish turned into a bundle part":   {[]map[string]any{with(steak, map[string]any{"item_type": "bundle_item"}), soup, soda, promo}, http.StatusOK},
		"a new promotion":                    {[]map[string]any{steak, soup, soda, promo, added(map[string]any{"item_type": "discount", "source_offer_id": 9})}, http.StatusForbidden},
		"a new free bundle part":             {[]map[string]any{steak, soup, soda, promo, added(map[string]any{"item_type": "bundle_item"})}, http.StatusForbidden},
		"a new dish with a huge option": {[]map[string]any{steak, soup, soda, promo,
			added(map[string]any{"options": []map[string]any{{"id": "x", "name": "X", "price_change": 92233720368547758.0}}})}, http.StatusBadRequest},
		"a huge price":                                  {[]map[string]any{steak, with(soup, map[string]any{"price": 1e300}), soda, promo}, http.StatusBadRequest},
		"a cheaper size, twice":                         {[]map[string]any{steak, soup, soda, promo, added(map[string]any{"menu_item_id": "soup", "price": 20, "options": []map[string]any{small, small}})}, http.StatusForbidden},
		"another dish in a line":                        {[]map[string]any{steak, with(soup, map[string]any{"menu_item_id": "soda", "name": "Soda", "price": 2, "subtotal": 2}), soda, promo}, http.StatusBadRequest},
		"the accepted steak moved to the waiting order": {[]map[string]any{with(steak, map[string]any{"order_id": waitingID, "quantity": 1}), soup, soda, promo}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			v := newPutVenue(t)
			w := v.put(v.waiter, tc.lines...)
			require.Equal(t, tc.code, w.Code, w.Body.String())
			if tc.code == http.StatusForbidden {
				requireAsksForAManager(t, w.Code, w.Body.Bytes())
			}
			require.EqualValues(t, 11700, v.subtotal())
			require.Equal(t, v.accepted.ID, uint(v.lines()[putSteak]["order_id"].(float64)))
			dishes, status := v.ordered(v.accepted)
			require.Equal(t, map[string]int{"steak": 1}, dishes)
			require.Equal(t, database.OrderStatusApproved, status)
		})
	}
}

// A dish taken off the bill while its order waits is not cooked.
func TestANewListOfLinesReachesTheWaitingOrder(t *testing.T) {
	v := newPutVenue(t)
	stored := v.lines()
	w := v.put(v.waiter, stored[putSteak], with(stored[putSoda], map[string]any{"quantity": 3, "subtotal": 6}), stored[putDiscount])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	dishes, _ := v.ordered(v.waiting)
	require.Equal(t, map[string]int{"soda": 3}, dishes)
	require.EqualValues(t, 10100, v.subtotal(), "100 + 6 - 5")

	require.NoError(t, database.UpdateOrderStatus(v.waiting.ID, database.OrderStatusApproved, "chef", ""))
	dishes, _ = v.ordered(v.waiting)
	require.Equal(t, map[string]int{"soda": 3}, dishes)
	require.EqualValues(t, 10100, v.subtotal())

	// The kitchen has it now: more is a new order, and less needs a manager.
	stored = v.lines()
	w = v.put(nil, stored[putSteak], with(stored[putSoda], map[string]any{"quantity": 4}), stored[putDiscount])
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), ErrCodeOrderAlreadySent)
	w = v.put(v.waiter, stored[putSteak], with(stored[putSoda], map[string]any{"quantity": 1}), stored[putDiscount])
	requireAsksForAManager(t, w.Code, w.Body.Bytes())
	w = v.put(nil, stored[putSteak], with(stored[putSoda], map[string]any{"quantity": 1}), stored[putDiscount])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	dishes, _ = v.ordered(v.waiting)
	require.Equal(t, map[string]int{"soda": 1}, dishes)
	require.EqualValues(t, 10000, v.subtotal(), "5 off a soda of 2 takes off 2")
}

func TestANewListWithoutAnOrdersDishesCancelsTheOrder(t *testing.T) {
	v := newPutVenue(t)
	stored := v.lines()
	w := v.putRead(v.waiter, v.version(), stored[putSteak], stored[putDiscount])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	_, status := v.ordered(v.waiting)
	require.Equal(t, database.OrderStatusOrderCancelled, status)
	require.EqualValues(t, 10000, v.subtotal(), "its promotion goes with it")
	require.Len(t, v.lines(), 1)

	var answer struct {
		Items []database.BillItem `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
	require.Len(t, answer.Items, 1)
}

// A list read before somebody else changed the bill must not undo the change.
func TestAnOldListDoesNotBringBackWhatIsGone(t *testing.T) {
	for name, remove := range map[string]func(*putVenue){
		"a cancelled order": func(v *putVenue) {
			require.NoError(v.t, database.UpdateOrderStatus(v.waiting.ID, database.OrderStatusOrderCancelled, "chef", ""))
		},
		"a removed dish": func(v *putVenue) {
			w := performBusinessJSONRequest(v.t, reductionRouter(v.waiter), http.MethodPatch,
				fmt.Sprintf("/bills/%d/items/%s", v.bill.ID, putSoup), map[string]any{"void": true, "reason": "mistake"})
			require.Equal(v.t, http.StatusOK, w.Code, w.Body.String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := newPutVenue(t)
			stored, version := v.lines(), v.version()
			old := []map[string]any{stored[putSteak], stored[putSoup], stored[putSoda], stored[putDiscount]}
			remove(v)
			left, lines := v.subtotal(), len(v.lines())
			for _, w := range []*httptest.ResponseRecorder{v.put(nil, old...), v.putRead(nil, version, old...)} {
				require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
				require.Equal(t, left, v.subtotal())
				require.Len(t, v.lines(), lines)
			}
			// A dish that is new to the bill still goes on it, under an id of the client.
			w := v.put(nil, append([]map[string]any{{"id": "55555555-5555-4555-8555-555555555555", "menu_item_id": "steak", "name": "Steak", "price": 100, "quantity": 1}},
				func() (kept []map[string]any) {
					for _, line := range v.lines() {
						kept = append(kept, line)
					}
					return kept
				}()...)...)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, left+10000, v.subtotal())
		})
	}
}

func TestAnOldListDoesNotCancelAnOrderItNeverSaw(t *testing.T) {
	v := newPutVenue(t)
	seen, version := v.lines(), v.version()
	const wine = "88888888-8888-4888-8888-888888888888"
	order := createCancelTestOrder(t, v.business.ID, v.bill.ID, database.OrderStatusPending)
	raw, err := json.Marshal([]database.OrderItem{{ID: wine, MenuItemID: "wine", MenuItemName: "Wine", ItemType: "menu_item", Quantity: 1, Price: 9, Subtotal: 9}})
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Model(order).Update("items", string(raw)).Error)
	bill, items, err := database.GetBillByID(v.bill.ID)
	require.NoError(t, err)
	bill.Subtotal, bill.TotalAmount = 12600, 12600
	require.NoError(t, database.UpdateBill(bill, append(items,
		database.BillItem{ID: wine, MenuItemID: "wine", Name: "Wine", ItemType: "menu_item", Quantity: 1, Price: 9, Subtotal: 9, OrderID: &order.ID})))

	old := []map[string]any{seen[putSteak], seen[putSoup], seen[putSoda], seen[putDiscount]}
	unversioned, versioned := v.put(nil, old...), v.putRead(nil, version, old...)
	require.Equal(t, http.StatusConflict, unversioned.Code, unversioned.Body.String())
	require.Contains(t, unversioned.Body.String(), "updated_at", "it says how to remove the order's dishes on purpose")
	require.Equal(t, http.StatusConflict, versioned.Code, versioned.Body.String())
	require.EqualValues(t, 12600, v.subtotal())
	_, status := v.ordered(order)
	require.Equal(t, database.OrderStatusPending, status)

	// Whoever read the bill with the wine on it may take it off.
	w := v.putRead(nil, v.version(), old...)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.EqualValues(t, 11700, v.subtotal())
	_, status = v.ordered(order)
	require.Equal(t, database.OrderStatusOrderCancelled, status)

	// The answer carries the version for the next change.
	var answer struct {
		Bill struct {
			UpdatedAt string `json:"updated_at"`
		} `json:"bill"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
	w = v.putRead(nil, answer.Bill.UpdatedAt, old[0])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.EqualValues(t, 10000, v.subtotal())
}

// Looking for lines that are gone costs nothing when the bill has every line.
func TestANewListOfKnownLinesDoesNotReadHistory(t *testing.T) {
	v := newPutVenue(t)
	stored := v.lines()
	var history int
	db := database.GetDB()
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:history", func(tx *gorm.DB) {
		if tx.Statement.Table == "bill_history_events" || strings.Contains(tx.Statement.SQL.String(), "SELECT `items` FROM `orders`") {
			history++
		}
	}))
	t.Cleanup(func() { _ = db.Callback().Query().Remove("test:history") })
	kept := []map[string]any{stored[putSteak], stored[putSoda], stored[putDiscount]}
	w := v.put(nil, kept...)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Zero(t, history)
	w = v.put(nil, append(kept, stored[putSoup])...)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Equal(t, 1, history, "one read by the bill and the unknown ids")
}

// The kitchen gets one change ticket for each dish that it no longer cooks.
func TestANewListTellsTheKitchen(t *testing.T) {
	v := newPutVenue(t)
	require.NoError(t, database.GetDB().Model(v.waiting).Update("status", database.OrderStatusInKitchen).Error)
	var told []database.OrderTicketChange
	database.SetOrderTicketChangePublisher(func(change database.OrderTicketChange) { told = append(told, change) })
	t.Cleanup(func() { database.SetOrderTicketChangePublisher(nil) })
	stored := v.lines()
	w := v.put(nil, stored[putSteak], stored[putSoda], stored[putDiscount])
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Len(t, told, 1)
	require.Equal(t, v.waiting.ID, told[0].OrderID)
	require.False(t, told[0].OrderCancelled)
	var event database.BillHistoryEvent
	require.NoError(t, database.GetDB().First(&event, told[0].BillEventID).Error)
	require.Equal(t, database.BillHistoryEventItemVoided, event.EventType)
	require.Contains(t, fmt.Sprint(event.Details["order_items"]), "Soup")
}

// A discount whose offer is gone keeps its amount, so it can outlive the dishes
// it was for. Then it would pay for other dishes.
func TestAWaiterCannotLeaveADiscountWithoutItsDishes(t *testing.T) {
	for _, route := range []string{http.MethodPut, http.MethodPatch} {
		t.Run(route, func(t *testing.T) {
			v := newPutVenue(t)
			require.NoError(t, database.GetDB().Model(&database.BillItem{}).Where("id = ?", putDiscount).Update("discount_terms", nil).Error)
			var bill database.Bill
			require.NoError(t, database.GetDB().First(&bill, v.bill.ID).Error)
			var lines []database.BillItem
			require.NoError(t, json.Unmarshal([]byte(bill.Items), &lines))
			lines[3].DiscountTerms = nil
			raw, err := json.Marshal(lines)
			require.NoError(t, err)
			require.NoError(t, database.GetDB().Model(&bill).Update("items", string(raw)).Error)

			stored := v.lines()
			remove := func(staff *database.Staff) *httptest.ResponseRecorder {
				if route == http.MethodPut {
					return v.put(staff, stored[putSteak], stored[putSoda], stored[putDiscount])
				}
				return performBusinessJSONRequest(t, reductionRouter(staff), http.MethodPatch,
					fmt.Sprintf("/bills/%d/items/%s", v.bill.ID, putSoup), map[string]any{"void": true, "reason": "mistake"})
			}
			w := remove(v.waiter)
			requireAsksForAManager(t, w.Code, w.Body.Bytes())
			require.EqualValues(t, 11700, v.subtotal())
			w = remove(nil)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.EqualValues(t, 9700, v.subtotal())
		})
	}
}

// A bundle and its dishes are one thing, whatever the request says about them.
func TestANewListKeepsABundleTogether(t *testing.T) {
	v := newPutVenue(t)
	const menu, side = "66666666-6666-4666-8666-666666666666", "77777777-7777-4777-8777-777777777777"
	bundleID := uint(3)
	bill, items, err := database.GetBillByID(v.bill.ID)
	require.NoError(t, err)
	require.NoError(t, database.UpdateBill(bill, append(items,
		database.BillItem{ID: menu, MenuItemID: "bundle-3", Name: "Lunch", ItemType: "bundle", Quantity: 1, Price: 30, Subtotal: 30, BundleID: &bundleID, BundleOccurrenceID: "b1", OrderID: &v.waiting.ID},
		database.BillItem{ID: side, MenuItemID: "soup", Name: "Soup", ItemType: "bundle_item", Quantity: 2, ParentBundleID: &bundleID, BundleOccurrenceID: "b1", OrderID: &v.waiting.ID})))
	_, ordered, err := database.GetOrderByID(v.waiting.ID)
	require.NoError(t, err)
	raw, err := json.Marshal(append(ordered,
		database.OrderItem{ID: menu, MenuItemID: "bundle-3", MenuItemName: "Lunch", ItemType: "bundle", Quantity: 1, Price: 30, Subtotal: 30, BundleOccurrenceID: "b1"},
		database.OrderItem{ID: side, MenuItemID: "soup", MenuItemName: "Soup", ItemType: "bundle_item", Quantity: 2, BundleOccurrenceID: "b1"}))
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Model(v.waiting).Update("items", string(raw)).Error)

	stored := v.lines()
	rest := []map[string]any{stored[putSteak], stored[putSoup], stored[putSoda], stored[putDiscount]}
	w := v.put(nil, append(rest, with(stored[menu], map[string]any{"quantity": 2}), stored[side])...)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.EqualValues(t, 4, v.lines()[side]["quantity"])
	require.EqualValues(t, 17700, v.subtotal())
	dishes, _ := v.ordered(v.waiting)
	require.Equal(t, map[string]int{"soup": 5, "soda": 1, "bundle-3": 2}, dishes)

	stored = v.lines()
	w = v.put(v.waiter, append(rest, stored[side])...)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotContains(t, v.lines(), side)
	require.EqualValues(t, 11700, v.subtotal())
	dishes, _ = v.ordered(v.waiting)
	require.Equal(t, map[string]int{"soup": 1, "soda": 1}, dishes)
}

func TestAddedDishAmountsHaveALimit(t *testing.T) {
	v := newPutVenue(t)
	for name, change := range map[string]map[string]any{
		"price":  {"price": 1e18},
		"option": {"options": []map[string]any{{"id": "x", "name": "X", "price_change": 92233720368547758.0}}},
	} {
		t.Run(name, func(t *testing.T) {
			w := performBusinessJSONRequest(t, reductionRouter(v.waiter), http.MethodPost, fmt.Sprintf("/bills/%d/items", v.bill.ID),
				with(map[string]any{"menu_item_id": "steak", "name": "Steak", "price": 100, "quantity": 1}, change))
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.EqualValues(t, 11700, v.subtotal())
		})
	}
}

// BenchmarkUpdateBill saves a bill of ten dishes with one quantity changed.
func BenchmarkUpdateBill(b *testing.B) {
	gin.SetMode(gin.TestMode)
	db := setupStaffHandlerTestDBForTB(b)
	require.NoError(b, db.AutoMigrate(&database.Table{}, &database.Bill{}, &database.Order{}, &database.Payment{},
		&database.BillHistoryEvent{}, &database.Menu{}, &database.DeliveryOrder{}, &database.AlternativePayment{}))
	createSQLiteBusinessRegressionBillItemsTable(b, db)
	business := &database.Business{BusinessId: "bench", OwnerAddress: "0xbench", Name: "Bench", IsActive: true}
	require.NoError(b, db.Create(business).Error)
	order := database.Order{BusinessID: business.ID, BillID: 1, OrderNumber: "O-1", Status: database.OrderStatusPending, CreatedBy: "guest"}
	items := make([]database.BillItem, 10)
	ordered := make([]database.OrderItem, 10)
	for i := range items {
		id := fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i)
		dish := fmt.Sprintf("dish-%d", i)
		items[i] = database.BillItem{ID: id, MenuItemID: dish, Name: dish, ItemType: "menu_item", Price: 10, Quantity: 1, Subtotal: 10}
		ordered[i] = database.OrderItem{ID: id, MenuItemID: dish, MenuItemName: dish, ItemType: "menu_item", Price: 10, Quantity: 1, Subtotal: 10}
	}
	raw, err := json.Marshal(ordered)
	require.NoError(b, err)
	order.Items = string(raw)
	require.NoError(b, db.Create(&order).Error)
	for i := range items {
		items[i].OrderID = &order.ID
	}
	raw, err = json.Marshal(items)
	require.NoError(b, err)
	bill := &database.Bill{BusinessID: business.ID, BillNumber: "B-1", Status: database.BillStatusOpen, Items: string(raw), Subtotal: 10000, TotalAmount: 10000}
	require.NoError(b, db.Create(bill).Error)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("token_type", "web3")
		c.Set("address", "0xbench")
	})
	router.PUT("/bills/:bill_id", UpdateBill)
	bodies := make([]string, 2)
	for i := range bodies {
		items[5].Quantity = 2 + i
		raw, err := json.Marshal(map[string]any{"items": items})
		require.NoError(b, err)
		bodies[i] = string(raw)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), strings.NewReader(bodies[i%2]))
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatal(w.Body.String())
		}
	}
}
