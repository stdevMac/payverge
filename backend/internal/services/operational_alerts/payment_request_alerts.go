package operational_alerts

import (
	"context"
	"errors"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const (
	paymentRequestAlertBatch = 200
	paymentRequestedType     = database.OperationalAlertTypePaymentRequested
	paymentRequestedResource = database.OperationalAlertResourceTypeAltPayment
)

// ResolvePaymentRequestedAlert closes the "payment requested" alert of one
// guest request once staff confirmed, rejected or cancelled it. The
// "payment received" alert of the same request stays open.
func (s *Service) ResolvePaymentRequestedAlert(ctx context.Context, businessID, requestID uint, actor Actor, reason string) error {
	return s.resolveActiveAlerts(ctx, businessID, paymentRequestedType, paymentRequestedResource, actor, reason, "resource_id = ?", int64(requestID))
}

// ResolvePaymentRequestedAlertsOfBill does the same for every request of a bill
// that is no longer pending.
func (s *Service) ResolvePaymentRequestedAlertsOfBill(ctx context.Context, businessID, billID uint, actor Actor, reason string) error {
	return s.resolveActiveAlerts(ctx, businessID, paymentRequestedType, paymentRequestedResource, actor, reason,
		"resource_id IN (SELECT id FROM alternative_payments WHERE bill_id = ? AND status <> ?)", billID, database.AltPaymentStatusPending)
}

// ResolveFiscalIssueFailedAlert closes the "invoice failed" alert of a bill once
// nothing of it needs attention any more.
func (s *Service) ResolveFiscalIssueFailedAlert(ctx context.Context, businessID, billID uint, actor Actor, reason string) error {
	return s.resolveActiveAlerts(ctx, businessID, database.OperationalAlertTypeFiscalIssueFailed, database.OperationalAlertResourceTypeBill,
		actor, reason, "resource_id = ?", int64(billID))
}

// resolveActiveAlerts closes the open and claimed alerts of one kind whose
// resource matches.
func (s *Service) resolveActiveAlerts(ctx context.Context, businessID uint, alertType database.OperationalAlertType, resourceType database.OperationalAlertResourceType, actor Actor, reason, resources string, args ...any) error {
	ctx, cancel := database.Detached(ctx, database.DetachedStepLimit)
	defer cancel()
	var alertIDs []uint
	if err := s.db.WithContext(ctx).
		Model(&database.OperationalAlert{}).
		Where("business_id = ? AND alert_type = ? AND resource_type = ? AND status IN ?",
			businessID, alertType, resourceType,
			[]database.OperationalAlertStatus{database.OperationalAlertStatusOpen, database.OperationalAlertStatusClaimed}).
		Where(resources, args...).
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
