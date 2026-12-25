package operational_alerts

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestServiceCallKeepsWhenStaffWereTold(t *testing.T) {
	db, business, staff := setupServiceTestDB(t)
	svc := NewService(db)
	ctx := context.Background()
	require.NoError(t, svc.CreateServiceCallAlert(ctx, business.ID, 7, "Table 7", "check"))
	asked, err := svc.GetServiceCall(ctx, business.ID, 7)
	require.NoError(t, err)
	require.NotNil(t, asked.AskedAt)
	require.WithinDuration(t, time.Now(), *asked.AskedAt, 2*time.Second)

	var alert database.OperationalAlert
	require.NoError(t, db.Where("resource_id = ?", 7).First(&alert).Error)
	_, err = svc.ClaimAlertForBusiness(ctx, business.ID, alert.ID, Actor{StaffID: &staff.ID, Name: staff.Name}, "manual")
	require.NoError(t, err)
	claimed, err := svc.GetServiceCall(ctx, business.ID, 7)
	require.NoError(t, err)
	require.Equal(t, ServiceCallStatusAcknowledged, claimed.Status)
	require.Equal(t, asked.AskedAt, claimed.AskedAt, "staff answering does not change when they were told")
}
