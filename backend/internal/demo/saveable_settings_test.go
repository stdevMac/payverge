package demo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

// What the demo is seeded with must pass the checks of the screens that save it.
func TestSeededSettingsCanBeSaved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newDemoServiceTestDB(t)
	database.SetTestDB(db)
	admin := seedAdmin(t, db, "saveable-admin@example.com")
	now := fixedNow()
	svc := NewService(db, Options{Now: func() time.Time { return now }, SeedVersion: "saveable-seed", BaselineDays: 1})
	instance, err := svc.EnsureForAdmin(context.Background(), admin.ID)
	require.NoError(t, err)

	for _, id := range []*uint{instance.PrimaryBusinessID, instance.SecondaryBusinessID} {
		require.NotNil(t, id)
		var business database.Business
		require.NoError(t, db.First(&business, *id).Error)
		require.Contains(t, []string{"centered", "split-left", "split-right"}, business.DesignSettings.HeroLayout)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"primary_color":"#1a6b6a"}`))
		c.Params = gin.Params{{Key: "id", Value: strconv.FormatUint(uint64(*id), 10)}}
		c.Set("user_id", admin.ID)
		c.Set("address", business.OwnerAddress)
		server.UpdateBusinessDesignSettings(c)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())

		var delivery database.DeliverySettings
		require.NoError(t, db.Where("business_id = ?", *id).First(&delivery).Error)
		_, err := server.NormalizeAndValidateExternalPartnerLinksForKind([]byte(delivery.ExternalPartnerLinks), server.ExternalPartnerKindDelivery)
		require.NoError(t, err)
	}
}
