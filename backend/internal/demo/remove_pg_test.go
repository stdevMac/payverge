package demo

import (
	"context"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// `demo remove` runs on servers that hold a real restaurant, so this runs on
// the production schema with its foreign keys: the demo goes, the real
// restaurant of the same admin and the people it shares with the demo stay.
func TestRemoveForAdmin_PostgresLeavesTheRealRestaurant(t *testing.T) {
	if testing.Short() {
		t.Skip("needs PostgreSQL")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	db := pg.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	svc := NewService(db, Options{BaselineDays: 2, SeedVersion: "pg-remove"})

	admin := database.User{Email: "owner@example.com", Role: "admin", AuthMethod: "email", EmailVerified: true}
	require.NoError(t, db.Create(&admin).Error)
	instance, err := svc.EnsureForAdmin(ctx, admin.ID)
	require.NoError(t, err)
	demoID := *instance.PrimaryBusinessID

	realBiz := database.Business{Name: "Cantina Ana", BusinessId: "cantina-ana", CustomURL: "cantina-ana", UserID: &admin.ID, IsActive: true}
	require.NoError(t, db.Create(&realBiz).Error)
	// One guest who used both, and one the seeder made whom staff of the real
	// restaurant later added to theirs.
	guest := database.Customer{Email: "guest@example.com", Name: "Guest"}
	require.NoError(t, db.Create(&guest).Error)
	require.NoError(t, db.Create(&database.CustomerPreferences{CustomerID: guest.ID}).Error)
	var seeded database.CustomerBusiness
	require.NoError(t, db.Where("business_id = ?", demoID).First(&seeded).Error)
	for _, link := range []database.CustomerBusiness{
		{CustomerID: guest.ID, BusinessID: demoID},
		{CustomerID: guest.ID, BusinessID: realBiz.ID},
		{CustomerID: seeded.CustomerID, BusinessID: realBiz.ID},
	} {
		require.NoError(t, db.Create(&link).Error)
	}
	bill := database.Bill{BusinessID: realBiz.ID, BillNumber: "B-REAL-1", Status: database.BillStatusOpen, CRMCustomerID: &guest.ID}
	require.NoError(t, db.Create(&bill).Error)

	checkReal := func() {
		t.Helper()
		for what, q := range map[string]*gorm.DB{
			"restaurant":   db.Model(&database.Business{}).Where("id = ?", realBiz.ID),
			"bill":         db.Model(&database.Bill{}).Where("id = ?", bill.ID),
			"guest":        db.Model(&database.Customer{}).Where("id = ?", guest.ID),
			"shared guest": db.Model(&database.Customer{}).Where("id = ?", seeded.CustomerID),
			"preferences":  db.Model(&database.CustomerPreferences{}).Where("customer_id = ?", guest.ID),
			"admin":        db.Model(&database.User{}).Where("id = ?", admin.ID),
		} {
			var n int64
			require.NoError(t, q.Count(&n).Error)
			require.EqualValues(t, 1, n, "%s must survive", what)
		}
		var links int64
		require.NoError(t, db.Model(&database.CustomerBusiness{}).Where("business_id = ?", realBiz.ID).Count(&links).Error)
		require.EqualValues(t, 2, links)
	}
	demoRows := func() (n int64) {
		require.NoError(t, db.Model(&database.Business{}).Where("is_demo").Count(&n).Error)
		return n
	}

	// A run cut off halfway leaves everything as it was.
	cut, cancel := context.WithCancel(ctx)
	require.NoError(t, db.Callback().Delete().After("gorm:delete").Register("test:cut", func(tx *gorm.DB) {
		if tx.Statement.Table == "bills" {
			cancel()
		}
	}))
	require.Error(t, svc.RemoveForAdmin(cut, admin.ID))
	require.NoError(t, db.Callback().Delete().Remove("test:cut"))
	require.EqualValues(t, 2, demoRows())
	checkReal()

	require.NoError(t, svc.RemoveForAdmin(ctx, admin.ID))
	require.Zero(t, demoRows())
	checkReal()
	var orphans int64
	require.NoError(t, db.Model(&database.Customer{}).Where("email LIKE ?", "demo+admin%").Count(&orphans).Error)
	require.EqualValues(t, 1, orphans, "only the shared guest is left of the seeder's guests")
	require.NoError(t, svc.RemoveForAdmin(ctx, admin.ID), "safe to repeat")

	// Seeding again works, and a demo whose bookkeeping is lost still goes.
	_, err = svc.EnsureForAdmin(ctx, admin.ID)
	require.NoError(t, err)
	require.NoError(t, db.Exec("DELETE FROM demo_runs").Error)
	require.NoError(t, db.Exec("DELETE FROM demo_instances").Error)
	owned, err := svc.OwnedBusinesses(ctx, 0)
	require.NoError(t, err)
	require.Len(t, owned, 2)
	require.NoError(t, svc.RemoveForAdmin(ctx, admin.ID))
	require.Zero(t, demoRows())
	checkReal()
}
