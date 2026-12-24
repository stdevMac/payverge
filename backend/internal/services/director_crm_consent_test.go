package services

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// An old link can still say opted in after the guest turned promotions off.
func TestDirectorCRMStatsHonourGuestOptOut(t *testing.T) {
	db := setupHospitalityServiceTestDB(t)
	for i, prefs := range []*database.CustomerPreferences{{ReceivePromotions: true}, {ReceiveNewsletters: true}, nil} {
		id := uint(i + 1)
		require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: id, BusinessID: 1, OptInMarketing: true, IsActive: true}).Error)
		if prefs != nil {
			prefs.CustomerID = id
			require.NoError(t, db.Create(prefs).Error)
		}
	}
	svc := &DirectorConsoleService{db: database.GetDBWrapper()}
	stats := svc.buildCRMStats(1)
	require.EqualValues(t, 3, stats["customers"])
	require.InDelta(t, 100.0/3, stats["marketing_opt_in_ratio"], 0.001)
}

func BenchmarkDirectorCRMStatsSQLite(b *testing.B) {
	db := testdb.OpenSQLite(b, &gorm.Config{Logger: logger.Discard})
	require.NoError(b, db.AutoMigrate(&database.CustomerBusiness{}, &database.CustomerPreferences{}))
	prev := database.GetDB()
	database.SetTestDB(db)
	b.Cleanup(func() { database.SetTestDB(prev) })
	links := make([]database.CustomerBusiness, 0, 5000)
	prefs := make([]database.CustomerPreferences, 0, 5000)
	for i := uint(1); i <= 5000; i++ {
		links = append(links, database.CustomerBusiness{CustomerID: i, BusinessID: 1, OptInMarketing: i%2 == 0, IsActive: true})
		prefs = append(prefs, database.CustomerPreferences{CustomerID: i, ReceivePromotions: true})
	}
	require.NoError(b, db.CreateInBatches(links, 200).Error)
	require.NoError(b, db.CreateInBatches(prefs, 200).Error)
	svc := &DirectorConsoleService{db: database.GetDBWrapper()}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		require.Equal(b, 50.0, svc.buildCRMStats(1)["marketing_opt_in_ratio"])
	}
}
