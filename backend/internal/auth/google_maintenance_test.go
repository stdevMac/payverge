package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
)

// The callback is a GET, so the middleware that blocks sign-ups in maintenance
// and read-only mode lets it through. It must check for itself.
func TestGoogleSignInMakesNoAccountWhileWritesArePaused(t *testing.T) {
	t.Setenv("PUBLIC_URL", callbackTestFrontend)
	for _, control := range []runtimecontrol.ControlKey{runtimecontrol.ControlMaintenance, runtimecontrol.ControlReadOnly} {
		t.Run(string(control), func(t *testing.T) {
			h, db := newAuthEnvelopeHandler(t)
			require.NoError(t, db.Exec(runtimeControlTestSchema).Error)
			service := runtimecontrol.New(db).WithRegistrationMode(func() config.RegistrationModeValue { return config.RegistrationModeOpen })
			h.SetRegistrationAdmission(service)
			require.NoError(t, db.AutoMigrate(&runtimecontrol.Control{}))
			pause := func(on bool) {
				require.NoError(t, db.Where("1 = 1").Delete(&runtimecontrol.Control{}).Error)
				require.NoError(t, db.Create(&runtimecontrol.Control{Key: control, Enabled: on, Owner: "o", Reason: "r", ExpiresAt: time.Now().Add(time.Hour)}).Error)
			}
			signIn := func(info GoogleUserInfo) string {
				h.exchangeGoogleCodeFn = func(context.Context, string) (*oauth2.Token, error) {
					return &oauth2.Token{AccessToken: "access", Expiry: time.Now().Add(time.Hour)}, nil
				}
				h.getGoogleUserInfoFn = func(context.Context, string) (*GoogleUserInfo, error) { return &info, nil }
				h.stateStore.Set("live-state", time.Now().Add(time.Minute), "", 0)
				w := googleCallbackRequest(h, "code=x&state=live-state", "live-state")
				require.Equal(t, http.StatusTemporaryRedirect, w.Code)
				return w.Header().Get("Location")
			}
			accounts := func() (n int64) {
				require.NoError(t, db.Model(&database.User{}).Count(&n).Error)
				return n
			}

			fresh := GoogleUserInfo{ID: "g1", Email: "new@example.com", VerifiedEmail: true}
			pause(true)
			require.Equal(t, callbackTestFrontend+"/dashboard?auth_error=writes_paused", signIn(fresh))
			require.Zero(t, accounts())

			pause(false)
			require.NotContains(t, signIn(fresh), "auth_error")
			require.EqualValues(t, 1, accounts())

			// Somebody with an account still gets in.
			pause(true)
			require.NotContains(t, signIn(fresh), "auth_error")
			require.NoError(t, db.Create(&database.User{Email: "wallet@example.com", AuthMethod: "web3", Role: "user", Address: "0xabc"}).Error)
			require.NotContains(t, signIn(GoogleUserInfo{ID: "g2", Email: "wallet@example.com", VerifiedEmail: true}), "auth_error")
			require.EqualValues(t, 2, accounts())
		})
	}
}
