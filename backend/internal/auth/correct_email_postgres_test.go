//go:build integration_postgres

package auth

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The correct-address flow runs hand-written SQL (LIKE on the packed token, the
// CASE in the password updates, the invite move), and its last guard against a
// taken address is the unique index on users. Both need real Postgres at the
// production schema.
func newCorrectEmailPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	setEmailMode(t, "smtp", "required")
	pg, err := genesisdb.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	return pg.DB
}

func seedUnverified(t *testing.T, db *gorm.DB, email string) uint {
	t.Helper()
	hash, err := HashPassword("password123")
	require.NoError(t, err)
	user := database.User{Email: email, Name: "Ana", AuthMethod: "email", Role: "user"}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&UserAuth{
		UserID: user.ID, Provider: "email", ProviderUserID: email, PasswordHash: hash,
	}).Error)
	return user.ID
}

func TestPostgresCorrectEmailMovesAccountAndInvite(t *testing.T) {
	db := newCorrectEmailPostgres(t)
	svc := NewAuthService(db)
	userID := seedUnverified(t, db, "tyop@example.com")
	batch := seedInviteClaim(t, db, "tyop@example.com")

	token, err := svc.CorrectUnverifiedEmail("Tyop@example.com", "right@example.com")
	require.NoError(t, err)
	require.NotEmpty(t, token)

	resent, err := svc.ResendVerification("tyop@example.com")
	require.NoError(t, err)
	require.Empty(t, resent, "a resend must not replace the corrected link")

	identity, err := svc.VerifyEmailIdentity(token)
	require.NoError(t, err)
	require.Equal(t, userID, identity.User.ID)
	require.Equal(t, "right@example.com", identity.User.Email)
	require.True(t, identity.User.EmailVerified)

	var auth UserAuth
	require.NoError(t, db.Where("user_id = ?", userID).First(&auth).Error)
	require.Equal(t, "right@example.com", auth.ProviderUserID)
	var claims []runtimecontrol.InviteClaim
	require.NoError(t, db.Where("invite_batch_id = ?", batch).Find(&claims).Error)
	require.Len(t, claims, 1)
	require.Equal(t, "right@example.com", claims[0].NormalizedEmail)

	// The password update runs its CASE on Postgres too.
	stored, err := svc.PasswordIdentity(userID)
	require.NoError(t, err)
	require.NoError(t, svc.ChangePassword(stored, "another-pass1"))
	_, err = svc.LoginWithEmail("right@example.com", "another-pass1")
	require.NoError(t, err)
}

func TestPostgresPasswordResetEndsAPendingCorrection(t *testing.T) {
	db := newCorrectEmailPostgres(t)
	svc := NewAuthService(db)
	seedUnverified(t, db, "tyop@example.com")
	reset, err := svc.RequestPasswordReset("tyop@example.com")
	require.NoError(t, err)
	token, err := svc.CorrectUnverifiedEmail("tyop@example.com", "right@example.com")
	require.NoError(t, err)

	_, err = svc.ResetPassword(reset, "strangers-pass1")
	require.NoError(t, err)
	_, err = svc.VerifyEmailIdentity(token)
	require.ErrorIs(t, err, ErrTokenInvalid)
}

// Two accounts correct to the same free address and open both links at once:
// exactly one gets it, the other keeps its own address and stays usable.
func TestPostgresTwoAccountsCorrectToTheSameAddress(t *testing.T) {
	db := newCorrectEmailPostgres(t)
	svc := NewAuthService(db)
	first := seedUnverified(t, db, "one@example.com")
	second := seedUnverified(t, db, "two@example.com")

	emails := []string{"one@example.com", "two@example.com"}
	for round := range 5 {
		target := string(rune('a'+round)) + "-shared@example.com"
		tokens := make([]string, 2)
		var wg sync.WaitGroup
		for i, from := range emails {
			wg.Go(func() {
				token, err := svc.CorrectUnverifiedEmail(from, target)
				if err == nil {
					tokens[i] = token
				}
			})
		}
		wg.Wait()
		require.NotEmpty(t, tokens[0])
		require.NotEmpty(t, tokens[1], "nobody has the address yet, so both get a link")

		errs := make([]error, 2)
		start := make(chan struct{})
		for i, token := range tokens {
			wg.Go(func() {
				<-start
				_, errs[i] = svc.VerifyEmailIdentity(token)
			})
		}
		close(start)
		wg.Wait()

		winner, loser := 0, 1
		if errs[0] != nil {
			winner, loser = 1, 0
		}
		require.NoError(t, errs[winner])
		require.ErrorIs(t, errs[loser], ErrTokenInvalid, "the loser gets the normal invalid-link answer")

		var holders []database.User
		require.NoError(t, db.Where("email = ?", target).Find(&holders).Error)
		require.Len(t, holders, 1)
		require.Equal(t, []uint{first, second}[winner], holders[0].ID)
		var left UserAuth
		require.NoError(t, db.Where("user_id = ?", []uint{first, second}[loser]).First(&left).Error)
		require.Equal(t, emails[loser], left.ProviderUserID)
		require.False(t, left.EmailVerified)

		// Back to the start for the next round.
		require.NoError(t, db.Model(&database.User{}).Where("id = ?", holders[0].ID).
			Updates(map[string]any{"email": emails[winner], "email_verified": false}).Error)
		require.NoError(t, db.Model(&UserAuth{}).Where("user_id = ?", holders[0].ID).
			Updates(map[string]any{"provider_user_id": emails[winner], "email_verified": false}).Error)
	}
}

func seedInviteClaim(t *testing.T, db *gorm.DB, email string) uint64 {
	t.Helper()
	service := runtimecontrol.New(db)
	batch, code, err := service.CreateInviteBatch(t.Context(), runtimecontrol.CreateInviteBatchInput{
		Name: "one", CohortCap: 1, Owner: "self-host", Reason: "test", ExpiresAt: time.Now().Add(time.Hour), Actor: "admin@example.test",
	})
	require.NoError(t, err)
	require.NoError(t, service.RegisterWithInvite(t.Context(), email, code, func(*gorm.DB) error { return nil }))
	return batch.ID
}
