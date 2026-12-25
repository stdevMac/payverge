package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/middleware"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/session"
)

const reversalTestReason = "guest complained"

// reversalFixture runs void and refund behind the middleware main.go gives
// them, starting with real tokens and sessions.
type reversalFixture struct {
	router   *gin.Engine
	business *database.Business
}

func newReversalFixture(t *testing.T) *reversalFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET_KEY", "delegated-refund-test-secret")
	db := setupPaymentRegressionDB(t)
	require.NoError(t, db.AutoMigrate(
		&database.CompVoidAudit{},
		&database.Order{},
		&database.InventorySettings{},
		&database.InventoryItem{},
		&database.InventoryRecipe{},
		&database.InventoryMovement{},
		&middleware.IdempotencyKey{},
	))
	previousStore := session.GlobalStore
	session.GlobalStore = session.NewStore(db)
	t.Cleanup(func() { session.GlobalStore = previousStore })

	ownerID := uint(61)
	business := createPaymentRegressionBusiness(t, "delegated-refund", &ownerID, "owner@example.com")

	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	router := gin.New()
	router.Use(server.HybridAuthenticationMiddleware())
	for action, handle := range map[string]gin.HandlerFunc{
		"void": handler.VoidBill, "refund": handler.RefundBillPayment,
	} {
		router.POST("/bills/:bill_id/"+action,
			server.RequireBillBusinessAccess(),
			server.RoleBasedAccessMiddleware("bills:refund"),
			middleware.Idempotency(db, "POST /bills/:bill_id/"+action),
			server.RequireManagerPIN("bill", action),
			handle)
	}
	return &reversalFixture{router: router, business: business}
}

func (f *reversalFixture) staff(t *testing.T, businessID uint, role database.StaffRole, grants string, denies ...string) *database.Staff {
	t.Helper()
	staff := &database.Staff{
		BusinessID: businessID, Email: fmt.Sprintf("staff-%d@example.com", time.Now().UnixNano()),
		Name: "Dana Manager", Role: role, IsActive: true, InvitedBy: "owner",
		CustomPermissions: grants, AuthzVersion: 1,
	}
	require.NoError(t, database.GetDB().Create(staff).Error)
	for _, permission := range denies {
		require.NoError(t, database.GetDB().Create(&database.StaffPermissionDeny{
			BusinessID: businessID, StaffID: staff.ID, Permission: permission, CreatedBy: "owner",
		}).Error)
	}
	return staff
}

// token opens a session that ends at expiresAt and signs a token for it.
func (f *reversalFixture) token(t *testing.T, provider string, expiresAt time.Time, sign func(sessionID uint) (string, error)) string {
	t.Helper()
	sess, err := session.GlobalStore.Create(session.CreateInput{
		TokenHash: fmt.Sprintf("pending-%d", time.Now().UnixNano()), Provider: provider, ExpiresAt: expiresAt,
	})
	require.NoError(t, err)
	token, err := sign(sess.ID)
	require.NoError(t, err)
	require.NoError(t, session.GlobalStore.UpdateTokenHash(sess.ID, session.HashToken(token)))
	return token
}

func (f *reversalFixture) staffToken(t *testing.T, staff *database.Staff, expiresAt time.Time) string {
	t.Helper()
	return f.token(t, "staff", expiresAt, func(id uint) (string, error) { return server.GenerateStaffToken(staff, id) })
}

func (f *reversalFixture) openBill(t *testing.T) *database.Bill {
	t.Helper()
	return createPaymentRegressionBill(t, f.business.ID, 25)
}

func (f *reversalFixture) paidBill(t *testing.T) (*database.Bill, *database.AlternativePayment) {
	t.Helper()
	bill := f.openBill(t)
	now := time.Now()
	payment := &database.AlternativePayment{
		BillID: bill.ID, ParticipantAddr: "guest", ParticipantName: "Guest", Amount: 2500, BillAmountCents: 2500,
		PaymentMethod: database.PaymentMethodCard, Status: database.AltPaymentStatusConfirmed,
		ConfirmedBy: "owner", ConfirmedAt: &now,
	}
	require.NoError(t, database.GetDB().Create(payment).Error)
	require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{
		"paid_amount": 2500, "status": database.BillStatusPaid,
	}).Error)
	return bill, payment
}

