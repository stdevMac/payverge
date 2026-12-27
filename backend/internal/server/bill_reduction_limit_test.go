package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newReductionVenue(t *testing.T) *database.Business {
	t.Helper()
	gin.SetMode(gin.TestMode)
	gormDB := setupBillSSEEmitTestDB(t)
	require.NoError(t, gormDB.AutoMigrate(&database.Order{}, &database.PrintJob{}, &database.Menu{}, &database.Offer{},
		&database.InventorySettings{}, &database.InventoryItem{}, &database.InventoryRecipe{}, &database.InventoryMovement{},
		&database.DeliveryOrder{}, &database.CompVoidAudit{}, &database.AuthAttempt{}, &database.AlternativePayment{},
		&database.BillSplitShare{}, &database.CryptoPaymentQuote{}, &database.TableReservation{}))
	return createOwnedBusiness(t, "0xReduction", t.Name())
}

func reductionStaff(t *testing.T, business *database.Business, role database.StaffRole, grants ...string) *database.Staff {
	t.Helper()
	staff := &database.Staff{BusinessID: business.ID, Name: "Ana", Email: fmt.Sprintf("%s-%d@resto.test", role, len(grants)), Role: role, IsActive: true, InvitedBy: "o"}
	if len(grants) > 0 {
		raw, err := json.Marshal(grants)
		require.NoError(t, err)
		staff.CustomPermissions = string(raw)
	}
	require.NoError(t, database.GetDB().Create(staff).Error)
	return staff
}

// asReductionStaff signs the request in as staff, or as the owner when nil.
func asReductionStaff(staff *database.Staff) gin.HandlerFunc {
	return func(c *gin.Context) {
		if staff == nil {
			c.Set("token_type", "web3")
			c.Set("address", "0xReduction")
			c.Set("business_owner_address", "0xReduction")
			return
		}
		c.Set("token_type", "staff")
		c.Set("staff_id", staff.ID)
		c.Set("staff_role", string(staff.Role))
		c.Set("staff_business_id", staff.BusinessID)
		c.Set("business_id", staff.BusinessID)
	}
}

// reductionRouter serves the routes that can lower a bill, as this person.
func reductionRouter(staff *database.Staff) *gin.Engine {
	r := gin.New()
	r.Use(asReductionStaff(staff))
	r.PATCH("/bills/:bill_id/items/:item_id", RequireManagerPIN("bill_item", "void"), AdjustBillItem)
	r.PUT("/bills/:bill_id", UpdateBill)
	r.POST("/bills/:bill_id/items", AddBillItem)
	r.PATCH("/businesses/:id/orders/:orderId/cancel", CancelOrder)
	r.PUT("/businesses/:id/menu/item-availability/:item_id", RoleBasedAnyAccessMiddleware("menu:availability", "menu:items"), SetMenuItemAvailability)
	return r
}

func reductionLine(bill *database.Bill) string {
	return fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", bill.ID)
}

func reductionBill(t *testing.T, business *database.Business, status database.OrderStatus) (*database.Bill, *database.Order) {
	t.Helper()
	bill := createBillSSEOpenBill(t, business.ID, 1200)
	order := createCancelTestOrder(t, business.ID, bill.ID, status)
	set := func(model any, items any) {
		raw, err := json.Marshal(items)
		require.NoError(t, err)
		require.NoError(t, database.GetDB().Model(model).Update("items", string(raw)).Error)
	}
	set(order, []database.OrderItem{{ID: reductionLine(bill), MenuItemName: "Soup", Quantity: 2, Price: 6, Subtotal: 12}})
	set(bill, []database.BillItem{{ID: reductionLine(bill), Name: "Soup", Quantity: 2, Price: 6, Subtotal: 12, OrderID: &order.ID}})
	return bill, order
}

func sendWithPin(t *testing.T, router *gin.Engine, method, path string, body any, pin string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(managerPinHeader, pin)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func requireAsksForAManager(t *testing.T, code int, body []byte) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, code, string(body))
	require.Contains(t, string(body), `"manager_required"`)
}

