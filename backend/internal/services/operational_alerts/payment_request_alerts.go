package operational_alerts

import (
	"context"
	"errors"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const paymentRequestAlertBatch = 200

// ResolvePaymentRequestedAlert closes the "payment requested" alert of one
// guest request once staff confirmed, rejected or cancelled it. The
// "payment received" alert of the same request stays open.
func (s *Service) ResolvePaymentRequestedAlert(ctx context.Context, businessID, requestID uint, actor Actor, reason string) error {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	var alertIDs []uint
	if err := s.db.WithContext(ctx).
		Model(&database.OperationalAlert{}).
		Where("business_id = ? AND alert_type = ? AND resource_type = ? AND resource_id = ? AND status IN ?",
			businessID, database.OperationalAlertTypePaymentRequested,
			database.OperationalAlertResourceTypeAltPayment, int64(requestID),
			[]database.OperationalAlertStatus{database.OperationalAlertStatusOpen, database.OperationalAlertStatusClaimed}).
		Pluck("id", &alertIDs).Error; err != nil {
		return err
	}
	for _, alertID := range alertIDs {
		if _, err := s.ResolveAlertByIDForBusiness(ctx, businessID, alertID, actor, reason); err != nil && !alertAlreadyDone(err) {
			return err
		}
	}
	return nil
}

// ResolveStalePaymentRequestAlerts closes "payment requested" alerts whose
// request lapsed or is no longer pending, so staff are not sent to a request
// they cannot confirm. Bounded per sweep. Idempotent.
func (s *Service) ResolveStalePaymentRequestAlerts(ctx context.Context, now time.Time) (int, error) {
	if s == nil || s.db == nil {
		return 0, ErrInvalidAlertInput
	}
	var alerts []database.OperationalAlert
	if err := s.db.WithContext(ctx).
		Model(&database.OperationalAlert{}).
		Select("operational_alerts.id, operational_alerts.business_id").
		Joins("JOIN alternative_payments ap ON ap.id = operational_alerts.resource_id").
		Where("operational_alerts.alert_type = ? AND operational_alerts.resource_type = ? AND operational_alerts.status IN ?",
			database.OperationalAlertTypePaymentRequested, database.OperationalAlertResourceTypeAltPayment,
			[]database.OperationalAlertStatus{database.OperationalAlertStatusOpen, database.OperationalAlertStatusClaimed}).
		Where("ap.status <> ? OR ap.expires_at <= ?", database.AltPaymentStatusPending, now.UTC()).
		Order("operational_alerts.id ASC").
		Limit(paymentRequestAlertBatch).
		Find(&alerts).Error; err != nil {
		return 0, err
	}
	resolved := 0
	for _, alert := range alerts {
		if _, err := s.ResolveAlertByIDForBusiness(ctx, alert.BusinessID, alert.ID, Actor{Name: "system"}, "payment_request_closed"); err != nil {
			if alertAlreadyDone(err) {
				continue
			}
			return resolved, err
		}
		resolved++
	}
	return resolved, nil
}

// alertAlreadyDone reports that someone else closed the alert first.
func alertAlreadyDone(err error) bool {
	var conflict *AlertConflictError
	return errors.Is(err, ErrAlertNotFound) || errors.Is(err, ErrAlertConflict) || errors.As(err, &conflict)
}
