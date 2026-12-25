package services

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
	"github.com/stdevmac/payverge/backend/internal/httpclientx"
	"gorm.io/gorm"
)

// WebPushService sends Web Push API notifications to subscribed devices.
type WebPushService struct {
	db        *gorm.DB
	vapidPub  string
	vapidPriv string
	vapidSubj string
	// httpClient sends deliveries without following redirects.
	httpClient *http.Client
	// validateEndpoint gates every stored endpoint before a send; tests swap
	// it to reach an httptest server.
	validateEndpoint func(string) error
}

// NewWebPushService creates a WebPushService. If vapidPub or vapidPriv are
// empty, every send is a no-op (web push not configured). vapidSubj is an email
// address, with or without the documented "mailto:", or an https: URL.
func NewWebPushService(db *gorm.DB, vapidPub, vapidPriv, vapidSubj string) *WebPushService {
	// webpush-go adds "mailto:" itself to anything but an https: URL.
	vapidSubj = strings.TrimSpace(vapidSubj)
	if len(vapidSubj) >= len("mailto:") && strings.EqualFold(vapidSubj[:len("mailto:")], "mailto:") {
		vapidSubj = strings.TrimSpace(vapidSubj[len("mailto:"):])
	}
	return &WebPushService{
		db: db, vapidPub: vapidPub, vapidPriv: vapidPriv, vapidSubj: vapidSubj,
		httpClient:       newPushHTTPClient(),
		validateEndpoint: ValidatePushEndpoint,
	}
}

// StaffPush is one localized push addressed to a staff member. UserID is the
// account behind the staff row (0 = none). Key and ShiftStartsAt decide how long
// the push service keeps it for an unreachable phone (see pushDelivery).
type StaffPush struct {
	StaffID uint
	UserID  uint
	Title   string
	Body    string
	Key     PushKey
	// ShiftStartsAt is set on shift reminders only.
	ShiftStartsAt time.Time
}

const (
	// pushTTLLive is for pushes that mislead when they arrive late.
	pushTTLLive = time.Minute
	// pushTTLNotice outlasts a night in flight mode or without signal.
	pushTTLNotice = 24 * time.Hour
)

// pushDelivery returns how long the push service should keep a push for a phone
// it cannot reach, and whether to wake the phone for it.
func pushDelivery(key PushKey, shiftStartsAt, now time.Time) (time.Duration, webpush.Urgency) {
	switch key {
	case PushKeyNewOrder, PushKeyNewDeliveryOrder, PushKeyOrderReady:
		return pushTTLLive, webpush.UrgencyHigh
	case PushKeyShiftReminder:
		// A reminder is useless once the shift has started.
		if left := shiftStartsAt.Sub(now); left > pushTTLLive {
			return min(left, pushTTLNotice), webpush.UrgencyHigh
		}
		return pushTTLLive, webpush.UrgencyHigh
	case PushKeyNewReservation, PushKeyClaimStolen:
		return pushTTLNotice, webpush.UrgencyHigh
	default:
		return pushTTLNotice, webpush.UrgencyNormal
	}
}

// SendStaffPushes delivers each push to the devices the staff member enabled in
// the staff app (staff principal, scoped to this business) and to those of the
// linked account. Subscriptions are loaded in one query for the whole batch,
// and a device registered both ways is sent each push once.
func (s *WebPushService) SendStaffPushes(businessID uint, pushes []StaffPush, url string) error {
	if s.vapidPub == "" || s.vapidPriv == "" || len(pushes) == 0 {
		return nil
	}

	staffIDs := make([]uint, 0, len(pushes))
	userIDs := make([]uint, 0, len(pushes))
	for _, p := range pushes {
		staffIDs = append(staffIDs, p.StaffID)
		if p.UserID != 0 {
			userIDs = append(userIDs, p.UserID)
		}
	}

	query := s.db.Where("business_id = ? AND principal_type = ? AND principal_id IN ?",
		businessID, database.PushPrincipalStaff, staffIDs)
	if len(userIDs) > 0 {
		query = query.Or("user_id IN ?", userIDs)
	}
	var subs []database.PushSubscription
	if err := query.Find(&subs).Error; err != nil {
		return err
	}

	for _, p := range pushes {
		seen := make(map[string]struct{})
		var targets []database.PushSubscription
		for _, sub := range subs {
			asStaff := sub.PrincipalType == database.PushPrincipalStaff &&
				sub.PrincipalID == p.StaffID && sub.BusinessID == businessID
			asUser := p.UserID != 0 && sub.UserID == p.UserID
			if !asStaff && !asUser {
				continue
			}
			if _, dup := seen[sub.Endpoint]; dup {
				continue
			}
			seen[sub.Endpoint] = struct{}{}
			targets = append(targets, sub)
		}
		if err := s.deliverToSubscriptions(targets, p.Title, p.Body, url, p.Key, p.ShiftStartsAt); err != nil {
			return err
		}
	}
	return nil
}