func TestOnlyManagersTakeADishOffAfterTheKitchenAcceptedIt(t *testing.T) {
	reductions := map[string]func(bill *database.Bill, order *database.Order) (method, path string, body map[string]any){
		"void": func(bill *database.Bill, _ *database.Order) (string, string, map[string]any) {
			return http.MethodPatch, fmt.Sprintf("/bills/%d/items/%s", bill.ID, reductionLine(bill)), map[string]any{"void": true, "reason": "mistake"}
		},
		"lower quantity": func(bill *database.Bill, _ *database.Order) (string, string, map[string]any) {
			return http.MethodPatch, fmt.Sprintf("/bills/%d/items/%s", bill.ID, reductionLine(bill)), map[string]any{"quantity": 1}
		},
		"new list of lines": func(bill *database.Bill, _ *database.Order) (string, string, map[string]any) {
			return http.MethodPut, fmt.Sprintf("/bills/%d", bill.ID), map[string]any{"items": []map[string]any{}, "updated_at": bill.UpdatedAt}
		},
		"cancel the order": func(bill *database.Bill, order *database.Order) (string, string, map[string]any) {
			return http.MethodPatch, fmt.Sprintf("/businesses/%d/orders/%d/cancel", bill.BusinessID, order.ID), map[string]any{"reason": "mistake"}
		},
	}
	for name, request := range reductions {
		t.Run(name, func(t *testing.T) {
			business := newReductionVenue(t)
			waiter := reductionStaff(t, business, database.StaffRoleServer)
			send := func(staff *database.Staff, status database.OrderStatus, pin ...string) (int, []byte) {
				bill, order := reductionBill(t, business, status)
				method, path, body := request(bill, order)
				w := sendWithPin(t, reductionRouter(staff), method, path, body, strings.Join(pin, ""))
				if w.Code == http.StatusForbidden {
					var after database.Bill
					require.NoError(t, database.GetDB().First(&after, bill.ID).Error)
					require.EqualValues(t, 1200, after.TotalAmount)
				}
				return w.Code, w.Body.Bytes()
			}

			code, body := send(waiter, database.OrderStatusApproved)
			requireAsksForAManager(t, code, body)
			code, body = send(waiter, database.OrderStatusPending)
			require.Equal(t, http.StatusOK, code, string(body))

			code, body = send(nil, database.OrderStatusApproved) // the owner
			require.Equal(t, http.StatusOK, code, string(body))
			for _, allowed := range []*database.Staff{
				reductionStaff(t, business, database.StaffRoleManager),
				reductionStaff(t, business, database.StaffRoleServer, "bills:refund"),
			} {
				code, body = send(allowed, database.OrderStatusApproved)
				require.Equal(t, http.StatusForbidden, code, string(body))
				require.Contains(t, string(body), `"pin_not_set"`)
				require.NoError(t, database.SetStaffPin(allowed.ID, "4821"))
				code, body = send(allowed, database.OrderStatusApproved)
				require.Equal(t, http.StatusForbidden, code, string(body))
				require.Contains(t, string(body), `"pin_required"`)
				code, body = send(allowed, database.OrderStatusApproved, "0000")
				require.Equal(t, http.StatusForbidden, code, string(body))
				require.Contains(t, string(body), `"pin_invalid"`)
				code, body = send(allowed, database.OrderStatusApproved, "4821")
				require.Equal(t, http.StatusOK, code, string(body))
				var filed []database.CompVoidAudit
				require.NoError(t, database.GetDB().Where("staff_id = ?", allowed.ID).Find(&filed).Error)
				require.Len(t, filed, 1)
				require.Equal(t, "void", filed[0].Action)
				require.True(t, filed[0].PinPresent)
				if !strings.HasPrefix(name, "void") && !strings.HasPrefix(name, "lower") {
					require.Equal(t, business.ID, filed[0].BusinessID)
					// What the kitchen has not accepted needs no PIN here.
					code, body = send(allowed, database.OrderStatusPending)
					require.Equal(t, http.StatusOK, code, string(body))
				}
			}
		})
	}
}