func (f *reversalFixture) post(t *testing.T, billID uint, action, token string, body map[string]any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/bills/%d/%s", billID, action), bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp := httptest.NewRecorder()
	f.router.ServeHTTP(resp, req)
	return resp
}

func (f *reversalFixture) voidBody() map[string]any {
	return map[string]any{"reason": reversalTestReason}
}

func refundBody(payment *database.AlternativePayment) map[string]any {
	return map[string]any{"alternative_payment_id": payment.ID, "reason": reversalTestReason}
}

func requireNothingReversed(t *testing.T, open, paid *database.Bill, payment *database.AlternativePayment) {
	t.Helper()
	var gotOpen, gotPaid database.Bill
	var gotPayment database.AlternativePayment
	require.NoError(t, database.GetDB().First(&gotOpen, open.ID).Error)
	require.NoError(t, database.GetDB().First(&gotPaid, paid.ID).Error)
	require.NoError(t, database.GetDB().First(&gotPayment, payment.ID).Error)
	require.Equal(t, database.BillStatusOpen, gotOpen.Status)
	require.Equal(t, int64(2500), gotPaid.PaidAmount)
	require.Equal(t, database.AltPaymentStatusConfirmed, gotPayment.Status)

	var events int64
	require.NoError(t, database.GetDB().Model(&database.BillHistoryEvent{}).Count(&events).Error)
	require.Zero(t, events)
}

func TestVoidAndRefundStayRefusedWithoutTheDelegatedPermission(t *testing.T) {
	const grant = `["bills:refund"]`
	hour := func() time.Time { return time.Now().Add(time.Hour) }

	cases := []struct {
		name   string
		token  func(t *testing.T, f *reversalFixture) string
		status int
	}{
		{"manager without the grant", func(t *testing.T, f *reversalFixture) string {
			return f.staffToken(t, f.staff(t, f.business.ID, database.StaffRoleManager, ""), hour())
		}, http.StatusForbidden},
		{"server without the grant", func(t *testing.T, f *reversalFixture) string {
			return f.staffToken(t, f.staff(t, f.business.ID, database.StaffRoleServer, `["bills:payment"]`), hour())
		}, http.StatusForbidden},
		{"grant with an explicit deny", func(t *testing.T, f *reversalFixture) string {
			return f.staffToken(t, f.staff(t, f.business.ID, database.StaffRoleManager, grant, "bills:refund"), hour())
		}, http.StatusForbidden},
		{"category grant with an explicit deny", func(t *testing.T, f *reversalFixture) string {
			return f.staffToken(t, f.staff(t, f.business.ID, database.StaffRoleManager, `["bills:*"]`, "bills:refund"), hour())
		}, http.StatusForbidden},
		{"grant at another venue", func(t *testing.T, f *reversalFixture) string {
			other := createPaymentRegressionBusiness(t, "delegated-refund-other", nil, "other@example.com")
			return f.staffToken(t, f.staff(t, other.ID, database.StaffRoleManager, grant), hour())
		}, http.StatusForbidden},
		{"customer token", func(t *testing.T, f *reversalFixture) string {
			customer := createPaymentRegressionCustomer(t, "guest@example.com")
			return f.token(t, "customer", hour(), func(id uint) (string, error) {
				return server.GenerateCustomerToken(customer.ID, customer.Email, id)
			})
		}, http.StatusUnauthorized},
		{"no token", func(*testing.T, *reversalFixture) string { return "" }, http.StatusUnauthorized},
		{"expired session", func(t *testing.T, f *reversalFixture) string {
			return f.staffToken(t, f.staff(t, f.business.ID, database.StaffRoleManager, grant), time.Now().Add(-time.Minute))
		}, http.StatusUnauthorized},
		{"grant changed after sign-in", func(t *testing.T, f *reversalFixture) string {
			staff := f.staff(t, f.business.ID, database.StaffRoleManager, grant)
			token := f.staffToken(t, staff, hour())
			require.NoError(t, database.GetDB().Model(staff).Update("authz_version", 2).Error)
			return token
		}, http.StatusUnauthorized},
		{"deactivated staff", func(t *testing.T, f *reversalFixture) string {
			staff := f.staff(t, f.business.ID, database.StaffRoleManager, grant)
			token := f.staffToken(t, staff, hour())
			require.NoError(t, database.GetDB().Model(staff).Update("is_active", false).Error)
			return token
		}, http.StatusUnauthorized},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newReversalFixture(t)
			open := f.openBill(t)
			paid, payment := f.paidBill(t)
			token := tc.token(t, f)

			resp := f.post(t, open.ID, "void", token, f.voidBody(), nil)
			require.Equal(t, tc.status, resp.Code, resp.Body.String())
			resp = f.post(t, paid.ID, "refund", token, refundBody(payment), nil)
			require.Equal(t, tc.status, resp.Code, resp.Body.String())

			requireNothingReversed(t, open, paid, payment)
		})
	}
}

