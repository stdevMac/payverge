package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Confirming cash with the register closed answers 409. Once the register is
// open, the same click must reach the handler.
func TestIdempotency_DoesNotCache409(t *testing.T) {
	db := newIdempotencyTestDB(t)
	require.Equal(t, http.StatusConflict, driveOnce(t, db, "k-409", http.StatusConflict))
	require.Equal(t, http.StatusOK, driveOnce(t, db, "k-409", http.StatusOK))
	require.Equal(t, http.StatusOK, driveOnce(t, db, "k-409", http.StatusInternalServerError), "the success is stored")
}

func TestIdempotency_PanicReleasesKey(t *testing.T) {
	db := newIdempotencyTestDB(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }))
	r.POST("/close", Idempotency(db, "bill_close"), func(*gin.Context) { panic("boom") })
	req := httptest.NewRequest(http.MethodPost, "/close", http.NoBody)
	req.Header.Set(IdempotencyHeaderName, "k-panic")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusInternalServerError, w.Code, "the panic still reaches the recovery middleware")

	require.Equal(t, http.StatusOK, driveOnce(t, db, "k-panic", http.StatusOK))
}

func TestIdempotency_TakesOverUnfinishedAndExpiredRows(t *testing.T) {
	seed := func(t *testing.T, db *gorm.DB, status int, age, ttl time.Duration, body string) *IdempotencyKey {
		t.Helper()
		row := &IdempotencyKey{
			Key: "k", Endpoint: "bill_close", RequestHash: sha256Hex([]byte(body)), ResponseStatus: status,
			ResponseBody: []byte(`{"old":true}`), CreatedAt: time.Now().Add(-age), TTLAt: time.Now().Add(ttl),
		}
		require.NoError(t, db.Create(row).Error)
		return row
	}
	for _, tc := range []struct {
		name     string
		status   int
		age, ttl time.Duration
		body     string
		want     int
	}{
		{"still running", 0, 30 * time.Second, 23 * time.Hour, "", http.StatusTooEarly},
		{"interrupted by a restart", 0, 3 * time.Minute, 23 * time.Hour, "", http.StatusCreated},
		{"interrupted, but another body", 0, 3 * time.Minute, 23 * time.Hour, "other", http.StatusConflict},
		{"finished long ago", http.StatusOK, 3 * time.Hour, 21 * time.Hour, "", http.StatusOK},
		{"expired", http.StatusOK, 25 * time.Hour, -time.Hour, "other", http.StatusCreated},
		{"interrupted and expired", 0, 25 * time.Hour, -time.Hour, "", http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newIdempotencyTestDB(t)
			row := seed(t, db, tc.status, tc.age, tc.ttl, tc.body)
			require.Equal(t, tc.want, driveOnce(t, db, "k", http.StatusCreated))
			if tc.want != http.StatusCreated {
				return
			}
			var rows []IdempotencyKey
			require.NoError(t, db.Find(&rows).Error)
			require.Len(t, rows, 1)
			require.Equal(t, row.ID, rows[0].ID)
			require.Equal(t, http.StatusCreated, rows[0].ResponseStatus)
			require.True(t, rows[0].TTLAt.After(time.Now().Add(23*time.Hour)))
			require.Equal(t, http.StatusCreated, driveOnce(t, db, "k", http.StatusOK), "the new response is replayed")
		})
	}
}

// Two retries that both read the abandoned row: only one may run.
func TestClaimIdempotencyRow_OneTakesOver(t *testing.T) {
	db := newIdempotencyTestDB(t)
	now := time.Now()
	row := IdempotencyKey{Key: "k", Endpoint: "e", RequestHash: "h", CreatedAt: now.Add(-time.Hour), TTLAt: now.Add(time.Hour)}
	require.NoError(t, db.Create(&row).Error)
	next := row
	next.CreatedAt, next.TTLAt = now, now.Add(idempotencyTTL)
	for _, want := range []bool{true, false} {
		attempt := next
		claimed, err := claimIdempotencyRow(db, &attempt, now)
		require.NoError(t, err)
		require.Equal(t, want, claimed)
	}
}

func TestPurgeExpiredIdempotencyKeys(t *testing.T) {
	db := newIdempotencyTestDB(t)
	now := time.Now()
	rows := make([]IdempotencyKey, 0, 2002)
	for i := range 2001 {
		rows = append(rows, IdempotencyKey{Key: fmt.Sprintf("old-%d", i), Endpoint: "e", RequestHash: "h", TTLAt: now.Add(-time.Minute)})
	}
	rows = append(rows, IdempotencyKey{Key: "live", Endpoint: "e", RequestHash: "h", TTLAt: now.Add(time.Minute)})
	require.NoError(t, db.CreateInBatches(&rows, 100).Error)
	require.NoError(t, PurgeExpiredIdempotencyKeys(db))
	var left []string
	require.NoError(t, db.Model(&IdempotencyKey{}).Pluck("key", &left).Error)
	require.Equal(t, "live", strings.Join(left, ","))
}
