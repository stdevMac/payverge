package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/stdevmac/payverge/backend/internal/config"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
)

const callbackTestFrontend = "https://venue.example.test"

func assertGoogleAuthErrorRedirect(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()
	require.Equal(t, http.StatusTemporaryRedirect, w.Code, "a failed callback must send the browser back, body: %s", w.Body.String())
	location, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/dashboard", location.Path)
	assert.Equal(t, url.Values{"auth_error": {code}}, location.Query())
}

func googleCallbackRequest(h *AuthHandler, query, state string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback?"+query, nil)
	c.Request.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: state})
	h.GoogleCallback(c)
	return w
}

// Google sends the browser to the callback as a page load, so every failure has
// to end on the sign-in page and not on a JSON body.
func TestGoogleCallbackFailuresReturnToSignIn(t *testing.T) {
	t.Setenv("PUBLIC_URL", callbackTestFrontend)
	exchanged := func(context.Context, string) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "access", Expiry: time.Now().Add(time.Hour)}, nil
	}
	identity := func(info GoogleUserInfo) func(context.Context, string) (*GoogleUserInfo, error) {
		return func(context.Context, string) (*GoogleUserInfo, error) { return &info, nil }
	}
	registrationMode := func(t *testing.T, h *AuthHandler, mode config.RegistrationModeValue) {
		require.NoError(t, h.db.Exec(runtimeControlTestSchema).Error)
		h.SetRegistrationAdmission(runtimecontrol.New(h.db).WithRegistrationMode(func() config.RegistrationModeValue { return mode }))
	}
	const live = "state=live-state"

	cases := []struct {
		name  string
		query string
		setup func(t *testing.T, h *AuthHandler)
		want  string
	}{
		{name: "unknown state", query: "code=x&state=unknown", want: "state_expired"},
		{name: "cancelled at Google", query: "error=access_denied&" + live, want: "cancelled"},
		{name: "other provider error", query: "error=%3Cscript%3E&" + live, want: "provider_error"},
		{name: "a redirect in the query is ignored", query: "error=access_denied&redirect=https%3A%2F%2Fevil.test&" + live, want: "cancelled"},
		{name: "code exchange fails", query: "code=x&" + live, want: "provider_error", setup: func(t *testing.T, h *AuthHandler) {
			h.exchangeGoogleCodeFn = func(context.Context, string) (*oauth2.Token, error) { return nil, errors.New("boom") }
		}},
		{name: "user info fails", query: "code=x&" + live, want: "provider_error", setup: func(t *testing.T, h *AuthHandler) {
			h.exchangeGoogleCodeFn = exchanged
			h.getGoogleUserInfoFn = func(context.Context, string) (*GoogleUserInfo, error) { return nil, errors.New("boom") }
		}},
		{name: "Google email not verified", query: "code=x&" + live, want: "email_unverified", setup: func(t *testing.T, h *AuthHandler) {
			h.exchangeGoogleCodeFn = exchanged
			h.getGoogleUserInfoFn = identity(GoogleUserInfo{ID: "g1", Email: "new@example.com"})
		}},
		{name: "registration closed", query: "code=x&" + live, want: "registration_closed", setup: func(t *testing.T, h *AuthHandler) {
			registrationMode(t, h, config.RegistrationModeClosed)
			h.exchangeGoogleCodeFn = exchanged
			h.getGoogleUserInfoFn = identity(GoogleUserInfo{ID: "g2", Email: "new@example.com", VerifiedEmail: true})
		}},
		{name: "no invite in the default mode", query: "code=x&" + live, want: "invite_required", setup: func(t *testing.T, h *AuthHandler) {
			registrationMode(t, h, config.RegistrationModeInvite)
			h.exchangeGoogleCodeFn = exchanged
			h.getGoogleUserInfoFn = identity(GoogleUserInfo{ID: "g4", Email: "new@example.com", VerifiedEmail: true})
		}},
		{name: "existing account with an unproven email", query: "code=x&" + live, want: "email_unproven", setup: func(t *testing.T, h *AuthHandler) {
			t.Setenv("EMAIL_VERIFICATION", "off")
			// A linked wallet marks the account as used, so it cannot be merged.
			user := &database.User{Email: "taken@example.com", AuthMethod: "email", Role: "user", Address: "0xabc"}
			require.NoError(t, h.db.Create(user).Error)
			require.NoError(t, h.db.Create(&UserAuth{UserID: user.ID, Provider: "email", ProviderUserID: user.Email, PasswordHash: "hash"}).Error)
			h.exchangeGoogleCodeFn = exchanged
			h.getGoogleUserInfoFn = identity(GoogleUserInfo{ID: "g3", Email: user.Email, VerifiedEmail: true})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newAuthEnvelopeHandler(t)
			h.stateStore.Set("live-state", time.Now().Add(time.Minute), "", 0)
			if tc.setup != nil {
				tc.setup(t, h)
			}
			query, err := url.ParseQuery(tc.query)
			require.NoError(t, err)

			w := googleCallbackRequest(h, tc.query, query.Get("state"))

			assertGoogleAuthErrorRedirect(t, w, tc.want)
			assert.Contains(t, w.Header().Get("Location"), callbackTestFrontend+"/dashboard?")
			if query.Get("state") == "live-state" {
				_, reusable := h.stateStore.Consume("live-state")
				assert.False(t, reusable, "a failed callback must still use up the state")
			}
		})
	}
}

