package auth

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"

	"github.com/stretchr/testify/require"
)

// Sign-up shows these refusals next to the invite field, so each one has to be
// told apart from a plain permission error.
func TestRegisterInviteRefusalsCarryAReason(t *testing.T) {
	h, db, svc := newModeRegisterHandler(t, config.RegistrationModeInvite)

	register := func(email, code string) (int, string) {
		t.Helper()
		w, c := postJSON(t, map[string]string{
			"email": email, "password": "password123", "name": "Ana", "invite_code": code,
		})
		h.Register(c)
		var body struct {
			Params struct {
				Reason string `json:"reason"`
			} `json:"params"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), w.Body.String())
		return w.Code, body.Params.Reason
	}
	oneSeat := func() string {
		t.Helper()
		_, code, err := svc.CreateInviteBatch(t.Context(), runtimecontrol.CreateInviteBatchInput{
			Name: "one", CohortCap: 1, Owner: "self-host", Reason: "test",
			ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
		})
		require.NoError(t, err)
		return code
	}

	status, reason := register("none@example.test", "")
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, "invite_required", reason)

	status, reason = register("typo@example.test", "not-a-code")
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, "invite_expired", reason)

	full := oneSeat()
	status, _ = register("first@example.test", full)
	require.Equal(t, http.StatusCreated, status)
	status, reason = register("second@example.test", full)
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "invite_full", reason)

	// The claim outlives the account it was used for.
	require.NoError(t, db.Create(&runtimecontrol.InviteClaim{
		InviteBatchID: 1, NormalizedEmail: "again@example.test", ClaimedAt: time.Now(),
	}).Error)
	status, reason = register("again@example.test", oneSeat())
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "invite_already_claimed", reason)
}

// Without a good code the answer must not tell which addresses have an account,
// and must not release an abandoned sign-up either.
func TestRegisterWithoutAGoodInviteDoesNotTellWhoHasAnAccount(t *testing.T) {
	h, db, svc := newModeRegisterHandler(t, config.RegistrationModeInvite)
	oneSeat := func() string {
		_, code, err := svc.CreateInviteBatch(t.Context(), runtimecontrol.CreateInviteBatchInput{
			Name: "one", CohortCap: 1, Owner: "self-host", Reason: "test",
			ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
		})
		require.NoError(t, err)
		return code
	}
	register := func(email, code string) (int, string) {
		w, c := postJSON(t, map[string]string{
			"email": email, "password": "password123", "name": "Ana", "invite_code": code,
		})
		h.Register(c)
		return w.Code, w.Body.String()
	}
	used := oneSeat()
	status, body := register("known@example.test", used)
	require.Equal(t, http.StatusCreated, status, body)
	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Update("verification_expiry", time.Now().Add(-time.Hour)).Error)
	require.NoError(t, db.Exec("UPDATE users SET created_at = ?", time.Now().Add(-48*time.Hour)).Error)

	for _, code := range []string{"", "not-a-code", used} {
		knownStatus, knownBody := register("known@example.test", code)
		freeStatus, freeBody := register("free@example.test", code)
		require.Equal(t, freeStatus, knownStatus)
		require.Equal(t, freeBody, knownBody)
		require.NotEqual(t, http.StatusCreated, freeStatus)
	}
	require.EqualValues(t, 1, userCount(t, db, "known@example.test"))

	// Someone who was invited still learns that the account exists.
	require.NoError(t, db.Model(&UserAuth{}).Where("1 = 1").Update("verification_expiry", time.Now().Add(time.Hour)).Error)
	status, body = register("known@example.test", oneSeat())
	require.Equal(t, http.StatusConflict, status, body)
	require.Contains(t, body, "VALIDATION_DUPLICATE_EMAIL")
}
