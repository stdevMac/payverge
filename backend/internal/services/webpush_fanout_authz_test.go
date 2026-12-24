package services

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func setupWebPushFanoutDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:webpush-fanout-%s?mode=memory&cache=shared", t.Name())
	g, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := g.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, g.AutoMigrate(
		&database.User{},
		&database.Business{},
		&database.Staff{},
		&database.PushSubscription{},
	))
	database.SetTestDB(g)
	return g
}

// Fanout must never deliver to a deactivated staff member's subscription, even
// when a stale push_subscriptions row still points at the business_id.
func TestSendLocalizedPushToBusiness_SkipsDeactivatedStaffPrincipal(t *testing.T) {
	g := setupWebPushFanoutDB(t)

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, "mailto:test@payverge.io")
	svc.validateEndpoint = func(string) error { return nil } // httptest endpoints are plain http

	ownerID := uint(9)
	biz := &database.Business{
		BusinessId:     "fanout-biz",
		Name:           "Fanout Biz",
		OwnerAddress:   "0xowner",
		SettlementAddr: "0x1111111111111111111111111111111111111111",
		TippingAddr:    "0x2222222222222222222222222222222222222222",
		UserID:         &ownerID,
		IsActive:       true,
	}
	require.NoError(t, g.Create(biz).Error)

	active := &database.Staff{
		BusinessID: biz.ID, Email: "active@example.com", Name: "Active",
		Role: database.StaffRoleServer, IsActive: true, InvitedBy: "0xowner", AuthzVersion: 1,
	}
	deact := &database.Staff{
		BusinessID: biz.ID, Email: "deact@example.com", Name: "Deact",
		Role: database.StaffRoleServer, IsActive: true, InvitedBy: "0xowner", AuthzVersion: 2,
	}
	require.NoError(t, g.Create(active).Error)
	require.NoError(t, g.Create(deact).Error)
	// GORM omits bool zero values on Create when default:true — force inactive.
	require.NoError(t, g.Model(deact).Update("is_active", false).Error)

	p256dh, auth := browserSubscriptionKeys(t)
	require.NoError(t, g.Create(&database.PushSubscription{
		UserID: 0, BusinessID: biz.ID,
		PrincipalType: database.PushPrincipalStaff, PrincipalID: active.ID,
		Endpoint: server.URL + "/active", P256dhKey: p256dh, AuthKey: auth,
	}).Error)
	require.NoError(t, g.Create(&database.PushSubscription{
		UserID: 0, BusinessID: biz.ID,
		PrincipalType: database.PushPrincipalStaff, PrincipalID: deact.ID,
		Endpoint: server.URL + "/deact", P256dhKey: p256dh, AuthKey: auth,
	}).Error)
	// Owner principal must still receive fanout.
	require.NoError(t, g.Create(&database.PushSubscription{
		UserID: ownerID, BusinessID: biz.ID,
		PrincipalType: database.PushPrincipalOwnerUser, PrincipalID: ownerID,
		Endpoint: server.URL + "/owner", P256dhKey: p256dh, AuthKey: auth,
	}).Error)

	require.NoError(t, svc.SendLocalizedPushToBusiness(biz.ID, PushKeyNewOrder, PushArgs{}, "/url"))

	// Active staff + owner only — not the deactivated staff.
	assert.Equal(t, int32(2), atomic.LoadInt32(&hits), "must deliver only to active members (active staff + owner)")
}

// A staff member who enabled push in the staff app has a staff-principal row
// with user_id 0. A notification addressed to them must reach that device,
// with or without a linked account, and only once per device.
func TestSendStaffPushes_ReachesStaffAppSubscriptions(t *testing.T) {
	g := setupWebPushFanoutDB(t)

	hits := map[string]int{}
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, "mailto:test@payverge.io")
	svc.validateEndpoint = func(string) error { return nil }

	p256dh, auth := browserSubscriptionKeys(t)
	add := func(path, principal string, principalID, userID, businessID uint) {
		require.NoError(t, g.Create(&database.PushSubscription{
			UserID: userID, BusinessID: businessID, PrincipalType: principal, PrincipalID: principalID,
			Endpoint: server.URL + path, P256dhKey: p256dh, AuthKey: auth,
		}).Error)
	}
	add("/no-account", database.PushPrincipalStaff, 11, 0, 1)
	add("/both", database.PushPrincipalStaff, 12, 0, 1)
	add("/both", database.PushPrincipalOwnerUser, 70, 70, 1)
	add("/account", database.PushPrincipalOwnerUser, 70, 70, 2)
	add("/other-staff", database.PushPrincipalStaff, 13, 0, 1)
	add("/other-business", database.PushPrincipalStaff, 11, 0, 2)

	require.NoError(t, svc.SendStaffPushes(1, []StaffPush{
		{StaffID: 11, Title: "t", Body: "b"},
		{StaffID: 12, UserID: 70, Title: "t", Body: "b"},
	}, "/schedule"))

	assert.Equal(t, map[string]int{"/no-account": 1, "/both": 1, "/account": 1}, hits)
}

// NotifyStaff must hand accountless staff to the push channel too.
func TestNotifyStaff_PushesToStaffWithoutAccount(t *testing.T) {
	g := setupWebPushFanoutDB(t)
	require.NoError(t, g.AutoMigrate(&database.StaffNotification{}))

	delivered := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		delivered <- r.Header.Get("TTL")
	}))
	defer server.Close()
	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	require.NoError(t, err)
	svc := NewWebPushService(g, vapidPub, vapidPriv, "mailto:test@payverge.io")
	svc.validateEndpoint = func(string) error { return nil }

	biz := &database.Business{BusinessId: "notify-biz", Name: "Notify", OwnerAddress: "0xowner", IsActive: true}
	require.NoError(t, g.Create(biz).Error)
	staff := &database.Staff{BusinessID: biz.ID, Email: "pin@example.com", Name: "Pin", Role: database.StaffRoleServer, IsActive: true, InvitedBy: "0xowner"}
	require.NoError(t, g.Create(staff).Error)
	p256dh, auth := browserSubscriptionKeys(t)
	require.NoError(t, g.Create(&database.PushSubscription{
		BusinessID: biz.ID, PrincipalType: database.PushPrincipalStaff, PrincipalID: staff.ID,
		Endpoint: server.URL + "/pin", P256dhKey: p256dh, AuthKey: auth,
	}).Error)

	NotifyStaff(database.GetDBWrapper(), svc, biz.ID, []uint{staff.ID}, "schedule_published", PushKeySchedulePublished, PushArgs{}, "/schedule")

	select {
	case ttl := <-delivered:
		require.Equal(t, "86400", ttl, "a notice waits for a phone that is offline")
	case <-time.After(5 * time.Second):
		t.Fatal("staff without an account never received the push")
	}
}