// The handlers must refuse on their own, in case a route loses its middleware.
func TestVoidAndRefundHandlersRefuseWithoutRouteMiddleware(t *testing.T) {
	f := newReversalFixture(t)
	open := f.openBill(t)
	paid, payment := f.paidBill(t)
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)

	staff := func(businessID uint, grants string, denies ...string) map[string]any {
		return map[string]any{
			"token_type": "staff", "staff_id": uint(7), "staff_name": "Dana Manager",
			"staff_role": string(database.StaffRoleManager), "staff_business_id": businessID,
			"staff_custom_permissions": grants, "staff_permission_denies": append([]string{}, denies...),
		}
	}
	customer := staff(f.business.ID, `["bills:refund"]`)
	customer["token_type"] = "customer"
	unidentified := staff(f.business.ID, `["bills:refund"]`)
	delete(unidentified, "staff_id")

	for name, values := range map[string]map[string]any{
		"no grant":                staff(f.business.ID, ""),
		"explicit deny":           staff(f.business.ID, `["bills:refund"]`, "bills:refund"),
		"category grant and deny": staff(f.business.ID, `["bills:*"]`, "bills:refund"),
		"another venue":           staff(f.business.ID+1, `["bills:refund"]`),
		"customer":                customer,
		"staff without identity":  unidentified,
		"anonymous":               {},
	} {
		t.Run(name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) {
				for key, value := range values {
					c.Set(key, value)
				}
			})
			router.POST("/bills/:bill_id/void", handler.VoidBill)
			router.POST("/bills/:bill_id/refund", handler.RefundBillPayment)

			resp := performPaymentRegressionRequest(t, router, http.MethodPost, fmt.Sprintf("/bills/%d/void", open.ID), f.voidBody())
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
			resp = performPaymentRegressionRequest(t, router, http.MethodPost, fmt.Sprintf("/bills/%d/refund", paid.ID), refundBody(payment))
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())

			requireNothingReversed(t, open, paid, payment)
		})
	}
}

