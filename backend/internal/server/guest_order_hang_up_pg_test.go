package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/services"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// hangUpAt says at which INSERT the phone of a request hangs up.
type hangUpAt struct {
	table  string
	hangUp context.CancelFunc
}

type hangUpKey struct{}

// A rush in which every phone loses the Wi-Fi: while its order is written, while
// its alert is raised, or at any other moment. There are fewer connections than phones, and the database is the one that production uses.
// Whatever was stored was announced exactly once, a second try finds or creates
// the order without a double, and no transaction stays behind.
func TestGuestOrderRushWithHangUpsOnPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gin.SetMode(gin.TestMode)
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	previous := database.GetDB()
	database.SetTestDB(pg.DB)
	t.Cleanup(func() { database.SetTestDB(previous) })
	services.ResetPricingCache()
	services.ResetTelegramNotificationEligibilityCache()
	db := database.GetDB()
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(8)

	require.NoError(t, db.Create(&database.User{ID: 77, Email: "owner@example.com"}).Error)
	business := createSensitiveGuestTableBusiness(t, "RUSH")
	require.NoError(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"id":"cat1","name":"Drinks","items":[{"id":"item1","name":"Coffee","price":3.5,"is_available":true}]}]`,
	}).Error)
	const tables, phones = 12, 96
	codes := make([]string, tables)
	for i := range codes {
		codes[i] = createGuestPublicTable(t, business.ID, fmt.Sprintf("RUSH%02d", i)).TableCode
	}
	send := func(ctx context.Context, phone int) *httptest.ResponseRecorder {
		code := codes[phone%tables]
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "code", Value: code}}
		c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/"+code+"/order",
			strings.NewReader(`{"items":[{"menu_item_id":"item1","menu_item_name":"Coffee","quantity":1,"price":3.5}]}`)).WithContext(ctx)
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("X-Request-Id", fmt.Sprintf("rush-%d", phone))
		CreateGuestOrder(c)
		return w
	}
	rush := func(try func(phone int)) {
		var all sync.WaitGroup
		for phone := range phones {
			all.Go(func() { try(phone) })
		}
		all.Wait()
	}

	stream, _, unsubscribe := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, "order.created")
	announced, stop, drained := map[string]int{}, make(chan struct{}), make(chan struct{})
	go func() { // a screen that reads along: the stream holds 64 events
		defer close(drained)
		for {
			select {
			case event := <-stream:
				announced[string(event.Data)]++
			case <-stop:
				for len(stream) > 0 {
					announced[string((<-stream).Data)]++
				}
				return
			}
		}
	}()
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("hang_up", func(tx *gorm.DB) {
		if at, ok := tx.Statement.Context.Value(hangUpKey{}).(hangUpAt); ok && at.table == tx.Statement.Table {
			at.hangUp()
		}
	}))
	rush(func(phone int) {
		ctx, hangUp := context.WithCancel(context.Background())
		defer hangUp()
		switch phone % 3 {
		case 0:
			ctx = context.WithValue(ctx, hangUpKey{}, hangUpAt{"orders", hangUp})
		case 1:
			ctx = context.WithValue(ctx, hangUpKey{}, hangUpAt{"operational_alerts", hangUp})
		default:
			time.AfterFunc(time.Duration(phone)*2*time.Millisecond, hangUp)
		}
		send(ctx, phone)
	})
	var stored int64
	require.NoError(t, db.Model(&database.Order{}).Count(&stored).Error)
	require.GreaterOrEqual(t, stored, int64(phones*2/3), "a phone that hangs up while its order is stored has ordered")
	// The driver closes interrupted connections in the background.
	idle := func() bool { return pool.Stats().InUse == 0 }
	require.Eventually(t, idle, 5*time.Second, 10*time.Millisecond, "a connection is held after the rush")

	rush(func(phone int) {
		w := send(context.Background(), phone)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Errorf("phone %d: %d %s", phone, w.Code, w.Body.String())
		}
	})

	close(stop)
	<-drained
	unsubscribe()
	require.Equal(t, phones, len(announced), "each order is announced")
	for order, times := range announced {
		require.Equal(t, 1, times, order)
	}
	count := func(query string) (n int64) {
		require.NoError(t, db.Raw(query).Scan(&n).Error)
		return n
	}
	require.EqualValues(t, phones, count(`SELECT count(*) FROM orders`))
	require.EqualValues(t, phones, count(`SELECT count(DISTINCT client_request_id) FROM orders`))
	require.EqualValues(t, phones, count(`SELECT count(*) FROM operational_alerts WHERE alert_type = 'order_new'`))
	require.EqualValues(t, phones, count(`SELECT count(*) FROM operational_alert_events`), "no alert was raised twice")
	require.EqualValues(t, tables, count(`SELECT count(*) FROM bills`))
	require.Zero(t, count(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND state LIKE 'idle in transaction%'`))
	require.True(t, idle())
}