// The PIN proves who is at the screen, not that a manager agreed.
func TestAPinSetByTheStaffMemberDoesNotReplaceAManager(t *testing.T) {
	business := newReductionVenue(t)
	waiter := reductionStaff(t, business, database.StaffRoleServer)
	require.NoError(t, database.SetStaffPin(waiter.ID, "4821"))
	bill, _ := reductionBill(t, business, database.OrderStatusApproved)

	req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/bills/%d/items/%s", bill.ID, reductionLine(bill)),
		strings.NewReader(`{"void":true,"reason":"mistake"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(managerPinHeader, "4821")
	w := httptest.NewRecorder()
	reductionRouter(waiter).ServeHTTP(w, req)
	requireAsksForAManager(t, w.Code, w.Body.Bytes())

	var audit []database.CompVoidAudit
	require.NoError(t, database.GetDB().Find(&audit).Error)
	require.Len(t, audit, 1, "the attempt stays in the audit")
	require.Equal(t, "void_refused", audit[0].Action, "but not as a void")
	require.True(t, audit[0].PinPresent)
	require.Equal(t, waiter.ID, *audit[0].StaffID)
}

func TestAuditTellsARefusalFromAnAction(t *testing.T) {
	newReductionVenue(t)
	for status, want := range map[int]string{
		http.StatusOK: "refund", http.StatusForbidden: "refund_refused", http.StatusConflict: "refund_refused",
		// The provider may have paid before this failed.
		http.StatusInternalServerError: "refund", http.StatusBadGateway: "refund",
	} {
		r := gin.New()
		r.POST("/bills/:bill_id/refund", RequireManagerPIN("bill", "refund"), func(c *gin.Context) { c.JSON(status, gin.H{}) })
		target := strconv.Itoa(status)
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/bills/"+target+"/refund", nil))
		var audit database.CompVoidAudit
		require.NoError(t, database.GetDB().Where("target_id = ?", target).Take(&audit).Error)
		require.Equal(t, want, audit.Action, target)
	}
	for _, action := range []string{"void", "refund", "request", "approve", "reject", "submit"} {
		require.LessOrEqual(t, len(action+database.AuditRefusedSuffix), 16)
	}
}

func TestReductionLimitPerPerson(t *testing.T) {
	business := newReductionVenue(t)
	cases := map[string]struct {
		staff *database.Staff
		want  database.BillReductionLimit
	}{
		"manager":               {reductionStaff(t, business, database.StaffRoleManager), database.ReductionUnlimited},
		"waiter":                {reductionStaff(t, business, database.StaffRoleServer), database.ReductionBeforeKitchen},
		"host":                  {reductionStaff(t, business, database.StaffRoleHost), database.ReductionBeforeKitchen},
		"cook":                  {reductionStaff(t, business, database.StaffRoleKitchen), database.ReductionByKitchen},
		"cook who takes money":  {reductionStaff(t, business, database.StaffRoleKitchen, "bills:payment"), database.ReductionBeforeKitchen},
		"waiter in the kitchen": {reductionStaff(t, business, database.StaffRoleServer, "orders:kitchen", "x"), database.ReductionBeforeKitchen},
		"waiter who may refund": {reductionStaff(t, business, database.StaffRoleServer, "bills:refund"), database.ReductionUnlimited},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("token_type", "staff")
			c.Set("staff_id", tc.staff.ID)
			c.Set("staff_role", string(tc.staff.Role))
			require.Equal(t, tc.want, BillReductionLimitFor(c))
		})
	}
}

func TestAWaiterCannotAddANegativeLine(t *testing.T) {
	business := newReductionVenue(t)
	bill, _ := reductionBill(t, business, database.OrderStatusApproved)
	w := performBusinessJSONRequest(t, reductionRouter(reductionStaff(t, business, database.StaffRoleServer)), http.MethodPost,
		fmt.Sprintf("/bills/%d/items", bill.ID), map[string]any{"menu_item_id": "x", "name": "Less", "price": -5, "quantity": 1})
	require.GreaterOrEqual(t, w.Code, 400, w.Body.String())
}

func TestSoldOutSwitchForTheKitchen(t *testing.T) {
	business := newReductionVenue(t)
	require.Equal(t, http.StatusNotFound, performBusinessJSONRequest(t, reductionRouter(nil), http.MethodPut,
		fmt.Sprintf("/businesses/%d/menu/item-availability/soup", business.ID), map[string]any{"is_available": false}).Code, "a venue without a menu")
	raw, err := json.Marshal([]database.MenuCategory{{ID: "c", Name: "Mains", Items: []database.MenuItem{{ID: "soup", Name: "Soup", Price: 6, IsAvailable: true}}}})
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Create(&database.Menu{BusinessID: business.ID, Categories: string(raw), IsActive: true, Version: 1}).Error)
	put := func(staff *database.Staff, item string, body map[string]any) int {
		return performBusinessJSONRequest(t, reductionRouter(staff), http.MethodPut,
			fmt.Sprintf("/businesses/%d/menu/item-availability/%s", business.ID, item), body).Code
	}
	stored := func() database.MenuItem {
		_, categories, err := database.GetMenuByBusinessID(business.ID)
		require.NoError(t, err)
		return categories[0].Items[0]
	}

	cook := reductionStaff(t, business, database.StaffRoleKitchen)
	require.Equal(t, http.StatusOK, put(cook, "soup", map[string]any{"is_available": false, "price": 0.01, "name": "Free soup"}))
	require.False(t, stored().IsAvailable)
	require.Equal(t, "Soup", stored().Name)
	require.EqualValues(t, 6, stored().Price)
	require.Equal(t, http.StatusBadRequest, put(cook, "soup", map[string]any{"price": 1}))
	require.Equal(t, http.StatusNotFound, put(cook, "missing", map[string]any{"is_available": true}))

	require.Equal(t, http.StatusForbidden, put(reductionStaff(t, business, database.StaffRoleServer), "soup", map[string]any{"is_available": true}))
	// Venues that already gave somebody menu:items keep the switch as it was.
	require.Equal(t, http.StatusOK, put(reductionStaff(t, business, database.StaffRoleServer, "menu:items"), "soup", map[string]any{"is_available": true}))
	require.NotContains(t, StaffRolePermissions[database.StaffRoleKitchen], PermMenuItems)

	require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{BusinessID: business.ID, StaffID: cook.ID, Permission: "menu:availability"}).Error)
	require.Equal(t, http.StatusForbidden, put(cook, "soup", map[string]any{"is_available": false}))
}
