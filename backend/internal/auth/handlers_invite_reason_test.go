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