func TestManagerWithDelegatedRefundCanVoidAndRefund(t *testing.T) {
	const pin = "4821"
	f := newReversalFixture(t)
	manager := f.staff(t, f.business.ID, database.StaffRoleManager, `["bills:refund"]`)
	require.NoError(t, database.SetStaffPin(manager.ID, pin))
	token := f.staffToken(t, manager, time.Now().Add(time.Hour))

	open := f.openBill(t)
	paid, payment := f.paidBill(t)

	for _, tc := range []struct {
		action, targetType string
		bill               *database.Bill
		targetID           uint
		body               map[string]any
		event              string
	}{
		{"void", "bill", open, open.ID, f.voidBody(), database.BillHistoryEventBillVoided},
		{"refund", "alternative_payment", paid, payment.ID, refundBody(payment), database.BillHistoryEventPaymentRefunded},
	} {
		t.Run(tc.action, func(t *testing.T) {
			key := map[string]string{"Idempotency-Key": "delegated-" + tc.action}

			// The PIN is still asked for, and a wrong one is refused.
			resp := f.post(t, tc.bill.ID, tc.action, token, tc.body, key)
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), server.ErrCodePinRequired)
			resp = f.post(t, tc.bill.ID, tc.action, token, tc.body, map[string]string{
				"Idempotency-Key": key["Idempotency-Key"], "X-Manager-Pin": "0000",
			})
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
			require.Contains(t, resp.Body.String(), server.ErrCodePinInvalid)

			// A repeated request replays the first answer instead of acting twice.
			key["X-Manager-Pin"] = pin
			split, _, stop := events.GetHub().SubscribeWithReplayTopic(f.business.ID, 0, "bill.split.updated")
			defer stop()
			first := f.post(t, tc.bill.ID, tc.action, token, tc.body, key)
			require.Equal(t, http.StatusOK, first.Code, first.Body.String())
			// Guests splitting this bill see at once what is left to pay.
			select {
			case <-split:
			case <-time.After(time.Second):
				t.Error("the split was not announced")
			}
			again := f.post(t, tc.bill.ID, tc.action, token, tc.body, key)
			require.Equal(t, http.StatusOK, again.Code, again.Body.String())
			require.JSONEq(t, first.Body.String(), again.Body.String())

			var events []database.BillHistoryEvent
			require.NoError(t, database.GetDB().Where("bill_id = ? AND event_type = ?", tc.bill.ID, tc.event).Find(&events).Error)
			require.Len(t, events, 1)
			require.Equal(t, "staff:Dana Manager", events[0].Actor)
			require.Equal(t, reversalTestReason, events[0].Reason)

			var audits []database.CompVoidAudit
			require.NoError(t, database.GetDB().Where("action = ?", tc.action).Find(&audits).Error)
			require.Len(t, audits, 1)
			audit := audits[0]
			require.NotNil(t, audit.StaffID)
			require.Equal(t, manager.ID, *audit.StaffID)
			require.Equal(t, f.business.ID, audit.BusinessID)
			require.Equal(t, tc.targetType, audit.TargetType)
			require.Equal(t, fmt.Sprint(tc.targetID), audit.TargetID)
			require.True(t, audit.PinPresent)
			require.Equal(t, reversalTestReason, audit.Reason)
			require.NotNil(t, audit.AmountCents)
			require.Equal(t, int64(2500), *audit.AmountCents)
		})
	}
}

// The refund hands back the tip as well, so the audit entry must say so.
func TestAlternativePaymentRefundAuditIncludesTip(t *testing.T) {
	f := newReversalFixture(t)
	bill, payment := f.paidBill(t)
	require.NoError(t, database.GetDB().Model(payment).Updates(map[string]any{
		"bill_amount_cents": 2500, "tip_amount_cents": 400,
	}).Error)
	require.NoError(t, database.GetDB().Model(bill).Update("tip_amount", 400).Error)
	manager := f.staff(t, f.business.ID, database.StaffRoleManager, `["bills:refund"]`)
	require.NoError(t, database.SetStaffPin(manager.ID, "4821"))
	token := f.staffToken(t, manager, time.Now().Add(time.Hour))

	resp := f.post(t, bill.ID, "refund", token, refundBody(payment), map[string]string{"X-Manager-Pin": "4821"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	var audit database.CompVoidAudit
	require.NoError(t, database.GetDB().Where("action = ?", "refund").First(&audit).Error)
	require.NotNil(t, audit.AmountCents)
	require.Equal(t, int64(2900), *audit.AmountCents)
}
