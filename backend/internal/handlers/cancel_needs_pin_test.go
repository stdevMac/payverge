package handlers

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// Cancelling food the kitchen accepted takes the same money off the bill as a
// void, so it asks for the same PIN, whichever button is used.
func TestManagersConfirmWithTheirPinToCancelAcceptedFood(t *testing.T) {
	type target struct {
		order    *database.Order
		delivery *database.DeliveryOrder
	}
	doors := map[string]struct {
		delivery bool
		body     string
		call     func(c *gin.Context)
	}{
		"order status":            {false, `{"status":"cancelled","reason":"mistake"}`, UpdateOrderStatus},
		"order status, delivery":  {true, `{"status":"cancelled","reason":"mistake"}`, UpdateOrderStatus},
		"cancel delivery":         {true, `{"reason":"mistake"}`, func(c *gin.Context) { testDeliveryHandler().CancelDeliveryOrder(c) }},
		"delivery status, cancel": {true, `{"status":"cancelled"}`, func(c *gin.Context) { testDeliveryHandler().UpdateDeliveryStatus(c) }},
		"delivery status, failed": {true, `{"status":"failed"}`, func(c *gin.Context) { testDeliveryHandler().UpdateDeliveryStatus(c) }},
	}
	for name, door := range doors {
		t.Run(name, func(t *testing.T) {
			setupHandlerTestDB(t)
			db := database.GetDB()
			require.NoError(t, db.AutoMigrate(&database.Staff{}, &database.StaffIdentity{}, &database.StaffMembership{},
				&database.StaffPermissionDeny{}, &database.CompVoidAudit{}, &database.AuthAttempt{}))
			previous := sharedDeliveryService
			SetSharedDeliveryService(services.NewDeliveryService(db, nil))
			t.Cleanup(func() { SetSharedDeliveryService(previous) })
			biz := createTestBusiness(t)
			manager := &database.Staff{BusinessID: biz.ID, Name: "Ana", Email: "ana@example.com", Role: database.StaffRoleManager, IsActive: true, InvitedBy: "o"}
			require.NoError(t, db.Create(manager).Error)
			require.NoError(t, database.SetStaffPin(manager.ID, "4821"))

			place := func(status database.OrderStatus) target {
				bill := createTestBill(t, biz.ID)
				require.NoError(t, db.Model(bill).Updates(map[string]any{"subtotal": 1000, "total_amount": 1000}).Error)
				order := &database.Order{BillID: bill.ID, BusinessID: biz.ID, OrderNumber: "O-" + string(status), Status: status, CreatedBy: "guest", Items: "[]"}
				require.NoError(t, db.Create(order).Error)
				made := target{order: order}
				if door.delivery {
					made.delivery = createTestDeliveryOrder(t, biz.ID, bill.ID)
					require.NoError(t, db.Model(made.delivery).Updates(map[string]any{
						"order_id": order.ID, "status": database.DeliveryStatusPreparing,
					}).Error)
					claimTestDelivery(t, biz.ID, made.delivery.ID, manager.ID)
				}
				return made
			}
			send := func(on target, role database.StaffRole, pin string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(biz.ID)}, {Key: "orderId", Value: fmt.Sprint(on.order.ID)}}
				if on.delivery != nil {
					c.Params = append(c.Params, gin.Param{Key: "delivery_id", Value: fmt.Sprint(on.delivery.ID)})
				}
				c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(door.body))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Request.Header.Set("X-Manager-Pin", pin)
				c.Set("token_type", "staff")
				c.Set("staff_id", manager.ID)
				c.Set("staff_name", manager.Name)
				c.Set("staff_email", manager.Email)
				c.Set("staff_role", string(role))
				c.Set("business_id", biz.ID)
				door.call(c)
				return w
			}
			statusOf := func(on target) database.OrderStatus {
				var order database.Order
				require.NoError(t, db.First(&order, on.order.ID).Error)
				return order.Status
			}
			filed := func() (rows []database.CompVoidAudit) {
				require.NoError(t, db.Find(&rows).Error)
				return rows
			}

			accepted := place(database.OrderStatusInKitchen)
			w := send(accepted, database.StaffRoleManager, "")
			require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), `"pin_required"`)
			require.Equal(t, database.OrderStatusInKitchen, statusOf(accepted))
			require.Empty(t, filed())
			w = send(accepted, database.StaffRoleManager, "4821")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, database.OrderStatusOrderCancelled, statusOf(accepted))
			rows := filed()
			require.Len(t, rows, 1)
			require.Equal(t, "void", rows[0].Action)
			require.True(t, rows[0].PinPresent)
			require.Equal(t, biz.ID, rows[0].BusinessID)
			require.Equal(t, manager.ID, *rows[0].StaffID)

			waiting := place(database.OrderStatusPending)
			w = send(waiting, database.StaffRoleManager, "")
			require.Equal(t, http.StatusOK, w.Code, "nothing was cooked yet: %s", w.Body.String())
			refusedByCook := place(database.OrderStatusApproved)
			w = send(refusedByCook, database.StaffRoleKitchen, "")
			require.Equal(t, http.StatusOK, w.Code, "a cook refuses an unpaid order: %s", w.Body.String())
			require.Len(t, filed(), 1)
		})
	}
}

func testDeliveryHandler() *DeliveryHandler {
	return NewDeliveryHandler(services.NewDeliveryService(database.GetDB(), nil))
}
