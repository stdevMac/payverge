package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

type readyFoodVenue struct {
	biz    *database.Business
	bill   *database.Bill
	staff  map[string]uint
	orders int
}

func newReadyFoodVenue(t testing.TB) *readyFoodVenue {
	t.Helper()
	setupHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Staff{}, &database.User{}, &database.TimeEntry{},
		&database.StaffNotification{}, &database.BusinessAlertSettings{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	biz := &database.Business{BusinessId: "ready", Name: "Ready", OwnerAddress: "0x1", SettlementAddr: "0x1", TippingAddr: "0x1"}
	require.NoError(t, db.Create(biz).Error)
	table := &database.Table{BusinessID: biz.ID, Name: "5", TableCode: "ready-5", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := &database.Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B1", Status: database.BillStatusOpen, SettlementAddr: "a", TippingAddr: "b"}
	require.NoError(t, db.Create(bill).Error)
	v := &readyFoodVenue{biz: biz, bill: bill, staff: map[string]uint{}}
	for name, role := range map[string]database.StaffRole{
		"ana": database.StaffRoleServer, "beto": database.StaffRoleServer, "mara": database.StaffRoleManager, "cook": database.StaffRoleKitchen,
	} {
		person := &database.Staff{BusinessID: biz.ID, Name: name, Email: name + "@resto.test", Role: role, IsActive: true}
		require.NoError(t, db.Create(person).Error)
		v.staff[name] = person.ID
	}
	return v
}

func (v *readyFoodVenue) order(t testing.TB, createdBy string) uint {
	t.Helper()
	items, err := json.Marshal([]database.OrderItem{
		{ID: "1", MenuItemName: "Fries", Price: 3, Quantity: 2, Subtotal: 6, CreatedAt: time.Now()},
		{ID: "2", MenuItemName: "Soup", Price: 4, Quantity: 1, Subtotal: 4, CreatedAt: time.Now()},
	})
	require.NoError(t, err)
	v.orders++
	order := &database.Order{BillID: v.bill.ID, BusinessID: v.biz.ID, OrderNumber: fmt.Sprintf("A%d", v.orders),
		Status: database.OrderStatusInKitchen, CreatedBy: createdBy, Items: string(items)}
	require.NoError(t, database.GetDB().Create(order).Error)
	return order.ID
}

func (v *readyFoodVenue) set(t testing.TB, order uint, status database.OrderStatus, actor string) {
	t.Helper()
	body, err := json.Marshal(UpdateOrderStatusRequest{Status: status, Reason: "x"})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(v.biz.ID)}, {Key: "orderId", Value: fmt.Sprint(order)}}
	c.Set("staff_email", actor+"@resto.test")
	UpdateOrderStatus(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func (v *readyFoodVenue) inbox(t testing.TB) (names []string, rows []database.StaffNotification) {
	t.Helper()
	require.NoError(t, database.GetDB().Order("id").Find(&rows).Error)
	for _, row := range rows {
		for name, id := range v.staff {
			if id == row.StaffID {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names, rows
}

func TestReadyFoodTellsWhoTookTheOrder(t *testing.T) {
	v := newReadyFoodVenue(t)
	order := v.order(t, "Ana@Resto.test")
	v.set(t, order, database.OrderStatusOrderReady, "cook")
	names, rows := v.inbox(t)
	require.Equal(t, []string{"ana"}, names)
	require.Equal(t, "Food is ready", rows[0].Title)
	require.Equal(t, "Table 5: 2x Fries, 1x Soup", rows[0].Body)
	require.Contains(t, rows[0].URL, "tab=tables")

	// A second tap on ready says nothing new.
	v.set(t, order, database.OrderStatusOrderReady, "cook")
	names, _ = v.inbox(t)
	require.Len(t, names, 1)

	// Another order's end leaves this notice alone; its own end removes it.
	other := v.order(t, "ana@resto.test")
	v.set(t, other, database.OrderStatusOrderReady, "cook")
	v.set(t, other, database.OrderStatusOrderDelivered, "beto")
	_, rows = v.inbox(t)
	require.Len(t, rows, 1)
	v.set(t, order, database.OrderStatusOrderDelivered, "ana")
	names, _ = v.inbox(t)
	require.Empty(t, names)
}

// The guests moved to another table while their food was on the pass.
func TestReadyFoodNoticeGoesAwayAfterAMove(t *testing.T) {
	v := newReadyFoodVenue(t)
	order := v.order(t, "ana@resto.test")
	v.set(t, order, database.OrderStatusOrderReady, "cook")
	table := &database.Table{BusinessID: v.biz.ID, Name: "6", TableCode: "ready-6", IsActive: true}
	require.NoError(t, database.GetDB().Create(table).Error)
	require.NoError(t, database.GetDB().Model(&database.Bill{}).Where("id = ?", v.bill.ID).Update("table_id", table.ID).Error)
	v.set(t, order, database.OrderStatusOrderDelivered, "ana")
	names, _ := v.inbox(t)
	require.Empty(t, names)
}

// Order 1 must not take the notice of order 12 with it.
func TestReadyFoodNoticeOfAnotherOrderStays(t *testing.T) {
	v := newReadyFoodVenue(t)
	first := v.order(t, "ana@resto.test")
	for i := 0; i < 11; i++ {
		v.order(t, "ana@resto.test")
	}
	require.EqualValues(t, 1, first)
	v.set(t, 12, database.OrderStatusOrderReady, "cook")
	v.set(t, 1, database.OrderStatusOrderCancelled, "cook")
	names, _ := v.inbox(t)
	require.Len(t, names, 1)
}

// The kitchen tablet often sleeps right after the tap on ready. The dishes are
// marked by then, so whoever carries them still has to hear of it.
func TestReadyFoodNoticeWhenTheTabletHangsUp(t *testing.T) {
	v := newReadyFoodVenue(t)
	order, _, err := database.GetOrderByID(v.order(t, "ana@resto.test"))
	require.NoError(t, err)
	order.Status = database.OrderStatusOrderReady
	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	noticeReadyFood(gone, order, database.OrderStatusInKitchen, "cook@resto.test")
	names, _ := v.inbox(t)
	require.Equal(t, []string{"ana"}, names)
}

func TestReadyFoodTargets(t *testing.T) {
	cases := map[string]struct {
		takenBy, readyBy string
		onClock          []string
		want             []string
	}{
		"guest order, nobody clocks in":     {takenBy: "guest", readyBy: "cook", want: []string{"ana", "beto"}},
		"guest order, one on the clock":     {takenBy: "guest", readyBy: "cook", onClock: []string{"beto", "cook"}, want: []string{"beto"}},
		"owner's order":                     {takenBy: "owner@else.test", readyBy: "cook", want: []string{"ana", "beto"}},
		"cook's own order":                  {takenBy: "cook@resto.test", readyBy: "cook", want: []string{"ana", "beto"}},
		"manager's order":                   {takenBy: "mara@resto.test", readyBy: "cook", want: []string{"mara"}},
		"taker marks it ready":              {takenBy: "ana@resto.test", readyBy: "ana"},
		"server marks a guest order":        {takenBy: "guest", readyBy: "ana", want: []string{"beto"}},
		"taker went home, nobody clocks in": {takenBy: "ana@resto.test", readyBy: "cook", want: []string{"ana"}},
		"taker went home, one on the clock": {takenBy: "ana@resto.test", readyBy: "cook", onClock: []string{"beto"}, want: []string{"ana", "beto"}},
		"taker on the clock with another":   {takenBy: "ana@resto.test", readyBy: "cook", onClock: []string{"ana", "beto"}, want: []string{"ana"}},
		"manager's order, one on the clock": {takenBy: "mara@resto.test", readyBy: "cook", onClock: []string{"beto"}, want: []string{"beto", "mara"}},
		"taker went home, other marks it":   {takenBy: "ana@resto.test", readyBy: "beto", onClock: []string{"beto"}, want: []string{"ana"}},
		"only server on the clock is at it": {takenBy: "guest", readyBy: "ana", onClock: []string{"ana"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			v := newReadyFoodVenue(t)
			for _, person := range tc.onClock {
				require.NoError(t, database.GetDB().Create(&database.TimeEntry{BusinessID: v.biz.ID, StaffID: v.staff[person], ClockInAt: time.Now()}).Error)
			}
			v.set(t, v.order(t, tc.takenBy), database.OrderStatusOrderReady, tc.readyBy)
			names, _ := v.inbox(t)
			require.Equal(t, tc.want, names)
		})
	}
}

func TestReadyFoodWithoutATakerIgnoresStaffWithoutEmail(t *testing.T) {
	v := newReadyFoodVenue(t)
	require.NoError(t, database.GetDB().Create(&database.Staff{BusinessID: v.biz.ID, Name: "pin", Role: database.StaffRoleManager, IsActive: true}).Error)
	v.set(t, v.order(t, ""), database.OrderStatusOrderReady, "cook")
	names, rows := v.inbox(t)
	require.Equal(t, []string{"ana", "beto"}, names)
	require.Len(t, rows, 2)
}

func TestReadyFoodStaysInItsVenue(t *testing.T) {
	v := newReadyFoodVenue(t)
	other := &database.Business{BusinessId: "other", Name: "Other", OwnerAddress: "0x2", SettlementAddr: "0x2", TippingAddr: "0x2"}
	require.NoError(t, database.GetDB().Create(other).Error)
	require.NoError(t, database.GetDB().Create(&database.Staff{BusinessID: other.ID, Name: "eva", Email: "eva@else.test", Role: database.StaffRoleServer, IsActive: true}).Error)
	v.set(t, v.order(t, "guest"), database.OrderStatusOrderReady, "cook")
	_, rows := v.inbox(t)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Equal(t, v.biz.ID, row.BusinessID)
	}
	v.set(t, v.order(t, "eva@else.test"), database.OrderStatusOrderReady, "cook")
	names, _ := v.inbox(t)
	require.Equal(t, []string{"ana", "ana", "beto", "beto"}, names, "somebody of another venue is not told")
}

func TestReadyFoodRespectsTheVenueSwitchAndDispatch(t *testing.T) {
	v := newReadyFoodVenue(t)
	db := database.GetDB()
	delivery := v.order(t, "ana@resto.test")
	require.NoError(t, db.Create(&database.DeliveryOrder{BusinessID: v.biz.ID, OrderID: &delivery, DeliveryNumber: "D1"}).Error)
	v.set(t, delivery, database.OrderStatusOrderReady, "cook")
	names, _ := v.inbox(t)
	require.Empty(t, names, "dispatch has its own board")

	// Settings saved before the switch existed count as on.
	settings, err := operational_alerts.NewService(db).GetSettings(t.Context(), v.biz.ID)
	require.NoError(t, err)
	settings.EventSettings.OrderReadyToServe = database.AlertTypeSetting{}
	require.NoError(t, db.Save(settings).Error)
	v.set(t, v.order(t, "ana@resto.test"), database.OrderStatusOrderReady, "cook")
	names, _ = v.inbox(t)
	require.Equal(t, []string{"ana"}, names)

	settings.EventSettings.OrderReadyToServe = database.AlertTypeSetting{Enabled: false, Priority: database.OperationalAlertPriorityHigh}
	require.NoError(t, db.Save(settings).Error)
	v.set(t, v.order(t, "ana@resto.test"), database.OrderStatusOrderReady, "cook")
	names, _ = v.inbox(t)
	require.Len(t, names, 1, "switched off")

	// What nobody marked as served does not pile up.
	require.NoError(t, db.Model(&database.StaffNotification{}).Where("1 = 1").Update("created_at", time.Now().Add(-13*time.Hour)).Error)
	v.set(t, v.order(t, "ana@resto.test"), database.OrderStatusOrderReady, "cook")
	names, _ = v.inbox(t)
	require.Empty(t, names)
}

func BenchmarkReadyFoodNoticeSQLite(b *testing.B) {
	v := newReadyFoodVenue(b)
	id := v.order(b, "guest")
	order, _, err := database.GetOrderByID(id)
	require.NoError(b, err)
	order.Status = database.OrderStatusOrderReady
	b.ReportAllocs()
	for b.Loop() {
		noticeReadyFood(b.Context(), order, database.OrderStatusInKitchen, "cook@resto.test")
	}
}
