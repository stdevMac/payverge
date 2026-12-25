package print

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// The kitchen has its paper, so the order counts as received although the
// station closed while the confirmation was saved. A second confirmation is
// refused and would not make up for it.
func TestPrintedTicketAcknowledgesTheOrderWhenTheStationHangsUpDuringCommit(t *testing.T) {
	for name, confirm := range map[string]func(context.Context, *Service, uint) error{
		"browser station": func(ctx context.Context, s *Service, id uint) error {
			return s.ConfirmPrinted(ctx, id, "station", time.Now(), "cook")
		},
		"marked by hand": func(ctx context.Context, s *Service, id uint) error {
			return s.MarkPrinted(ctx, id, "cook")
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTestDB(t)
			business := mustCreateBusiness(t, db)
			order := database.Order{BusinessID: business.ID, BillID: 1, OrderNumber: "O-1", Status: database.OrderStatusApproved, CreatedBy: "guest", Items: "[]"}
			require.NoError(t, db.Create(&order).Error)
			station := "station"
			job := database.PrintJob{
				BusinessID: business.ID, OrderID: &order.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
				SourceID: order.ID, Status: database.PrintJobStatusPrinting, ClaimedBy: &station, MaxAttempts: 6,
			}
			require.NoError(t, db.Create(&job).Error)

			client, hangUp := context.WithCancel(context.Background())
			defer hangUp()
			restore := testdb.HangUpDuringCommit(t, db, hangUp)
			err := confirm(client, NewService(db), job.ID)
			restore()
			require.NoError(t, err)
			require.Error(t, client.Err(), "the station hung up")
			require.NoError(t, db.First(&order, order.ID).Error)
			require.NotNil(t, order.KitchenAckedAt)
		})
	}
}
