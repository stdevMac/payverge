package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// BenchmarkGuestFiscalReceiptWaiting is what one look of the paid screen costs
// while there is no receipt: the case that now also reads the venue's mode.
func BenchmarkGuestFiscalReceiptWaiting(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	db, err := gorm.Open(sqlite.Open(b.TempDir()+"/fiscal.db"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		b.Fatal(err)
	}
	database.SetTestDB(db)
	business := database.Business{Name: "Bench", BusinessId: "bench-fiscal", OwnerAddress: "0xowner", Kind: database.BusinessKindReal}
	seed := []any{
		&business,
		&runtimecontrol.Control{Key: runtimecontrol.ControlFiscal, Enabled: true, Owner: "bench", Reason: "bench", ExpiresAt: time.Now().UTC().Add(time.Hour), UpdatedBy: "bench", UpdatedAt: time.Now().UTC()},
	}
	if err := db.AutoMigrate(&database.Business{}, &database.Table{}, &database.Bill{}, &database.Payment{}, &database.FiscalReceipt{}, &database.BusinessFiscalSettings{}, &runtimecontrol.Control{}); err != nil {
		b.Fatal(err)
	}
	for _, row := range seed {
		if err := db.Create(row).Error; err != nil {
			b.Fatal(err)
		}
	}
	for _, row := range []any{
		&database.Bill{BusinessID: business.ID, BillNumber: "BF-1", PublicToken: "tok-bench", TotalAmount: 1000, Status: database.BillStatusPaid, SettlementAddr: "0xs", TippingAddr: "0xt"},
		&database.BusinessFiscalSettings{BusinessID: business.ID, Mode: database.FiscalModeAutomaticNonBlocking, Country: "AR", Provider: "arca"},
	} {
		if err := db.Create(row).Error; err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Params = gin.Params{{Key: "bill_token", Value: "tok-bench"}}
		GetGuestFiscalReceipt(c)
		if w.Code != http.StatusOK {
			b.Fatal(w.Code, w.Body.String())
		}
	}
}
