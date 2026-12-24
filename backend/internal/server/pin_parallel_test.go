package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestPinGuessesInParallelStopAtTheLimit(t *testing.T) {
	db := setupStaffHandlerTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() }) // drops the in-memory database, for -count
	require.NoError(t, db.AutoMigrate(&database.AuthAttempt{}, &database.CompVoidAudit{}))
	checkParallelPinGuesses(t)
}

// checkParallelPinGuesses sends 60 PINs at once to every place that takes one.
func checkParallelPinGuesses(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	const guesses, limit, right = 60, 5, "7341"
	SetManagerPinThrottle(auththrottle.New(database.GetDB(), auththrottle.Config{MaxAttempts: limit}))
	t.Cleanup(func() { SetManagerPinThrottle(nil) })
	business := createOwnedBusiness(t, "0xParallelPin", "Parallel")

	serve := func(staffID uint, handler gin.HandlerFunc, body, header string) int {
		r := gin.New()
		r.POST("/staff/:staff_id/pin", stubStaffContext(staffID), handler, func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/staff/%d/pin", staffID), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(managerPinHeader, header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	surfaces := map[string]func(staffID uint, pin string) int{
		"manager": func(id uint, pin string) int {
			return serve(id, RequireManagerPIN("bill_item", "void"), "", pin)
		},
		"change": func(id uint, pin string) int {
			return serve(id, SetStaffPin, `{"pin":"9999","current_pin":"`+pin+`"}`, "")
		},
		"kiosk": func(id uint, pin string) int {
			return serve(id, func(c *gin.Context) {
				switch _, err := VerifyKioskPin(c.Request.Context(), id, pin); err {
				case nil:
				case database.ErrPinInvalid:
					c.AbortWithStatus(http.StatusForbidden)
				case ErrKioskPinLocked:
					c.AbortWithStatus(http.StatusTooManyRequests)
				default:
					c.AbortWithStatus(http.StatusInternalServerError)
				}
			}, "", "")
		},
	}
	for name, guess := range surfaces {
		for _, withRight := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/right=%v", name, withRight), func(t *testing.T) {
				staff := createStaffMember(t, business.ID, fmt.Sprintf("%s-%v@example.com", name, withRight), name)
				require.NoError(t, database.SetStaffPin(staff.ID, right))
				var mu sync.Mutex
				codes := map[int]int{}
				var wg sync.WaitGroup
				start := make(chan struct{})
				for i := range guesses {
					pin := fmt.Sprintf("%04d", i)
					if withRight && i == guesses/2 {
						pin = right
					}
					wg.Go(func() {
						<-start
						code := guess(staff.ID, pin)
						mu.Lock()
						defer mu.Unlock()
						codes[code]++
					})
				}
				close(start)
				wg.Wait()

				wrong, accepted, refused := codes[http.StatusForbidden], codes[http.StatusOK], codes[http.StatusTooManyRequests]
				require.Equal(t, guesses, wrong+accepted+refused, "unexpected status: %v", codes)
				if accepted == 0 {
					require.Equal(t, limit, wrong, "PINs checked: %v", codes)
					return
				}
				// The right PIN got its turn before the lock and reset the count.
				require.True(t, withRight && accepted == 1, "%v", codes)
				require.LessOrEqual(t, wrong, limit-1+limit, "PINs checked: %v", codes)
			})
		}
	}
}
