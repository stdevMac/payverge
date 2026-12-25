package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
)

// A guest asks to pay their share at the counter, comes back later and asks
// again with a tip: staff keep one request, brought up to date.
func TestRequestAlternativePayment_RepeatedShareRequestIsOneRequest(t *testing.T) {
	f := newCounterVisitFixture(t, "share-again")
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	f.router.POST("/guest/bill/:bill_token/request-alternative-payment", handler.RequestAlternativePayment)
	share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
		BillID: f.bill.ID, GuestSessionID: "g1", Mode: database.BillSplitModeCustom,
		AmountCents: 1000, IdempotencyKey: "g1", HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	ask := func(tip string) {
		w := performPaymentRegressionRequestWithGuestSession(t, f.router, http.MethodPost,
			fmt.Sprintf("/guest/bill/%s/request-alternative-payment", f.bill.PublicToken), map[string]any{
				"amount": "10.00", "tip_amount": tip, "payment_method": "cash", "split_share_id": share.ID,
				"participant_name": "tip " + tip,
			}, "g1")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	ask("0.00")
	require.NoError(t, database.GetDB().Model(&database.AlternativePayment{}).Where("bill_id = ?", f.bill.ID).
		Updates(map[string]any{"idempotency_key_hash": strings.Repeat("a", 64), "expires_at": time.Now().UTC().Add(time.Minute)}).Error)
	ask("2.00")

	var requests []database.AlternativePayment
	require.NoError(t, database.GetDB().Where("bill_id = ?", f.bill.ID).Find(&requests).Error)
	require.Len(t, requests, 1)
	require.EqualValues(t, 200, requests[0].TipAmountCents)
	require.True(t, requests[0].ExpiresAt.After(time.Now().UTC().Add(4*time.Minute)))
}

func TestMarkAlternativePayment_SettlesTheShareStaffNamed(t *testing.T) {
	f := newCounterVisitFixture(t, "staff-named-share")
	var shares []uint
	for _, guest := range []string{"g1", "g2"} {
		share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
			BillID: f.bill.ID, GuestSessionID: guest, Mode: database.BillSplitModeCustom,
			AmountCents: 1000, IdempotencyKey: guest, HoldTTL: 30 * time.Minute, Now: time.Now().UTC(),
		})
		require.NoError(t, err)
		shares = append(shares, share.ID)
	}
	waiting := &database.AlternativePayment{BillID: f.bill.ID, ParticipantAddr: database.BillSplitAlternativePaymentParticipantAddr(shares[0]),
		Amount: 1000, BillAmountCents: 1000, PaymentMethod: database.PaymentMethodCash, Status: database.AltPaymentStatusPending, CreatedAt: time.Now().UTC()}
	require.NoError(t, database.GetDB().Create(waiting).Error)
	received, _, stop := events.GetHub().SubscribeWithReplayTopic(f.bill.BusinessID, 0, "payment.received")
	defer stop()
	require.Equal(t, http.StatusOK, f.pay(t, map[string]any{"amount": "10.00", "payment_method": "cash", "split_share_id": shares[0]}))
	select {
	case event := <-received:
		// The dashboards stop waiting for the guest's own request.
		require.Contains(t, string(event.Data), fmt.Sprintf(`"request_id":%d`, waiting.ID))
	case <-time.After(time.Second):
		t.Fatal("no payment.received")
	}
	for i, status := range []database.BillSplitShareStatus{database.BillSplitShareStatusSettled, database.BillSplitShareStatusHeld} {
		var share database.BillSplitShare
		require.NoError(t, database.GetDB().First(&share, shares[i]).Error)
		require.Equal(t, status, share.Status)
	}
	require.Equal(t, http.StatusConflict, f.pay(t, map[string]any{"amount": "10.00", "payment_method": "card", "split_share_id": shares[0]}))
}
