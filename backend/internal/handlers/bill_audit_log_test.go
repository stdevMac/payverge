package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

func createAuditTestPayment(t *testing.T, id, billID uint) *database.Payment {
	t.Helper()
	payment := &database.Payment{
		ID: id, BillID: billID, PayerAddr: "guest", Amount: 2500, PaymentMethod: "cash",
		TxHash: fmt.Sprintf("audit-%d", id), Status: database.PaymentStatusConfirmed,
	}
	require.NoError(t, database.GetDB().Create(payment).Error)
	return payment
}

func createAuditTestAlternativePayment(t *testing.T, id, billID uint) *database.AlternativePayment {
	t.Helper()
	payment := &database.AlternativePayment{
		ID: id, BillID: billID, ParticipantAddr: "guest", Amount: 2500, BillAmountCents: 2500,
		PaymentMethod: database.PaymentMethodCard, Status: database.AltPaymentStatusConfirmed, ConfirmedBy: "owner",
	}
	require.NoError(t, database.GetDB().Create(payment).Error)
	return payment
}

func auditTargets(entries []database.CompVoidAudit) []string {
	targets := make([]string, 0, len(entries))
	for _, entry := range entries {
		targets = append(targets, entry.TargetType+":"+entry.TargetID)
	}
	return targets
}

func TestRefundsAreListedOnTheirOwnBillOnly(t *testing.T) {
	f := newReversalFixture(t)
	other := createPaymentRegressionBusiness(t, "audit-other-venue", nil, "other@example.com")
	bill := createPaymentRegressionBill(t, f.business.ID, 50)
	sameVenueBill := createPaymentRegressionBill(t, f.business.ID, 25)
	otherVenueBill := createPaymentRegressionBill(t, other.ID, 25)

	// Both payments share their number with the other venue's bill.
	collidingID := otherVenueBill.ID
	payment := createAuditTestPayment(t, collidingID, bill.ID)
	alternative := createAuditTestAlternativePayment(t, collidingID, bill.ID)
	require.NoError(t, database.GetDB().Model(bill).Updates(map[string]any{
		"paid_amount": 5000, "status": database.BillStatusPaid,
	}).Error)
	// These share their number with neither refund.
	createAuditTestPayment(t, collidingID+100, sameVenueBill.ID)
	createAuditTestAlternativePayment(t, collidingID+101, otherVenueBill.ID)

	manager := f.staff(t, f.business.ID, database.StaffRoleManager, `["bills:refund"]`)
	require.NoError(t, database.SetStaffPin(manager.ID, "4821"))
	token := f.staffToken(t, manager, time.Now().Add(time.Hour))
	for _, body := range []map[string]any{
		{"payment_id": payment.ID, "reason": reversalTestReason},
		refundBody(alternative),
	} {
		resp := f.post(t, bill.ID, "refund", token, body, map[string]string{"X-Manager-Pin": "4821"})
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	}

	list := func(venueID, billID uint) []database.CompVoidAudit {
		resp := performPaymentRegressionRequest(t, staffBillRouter(database.StaffRoleManager, venueID),
			http.MethodGet, fmt.Sprintf("/bills/%d/audit", billID), nil)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var body struct {
			Entries []database.CompVoidAudit `json:"entries"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		return body.Entries
	}

	require.Equal(t, []string{
		fmt.Sprintf("alternative_payment:%d", collidingID),
		fmt.Sprintf("payment:%d", collidingID),
	}, auditTargets(list(f.business.ID, bill.ID)))
	require.Empty(t, list(f.business.ID, sameVenueBill.ID))
	require.Empty(t, list(other.ID, otherVenueBill.ID))
}

// target_id is a varchar and the payment IDs are integers, which only Postgres
// refuses to compare.
func TestBillAuditLogOnPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	database.SetTestDB(pg.DB)

	business := createPaymentRegressionBusiness(t, "audit-venue", nil, "venue@example.com")
	other := createPaymentRegressionBusiness(t, "audit-other-venue", nil, "other@example.com")
	bill := createPaymentRegressionBill(t, business.ID, 50)
	otherVenueBill := createPaymentRegressionBill(t, other.ID, 25)
	createAuditTestPayment(t, otherVenueBill.ID, bill.ID)
	createAuditTestAlternativePayment(t, otherVenueBill.ID, bill.ID)

	// Rows from before the venue was recorded hold business 0.
	start := time.Now().UTC()
	for i, row := range []database.CompVoidAudit{
		{TargetType: "bill", TargetID: fmt.Sprint(bill.ID), Action: "refund"},
		{TargetType: "payment", TargetID: fmt.Sprint(otherVenueBill.ID), Action: "refund"},
		{TargetType: "alternative_payment", TargetID: fmt.Sprint(otherVenueBill.ID), Action: "refund", BusinessID: business.ID},
		{TargetType: "bill", TargetID: fmt.Sprint(otherVenueBill.ID), Action: "void", BusinessID: other.ID},
	} {
		row.CreatedAt = start.Add(time.Duration(i) * time.Second)
		require.NoError(t, database.GetDB().Create(&row).Error)
	}

	rows, err := database.ListCompVoidAuditForBill(bill.ID, 50)
	require.NoError(t, err)
	require.Equal(t, []string{
		fmt.Sprintf("alternative_payment:%d", otherVenueBill.ID),
		fmt.Sprintf("payment:%d", otherVenueBill.ID),
		fmt.Sprintf("bill:%d", bill.ID),
	}, auditTargets(rows))

	rows, err = database.ListCompVoidAuditForBill(otherVenueBill.ID, 50)
	require.NoError(t, err)
	require.Equal(t, []string{fmt.Sprintf("bill:%d", otherVenueBill.ID)}, auditTargets(rows))
}
