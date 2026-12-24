package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// BenchmarkSetupStatus measures the read behind the Overview setup card for a
// venue that is already trading, the size at which an unbounded query would show.
func BenchmarkSetupStatus(b *testing.B) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		b.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		b.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	database.SetTestDB(db)
	if err := db.AutoMigrate(
		&database.Business{}, &database.Staff{}, &database.StaffInvitation{},
		&database.Table{}, &database.Menu{}, &database.Plugin{}, &database.BusinessPlugin{},
		&database.Bill{}, &database.Order{}, &database.RestaurantSpace{},
	); err != nil {
		b.Fatal(err)
	}
	InitializeRBAC(database.GetDBWrapper())

	business := &database.Business{
		BusinessId: "setup-status-bench", Name: "Bench Bistro", OwnerAddress: "0xowner",
		DefaultCurrency: "USD", IsActive: true,
	}
	must := func(err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
	}
	must(db.Create(business).Error)
	for i := range 20 {
		must(db.Create(&database.Table{
			BusinessID: business.ID, TableCode: fmt.Sprintf("bench-%d", i),
			Name: fmt.Sprintf("Table %d", i+1), IsActive: true,
		}).Error)
	}
	categories := make([]database.MenuCategory, 8)
	for c := range categories {
		items := make([]database.MenuItem, 10)
		for i := range items {
			items[i] = database.MenuItem{
				ID: fmt.Sprintf("%d-%d", c, i), Name: "Dish",
				Description: "A description long enough to look like a real menu entry.", IsAvailable: true,
			}
		}
		categories[c] = database.MenuCategory{ID: fmt.Sprint(c), Name: "Section", Items: items}
	}
	raw, err := json.Marshal(categories)
	must(err)
	must(db.Create(&database.Menu{BusinessID: business.ID, Categories: string(raw), IsActive: true}).Error)
	for i := range 1000 {
		must(db.Create(&database.Bill{
			BusinessID: business.ID, BillNumber: fmt.Sprintf("BENCH-%d", i), Status: database.BillStatusPaid,
		}).Error)
		must(db.Create(&database.Order{
			BusinessID: business.ID, BillID: uint(i + 1), OrderNumber: fmt.Sprint(i), CreatedBy: "guest",
		}).Error)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: business.BusinessId}}
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Set("address", "0xowner")
		GetSetupStatus(c)
		if w.Code != http.StatusOK {
			b.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
	}
}