// SendLocalizedPushToBusiness delivers a push notification to all staff
// subscribed to a business, with the title/body localized to the business
// owner's language. This is the localized seam for operator browser push:
// callers pass a notification key + interpolation args instead of a hard-coded
// English title/body, and the owner's language (resolved via
// DetermineBusinessOwnerLanguage, the same source the Telegram and email
// channels use) selects the localized copy from pushMessagesByLocale.
//
// Owner-language resolution happens here, not at the call site, because it needs
// the full *database.Business (owner relations); call sites only have the
// businessID. If the business can't be loaded we fall back to English copy so a
// lookup miss never silences the operator.
func (s *WebPushService) SendLocalizedPushToBusiness(businessID uint, key PushKey, args PushArgs, url string) error {
	if s.vapidPub == "" || s.vapidPriv == "" {
		return nil
	}

	language := emails.LanguageEnglish
	if business, err := database.GetBusinessByID(businessID); err == nil {
		language = DetermineBusinessOwnerLanguage(business)
	}

	title, body := LocalizePush(language, key, args)

	subs, err := s.loadActiveBusinessPushSubscriptions(businessID)
	if err != nil {
		return err
	}

	return s.deliverToSubscriptions(subs, title, body, url, key, time.Time{})
}

// loadActiveBusinessPushSubscriptions returns push rows for a business whose
// principal is still an active member: active staff rows for principal_type=staff,
// or the business owner for principal_type=owner_user. Single query — no N+1.
func (s *WebPushService) loadActiveBusinessPushSubscriptions(businessID uint) ([]database.PushSubscription, error) {
	var subs []database.PushSubscription
	// SQLite-compatible EXISTS form (also works on Postgres).
	err := s.db.Where("business_id = ?", businessID).
		Where(`(
			(principal_type = ? AND EXISTS (
				SELECT 1 FROM staff
				WHERE staff.id = push_subscriptions.principal_id
				  AND staff.business_id = push_subscriptions.business_id
				  AND staff.is_active = ?
			))
			OR
			(principal_type = ? AND EXISTS (
				SELECT 1 FROM businesses
				WHERE businesses.id = push_subscriptions.business_id
				  AND businesses.user_id = push_subscriptions.principal_id
			))
		)`, database.PushPrincipalStaff, true, database.PushPrincipalOwnerUser).
		Find(&subs).Error
	return subs, err
}

func (s *WebPushService) deliverToSubscriptions(subs []database.PushSubscription, title, body, url string, key PushKey, shiftStartsAt time.Time) error {
	ttl, urgency := pushDelivery(key, shiftStartsAt, time.Now())
	payload, _ := json.Marshal(map[string]string{
		"title": title,
		"body":  body,
		"url":   url,
		"kind":  string(key),
	})

	for _, sub := range subs {
		// Rows stored before the endpoint allowlist existed are skipped, not
		// sent: the sender must never POST to an arbitrary URL (M-push).
		if s.validateEndpoint != nil {
			if err := s.validateEndpoint(sub.Endpoint); err != nil {
				log.Printf("[WebPush] skipped subscription %d: endpoint host %s is not an allowed push service", sub.ID, endpointHost(sub.Endpoint))
				continue
			}
		}
		ws := &webpush.Subscription{
			Endpoint: sub.Endpoint,
			Keys: webpush.Keys{
				P256dh: sub.P256dhKey,
				Auth:   sub.AuthKey,
			},
		}

		client := s.httpClient
		if client == nil {
			client = newPushHTTPClient()
		}
		resp, err := webpush.SendNotification(payload, ws, &webpush.Options{
			HTTPClient:      client,
			Subscriber:      s.vapidSubj,
			VAPIDPublicKey:  s.vapidPub,
			VAPIDPrivateKey: s.vapidPriv,
			TTL:             int(ttl.Seconds()),
			Urgency:         urgency,
		})
		if err != nil {
			log.Printf("[WebPush] send error for endpoint %s: %v", endpointHost(sub.Endpoint), httpclientx.RedactURLError(err))
			continue
		}
		resp.Body.Close()

		switch {
		case resp.StatusCode == http.StatusGone || resp.StatusCode == http.StatusNotFound:
			// 410 Gone and 404 Not Found both mean the subscription no longer
			// exists at the push service — prune it so we stop paying for the
			// send on every fan-out.
			s.db.Delete(&sub)
			log.Printf("[WebPush] removed expired subscription %d (status %d)", sub.ID, resp.StatusCode)
		case resp.StatusCode < 200 || resp.StatusCode >= 300:
			// Any other non-2xx was previously invisible (only err!=nil logged).
			// One warn line per failure, endpoint host only (endpoints embed
			// per-device tokens; don't log them).
			log.Printf("[WebPush] push rejected: subscription=%d host=%s status=%d", sub.ID, endpointHost(sub.Endpoint), resp.StatusCode)
		}
	}
	return nil
}

// endpointHost extracts just the host from a push endpoint URL for logging;
// the path carries a per-device secret token and must stay out of logs.
func endpointHost(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "invalid"
	}
	return u.Host
}
