package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The staff dialog first learns that guests hold shares, then may record the
// payment in their place.
func TestMarkAlternativePayment_ReleasesHeldSharesOnlyWhenAsked(t *testing.T) {
	f := newCounterVisitFixture(t, "release-held")
	for _, guest := range []string{"g1", "g2"} {
		_, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
			BillID: f.bill.ID, GuestSessionID: guest, Mode: database.BillSplitModeCustom,
			AmountCents: 1000, IdempotencyKey: guest, HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
		})
		require.NoError(t, err)
	}
	pay := func(body map[string]any) (int, string) {
		w := performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path, body)
		var answer struct {
			Code string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer))
		return w.Code, answer.Code
	}

	status, code := pay(map[string]any{"amount": "10.00", "payment_method": "cash"})
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "split_share_conflict", code)

	status, _ = pay(map[string]any{"amount": "10.00", "payment_method": "cash", "release_held_shares": true})
	require.Equal(t, http.StatusOK, status)
	var bill database.Bill
	require.NoError(t, database.GetDB().First(&bill, f.bill.ID).Error)
	require.Equal(t, int64(1000), bill.PaidAmount)
	var held int64
	require.NoError(t, database.GetDB().Model(&database.BillSplitShare{}).
		Where("bill_id = ? AND status = ?", f.bill.ID, database.BillSplitShareStatusHeld).Count(&held).Error)
	require.Zero(t, held)
}

func TestMarkAlternativePayment_TellsStaffAGuestIsPayingOnline(t *testing.T) {
	f := newCounterVisitFixture(t, "release-online")
	share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
		BillID: f.bill.ID, GuestSessionID: "g1", Mode: database.BillSplitModeCustom,
		AmountCents: 2000, IdempotencyKey: "g1", HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: f.bill.ID, ParticipantAddr: "pi_1", ParticipantName: pluginTrackerParticipantName("stripe", &share.ID),
		Amount: 2000, BillAmountCents: 2000, PaymentMethod: "stripe", Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC(),
	}).Error)
	w := performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path,
		map[string]any{"amount": "10.00", "payment_method": "cash", "release_held_shares": true})
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)

	// So does confirming the request the same guest sent to the counter, while a
	// USDC transfer for the share may be on its way.
	quote := persistTestCryptoQuote(t, f.bill.ID, "usdc", 20_000_001, time.Now())
	require.NoError(t, database.GetDB().Model(quote).Update("split_share_id", share.ID).Error)
	request := &database.AlternativePayment{
		BillID: f.bill.ID, ParticipantAddr: database.BillSplitAlternativePaymentParticipantAddr(share.ID),
		Amount: 2000, PaymentMethod: database.PaymentMethodCard, Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC(),
	}
	require.NoError(t, database.GetDB().Create(request).Error)
	w = performPaymentRegressionRequest(t, f.router, http.MethodPost, f.path,
		map[string]any{"amount": "20.00", "payment_method": "card", "request_id": request.ID})
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"online_checkout_in_progress"`)
}