func TestGoogleStaffCallbackFailuresReturnToStaffLogin(t *testing.T) {
	t.Setenv("PUBLIC_URL", callbackTestFrontend)
	staffLogin := callbackTestFrontend + "/staff/login"

	cases := []struct {
		name, query, redirect, want string
		setup                       func(h *AuthHandler)
	}{
		{name: "unknown state", query: "code=x&state=unknown", redirect: staffLogin, want: staffLogin + "?staff_error=state_expired"},
		{name: "cancelled", query: "error=access_denied&state=staff-state", redirect: staffLogin, want: staffLogin + "?staff_error=cancelled"},
		{name: "exchange fails", query: "code=x&state=staff-state", redirect: staffLogin, want: staffLogin + "?staff_error=provider_error"},
		{name: "keeps the query of the start page", query: "error=access_denied&state=staff-state", redirect: staffLogin + "?redirect=%2Fx", want: staffLogin + "?redirect=%2Fx&staff_error=cancelled"},
		{name: "user info fails", query: "code=x&state=staff-state", redirect: staffLogin, want: staffLogin + "?staff_error=provider_error", setup: func(h *AuthHandler) {
			h.exchangeGoogleCodeFn = func(context.Context, string) (*oauth2.Token, error) {
				return &oauth2.Token{AccessToken: "access", Expiry: time.Now().Add(time.Hour)}, nil
			}
			h.getGoogleUserInfoFn = func(context.Context, string) (*GoogleUserInfo, error) { return nil, errors.New("boom") }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &AuthHandler{
				oauthConfig:     &OAuthConfig{},
				staffStateStore: map[string]StaffOAuthState{"staff-state": {ExpiresAt: time.Now().Add(time.Minute), Redirect: tc.redirect}},
			}
			if tc.setup != nil {
				tc.setup(h)
			}
			query, err := url.ParseQuery(tc.query)
			require.NoError(t, err)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/staff/callback?"+tc.query, nil)
			c.Request.AddCookie(&http.Cookie{Name: oauthStateCookieName, Value: query.Get("state")})

			h.GoogleStaffCallback(c)

			assert.Equal(t, http.StatusTemporaryRedirect, w.Code, w.Body.String())
			assert.Equal(t, tc.want, w.Header().Get("Location"))
		})
	}
}

func TestGoogleStaffCallbackRecordsTheSignIn(t *testing.T) {
	t.Setenv("PUBLIC_URL", callbackTestFrontend)
	h, _ := newAuthEnvelopeHandler(t)
	previous := database.GetDB()
	database.SetTestDB(h.db)
	t.Cleanup(func() { database.SetTestDB(previous) })
	require.NoError(t, h.db.AutoMigrate(&database.Staff{}))
	staff := &database.Staff{BusinessID: 1, Name: "Sam", Email: "sam@example.com", Role: database.StaffRoleServer, IsActive: true}
	require.NoError(t, h.db.Create(staff).Error)
	h.staffStateStore = map[string]StaffOAuthState{
		"staff-state": {ExpiresAt: time.Now().Add(time.Minute), Redirect: callbackTestFrontend + "/staff/login"},
	}
	h.exchangeGoogleCodeFn = func(context.Context, string) (*oauth2.Token, error) { return &oauth2.Token{AccessToken: "t"}, nil }
	h.getGoogleUserInfoFn = func(context.Context, string) (*GoogleUserInfo, error) {
		return &GoogleUserInfo{ID: "g", Email: staff.Email, VerifiedEmail: true}, nil
	}

	w := googleCallbackRequest(h, "code=x&state=staff-state", "staff-state")

	require.Contains(t, w.Header().Get("Location"), "staff_auth=success")
	var stored database.Staff
	require.NoError(t, h.db.First(&stored, staff.ID).Error)
	require.NotNil(t, stored.LastLoginAt)
}
