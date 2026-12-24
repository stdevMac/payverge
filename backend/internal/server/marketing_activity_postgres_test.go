package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
)

// The review handoff on the production schema: staff mark a creative ready, the
// owner approves it, staff post it. SQLite does not hold the status CHECK that
// used to turn the first two steps into a 500.
func TestMarketingActivityHandoffOnPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	pg, err := genesisdb.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	prev := database.GetDB()
	t.Cleanup(func() { database.SetTestDB(prev) })
	database.SetTestDB(pg.DB)
	biz := &database.Business{BusinessId: "mkt-pg", Name: "Marketing", OwnerAddress: "0xowner", IsActive: true}
	require.NoError(t, pg.DB.Create(biz).Error)

	record := func(action string, staff bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c := marketingActivityCtx(w, http.MethodPost,
			`{"action":"`+action+`","suggestion":{"id":"1:offer:pg","play":"offer","title":"Sale"},"creative_snapshot":`+validCreativeSnapshotJSON()+`}`,
			biz.BusinessId)
		if staff {
			c.Set("staff_id", uint(7))
		}
		RecordMarketingActivityHandler(c)
		return w
	}

	for _, step := range []struct {
		action string
		staff  bool
		status string
	}{
		{"mark_ready", true, "ready"},
		{"approve", false, "approved"},
		{"post", true, "posted"},
		{"dismiss", true, "dismissed"},
	} {
		w := record(step.action, step.staff)
		require.Equalf(t, http.StatusOK, w.Code, "%s: %s", step.action, w.Body.String())
		require.Contains(t, w.Body.String(), `"status":"`+step.status+`"`)
	}
}
