package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/auth"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/emails"
)

type resetMailStub struct {
	err  error
	sent int
}

func (p *resetMailStub) Send(context.Context, emails.EmailMessage) error {
	p.sent++
	return p.err
}

type resetSuppressAll struct{}

func (resetSuppressAll) Lookup(context.Context, string) (*emails.EmailSuppression, error) {
	return &emails.EmailSuppression{LastEventAt: time.Now()}, nil
}

func TestAdminResetPasswordReportsWhetherTheEmailWasSent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&database.User{}, &auth.UserAuth{}, &database.AdminAction{}))
	database.SetTestDB(db)
	user := database.User{Email: "owner@pos.example", AuthMethod: "email"}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&auth.UserAuth{UserID: user.ID, Provider: "email", ProviderUserID: user.Email}).Error)

	previous := emails.EmailServerInstance
	t.Cleanup(func() { emails.EmailServerInstance = previous })
	t.Setenv("EMAIL_PROVIDER", "smtp")

	reset := func(server *emails.EmailServer) *httptest.ResponseRecorder {
		emails.EmailServerInstance = server
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(int(user.ID))}}
		c.Set("user_id", uint(99))
		NewAdminUserHandler(auth.NewAuthService(db)).AdminResetPassword(c)
		return w
	}
	newServer := func(p emails.EmailProvider) *emails.EmailServer {
		s, err := emails.NewEmailServer(p, "a@pos.example", "b@pos.example", "../../email/templates")
		require.NoError(t, err)
		return s
	}
	actions := func() (n int64) {
		require.NoError(t, db.Model(&database.AdminAction{}).Count(&n).Error)
		return n
	}

	require.Equal(t, http.StatusServiceUnavailable, reset(nil).Code)

	w := reset(newServer(&resetMailStub{err: errors.New("535 authentication failed")}))
	require.Equal(t, http.StatusBadGateway, w.Code)
	require.Contains(t, w.Body.String(), "EMAIL_SEND_FAILED")
	require.NotContains(t, w.Body.String(), "535")

	suppressed := newServer(&resetMailStub{})
	suppressed.SetSuppressionStore(resetSuppressAll{})
	w = reset(suppressed)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Contains(t, w.Body.String(), "EMAIL_SUPPRESSED")
	require.Zero(t, actions(), "a reset that was not sent is not audited as done")

	ok := &resetMailStub{}
	w = reset(newServer(ok))
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"success":true,"email_enabled":true}`, w.Body.String())
	require.Equal(t, 1, ok.sent)
	require.EqualValues(t, 1, actions())

	t.Setenv("EMAIL_PROVIDER", "log")
	w = reset(newServer(&resetMailStub{}))
	require.JSONEq(t, `{"success":true,"email_enabled":false}`, w.Body.String())
}
