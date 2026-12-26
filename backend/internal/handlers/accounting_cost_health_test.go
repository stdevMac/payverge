package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/foodcost"
)

func TestCostHealthFieldsLeaveOutWhatIsNotKnown(t *testing.T) {
	for name, tc := range map[string]struct {
		fc         foodcost.Report
		fcOK       bool
		hasLabor   bool
		coverage   float64
		hasFood    bool
		wantsPrime bool
	}{
		"costed":           {foodcost.Report{TotalRevenue: 1000, CostedRevenue: 250, EstimatedCOGS: 100}, true, true, 0.25, true, true},
		"no recipes":       {foodcost.Report{TotalRevenue: 1000}, true, true, 0, false, false},
		"food cost failed": {foodcost.Report{}, false, true, 0, false, false},
		"no payroll":       {foodcost.Report{TotalRevenue: 1000, CostedRevenue: 1000, EstimatedCOGS: 100}, true, false, 1, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			data := gin.H{}
			mergeCostHealthFields(data, composeCostHealth(1000, 300, tc.fc, tc.fcOK), hasFoodCost(tc.fc, tc.fcOK), tc.hasLabor)
			require.InDelta(t, tc.coverage, data["recipe_coverage_pct"], 0.0001)
			require.Equal(t, tc.hasFood, data["has_food_cost"])
			_, hasPrime := data["prime_cost_pct"]
			require.Equal(t, tc.wantsPrime, hasPrime)
		})
	}
}

// A statement with a cost of goods of 0 looks like a better month than it was.
func TestProfitLossFailsWhenFoodCostCannotBeRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gormDB := setupLaborHandlerDB(t)
	business := createAccountingHandlerBusiness(t, "0xPnlFood")
	handler := NewAccountingHandler(database.GetDBWrapper())
	router := ownerRouter("0xPnlFood")
	router.GET("/b/:id/pnl", handler.GetProfitLoss)
	router.GET("/b/:id/pnl.csv", handler.ExportProfitLossCSV)

	get := func(path string) int {
		w := performAccountingRequest(t, router, http.MethodGet, fmt.Sprintf("/b/%d/%s?start=2026-06-01&end=2026-06-07", business.ID, path), nil)
		require.True(t, w.Code != http.StatusInternalServerError || json.Valid(w.Body.Bytes()))
		return w.Code
	}
	require.Equal(t, http.StatusOK, get("pnl"))
	require.NoError(t, gormDB.Migrator().DropTable(&database.InventoryRecipe{}))
	require.Equal(t, http.StatusInternalServerError, get("pnl"))
	require.Equal(t, http.StatusInternalServerError, get("pnl.csv"))
}
