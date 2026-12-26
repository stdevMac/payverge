package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
	operational_alerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// A phone that loses the Wi-Fi during COMMIT leaves a stored order behind. The
// kitchen must hear of it then: the phone's second try is only a replay, which
// tells nobody.
func TestCreateGuestOrderReachesStaffWhenThePhoneHangsUpDuringCommit(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	db, business := database.GetDB(), order.business

	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	defer cancel()

	phone, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	restore := testdb.HangUpDuringCommit(t, db, hangUp)
	order.send(phone)
	restore()
	require.Error(t, phone.Err(), "the phone hung up")

	again := order.send(context.Background())
	require.Equal(t, http.StatusOK, again.Code, "the order was stored, so this is a replay: %s", again.Body.String())

	require.Len(t, stream, 1, "the kitchen hears of the order exactly once")
	var orders, alerts int64
	require.NoError(t, db.Model(&database.Order{}).Where("business_id = ?", business.ID).Count(&orders).Error)
	require.EqualValues(t, 1, orders)
	require.NoError(t, db.Model(&database.OperationalAlert{}).
		Where("business_id = ? AND alert_type = ?", business.ID, database.OperationalAlertTypeOrderNew).
		Count(&alerts).Error)
	require.EqualValues(t, 1, alerts, "the new order alert is raised as well")
}

type guestOrderHangUp struct {
	business *database.Business
	send     func(context.Context) *httptest.ResponseRecorder
	sendAs   func(ctx context.Context, requestID string) *httptest.ResponseRecorder
}

func setupGuestOrderHangUp(t testing.TB) guestOrderHangUp {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupPublicGuestTableHandlerTestDB(t)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Order{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{},
	))
	services.ResetPricingCache()
	services.ResetTelegramNotificationEligibilityCache()

	business := createSensitiveGuestTableBusiness(t, "HANGUP")
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"id":"cat1","name":"Drinks","items":[{"id":"item1","name":"Coffee","price":3.5,"is_available":true}]}]`,
	}).Error)
	table := createGuestPublicTable(t, business.ID, "HANGUP1")

	sendAs := func(ctx context.Context, requestID string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "code", Value: table.TableCode}}
		c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/"+table.TableCode+"/order",
			strings.NewReader(`{"items":[{"menu_item_id":"item1","menu_item_name":"Coffee","quantity":1,"price":3.5}]}`)).WithContext(ctx)
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Request-Id", requestID)
		CreateGuestOrder(c)
		return w
	}
	send := func(ctx context.Context) *httptest.ResponseRecorder { return sendAs(ctx, "hang-up-1") }
	return guestOrderHangUp{business: business, send: send, sendAs: sendAs}
}

// A phone that is gone before anything is stored leaves nothing behind.
func TestCreateGuestOrderStoresNothingForAPhoneThatIsGone(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	order.send(gone)

	var orders int64
	require.NoError(t, database.GetDB().Model(&database.Order{}).Count(&orders).Error)
	require.Zero(t, orders)
	require.Equal(t, http.StatusCreated, order.send(context.Background()).Code, "the second try is the real order")
}

// The replay of an order that staff never heard of, because the server stopped
// between storing and announcing it, announces it once. Any other replay is
// silent.
func TestCreateGuestOrderReplayAnnouncesOnlyAnOrderStaffNeverHeardOf(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	db, business := database.GetDB(), order.business
	require.Equal(t, http.StatusCreated, order.send(context.Background()).Code)
	var stored database.Order
	require.NoError(t, db.Where("business_id = ?", business.ID).First(&stored).Error)

	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created", "alert.created", "alert.updated", "alert.reopened")
	defer cancel()
	replay := func() int {
		w := order.send(context.Background())
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		n := len(stream)
		for len(stream) > 0 {
			<-stream
		}
		return n
	}
	forget := func() {
		require.NoError(t, db.Model(&database.Order{}).Where("id = ?", stored.ID).UpdateColumn("announced_at", nil).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&database.OperationalAlertEvent{}).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&database.OperationalAlert{}).Error)
	}
	age := func(d time.Duration, status database.OrderStatus) {
		require.NoError(t, db.Model(&database.Order{}).Where("id = ?", stored.ID).
			UpdateColumns(map[string]any{"created_at": time.Now().Add(-d), "status": status}).Error)
	}

	age(time.Minute, database.OrderStatusPending)
	require.Zero(t, replay(), "staff have the alert")
	alerts := operational_alerts.NewService(db)
	require.NoError(t, alerts.ResolveAlertForResource(context.Background(), business.ID,
		database.OperationalAlertResourceTypeOrder, stored.ID, operational_alerts.Actor{Name: "staff"}, "seen"))
	require.Zero(t, replay(), "staff closed the alert")

	forget()
	age(time.Minute, database.OrderStatusApproved)
	require.Zero(t, replay(), "staff accepted it already")

	age(time.Second, database.OrderStatusPending)
	require.Equal(t, 2, replay(), "the order and its alert, also when the phone tries again at once")
	require.Zero(t, replay(), "only once")

	// The server stopped after it claimed the announcement and before the alert.
	forget()
	claimed := func(ago time.Duration) {
		require.NoError(t, db.Model(&database.Order{}).Where("id = ?", stored.ID).
			UpdateColumn("announced_at", time.Now().Add(-ago)).Error)
	}
	claimed(time.Second)
	require.Zero(t, replay(), "the request that claimed it can still be at work")
	claimed(time.Minute)
	require.Equal(t, 2, replay(), "nobody was told, so this try tells them")
	claimed(time.Minute)
	require.Zero(t, replay(), "staff have the alert")
}

// The time limit, or a lost connection, can end the wait for COMMIT although the
// database kept the order. The guest and the staff hear of it as of any other.
func TestCreateGuestOrderFindsAnOrderWhoseCommitAnswerWasLost(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	db, business := database.GetDB(), order.business
	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	defer cancel()

	restore := testdb.LoseCommitAnswer(t, db, 1, context.DeadlineExceeded)
	w := order.send(context.Background())
	restore()
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"replay":false`)
	require.Len(t, stream, 1)

	require.Equal(t, http.StatusOK, order.send(context.Background()).Code)
	require.Len(t, stream, 1, "told once")
}

// When the database does not even answer whether the order is there, the guest
// is not told that it was refused, and the next try reaches the staff.
func TestCreateGuestOrderSaysWhenTheOutcomeIsUnknown(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	db, business := database.GetDB(), order.business
	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	defer cancel()

	restore := testdb.LoseCommitAnswer(t, db, 2, context.DeadlineExceeded)
	w := order.send(context.Background())
	restore()
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"code":"order_unconfirmed"`)
	require.Empty(t, stream)

	require.Equal(t, http.StatusOK, order.send(context.Background()).Code)
	require.Len(t, stream, 1, "the next try tells the staff at once")
}

// BenchmarkCreateGuestOrderSQLite is the whole request, with its announcement.
func BenchmarkCreateGuestOrderSQLite(b *testing.B) {
	order := setupGuestOrderHangUp(b)
	memory, err := database.GetDB().DB()
	require.NoError(b, err)
	b.Cleanup(func() { _ = memory.Close() }) // each run starts with an empty database
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if w := order.sendAs(context.Background(), fmt.Sprintf("bench-%d", i)); w.Code != http.StatusCreated {
			b.Fatal(w.Code, w.Body.String())
		}
		b.StopTimer()
		if err := database.GetDB().Model(&database.Bill{}).Where("status = ?", "open").Update("status", "closed").Error; err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
