package marketing

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

func BenchmarkLapsedMarketableCountSQLite(b *testing.B) {
	db := testdb.OpenSQLite(b, &gorm.Config{Logger: logger.Discard})
	require.NoError(b, db.AutoMigrate(&database.CustomerBusiness{}, &database.CustomerPreferences{}))
	prev := database.GetDB()
	database.SetTestDB(db)
	b.Cleanup(func() { database.SetTestDB(prev) })
	old := time.Now().AddDate(0, 0, -45)
	links := make([]database.CustomerBusiness, 0, 5000)
	prefs := make([]database.CustomerPreferences, 0, 5000)
	for i := uint(1); i <= 5000; i++ {
		links = append(links, database.CustomerBusiness{
			CustomerID: i, BusinessID: 1, VisitCount: 3, LastVisitAt: &old, OptInMarketing: i%2 == 0, IsActive: true,
		})
		prefs = append(prefs, database.CustomerPreferences{CustomerID: i, ReceivePromotions: true})
	}
	require.NoError(b, db.CreateInBatches(links, 200).Error)
	require.NoError(b, db.CreateInBatches(prefs, 200).Error)
	eng := NewEngine(database.GetDBWrapper(), nil, nil)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := eng.lapsedMarketableCount(context.Background(), 1)
		require.NoError(b, err)
		require.Equal(b, 2500, n)
	}
}
