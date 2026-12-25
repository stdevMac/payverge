package operational_alerts

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/testdb"
)

// Claiming, snoozing and resolving from one tablet must reach the others, also
// when that tablet drops out during COMMIT: a second try changes nothing any
// more, so it would tell nobody.
func TestAlertChangesReachOtherScreensWhenTheTabletHangsUpDuringCommit(t *testing.T) {
	for event, change := range map[string]func(context.Context, *Service, uint, uint) error{
		"alert.claimed": func(ctx context.Context, s *Service, businessID, id uint) error {
			_, err := s.ClaimAlertForBusiness(ctx, businessID, id, Actor{Name: "Sofia"}, "test")
			return err
		},
		"alert.updated": func(ctx context.Context, s *Service, businessID, id uint) error {
			_, err := s.SnoozeAlertForBusiness(ctx, businessID, id, Actor{Name: "Sofia"}, time.Now().Add(time.Minute))
			return err
		},
		"alert.resolved": func(ctx context.Context, s *Service, businessID, id uint) error {
			_, err := s.ResolveAlertByIDForBusiness(ctx, businessID, id, Actor{Name: "Sofia"}, "done")
			return err
		},
	} {
		t.Run(event, func(t *testing.T) {
			db, business, _ := setupServiceTestDB(t)
			alert := database.OperationalAlert{
				BusinessID: business.ID, AlertType: database.OperationalAlertTypeOrderNew,
				ResourceType: database.OperationalAlertResourceTypeOrder, ResourceID: 1,
				Status: database.OperationalAlertStatusOpen, LastEventAt: time.Now(),
			}
			require.NoError(t, db.Create(&alert).Error)
			stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(business.ID, 0, event)
			defer cancel()

			tablet, hangUp := context.WithCancel(context.Background())
			defer hangUp()
			restore := testdb.HangUpDuringCommit(t, db, hangUp)
			err := change(tablet, NewService(db), business.ID, alert.ID)
			restore()
			require.NoError(t, err)
			require.Error(t, tablet.Err(), "the tablet hung up")
			require.Len(t, stream, 1)
		})
	}
}
