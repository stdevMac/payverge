package services

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A venue that never saved delivery settings has no fee and no free-delivery
// threshold. A made-up amount means something else in every currency: "free from
// 30" waived the fee of nearly every order in ARS, CLP, COP or JPY.
func TestGetDeliverySettingsDTO_DefaultsInventNoAmounts(t *testing.T) {
	db := setupDeliveryPerfTestDB(t, nil)
	require.NoError(t, db.AutoMigrate(&database.DeliverySettings{}))

	svc := NewDeliveryService(db, nil)
	dto, err := svc.GetDeliverySettingsDTO(4242, false) // business with no settings row
	require.NoError(t, err)
	require.Zero(t, dto.FlatDeliveryFee)
	require.Zero(t, dto.FreeDeliveryMinimum)
}
