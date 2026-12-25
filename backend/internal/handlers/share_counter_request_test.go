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
	// Staff see it for as long as the share waits for it, after both requests.
	var held database.BillSplitShare
	require.NoError(t, database.GetDB().First(&held, share.ID).Error)
	require.WithinDuration(t, *held.HoldExpiresAt, *requests[0].ExpiresAt, time.Second)
	require.True(t, requests[0].ExpiresAt.After(time.Now().UTC().Add(29*time.Minute)))
}

// The guest walks to the counter: the request lasts as long as the share, the
// guest's screen hears of the new end, and staff take the money once.
func TestRequestAlternativePayment_ShareRequestLastsAsLongAsTheShare(t *testing.T) {
	for name, tc := range map[string]struct {
		hold      any
		confirmAt time.Duration // how much of the new hold has passed
		wantErr   error
	}{
		"short hold is extended":    {hold: time.Now().UTC().Add(time.Minute), confirmAt: 0},
		"no hold is held forever":   {hold: nil, confirmAt: 0},
		"an expired one is refused": {hold: time.Now().UTC().Add(time.Minute), confirmAt: 31 * time.Minute, wantErr: database.ErrAlternativePaymentRequestExpired},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCounterVisitFixture(t, "share-lasts")
			handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
			f.router.POST("/guest/bill/:bill_token/request-alternative-payment", handler.RequestAlternativePayment)
			share, _, err := database.HoldBillSplitShare(database.HoldBillSplitShareInput{
				BillID: f.bill.ID, GuestSessionID: "g1", Mode: database.BillSplitModeCustom,
				AmountCents: 1000, IdempotencyKey: "g1", HoldTTL: 10 * time.Minute, Now: time.Now().UTC(),
			})
			require.NoError(t, err)
			gdb := database.GetDB()
			require.NoError(t, gdb.Model(&database.BillSplitShare{}).Where("id = ?", share.ID).Update("hold_expires_at", tc.hold).Error)
			split, _, stop := events.GetHub().SubscribeWithReplayTopic(f.bill.BusinessID, 0, "bill.split.updated")
			defer stop()

			w := performPaymentRegressionRequestWithGuestSession(t, f.router, http.MethodPost,
				fmt.Sprintf("/guest/bill/%s/request-alternative-payment", f.bill.PublicToken), map[string]any{
					"amount": "10.00", "payment_method": "cash", "split_share_id": share.ID,
				}, "g1")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			select {
			case event := <-split:
				require.Contains(t, string(event.Data), `"hold_expires_at"`)
			case <-time.After(time.Second):
				t.Fatal("the guest's screen was not told")
			}

			var request database.AlternativePayment
			require.NoError(t, gdb.Where("bill_id = ?", f.bill.ID).First(&request).Error)
			var held database.BillSplitShare
			require.NoError(t, gdb.First(&held, share.ID).Error)
			require.NotNil(t, held.HoldExpiresAt)
			require.WithinDuration(t, time.Now().Add(30*time.Minute), *held.HoldExpiresAt, 10*time.Second)
			require.WithinDuration(t, *held.HoldExpiresAt, *request.ExpiresAt, time.Second)

			if tc.confirmAt > 0 {
				past := time.Now().UTC().Add(30*time.Minute - tc.confirmAt)
				require.NoError(t, gdb.Model(&held).Update("hold_expires_at", past).Error)
				require.NoError(t, gdb.Model(&request).Update("expires_at", past).Error)
			}
			_, _, err = database.ConfirmPendingAlternativePayment(f.bill.ID, request.ID, "staff", nil)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			// Never a second time, whichever way the first went.
			_, _, err = database.ConfirmPendingAlternativePayment(f.bill.ID, request.ID, "staff", nil)
			var bill database.Bill
			require.NoError(t, gdb.First(&bill, f.bill.ID).Error)
			if tc.wantErr != nil {
				require.Error(t, err)
				require.Zero(t, bill.PaidAmount)
			} else {
				require.EqualValues(t, 1000, bill.PaidAmount)
			}
		})
	}
}

// Without a share a request keeps its short life.
func TestRequestAlternativePayment_OrdinaryRequestStaysShort(t *testing.T) {
	f := newCounterVisitFixture(t, "ordinary-short")
	handler := NewPaymentHandler(database.GetDBWrapper(), nil, nil, nil)
	f.router.POST("/guest/bill/:bill_token/request-alternative-payment", handler.RequestAlternativePayment)
	w := performPaymentRegressionRequestWithGuestSession(t, f.router, http.MethodPost,
		fmt.Sprintf("/guest/bill/%s/request-alternative-payment", f.bill.PublicToken), map[string]any{
			"amount": "10.00", "payment_method": "cash",
		}, "g1")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var request database.AlternativePayment
	require.NoError(t, database.GetDB().Where("bill_id = ?", f.bill.ID).First(&request).Error)
	require.WithinDuration(t, time.Now().Add(database.AlternativePaymentRequestTTL), *request.ExpiresAt, 10*time.Second)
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
