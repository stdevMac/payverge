package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

const (
	orderReadyNoticeKind = "order.ready"
	// orderReadyNoticeMaxAge removes what nobody marked as served.
	orderReadyNoticeMaxAge = 12 * time.Hour
)

// orderStatusBefore reads the status an order has before it changes. Only the
// step to or from "ready" needs it; "" otherwise.
func orderStatusBefore(orderID uint, next database.OrderStatus) database.OrderStatus {
	switch next {
	case database.OrderStatusOrderReady, database.OrderStatusOrderDelivered, database.OrderStatusOrderCancelled, database.OrderStatusInKitchen:
	default:
		return ""
	}
	var row struct{ Status database.OrderStatus }
	if err := database.GetDB().Model(&database.Order{}).Select("status").Where("id = ?", orderID).Take(&row).Error; err != nil {
		return next // Unknown: treat it as no change, so nobody is told twice.
	}
	return row.Status
}

// noticeReadyFood tells the person who took the order that its food is ready,
// or the servers when that person is not on the staff list (a guest, the owner).
// Best effort. Once the food left the pass the notice is removed.
//
// It goes to the staff inbox and to phones. Open dashboards show their own
// notice from the order event, so the service worker stays quiet there (sw.js).
func noticeReadyFood(ctx context.Context, order *database.Order, before database.OrderStatus, actor string) {
	if before == "" || before == order.Status ||
		(before != database.OrderStatusOrderReady && order.Status != database.OrderStatusOrderReady) {
		return
	}
	// The order is saved already, so a kitchen tablet that hangs up must not cost
	// the servers their notice.
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	db := database.GetDBWrapper()
	var place struct {
		TableID    uint
		TableName  string
		IsDelivery bool
	}
	if err := db.GetGorm().WithContext(ctx).Table("bills AS b").
		Select(`COALESCE(b.table_id, 0) AS table_id, COALESCE(t.name, '') AS table_name,
			EXISTS (SELECT 1 FROM delivery_orders d WHERE d.order_id = ?) AS is_delivery`, order.ID).
		Joins("LEFT JOIN tables t ON t.id = b.table_id").
		Where("b.id = ? AND b.business_id = ?", order.BillID, order.BusinessID).
		Limit(1).Scan(&place).Error; err != nil {
		log.Printf("ready food notice: place lookup failed: order_id=%d error=%v", order.ID, err)
		return
	}
	if place.IsDelivery {
		return // Dispatch has its own board.
	}
	url := fmt.Sprintf("/business/%d/dashboard?tab=tables&order=%d", order.BusinessID, order.ID)
	if place.TableID != 0 {
		url += fmt.Sprintf("&tableId=%d", place.TableID)
	}

	gone, err := db.DeleteStaffNotifications(order.BusinessID, orderReadyNoticeKind, url, time.Now().Add(-orderReadyNoticeMaxAge))
	if err != nil {
		log.Printf("ready food notice: removal failed: order_id=%d error=%v", order.ID, err)
	} else if len(gone) > 0 {
		events.GetHub().PublishJSON(order.BusinessID, "notification.new", map[string]interface{}{"staff_ids": gone})
	}
	if order.Status != database.OrderStatusOrderReady {
		return
	}

	settings, err := operational_alerts.NewService(db.GetGorm()).GetSettings(ctx, order.BusinessID)
	if err != nil {
		log.Printf("ready food notice: settings not loaded: order_id=%d error=%v", order.ID, err)
		return
	}
	if !settings.Enabled || !settings.EventSettings.OrderReadyToServe.Enabled {
		return
	}
	targets, err := readyFoodTargets(ctx, db, order, actor)
	if err != nil {
		log.Printf("ready food notice: staff lookup failed: order_id=%d error=%v", order.ID, err)
		return
	}
	notifyStaff(db, order.BusinessID, targets, orderReadyNoticeKind, services.PushKeyOrderReady, services.PushArgs{
		OrderNumber: order.OrderNumber, TableName: place.TableName, Dishes: orderDishes(order.Items),
	}, url)
}

// readyFoodTargets is the person who took the order, else the servers: those on
// the clock, or all of them at a venue where nobody clocks in. Never whoever
// marked the order as ready.
func readyFoodTargets(ctx context.Context, db *database.DB, order *database.Order, actor string) ([]uint, error) {
	taker := strings.ToLower(strings.TrimSpace(order.CreatedBy))
	var staff []struct {
		ID      uint
		Email   string
		Role    database.StaffRole
		OnClock bool
	}
	if err := db.GetGorm().WithContext(ctx).Table("staff AS s").
		Select(`s.id, LOWER(s.email) AS email, s.role,
			EXISTS (SELECT 1 FROM time_entries e WHERE e.business_id = s.business_id AND e.staff_id = s.id AND e.clock_out_at IS NULL) AS on_clock`).
		Where("s.business_id = ? AND s.is_active AND (s.role = ? OR LOWER(s.email) = ?)", order.BusinessID, database.StaffRoleServer, taker).
		Scan(&staff).Error; err != nil {
		return nil, err
	}
	actor = strings.ToLower(strings.TrimSpace(actor))
	var all, onClock []uint
	for _, person := range staff {
		if taker != "" && person.Email == taker && person.Role != database.StaffRoleKitchen {
			if person.Email == actor {
				return nil, nil // They have the food in front of them.
			}
			return []uint{person.ID}, nil
		}
		if person.Role != database.StaffRoleServer {
			continue
		}
		if person.OnClock {
			onClock = append(onClock, person.ID)
		}
		if person.Email != actor {
			all = append(all, person.ID)
		}
	}
	if len(onClock) == 0 {
		return all, nil
	}
	targets := onClock[:0]
	for _, id := range onClock {
		for _, other := range all {
			if id == other {
				targets = append(targets, id)
			}
		}
	}
	return targets, nil
}

// orderDishes lists an order as "2x Fries, 1x Soup". A bundle is named by its
// dishes.
func orderDishes(snapshot string) string {
	var items []database.OrderItem
	if snapshot == "" || json.Unmarshal([]byte(snapshot), &items) != nil {
		return ""
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		if item.ItemType == "bundle" || item.ItemType == "discount" || item.Quantity <= 0 {
			continue
		}
		names = append(names, fmt.Sprintf("%dx %s", item.Quantity, item.MenuItemName))
	}
	return strings.Join(names, ", ")
}
