package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/spaces"
)

// BenchmarkListSpacesSQLite lists 4 published spaces of 25 tables each, with
// and without an inactive table on every plan.
func BenchmarkListSpacesSQLite(b *testing.B) {
	for _, inactive := range []int{0, 1} {
		b.Run(fmt.Sprintf("inactive=%d", inactive), func(b *testing.B) {
			gormDB, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:list-spaces-%d?mode=memory&cache=shared", inactive)),
				&gorm.Config{Logger: logger.Discard})
			if err != nil {
				b.Fatal(err)
			}
			sqlDB, err := gormDB.DB()
			if err != nil {
				b.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			b.Cleanup(func() { _ = sqlDB.Close() })
			database.SetTestDB(gormDB)
			must := func(err error) {
				if err != nil {
					b.Fatal(err)
				}
			}
			must(gormDB.AutoMigrate(&database.Business{}, &database.Table{}, &database.RestaurantSpace{}))
			business := &database.Business{BusinessId: "bench-spaces", Name: "Bench", OwnerAddress: "0xbench"}
			must(gormDB.Create(business).Error)
			for s := range 4 {
				doc := spaces.LayoutDocument{SchemaVersion: 1, WidthMm: 12000, HeightMm: 8000}
				for i := range 25 {
					table := &database.Table{BusinessID: business.ID, Name: fmt.Sprintf("T%d", i), TableCode: fmt.Sprintf("B%d-%d", s, i), Capacity: 4, IsActive: true}
					must(gormDB.Create(table).Error)
					if i < inactive {
						must(database.DeleteTable(table.ID))
					}
					doc.Tables = append(doc.Tables, spaces.LayoutTable{TableID: table.ID, Name: table.Name, XMm: i * 100, WidthMm: 900, HeightMm: 900, Shape: "square"})
				}
				layout, err := json.Marshal(doc)
				must(err)
				must(database.CreateRestaurantSpace(&database.RestaurantSpace{
					BusinessID: business.ID, Name: fmt.Sprintf("S%d", s), SpaceType: "indoor",
					DraftLayoutJSON: layout, PublishedLayoutJSON: layout,
				}))
			}
			gin.SetMode(gin.TestMode)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
				c.Set("address", business.OwnerAddress)
				c.Params = gin.Params{{Key: "id", Value: business.BusinessId}}
				ListSpaces(c)
				if w.Code != http.StatusOK {
					b.Fatalf("got %d: %s", w.Code, w.Body.String())
				}
			}
		})
	}
}
