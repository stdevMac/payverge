//go:build integration
// +build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/server"
)

func openAdminUsersPG(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping Postgres integration test")
	}
	gin.SetMode(gin.TestMode)
	gormDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	database.SetTestDB(gormDB)
	require.NoError(t, gormDB.AutoMigrate(&database.User{}, &database.Business{}))
	return gormDB
}

// The search and status filters join businesses. SQLite accepts the SELECT
// DISTINCT users.id ... ORDER BY users.created_at that used to be sent for the
// list; Postgres refuses it, so the page answered 500.
func TestGetUserList_FiltersOnPostgres(t *testing.T) {
	db := openAdminUsersPG(t)
	tag := fmt.Sprintf("ul%d", time.Now().UnixNano())
	closedAt := time.Now()
	statuses := []string{"active", "suspended", "closed"}
	var userIDs []uint
	t.Cleanup(func() {
		db.Exec("DELETE FROM businesses WHERE user_id IN ?", userIDs)
		db.Exec("DELETE FROM users WHERE id IN ?", userIDs)
	})
	for _, status := range statuses {
		user := &database.User{
			Name: tag + " " + status, Email: tag + "-" + status + "@payverge.test",
			Address: tag + status, Role: "user",
		}
		require.NoError(t, db.Create(user).Error)
		userIDs = append(userIDs, user.ID)
		// Two venues per owner: the join must not repeat the owner.
		for i := 0; i < 2; i++ {
			biz := &database.Business{
				BusinessId: fmt.Sprintf("%s-%s-%d", tag, status, i),
				CustomURL:  fmt.Sprintf("%s-%s-%d", tag, status, i),
				Name:       "Venue " + tag, UserID: &user.ID,
			}
			if status == "closed" {
				biz.ClosedAt = &closedAt
			}
			require.NoError(t, db.Create(biz).Error)
			// The column defaults to true, so Create cannot store false.
			require.NoError(t, db.Model(biz).Update("is_active", status == "active").Error)
		}
	}

	router := gin.New()
	router.GET("/users", server.GetUserList)
	list := func(query url.Values) []server.AdminUserListItem {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var body struct {
			Users []server.AdminUserListItem `json:"users"`
			Total int64                      `json:"total"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.EqualValues(t, len(body.Users), body.Total)
		return body.Users
	}

	require.Len(t, list(url.Values{"search": {"venue " + tag}}), 3)
	for _, status := range statuses {
		users := list(url.Values{"search": {tag}, "status": {status}})
		require.Len(t, users, 1, status)
		require.Equal(t, tag+" "+status, users[0].Name)
		require.Equal(t, tag+"-"+status+"@payverge.test", users[0].Email)
	}
}

// Two admins who leave at the same moment must not both count the other one.
func TestDeleteAccount_LastTwoAdminsAtOnce(t *testing.T) {
	db := openAdminUsersPG(t)
	var others int64
	require.NoError(t, db.Model(&database.User{}).
		Where("role = ? AND deleted_at IS NULL", "admin").Count(&others).Error)
	if others > 0 {
		t.Skip("the test database already has a platform admin")
	}
	tag := fmt.Sprintf("la%d", time.Now().UnixNano())
	admins := make([]*database.User, 2)
	for i := range admins {
		admins[i] = &database.User{
			Email: fmt.Sprintf("%s-%d@payverge.test", tag, i), Address: fmt.Sprintf("%s-%d", tag, i), Role: "admin",
		}
		require.NoError(t, db.Create(admins[i]).Error)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id IN ?", []uint{admins[0].ID, admins[1].ID}) })

	var wg sync.WaitGroup
	for _, admin := range admins {
		wg.Add(1)
		go func(admin *database.User) {
			defer wg.Done()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"confirm_email":"`+admin.Email+`"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("user_id", admin.ID)
			server.RequestAccountDeletion(c)
		}(admin)
	}
	wg.Wait()

	var left int64
	require.NoError(t, db.Model(&database.User{}).
		Where("role = ? AND deleted_at IS NULL", "admin").Count(&left).Error)
	require.EqualValues(t, 1, left)
}
